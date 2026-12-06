package store

import (
	"sort"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// Trend compares a run with the previous run of its series. A survivor is
// fixed only when a test now kills it (or it times out); one that was not
// evaluated this time is unknown, never fixed.
func Trend(prev, cur *evidence.Evidence) *evidence.Trend {
	t := &evidence.Trend{
		PreviousRunID: prev.RunID,
		Survivors: evidence.SurvivorTrend{
			Fixed: []string{}, Persisted: []string{}, New: []string{}, Gone: []string{}, Unknown: []string{},
		},
		RiskBefore: prev.Risk.Level, RiskAfter: cur.Risk.Level,
		EditsBefore: len(prev.TestEdits), EditsAfter: len(cur.TestEdits),
		PreviousUntested: prev.Mutation == nil,
	}
	t.ChangedBefore, t.CoveredBefore = coverage(prev)
	t.ChangedAfter, t.CoveredAfter = coverage(cur)

	before, now := statuses(prev), statuses(cur)
	for id, s := range before {
		if s != evidence.Survived {
			continue
		}
		t.SurvivorsBefore++
		ns, ok := now[id]
		switch {
		case cur.Mutation == nil:
			t.Survivors.Unknown = append(t.Survivors.Unknown, id)
		case !ok && !cur.Mutation.Complete:
			// The run stopped before reaching it.
			t.Survivors.Unknown = append(t.Survivors.Unknown, id)
		case !ok:
			t.Survivors.Gone = append(t.Survivors.Gone, id)
		case ns == evidence.Survived:
			t.Survivors.Persisted = append(t.Survivors.Persisted, id)
		case ns == evidence.Killed || ns == evidence.Timeout:
			t.Survivors.Fixed = append(t.Survivors.Fixed, id)
		default:
			t.Survivors.Unknown = append(t.Survivors.Unknown, id)
		}
	}
	for id, s := range now {
		if s != evidence.Survived {
			continue
		}
		t.SurvivorsAfter++
		if !t.PreviousUntested && before[id] != evidence.Survived {
			t.Survivors.New = append(t.Survivors.New, id)
		}
	}
	for _, l := range [][]string{t.Survivors.Fixed, t.Survivors.Persisted, t.Survivors.New, t.Survivors.Gone, t.Survivors.Unknown} {
		sort.Strings(l)
	}
	return t
}

func statuses(e *evidence.Evidence) map[string]evidence.MutantStatus {
	out := map[string]evidence.MutantStatus{}
	if e.Mutation != nil {
		for _, m := range e.Mutation.Mutants {
			out[m.ID] = m.Status
		}
	}
	return out
}

func coverage(e *evidence.Evidence) (changed, covered int) {
	for _, c := range e.Coverage {
		changed += c.ChangedLines
		covered += c.CoveredLines
	}
	return changed, covered
}
