package gitx

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// ResolveBase picks the commit to compare the work tree with. It tries, in
// order: the flag, $TRYSQUARE_BASE, the remote's default branch, a local
// main or master branch, HEAD, and finally the empty tree. Branch candidates
// resolve to their merge-base with HEAD, so a feature branch is compared with
// the point it forked from rather than with later work on main.
func ResolveBase(ctx context.Context, r Repo, flag string) (evidence.Base, error) {
	for _, c := range []struct {
		value string
		kind  evidence.BaseKind
	}{{flag, evidence.BaseFlag}, {os.Getenv("TRYSQUARE_BASE"), evidence.BaseEnv}} {
		if c.value == "" {
			continue
		}
		if strings.HasPrefix(c.value, "-") {
			return evidence.Base{}, fmt.Errorf("base %q must not start with \"-\"", c.value)
		}
		sha, ok, err := r.resolveCommit(ctx, c.value)
		if err != nil {
			return evidence.Base{}, err
		}
		if !ok {
			return evidence.Base{}, fmt.Errorf("base %q does not name a commit in %s", c.value, r.Root)
		}
		return evidence.Base{Kind: c.kind, Ref: c.value, SHA: sha}, nil
	}

	head, hasHead, err := r.HeadCommit(ctx)
	if err != nil {
		return evidence.Base{}, err
	}
	if hasHead {
		var candidates []struct {
			ref  string
			kind evidence.BaseKind
		}
		if out, err := r.Git(ctx, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"); err == nil {
			if ref := strings.TrimSpace(string(out)); ref != "" {
				candidates = append(candidates, struct {
					ref  string
					kind evidence.BaseKind
				}{ref, evidence.BaseRemoteDefault})
			}
		}
		for _, b := range []string{"refs/heads/main", "refs/heads/master"} {
			candidates = append(candidates, struct {
				ref  string
				kind evidence.BaseKind
			}{b, evidence.BaseLocalDefault})
		}
		for _, c := range candidates {
			if _, ok, err := r.resolveCommit(ctx, c.ref); err != nil {
				return evidence.Base{}, err
			} else if !ok {
				continue
			}
			out, err := r.Git(ctx, "merge-base", c.ref, "HEAD")
			if err != nil {
				continue // unrelated histories
			}
			return evidence.Base{Kind: c.kind, Ref: shortRef(c.ref), SHA: strings.TrimSpace(string(out))}, nil
		}
		return evidence.Base{Kind: evidence.BaseHead, Ref: "HEAD", SHA: head}, nil
	}
	return evidence.Base{Kind: evidence.BaseEmpty, SHA: EmptyTree}, nil
}

func shortRef(ref string) string {
	for _, p := range []string{"refs/remotes/", "refs/heads/"} {
		if strings.HasPrefix(ref, p) {
			return strings.TrimPrefix(ref, p)
		}
	}
	return ref
}
