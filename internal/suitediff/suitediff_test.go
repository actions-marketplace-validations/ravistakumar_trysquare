package suitediff

import (
	"reflect"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

type outcomes = map[string]evidence.TestOutcome

func pkg(path string, st evidence.PackageStatus, tests outcomes) evidence.PackageRun {
	if tests == nil {
		tests = outcomes{}
	}
	return evidence.PackageRun{ImportPath: path, Status: st, Tests: tests}
}

func suite(pkgs ...evidence.PackageRun) evidence.SuiteRun {
	return evidence.SuiteRun{Packages: pkgs}
}

func refs(pairs ...string) []evidence.TestRef {
	out := []evidence.TestRef{}
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, evidence.TestRef{Package: pairs[i], Test: pairs[i+1]})
	}
	return out
}

const (
	pass = evidence.TestPass
	fail = evidence.TestFail
	skip = evidence.TestSkip
	intr = evidence.TestInterrupted
	flak = evidence.TestFlaky
)

func TestDiff(t *testing.T) {
	tests := []struct {
		name  string
		base  *evidence.SuiteRun
		head  evidence.SuiteRun
		check func(t *testing.T, d evidence.SuiteDiff)
	}{
		{
			name: "test added to an existing package",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass}))),
			head: suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass, "TestB": pass})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "Added", d.Added, refs("p", "TestB"))
				eq(t, "Removed", d.Removed, refs())
			},
		},
		{
			name: "package absent at base",
			base: ptr(suite()),
			head: suite(pkg("q", evidence.PackagePass, outcomes{"TestX": pass})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "Added", d.Added, refs("q", "TestX"))
			},
		},
		{
			name: "test removed while the package still runs",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass, "TestB": pass}))),
			head: suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "Removed", d.Removed, refs("p", "TestB"))
			},
		},
		{
			name: "head package missing removes its tests",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestB": pass, "TestA": pass}))),
			head: suite(pkg("p", evidence.PackageMissing, nil)),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "Removed", d.Removed, refs("p", "TestA", "p", "TestB"))
				eq(t, "BuildBroken", d.BuildBroken, []string{})
			},
		},
		{
			name: "newly failing from pass, skip and absent; interrupted counts",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass, "TestB": skip, "TestC": pass}))),
			head: suite(pkg("p", evidence.PackageFail, outcomes{"TestA": fail, "TestB": fail, "TestC": intr, "TestD": fail})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "NewlyFailing", d.NewlyFailing, refs("p", "TestA", "p", "TestB", "p", "TestC", "p", "TestD"))
				eq(t, "Added", d.Added, refs("p", "TestD"))
				eq(t, "PackageFailures", d.PackageFailures, []string{})
			},
		},
		{
			name: "no base: every head failure is newly failing",
			base: nil,
			head: suite(pkg("p", evidence.PackageFail, outcomes{"TestA": fail, "TestB": pass})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				if d.BaseAvailable {
					t.Error("BaseAvailable is true with no base")
				}
				eq(t, "NewlyFailing", d.NewlyFailing, refs("p", "TestA"))
			},
		},
		{
			name: "still failing and fixed",
			base: ptr(suite(pkg("p", evidence.PackageFail, outcomes{"TestA": fail, "TestB": fail}))),
			head: suite(pkg("p", evidence.PackageFail, outcomes{"TestA": fail, "TestB": pass})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				if !d.BaseAvailable {
					t.Error("BaseAvailable is false with a base")
				}
				eq(t, "StillFailing", d.StillFailing, refs("p", "TestA"))
				eq(t, "Fixed", d.Fixed, refs("p", "TestB"))
				eq(t, "NewlyFailing", d.NewlyFailing, refs())
			},
		},
		{
			name: "newly skipped",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass}))),
			head: suite(pkg("p", evidence.PackagePass, outcomes{"TestA": skip})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "NewlySkipped", d.NewlySkipped, refs("p", "TestA"))
			},
		},
		{
			name: "flaky is flaky only",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass}))),
			head: suite(pkg("p", evidence.PackagePass, outcomes{"TestA": flak, "TestN": flak})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "Flaky", d.Flaky, refs("p", "TestA", "p", "TestN"))
				eq(t, "Added", d.Added, refs())
				eq(t, "NewlyFailing", d.NewlyFailing, refs())
			},
		},
		{
			name: "build broken at head",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass}), pkg("q", evidence.PackageBuildFailed, nil))),
			head: suite(pkg("p", evidence.PackageBuildFailed, nil), pkg("q", evidence.PackageBuildFailed, nil)),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "BuildBroken", d.BuildBroken, []string{"p"})
				eq(t, "Removed", d.Removed, refs())
			},
		},
		{
			name: "build broken with no base",
			base: nil,
			head: suite(pkg("p", evidence.PackageBuildFailed, nil)),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "BuildBroken", d.BuildBroken, []string{"p"})
			},
		},
		{
			name: "package failure with no failing test",
			base: ptr(suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass}), pkg("q", evidence.PackagePass, nil))),
			head: suite(pkg("p", evidence.PackageFail, outcomes{"TestA": pass}), pkg("q", evidence.PackageTimeout, nil)),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "PackageFailures", d.PackageFailures, []string{"p", "q"})
			},
		},
		{
			name: "base build-failed and head passes: tests are added, not fixed",
			base: ptr(suite(pkg("p", evidence.PackageBuildFailed, nil))),
			head: suite(pkg("p", evidence.PackagePass, outcomes{"TestA": pass})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				eq(t, "Added", d.Added, refs("p", "TestA"))
				eq(t, "Fixed", d.Fixed, refs())
			},
		},
		{
			name: "head counts",
			base: nil,
			head: suite(pkg("p", evidence.PackageFail, outcomes{"TestA": pass, "TestB": fail, "TestC": skip})),
			check: func(t *testing.T, d evidence.SuiteDiff) {
				if d.HeadTests != 3 || d.HeadPassing != 1 {
					t.Errorf("HeadTests=%d HeadPassing=%d, want 3 and 1", d.HeadTests, d.HeadPassing)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.check(t, Diff(tc.base, tc.head))
		})
	}
}

func ptr(s evidence.SuiteRun) *evidence.SuiteRun { return &s }

func eq(t *testing.T, field string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", field, got, want)
	}
}

func TestDiffBrokenOnBothSides(t *testing.T) {
	base := suite(pkg("p", evidence.PackageBuildFailed, nil))
	d := Diff(&base, suite(pkg("p", evidence.PackageBuildFailed, nil)))
	if len(d.BuildBroken) != 0 || len(d.BrokenBoth) != 1 || d.BrokenBoth[0] != "p" {
		t.Fatalf("broken %v, broken both %v", d.BuildBroken, d.BrokenBoth)
	}
	d = Diff(&base, suite(pkg("q", evidence.PackagePass, nil)))
	if d.BrokenBoth == nil {
		t.Error("BrokenBoth is nil, want an empty list")
	}
}
