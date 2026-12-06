package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/report"
	"github.com/ravistakumar/trysquare/internal/store"
)

func exitFor(v evidence.Verdict) int {
	if v.Result == evidence.ResultFail {
		return exitFail
	}
	return exitOK
}

func cmdVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify", stderr)
	var o pipeline.Options
	fs.StringVar(&o.RepoDir, "repo", ".", "directory inside the git work tree to verify")
	fs.StringVar(&o.Base, "base", "", "git ref or SHA to compare with (default: merge-base with the default branch)")
	fs.StringVar(&o.StoreDir, "store", "", "run store directory (default: .trysquare at the repository root)")
	fs.StringVar(&o.Series, "series", "", "name the runs compared for the trend (default: the current branch)")
	fs.BoolVar(&o.InPlace, "in-place", false, "run tests in the work tree instead of a snapshot copy")
	fs.BoolVar(&o.NoMutation, "no-mutation", false, "skip mutation testing")
	fs.IntVar(&o.MaxMutants, "max-mutants", 0, "most mutants to run (default: the config's max_per_run)")
	fs.DurationVar(&o.Timeout, "timeout", 0, "time limit for mutation testing, counted from the start of the run; mutants not run by then are reported and the run is marked incomplete (default: the config's mutation.timeout)")
	fs.BoolVar(&o.Stryker, "stryker", false, "also write mutation.json in the Stryker mutation-testing-report format")
	asJSON := fs.Bool("json", false, "print a JSON summary instead of the report")
	summaryFile := fs.String("summary-file", "", "append the report to this file (for $GITHUB_STEP_SUMMARY)")
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "trysquare verify: unexpected argument %q\n", fs.Arg(0))
		return exitToolError
	}
	o.Progress = func(p pipeline.Progress) {
		fmt.Fprintf(stderr, "trysquare: %s: %s\n", p.Stage, p.Message)
	}

	ctx, cancel := signalContext()
	defer cancel()
	dir, err := pipeline.StoreDir(ctx, o)
	if err != nil {
		return toolError(stderr, err)
	}
	o.StoreDir = dir
	e, err := pipeline.Run(ctx, o)
	if err != nil {
		return toolError(stderr, err)
	}
	reportPath := filepath.Join((&store.Store{Dir: dir}).RunDir(e.RunID), "report.md")
	md, err := os.ReadFile(reportPath)
	if err != nil {
		md = []byte(report.Markdown(e))
	}
	if *summaryFile != "" {
		f, err := os.OpenFile(*summaryFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return toolError(stderr, err)
		}
		_, werr := f.Write(append(md, '\n'))
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return toolError(stderr, werr)
		}
	}
	if *asJSON {
		s := report.Summarize(e, 10)
		s.ReportPath = reportPath
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(s); err != nil {
			return toolError(stderr, err)
		}
	} else if _, err := stdout.Write(md); err != nil {
		return toolError(stderr, err)
	}
	return exitFor(e.Verdict)
}
