package report

import (
	"encoding/json"
	"errors"
	"sort"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// strykerStatus maps a mutant status to the mutation-testing-report-schema
// enum.
var strykerStatus = map[evidence.MutantStatus]string{
	evidence.Killed:       "Killed",
	evidence.Survived:     "Survived",
	evidence.NoCoverage:   "NoCoverage",
	evidence.CompileError: "CompileError",
	evidence.Timeout:      "Timeout",
	evidence.ToolError:    "RuntimeError",
	evidence.NotRun:       "Pending",
	evidence.Ignored:      "Ignored",
}

type strykerPos struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type strykerMutant struct {
	ID          string `json:"id"`
	MutatorName string `json:"mutatorName"`
	Replacement string `json:"replacement"`
	Location    struct {
		Start strykerPos `json:"start"`
		End   strykerPos `json:"end"`
	} `json:"location"`
	Status         string   `json:"status"`
	StatusReason   string   `json:"statusReason"`
	KilledBy       []string `json:"killedBy"`
	TestsCompleted int      `json:"testsCompleted"`
	Duration       int64    `json:"duration"`
}

type strykerFile struct {
	Language string          `json:"language"`
	Source   string          `json:"source"`
	Mutants  []strykerMutant `json:"mutants"`
}

type strykerReport struct {
	SchemaVersion string                 `json:"schemaVersion"`
	Thresholds    map[string]int         `json:"thresholds"`
	ProjectRoot   string                 `json:"projectRoot"`
	Files         map[string]strykerFile `json:"files"`
}

// Stryker renders the mutation results in the mutation-testing-report-schema
// format (version 2), with each mutated file's full head source. It is the
// only output that carries whole files, so it is written only on request.
func Stryker(e *evidence.Evidence, sources map[string][]byte) ([]byte, error) {
	if e.Mutation == nil {
		return nil, errors.New("no mutation results to export")
	}
	rep := strykerReport{SchemaVersion: "2", Thresholds: map[string]int{"high": 80, "low": 60}, Files: map[string]strykerFile{}}
	ms := append([]evidence.Mutant(nil), e.Mutation.Mutants...)
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
	for _, m := range ms {
		f, ok := rep.Files[m.Path]
		if !ok {
			f = strykerFile{Language: "go", Source: string(sources[m.Path]), Mutants: []strykerMutant{}}
		}
		sm := strykerMutant{
			ID: m.ID, MutatorName: m.Operator, Replacement: m.Replacement,
			Status: strykerStatus[m.Status], StatusReason: m.Reason,
			KilledBy: m.KilledBy, TestsCompleted: m.TestsRun, Duration: m.DurationMS,
		}
		if sm.Status == "" {
			sm.Status = "RuntimeError"
		}
		if sm.KilledBy == nil {
			sm.KilledBy = []string{}
		}
		sm.Location.Start = strykerPos{m.Line, m.Col}
		sm.Location.End = strykerPos{m.EndLine, m.EndCol}
		f.Mutants = append(f.Mutants, sm)
		rep.Files[m.Path] = f
	}
	return json.Marshal(rep)
}
