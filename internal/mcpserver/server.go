package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/gitx"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/report"
	"github.com/ravistakumar/trysquare/internal/store"
)

// Instructions are sent to clients when they connect.
const Instructions = `trysquare verifies a code change in a git repository: tests vs the base commit, mutation testing of changed lines, risk, and an evidence bundle. Call verify with the repository path when you think a change is done. If the result is "running", call get_run with the run_id until it finishes. Fix newly failing tests first, then strengthen tests to kill surviving mutants, then verify again. Editing, skipping or removing existing tests is detected and reported to reviewers. Use get_evidence (markdown) for the pull request description.`

const nextPoll = "Call get_run with this run_id until it finishes."

// VerifyInput is the verify tool's input.
type VerifyInput struct {
	Repo        string `json:"repo" jsonschema:"absolute path of the repository to verify"`
	Base        string `json:"base,omitempty" jsonschema:"git ref or SHA to compare with; default: merge-base with the default branch"`
	WaitSeconds *int   `json:"wait_seconds,omitempty" jsonschema:"seconds to wait for completion, 0-50, default 50"`
	NoMutation  bool   `json:"no_mutation,omitempty" jsonschema:"skip mutation testing for a fast check"`
}

// GetRunInput is the get_run tool's input.
type GetRunInput struct {
	Repo        string `json:"repo" jsonschema:"absolute path of the repository"`
	RunID       string `json:"run_id" jsonschema:"run id from verify, or latest"`
	WaitSeconds *int   `json:"wait_seconds,omitempty" jsonschema:"seconds to wait, 0-50, default 50"`
}

// GetEvidenceInput is the get_evidence tool's input.
type GetEvidenceInput struct {
	Repo   string `json:"repo" jsonschema:"absolute path of the repository"`
	RunID  string `json:"run_id" jsonschema:"run id, or latest"`
	Format string `json:"format,omitempty" jsonschema:"markdown (default) or json"`
}

// RunOutput is the result of verify and get_run: a summary, or the
// progress of a run that is still going.
type RunOutput struct {
	report.Summary
	Progress *pipeline.Progress `json:"progress,omitempty"`
}

// EvidenceOutput is the result of get_evidence.
type EvidenceOutput struct {
	Format  string `json:"format"`
	Content string `json:"content"`
}

// Option configures New.
type Option func(*server)

// WithWaitCap sets the longest a tool call waits for a run (default 50s,
// under the 60s tool timeout some clients use).
func WithWaitCap(d time.Duration) Option { return func(s *server) { s.waitCap = d } }

type server struct {
	m       *Manager
	waitCap time.Duration
}

// New builds the MCP server with the verify, get_run and get_evidence tools.
func New(version string, m *Manager, opts ...Option) *mcp.Server {
	s := &server{m: m, waitCap: 50 * time.Second}
	for _, o := range opts {
		o(s)
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "trysquare", Version: version}, &mcp.ServerOptions{Instructions: Instructions})
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "verify",
		Description: "Verify the change in a git repository against its base: tests on both sides, mutation testing of changed lines, test edits, risk. Returns the result, or a run_id with progress if it is still running.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true},
	}, s.verify)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_run",
		Description: "Wait for a run started by verify and return its result, or its progress if it is still running.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.getRun)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_evidence",
		Description: "The reviewer report of a finished run as markdown (for a pull request description), or its full evidence as JSON.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, s.getEvidence)
	return srv
}

// checkRepo requires an absolute path inside a git work tree and returns
// the run store it uses.
func (s *server) checkRepo(ctx context.Context, repo string) (string, error) {
	if !filepath.IsAbs(repo) {
		return "", fmt.Errorf("repo must be an absolute path, not %q", repo)
	}
	if _, err := gitx.Open(ctx, repo); err != nil {
		return "", fmt.Errorf("repo %q is not inside a git work tree: %v", repo, err)
	}
	dir, err := pipeline.StoreDir(ctx, pipeline.Options{RepoDir: repo})
	if err != nil {
		return "", err
	}
	s.m.addStore(dir)
	return dir, nil
}

func (s *server) wait(secs *int) time.Duration {
	d := s.waitCap
	if secs != nil {
		d = time.Duration(max(*secs, 0)) * time.Second
	}
	return min(d, s.waitCap)
}

func (s *server) verify(ctx context.Context, req *mcp.CallToolRequest, in VerifyInput) (*mcp.CallToolResult, RunOutput, error) {
	if _, err := s.checkRepo(ctx, in.Repo); err != nil {
		return nil, RunOutput{}, err
	}
	st, err := s.m.Start(pipeline.Options{RepoDir: in.Repo, Base: in.Base, NoMutation: in.NoMutation})
	if err != nil {
		return nil, RunOutput{}, err
	}
	return s.await(ctx, req, st.RunID, s.wait(in.WaitSeconds))
}

func (s *server) getRun(ctx context.Context, req *mcp.CallToolRequest, in GetRunInput) (*mcp.CallToolResult, RunOutput, error) {
	dir, err := s.checkRepo(ctx, in.Repo)
	if err != nil {
		return nil, RunOutput{}, err
	}
	id, err := s.resolve(dir, in.RunID)
	if err != nil {
		return nil, RunOutput{}, err
	}
	return s.await(ctx, req, id, s.wait(in.WaitSeconds))
}

// resolve turns "latest" into the newest stored run's ID, and accepts a
// run ID only if the run belongs to the store of the repository named in
// the call.
func (s *server) resolve(dir, id string) (string, error) {
	if id != "latest" {
		if d, ok := s.m.storeOf(id); ok {
			if d != dir {
				return "", fmt.Errorf("unknown run %q in this repository", id)
			}
			return id, nil
		}
		if _, err := (&store.Store{Dir: dir}).Load(id); err != nil {
			return "", fmt.Errorf("unknown run %q in this repository", id)
		}
		return id, nil
	}
	e, err := (&store.Store{Dir: dir}).Load("latest")
	if err != nil {
		return "", err
	}
	return e.RunID, nil
}

// await waits up to d for a run, forwarding progress when the client asked
// for it, and summarizes the state.
func (s *server) await(ctx context.Context, req *mcp.CallToolRequest, id string, d time.Duration) (*mcp.CallToolResult, RunOutput, error) {
	if tok := req.Params.GetProgressToken(); tok != nil && d > 0 {
		ch, stop := s.m.Subscribe(id)
		defer stop()
		go func() {
			n := 0
			for p := range ch {
				n++
				_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
					ProgressToken: tok, Progress: float64(n), Message: p.Stage + ": " + p.Message,
				})
			}
		}()
	}
	st, err := s.m.Wait(ctx, id, d)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return nil, RunOutput{}, err
	}
	return nil, s.output(st), nil
}

func (s *server) output(st State) RunOutput {
	switch {
	case st.Status == StatusFailed:
		return RunOutput{Summary: emptySummary(st.RunID, StatusFailed, "The run failed: "+st.Err+". Fix the cause, then call verify again.")}
	case st.Evidence == nil:
		return RunOutput{Summary: emptySummary(st.RunID, StatusRunning, nextPoll), Progress: st.Progress}
	}
	sum := report.Summarize(st.Evidence, 10)
	if dir, ok := s.m.storeOf(st.Evidence.RunID); ok {
		sum.ReportPath = filepath.Join((&store.Store{Dir: dir}).RunDir(st.Evidence.RunID), "report.md")
	}
	return RunOutput{Summary: sum}
}

func emptySummary(id, status, next string) report.Summary {
	return report.Summary{
		RunID: id, Status: status, Reasons: []string{}, Mutants: map[evidence.MutantStatus]int{},
		Survivors: []report.Survivor{}, TestChanges: []string{}, Uncovered: []string{}, Next: next,
	}
}

func (s *server) getEvidence(ctx context.Context, req *mcp.CallToolRequest, in GetEvidenceInput) (*mcp.CallToolResult, EvidenceOutput, error) {
	if in.Format == "" {
		in.Format = "markdown"
	}
	if in.Format != "markdown" && in.Format != "json" {
		return nil, EvidenceOutput{}, fmt.Errorf("format must be markdown or json, not %q", in.Format)
	}
	dir, err := s.checkRepo(ctx, in.Repo)
	if err != nil {
		return nil, EvidenceOutput{}, err
	}
	id, err := s.resolve(dir, in.RunID)
	if err != nil {
		return nil, EvidenceOutput{}, err
	}
	st, err := s.m.Wait(ctx, id, 0)
	if err != nil {
		return nil, EvidenceOutput{}, err
	}
	if st.Evidence == nil {
		return nil, EvidenceOutput{}, fmt.Errorf("run %s is %s; call get_run until it finishes", id, st.Status)
	}
	e := st.Evidence
	st2 := &store.Store{Dir: dir}
	var content string
	if in.Format == "json" {
		b, err := st2.ReadRunFile(e.RunID, store.EvidenceFile)
		if err != nil {
			if b, err = evidence.JSON(e); err != nil {
				return nil, EvidenceOutput{}, err
			}
		}
		content = string(b)
	} else if b, err := st2.ReadRunFile(e.RunID, "report.md"); err == nil {
		content = string(b)
	} else {
		content = report.Markdown(e)
	}
	res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: content}}}
	return res, EvidenceOutput{Format: in.Format, Content: content}, nil
}
