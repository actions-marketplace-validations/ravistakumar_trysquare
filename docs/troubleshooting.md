# Troubleshooting

## `not inside a git work tree` (exit code 2)

```text
$ trysquare verify
trysquare: /path/to/notgit: not inside a git work tree
```

trysquare compares a change with a base commit, so it needs a git
repository. Run it inside one, or pass `--repo DIR`. A repository with no
commits works: everything counts as new.

## `unknown key` in `trysquare.yaml` (exit code 2)

```text
trysquare: config at base 79705f8dee4a: trysquare.yaml: line 3: unknown key "survivor"
```

Unknown keys are errors, so a typo cannot silently switch a check off. The
config is read from the **base** commit, so fix it on the base branch; an
edit in your change applies only once it is merged. All keys:
[config.md](config.md). The file is `trysquare.yaml`, not `trysquare.yml`.

## Tests fail on both sides, or "could not be tested"

Tests run in a snapshot of the tracked and untracked files, minus anything
git ignores. Tests that need a git-ignored file (a local `.env`, generated
assets, a downloaded fixture) fail on both base and head, and the files they
cover are reported as not tested. Either make the tests independent of those
files, or run with `--in-place` to use the working tree:

```bash
trysquare verify --in-place
```

## A changed line is "not covered by any test"

```text
| Changed lines covered | 0 of 1 |
…
### Why warn
- **warn:** 1 changed line not covered by any test.
```

No test of the line's own package executes it. Coverage is measured per
package, so a line exercised only by tests in another package (an
integration test package, for example) also counts as not covered. Add a
test in the package, or accept the warning. Uncovered lines are not
mutated.

## A surviving mutant that no test could ever kill

Sometimes a mutant behaves exactly like the original (an "equivalent
mutant"), for example `<` versus `<=` where the two sides can never be
equal. Suppress that line with a reason, which is listed in the report so a
reviewer sees it:

```go
if i < len(xs) { // trysquare:ignore i never equals len(xs) here
```

## The run is `incomplete`

The mutation stage hit its time limit (`--timeout`, or `mutation.timeout`,
15 minutes by default) or the mutant limit. The report lists the mutants
that did not run. Raise the limit, lower `--max-mutants`, or run
`--no-mutation` for a quick check. Mutants that were not run are never
counted as fixed.

## The run is `stale`

Files changed while trysquare was running, for example because an agent kept
editing. The results describe the tree as it was when the run started.
Run `trysquare verify` again once the edits are done.

## trysquare printed an old result

```text
trysquare: reuse: reused run run_20261206T055512Z_63b2
```

The tree, base, config and options match a stored run, so it was reused.
Change a file or delete that run from `.trysquare/runs/` to run again. See
[usage.md](usage.md#reused-runs).

## It is slow

Each mutant reruns the tests of its package, so a package with a slow test
suite makes every mutant slow. Run fewer mutants (`--max-mutants 10`), skip
mutation for a quick loop (`--no-mutation`), or exclude generated code with
`ignore` in `trysquare.yaml`. Mutants run one at a time in v0.1.

## GitHub Action

| Symptom | Cause and fix |
|---|---|
| `no trysquare release v0.9.9 with trysquare_linux_amd64.tar.gz …` | No published release has that tag. Check the `version` input against the [releases](https://github.com/ravistakumar/trysquare/releases), or use `version: source` to build from the action's checkout. |
| No comment on the pull request | The workflow lacks `permissions: pull-requests: write`, or the pull request comes from a fork (fork pull requests get a read-only token; the job summary says the comment was skipped). |
| A new comment on every push | The comment was posted with a personal token. The action only edits a comment by `github-actions[bot]` (the default `GITHUB_TOKEN`) that starts with `<!-- trysquare -->`. |
| The trend row is missing | The cache had no earlier run for this branch, as on a pull request's first push. |
| `base … does not name a commit` | The base commit is not in the checkout and could not be fetched. Use `actions/checkout` with `fetch-depth: 0`, or check the `base` input. |

## Platforms

Linux and macOS only; Windows is not supported in v0.1. trysquare needs Go
1.25 or later and git on `PATH`. It runs your repository's own Go
toolchain, so the repository must build with the Go version installed.

## Still stuck?

Open an issue with the command, the output of `trysquare version`, and the
report or `evidence.json` from `.trysquare/runs/<run-id>/` (remove anything
private first).
