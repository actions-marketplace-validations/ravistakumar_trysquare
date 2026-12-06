package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

func TestStrykerExport(t *testing.T) {
	a := "package a\n\nfunc F(x int) bool { return x >= 0 }\n"
	b := "package b\n\nfunc G() error {\n\tif err := h(); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	e := &evidence.Evidence{Mutation: &evidence.Mutation{Mutants: []evidence.Mutant{
		{ID: "m_1", Path: "a/a.go", Operator: "ROR_BOUNDARY", Original: ">=", Replacement: ">", Line: 3, Col: 31, EndLine: 3, EndCol: 33, Status: evidence.Survived, TestsRun: 2, DurationMS: 120},
		{ID: "m_2", Path: "b/b.go", Operator: "ERR_SWALLOW", Original: "return err", Replacement: "return nil", Line: 5, Col: 3, EndLine: 5, EndCol: 13, Status: evidence.Killed, KilledBy: []string{"TestG"}, TestsRun: 1, DurationMS: 80},
		{ID: "m_3", Path: "b/b.go", Operator: "ROR_NEGATE", Original: "!=", Replacement: "==", Line: 4, Col: 24, EndLine: 4, EndCol: 26, Status: evidence.ToolError, Reason: "test binary crashed"},
		{ID: "m_4", Path: "b/b.go", Operator: "STMT_REMOVE", Original: "return nil", Replacement: "", Line: 7, Col: 2, EndLine: 7, EndCol: 12, Status: evidence.NotRun},
	}}}
	out, err := Stryker(e, map[string][]byte{"a/a.go": []byte(a), "b/b.go": []byte(b)})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["schemaVersion"] != "2" {
		t.Errorf("schemaVersion %v", doc["schemaVersion"])
	}
	th := doc["thresholds"].(map[string]any)
	if th["high"] != 80.0 || th["low"] != 60.0 {
		t.Errorf("thresholds %v", th)
	}
	if _, ok := doc["projectRoot"]; !ok {
		t.Error("no projectRoot")
	}
	enum := map[string]bool{"Killed": true, "Survived": true, "NoCoverage": true, "CompileError": true, "Timeout": true, "RuntimeError": true, "Pending": true, "Ignored": true}
	want := map[string]string{"m_1": "Survived", "m_2": "Killed", "m_3": "RuntimeError", "m_4": "Pending"}
	files := doc["files"].(map[string]any)
	if len(files) != 2 {
		t.Fatalf("files %v", files)
	}
	seen := 0
	for path, f := range files {
		f := f.(map[string]any)
		if f["language"] != "go" {
			t.Errorf("%s language %v", path, f["language"])
		}
		lines := strings.Split(f["source"].(string), "\n")
		for _, m := range f["mutants"].([]any) {
			m := m.(map[string]any)
			for _, k := range []string{"id", "mutatorName", "replacement", "location", "status", "statusReason", "killedBy", "testsCompleted", "duration"} {
				if _, ok := m[k]; !ok {
					t.Errorf("%s mutant %v lacks %s", path, m["id"], k)
				}
			}
			st := m["status"].(string)
			if !enum[st] || want[m["id"].(string)] != st {
				t.Errorf("%v status %q", m["id"], st)
			}
			loc := m["location"].(map[string]any)
			for _, end := range []string{"start", "end"} {
				p := loc[end].(map[string]any)
				l, c := int(p["line"].(float64)), int(p["column"].(float64))
				if l < 1 || l > len(lines) || c < 1 || c > len(lines[l-1])+1 {
					t.Errorf("%v %s %d:%d outside %s", m["id"], end, l, c, path)
				}
			}
			seen++
		}
	}
	if seen != 4 {
		t.Errorf("saw %d mutants, want 4", seen)
	}
	if !strings.Contains(string(out), `"killedBy":["TestG"]`) {
		t.Errorf("killedBy lost: %s", out)
	}
}

func TestStrykerNoMutation(t *testing.T) {
	if _, err := Stryker(&evidence.Evidence{}, nil); err == nil {
		t.Error("want an error without a mutation section")
	}
}
