package store

import (
	"reflect"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

func withMutants(ms map[string]evidence.MutantStatus) *evidence.Evidence {
	e := &evidence.Evidence{RunID: "run_x", Mutation: &evidence.Mutation{}}
	for id, s := range ms {
		e.Mutation.Mutants = append(e.Mutation.Mutants, evidence.Mutant{ID: id, Status: s})
	}
	return e
}

func TestTrend(t *testing.T) {
	prev := withMutants(map[string]evidence.MutantStatus{
		"fixed": evidence.Survived, "timeout": evidence.Survived, "persisted": evidence.Survived,
		"gone": evidence.Survived, "notrun": evidence.Survived, "toolerr": evidence.Survived,
		"killedbefore": evidence.Killed,
	})
	prev.RunID = "run_prev"
	prev.Risk.Level = evidence.LevelHigh
	cur := withMutants(map[string]evidence.MutantStatus{
		"fixed": evidence.Killed, "timeout": evidence.Timeout, "persisted": evidence.Survived,
		"notrun": evidence.NotRun, "toolerr": evidence.ToolError,
		"killedbefore": evidence.Survived, "brandnew": evidence.Survived,
	})
	cur.Risk.Level = evidence.LevelMedium
	cur.Mutation.Complete = true
	tr := Trend(prev, cur)
	want := evidence.SurvivorTrend{
		Fixed:     []string{"fixed", "timeout"},
		Persisted: []string{"persisted"},
		New:       []string{"brandnew", "killedbefore"},
		Gone:      []string{"gone"},
		Unknown:   []string{"notrun", "toolerr"},
	}
	if !reflect.DeepEqual(tr.Survivors, want) {
		t.Errorf("survivors\n got %+v\nwant %+v", tr.Survivors, want)
	}
	if tr.PreviousRunID != "run_prev" || tr.SurvivorsBefore != 6 || tr.SurvivorsAfter != 3 {
		t.Errorf("trend %+v", tr)
	}
	if tr.RiskBefore != evidence.LevelHigh || tr.RiskAfter != evidence.LevelMedium {
		t.Errorf("risk %s → %s", tr.RiskBefore, tr.RiskAfter)
	}
}

func TestTrendNeverFixedWithoutMutation(t *testing.T) {
	prev := withMutants(map[string]evidence.MutantStatus{"a": evidence.Survived})
	cur := &evidence.Evidence{}
	tr := Trend(prev, cur)
	if len(tr.Survivors.Fixed) != 0 || !reflect.DeepEqual(tr.Survivors.Unknown, []string{"a"}) {
		t.Errorf("no mutation now: %+v", tr.Survivors)
	}
}

// After a run without mutation testing, survivors cannot be compared: none
// is "new", and the trend says the previous run did not test mutants.
func TestTrendAfterRunWithoutMutation(t *testing.T) {
	prev := &evidence.Evidence{RunID: "run_prev"}
	cur := withMutants(map[string]evidence.MutantStatus{"m1": evidence.Survived})
	tr := Trend(prev, cur)
	if !tr.PreviousUntested || len(tr.Survivors.New) != 0 {
		t.Fatalf("got PreviousUntested=%v New=%v, want true and none", tr.PreviousUntested, tr.Survivors.New)
	}
}

// A run that stopped early (time or mutant limit) says nothing about the
// survivors it did not reach: they are unknown, not gone.
func TestTrendIncompleteRunLeavesMissingSurvivorsUnknown(t *testing.T) {
	prev := withMutants(map[string]evidence.MutantStatus{"a": evidence.Survived})
	cur := withMutants(map[string]evidence.MutantStatus{})
	tr := Trend(prev, cur)
	if len(tr.Survivors.Gone) != 0 || !reflect.DeepEqual(tr.Survivors.Unknown, []string{"a"}) {
		t.Errorf("incomplete run: %+v, want a unknown", tr.Survivors)
	}
}
