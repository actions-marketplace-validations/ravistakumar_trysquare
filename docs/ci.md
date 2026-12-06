# trysquare in CI (GitHub Actions)

The action runs `trysquare verify` on each pull request. It writes the report
to the job summary, keeps one sticky comment on the pull request up to date,
uploads the evidence bundle as an artifact, and caches runs so each push is
compared with the previous one.

## A complete workflow

Save as `.github/workflows/trysquare.yml`:

```yaml
name: trysquare

on:
  pull_request:

permissions:
  contents: read
  pull-requests: write # for the sticky report comment

jobs:
  verify:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false # the tests need no git credentials
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version-file: go.mod
      - uses: ravistakumar/trysquare@v0
        with:
          args: --max-mutants 40
```

The same file is in [examples/github-workflow.yml](../examples/github-workflow.yml).

`@v0` follows the latest v0.x release, and the default `version: latest`
installs the latest release's binary, checked against its `checksums.txt`.
To pin one release exactly, pin the action to that release's commit and
its binary to the same tag:

```yaml
      - uses: ravistakumar/trysquare@<commit of v0.1.0>   # v0.1.0
        with:
          version: v0.1.0
```

`git ls-remote https://github.com/ravistakumar/trysquare refs/tags/v0.1.0`
prints the commit. Tools such as Dependabot can keep a pinned commit up to
date.

## What it posts

The action posted this comment on a test pull request in this repository,
on GitHub's `ubuntu-latest` runner. The change added a small package whose
test missed a boundary, plus an edit elsewhere:

```markdown
## trysquare: warn, 2 gaps to look at
base d9a7798 (d9a77980fef4cf09abdca9fc2bd490835f8e1b2c) → head 36fcb01 · 6 files, +99 −2 · complete in 17s

| Signal | Result |
|---|---|
| Risk | low: test code |
| Tests vs base | 2 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 0 |
| Changed lines covered | 8 of 9 |
| Mutants on changed lines | 1 killed · 1 survived · 1 not covered |

### Why warn
- **warn:** 1 surviving mutant on changed lines.
- **warn:** 1 changed line not covered by any test.

### Look here first
1. cmd/trysquare/runs.go:82-95: 1 changed line not covered by any test
2. internal/e2eprobe/probe.go:1-8: 1 surviving mutant

### Surviving mutants
- internal/e2eprobe/probe.go:7  `return n >= min` → `return n > min`
  ran 1 test in package e2eprobe; none failed
  hint: No test tells \>= from \> here. Add a case where the two sides are equal.
…
```

That run found two things worth fixing in trysquare itself: the base hash
was repeated in the header (now printed as `base d9a7798 → head …`), and a
line in `runs.go` had no test (now it has one). Since then the heading reads
`2 places to look first`, and names and hints are no longer backslash-escaped
where Markdown would not act on them (`No test tells >= from > here.`).

After a stronger test was pushed, the action edited the same comment
instead of adding a second one. The cache restored the previous run, so the
trend row shows the fix:

```markdown
## trysquare: pass
base d9a7798 → head 9370226 · 8 files, +148 −3 · complete in 40s

| Signal | Result |
|---|---|
| Risk | low: test code |
| Tests vs base | 4 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 0 |
| Changed lines covered | 12 of 12 |
| Mutants on changed lines | 4 killed · 0 survived |
| Since previous run | survivors 1 → 0 · risk unchanged |
…
```

## Inputs

| Input | Default | Meaning |
|---|---|---|
| `version` | `latest` | Release to install: `latest`, a tag such as `v0.1.0`, or `source` to build from the action's checkout. A download is checked against the release's `checksums.txt`. |
| `base` | the pull request's base commit | Commit to compare with. In a shallow checkout the action fetches it. |
| `args` | none | Extra `trysquare verify` flags, for example `--no-mutation` or `--max-mutants 20`. See [docs/usage.md](usage.md#flags). |
| `comment` | `true` | Post the report as a sticky comment. The action edits its own earlier comment (a bot comment that starts with `<!-- trysquare -->`) rather than adding one per push. |
| `fail-on-verdict` | `true` | Fail the job when the verdict is `fail`. |

## Outputs

| Output | Meaning |
|---|---|
| `verdict` | `pass`, `warn` or `fail`. |
| `status` | `complete`, `incomplete` or `stale`. |
| `run-id` | The run's ID in the evidence store. |
| `report-path` | Path of the markdown report. |

## What fails the job

By default only newly failing tests and a broken build make the verdict
`fail`. Survivors, edited tests, uncovered lines and risk are warnings in
the report until the repository opts in, in `trysquare.yaml` at the root:

```yaml
version: 1
fail_on:
  survivors: true        # any surviving mutant on a changed line
  test_edits: true       # pre-existing tests removed, skipped or rewritten
  uncovered_lines: true  # changed lines no test executes
  risk: high             # high risk together with a gap above
```

The config is read from the base commit, so a pull request cannot relax its
own checks by editing it; a change to `trysquare.yaml` is listed in the
report. The pull request's tests do run in the job, though, so a verdict is
no defense against a contributor who sets out to deceive it: see
[Security](#security). All keys:
[docs/config.md](config.md).

## Runs and trend

The action caches `.trysquare/runs` under the key
`trysquare:<branch>:<workflow run id>` and restores the newest entry for the
branch, so each push is compared with the previous one. It passes the pull
request's branch as `--series`, so pull requests do not share a history.

## Permissions and forks

The workflow needs `contents: read`, plus `pull-requests: write` for the
comment. GitHub gives pull requests from forks a read-only token, so the
action skips the comment there and says so in the job summary; the report
and the evidence artifact are still produced.

The example checks out with `persist-credentials: false`, so the tests
cannot read the job's git credentials from `.git/config`. In a private
repository the action then cannot fetch the base commit; add
`fetch-depth: 0` to the checkout so the base is already there.

## Security

trysquare is not a sandbox, and in CI it runs the pull request's own tests
in the checkout. Code in a pull request can make its tests pass, end the job
early or write its own report into the log; trysquare's verdict describes
an honest change and does not stop one built to deceive it. Read the diff of
a pull request from someone you do not trust before you trust its check.

- Trigger the workflow with `pull_request`. Never use
  `pull_request_target`, or `workflow_run`, with a checkout of the pull
  request's code: that hands the code a token that can write to your
  repository, and your secrets.
- Do not run it on self-hosted runners for pull requests from people you
  do not trust.
- Keep `permissions` to the two above.

What trysquare guards against on its side, and what it does not, is in
[SECURITY.md](../SECURITY.md#trust-model).

## Runners and cost

Linux and macOS runners. The action runs tests in the checkout itself
(`--in-place`), since a CI checkout is disposable.

Each mutant reruns the tests of its package, so the mutation stage costs
roughly the number of mutants times the test time of the changed packages.
The default limit is 40 mutants per run. Lower it with `args: --max-mutants
20` or `mutation.max_per_run`, or bound the time with `mutation.timeout`.
