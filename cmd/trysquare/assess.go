package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/ravistakumar/trysquare/internal/evidence"
	"github.com/ravistakumar/trysquare/internal/pipeline"
	"github.com/ravistakumar/trysquare/internal/report"
)

// signalContext is cancelled on SIGINT or SIGTERM, so child processes are
// stopped cleanly.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("trysquare "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func toolError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "trysquare: %v\n", err)
	return exitToolError
}

func cmdAssess(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("assess", stderr)
	repo := fs.String("repo", ".", "directory inside the git work tree to assess")
	base := fs.String("base", "", "git ref or SHA to compare with (default: merge-base with the default branch)")
	asJSON := fs.Bool("json", false, "print the risk assessment as JSON")
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	ctx, cancel := signalContext()
	defer cancel()
	e, err := pipeline.Run(ctx, pipeline.Options{RepoDir: *repo, Base: *base, RiskOnly: true})
	if err != nil {
		return toolError(stderr, err)
	}
	if *asJSON {
		b, err := evidence.JSON(e.Risk)
		if err != nil {
			return toolError(stderr, err)
		}
		if _, err := stdout.Write(b); err != nil {
			return toolError(stderr, err)
		}
		return exitOK
	}
	printRisk(stdout, e)
	return exitOK
}

func printRisk(w io.Writer, e *evidence.Evidence) {
	fmt.Fprintf(w, "risk: %s (base %s, %d files, +%d -%d)\n", e.Risk.Level, baseLabel(e.Base), len(e.Changes.Files), e.Changes.AddedLines, e.Changes.DeletedLines)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, f := range e.Risk.Files {
		var reasons []string
		for _, fd := range e.Risk.Findings {
			if fd.Path == f.Path {
				reasons = append(reasons, fd.Reason)
			}
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\n", f.Level, clean(f.Path), clean(strings.Join(reasons, "; ")))
	}
	tw.Flush()
	for _, n := range e.NotChecked {
		fmt.Fprintf(w, "not checked: %s\n", clean(n))
	}
}

func baseLabel(b evidence.Base) string {
	if b.Kind == evidence.BaseEmpty {
		return "none"
	}
	sha := b.SHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	if b.Ref != "" {
		return b.Ref + "@" + sha
	}
	return sha
}

// clean makes text safe to print on a terminal: control characters,
// invisible formatting characters (such as bidirectional overrides) and other
// unprintable runes, which a file name may contain, are shown as escapes.
// clean escapes repository text for the terminal.
func clean(s string) string { return report.Clean(s) }
