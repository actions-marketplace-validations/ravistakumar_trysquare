// Package suitediff compares the test results of the base and the head.
package suitediff

import (
	"sort"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

func failing(o evidence.TestOutcome) bool {
	return o == evidence.TestFail || o == evidence.TestInterrupted
}

// runsTests reports whether a package's tests were reached at all, so that
// the absence of a test there means something.
func runsTests(st evidence.PackageStatus) bool {
	return st != evidence.PackageBuildFailed && st != evidence.PackageMissing
}

// Diff compares head's test results with base's, per package and then per
// top-level test. A nil base means there is none: every head failure is
// newly failing. Every list is sorted and never nil.
func Diff(base *evidence.SuiteRun, head evidence.SuiteRun) evidence.SuiteDiff {
	d := evidence.SuiteDiff{
		BaseAvailable:   base != nil,
		Added:           []evidence.TestRef{},
		Removed:         []evidence.TestRef{},
		NewlyFailing:    []evidence.TestRef{},
		Fixed:           []evidence.TestRef{},
		NewlySkipped:    []evidence.TestRef{},
		StillFailing:    []evidence.TestRef{},
		Flaky:           []evidence.TestRef{},
		BuildBroken:     []string{},
		BrokenBoth:      []string{},
		PackageFailures: []string{},
	}
	for _, hp := range head.Packages {
		bp := base.Package(hp.ImportPath)
		var baseTests map[string]evidence.TestOutcome
		if bp != nil {
			baseTests = bp.Tests
		}

		if hp.Status == evidence.PackageBuildFailed {
			if bp == nil || bp.Status != evidence.PackageBuildFailed {
				d.BuildBroken = append(d.BuildBroken, hp.ImportPath)
			} else {
				d.BrokenBoth = append(d.BrokenBoth, hp.ImportPath)
			}
			continue
		}
		if hp.Status == evidence.PackageMissing {
			if bp != nil {
				for name := range bp.Tests {
					d.Removed = append(d.Removed, evidence.TestRef{Package: hp.ImportPath, Test: name})
				}
			}
			continue
		}

		anyFailing := false
		for name, ho := range hp.Tests {
			ref := evidence.TestRef{Package: hp.ImportPath, Test: name}
			d.HeadTests++
			if ho == evidence.TestPass {
				d.HeadPassing++
			}
			if ho == evidence.TestFlaky {
				d.Flaky = append(d.Flaky, ref)
				continue
			}
			bo, inBase := baseTests[name]
			if !inBase {
				d.Added = append(d.Added, ref)
			}
			switch {
			case failing(ho):
				anyFailing = true
				if inBase && failing(bo) {
					d.StillFailing = append(d.StillFailing, ref)
				} else {
					d.NewlyFailing = append(d.NewlyFailing, ref)
				}
			case ho == evidence.TestPass && inBase && failing(bo):
				d.Fixed = append(d.Fixed, ref)
			case ho == evidence.TestSkip && inBase && bo == evidence.TestPass:
				d.NewlySkipped = append(d.NewlySkipped, ref)
			}
		}
		if bp != nil && runsTests(hp.Status) {
			for name := range bp.Tests {
				if _, ok := hp.Tests[name]; !ok {
					d.Removed = append(d.Removed, evidence.TestRef{Package: hp.ImportPath, Test: name})
				}
			}
		}
		if (hp.Status == evidence.PackageFail || hp.Status == evidence.PackageTimeout) && !anyFailing {
			d.PackageFailures = append(d.PackageFailures, hp.ImportPath)
		}
	}
	for _, l := range []*[]evidence.TestRef{&d.Added, &d.Removed, &d.NewlyFailing, &d.Fixed, &d.NewlySkipped, &d.StillFailing, &d.Flaky} {
		sortRefs(*l)
	}
	sort.Strings(d.BuildBroken)
	sort.Strings(d.BrokenBoth)
	sort.Strings(d.PackageFailures)
	return d
}

func sortRefs(r []evidence.TestRef) {
	sort.Slice(r, func(i, j int) bool {
		if r[i].Package != r[j].Package {
			return r[i].Package < r[j].Package
		}
		return r[i].Test < r[j].Test
	})
}
