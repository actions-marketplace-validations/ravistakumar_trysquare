package evidence

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLevelOrder(t *testing.T) {
	if got := MaxLevel(LevelLow, LevelHigh); got != LevelHigh {
		t.Fatalf("MaxLevel(low, high) = %q, want high", got)
	}
	if got := MaxLevel(LevelCritical, LevelMedium); got != LevelCritical {
		t.Fatalf("MaxLevel(critical, medium) = %q, want critical", got)
	}
	if got := MaxLevel("", LevelLow); got != LevelLow {
		t.Fatalf("MaxLevel(\"\", low) = %q, want low", got)
	}
	if _, err := ParseLevel("bogus"); err == nil {
		t.Fatal("ParseLevel(bogus) succeeded, want an error")
	}
	if l, err := ParseLevel("High"); err != nil || l != LevelHigh {
		t.Fatalf("ParseLevel(High) = %q, %v; want high", l, err)
	}
}

func TestLines(t *testing.T) {
	got := Lines([]LineRange{{3, 5}, {4, 6}})
	if want := []int{3, 4, 5, 6}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestEvidenceRoundTrip(t *testing.T) {
	score := 0.9
	e := Evidence{
		Schema: Schema, RunID: "run_x", Series: "main",
		Key:       RunKey{Fingerprint: "sha256:aa", BaseSHA: "bb", ConfigDigest: "cc", Options: "full"},
		StartedAt: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Base:      Base{Kind: BaseEmpty, SHA: "4b825d"},
		Changes:   ChangeSet{Files: []FileChange{{Path: "a.go", Status: StatusAdded, Added: []LineRange{{1, 3}}, AddedLines: 3}}, AddedLines: 3},
		Risk:      Risk{Level: LevelHigh, LookHereFirst: []Focus{{Path: "a.go", Lines: LineRange{1, 3}, Reasons: []string{"x"}}}},
		Suite:     &SuiteDiff{BaseAvailable: true, Added: []TestRef{{Package: "p", Test: "TestA"}}},
		Mutation:  &Mutation{Mutants: []Mutant{{ID: "m_1", Status: Survived}}, Counts: map[MutantStatus]int{Survived: 1}, Score: &score},
		Verdict:   Verdict{Result: "warn", Status: "complete", Reasons: []Reason{{Code: "mutants_survived", Severity: SeverityWarn, Message: "1 surviving mutant"}}},
		Files:     map[string]string{"report.md": "sha256:00"},
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"run_id"`, `"look_here_first"`, `"base_available"`, `"added_lines"`} {
		if !strings.Contains(string(data), key) {
			t.Fatalf("JSON %s lacks key %s", data, key)
		}
	}
	var back Evidence
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e, back) {
		t.Fatalf("round trip changed the value:\n got %+v\nwant %+v", back, e)
	}
}

func TestJSONKeepsCodeReadable(t *testing.T) {
	b, err := JSON(map[string]string{"change": "if a < b && c > d"})
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"change\": \"if a < b && c > d\"\n}\n"
	if string(b) != want {
		t.Errorf("JSON = %q, want %q", b, want)
	}
}
