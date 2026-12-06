package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/report"
	"github.com/ravistakumar/trysquare/internal/store"
)

// openStore finds the run store for --repo and --store.
func openStore(repo, dir string) (*store.Store, error) {
	ctx, cancel := signalContext()
	defer cancel()
	d, err := pipeline.StoreDir(ctx, pipeline.Options{RepoDir: repo, StoreDir: dir})
	if err != nil {
		return nil, err
	}
	return &store.Store{Dir: d}, nil
}

func cmdReport(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("report", stderr)
	repo := fs.String("repo", ".", "directory inside the git work tree")
	dir := fs.String("store", "", "run store directory (default: .trysquare at the repository root)")
	id := fs.String("run", "latest", "run ID, or latest")
	format := fs.String("format", "markdown", "markdown or json")
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	if *format != "markdown" && *format != "json" {
		fmt.Fprintf(stderr, "trysquare report: --format must be markdown or json, not %q\n", *format)
		return exitToolError
	}
	st, err := openStore(*repo, *dir)
	if err != nil {
		return toolError(stderr, err)
	}
	e, err := st.Load(*id)
	if err != nil {
		return toolError(stderr, err)
	}
	name := "report.md"
	if *format == "json" {
		name = store.EvidenceFile
	}
	b, err := os.ReadFile(filepath.Join(st.RunDir(e.RunID), name))
	if err != nil && *format == "markdown" {
		b, err = []byte(report.Markdown(e)), nil
	}
	if err != nil {
		return toolError(stderr, err)
	}
	if _, err := stdout.Write(b); err != nil {
		return toolError(stderr, err)
	}
	return exitOK
}

func cmdRuns(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("runs", stderr)
	repo := fs.String("repo", ".", "directory inside the git work tree")
	dir := fs.String("store", "", "run store directory (default: .trysquare at the repository root)")
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	st, err := openStore(*repo, *dir)
	if err != nil {
		return toolError(stderr, err)
	}
	all, err := st.List()
	if err != nil {
		return toolError(stderr, err)
	}
	for _, e := range all {
		survivors := "-"
		if e.Mutation != nil {
			survivors = survivorsLabel(e.Mutation.Counts[evidence.Survived])
		}
		fmt.Fprintf(stdout, "%s  %s  %s  %s  %s\n", e.RunID, report.Clean(e.Series), e.Verdict.Result, e.Verdict.Status, survivors)
	}
	return exitOK
}

// survivorsLabel says how many mutants survived, in the singular for one.
func survivorsLabel(n int) string {
	if n == 1 {
		return "1 survivor"
	}
	return fmt.Sprintf("%d survivors", n)
}
