package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/testrepo"
)

// survivorRun is a RunFunc whose runs take delay and end warn with one
// survivor.
func survivorRun(delay time.Duration) RunFunc {
	return func(ctx context.Context, o pipeline.Options) (*evidence.Evidence, error) {
		o.Progress(pipeline.Progress{Stage: "mutation", Done: 1, Total: 3, Message: "mutant 1 of 3"})
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		m := evidence.Mutant{ID: "m_1", Path: "a.go", Package: "example.com/a", Operator: "ROR_BOUNDARY", Original: ">=", Replacement: ">", Line: 3, Status: evidence.Survived, TestsRun: 2, Snippet: "return x >= 0"}
		return &evidence.Evidence{
			Schema: evidence.Schema, RunID: o.RunID,
			Mutation: &evidence.Mutation{Mutants: []evidence.Mutant{m}, Counts: map[evidence.MutantStatus]int{evidence.Survived: 1}, Complete: true},
			Verdict: evidence.Verdict{Result: evidence.ResultWarn, Status: evidence.StatusComplete,
				Reasons: []evidence.Reason{{Code: "mutants_survived", Severity: evidence.SeverityWarn, Message: "1 mutant survived."}}},
		}, nil
	}
}

func connect(t *testing.T, run RunFunc, opts ...Option) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv := New("test", NewManager(ctx, run), opts...)
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		json.Unmarshal(b, &out)
	}
	return res, out
}

func gitRepo(t *testing.T) string {
	r := testrepo.New(t)
	r.Write(t, "a.txt", "a\n")
	r.Commit(t, "base")
	r.Write(t, "a.txt", "b\n")
	return r.Dir
}

func TestListTools(t *testing.T) {
	cs := connect(t, survivorRun(0))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.OutputSchema == nil {
			t.Errorf("%s has no output schema", tool.Name)
		}
		if ro := tool.Annotations != nil && tool.Annotations.ReadOnlyHint; ro != (tool.Name != "verify") {
			t.Errorf("%s readOnlyHint = %v", tool.Name, ro)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"get_evidence", "get_run", "verify"}) {
		t.Fatalf("tools %v", names)
	}
}

func TestVerifyThenGetRun(t *testing.T) {
	cs := connect(t, survivorRun(200*time.Millisecond))
	repo := gitRepo(t)
	res, out := call(t, cs, "verify", map[string]any{"repo": repo, "wait_seconds": 0})
	if res.IsError || out["status"] != "running" || out["run_id"] == "" {
		t.Fatalf("verify = %v %v", res.Content, out)
	}
	id := out["run_id"].(string)
	res, out = call(t, cs, "get_run", map[string]any{"repo": repo, "run_id": id, "wait_seconds": 10})
	if res.IsError || out["status"] != "complete" || out["verdict"] != "warn" {
		t.Fatalf("get_run = %v %v", res.Content, out)
	}
	sv, _ := out["survivors"].([]any)
	if len(sv) != 1 || !strings.Contains(sv[0].(map[string]any)["change"].(string), ">=") {
		t.Fatalf("survivors %v", out["survivors"])
	}
	res, out = call(t, cs, "get_evidence", map[string]any{"repo": repo, "run_id": id})
	if res.IsError || !strings.HasPrefix(out["content"].(string), "## trysquare:") || out["format"] != "markdown" {
		t.Fatalf("get_evidence = %v %v", res.Content, out)
	}
	res, out = call(t, cs, "get_evidence", map[string]any{"repo": repo, "run_id": id, "format": "json"})
	var e evidence.Evidence
	if res.IsError || json.Unmarshal([]byte(out["content"].(string)), &e) != nil || e.RunID != id {
		t.Fatalf("get_evidence json = %v %v", res.Content, out)
	}
}

func TestWaitIsCapped(t *testing.T) {
	cs := connect(t, survivorRun(2*time.Second), WithWaitCap(100*time.Millisecond))
	start := time.Now()
	res, out := call(t, cs, "verify", map[string]any{"repo": gitRepo(t), "wait_seconds": 500})
	if res.IsError || out["status"] != "running" {
		t.Fatalf("verify = %v %v", res.Content, out)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("verify waited %s", el)
	}
	if p, _ := out["progress"].(map[string]any); p == nil || p["stage"] != "mutation" {
		t.Errorf("no progress in a running result: %v", out)
	}
}

func TestRelativeRepoIsAToolError(t *testing.T) {
	cs := connect(t, survivorRun(0))
	for _, repo := range []string{"relative/dir", filepath.Join(t.TempDir(), "not-a-repo")} {
		res, _ := call(t, cs, "verify", map[string]any{"repo": repo})
		if !res.IsError {
			t.Errorf("verify accepted repo %q", repo)
		}
	}
}

// A run directory planted in the repository cannot make get_evidence return
// another file through a symlink.
func TestGetEvidenceDoesNotFollowSymlinks(t *testing.T) {
	cs := connect(t, survivorRun(0))
	repo := gitRepo(t)
	id := "run_20261205T181203Z_9b7e"
	runDir := filepath.Join(repo, ".trysquare", "runs", id)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := evidence.Evidence{Schema: evidence.Schema, RunID: id, Verdict: evidence.Verdict{Result: evidence.ResultPass, Status: evidence.StatusComplete}}
	b, _ := evidence.JSON(e)
	if err := os.WriteFile(filepath.Join(runDir, "evidence.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("SECRET-TOKEN"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(runDir, "report.md")); err != nil {
		t.Fatal(err)
	}
	res, out := call(t, cs, "get_evidence", map[string]any{"repo": repo, "run_id": id})
	if s, _ := out["content"].(string); strings.Contains(s, "SECRET-TOKEN") {
		t.Fatalf("get_evidence returned the symlink target: %v", res.Content)
	}
}

// get_run and get_evidence answer only for runs of the repository named in
// the call.
func TestRunsAreScopedToTheirRepository(t *testing.T) {
	cs := connect(t, survivorRun(0))
	a, b := gitRepo(t), gitRepo(t)
	res, out := call(t, cs, "verify", map[string]any{"repo": a, "wait_seconds": 10})
	if res.IsError || out["status"] != "complete" {
		t.Fatalf("verify = %v %v", res.Content, out)
	}
	id := out["run_id"].(string)
	for _, tool := range []string{"get_run", "get_evidence"} {
		res, out := call(t, cs, tool, map[string]any{"repo": b, "run_id": id})
		if !res.IsError {
			t.Errorf("%s answered for another repository's run: %v", tool, out)
		}
		if res, _ := call(t, cs, tool, map[string]any{"repo": a, "run_id": id}); res.IsError {
			t.Errorf("%s refused the run's own repository: %v", tool, res.Content)
		}
	}
}
