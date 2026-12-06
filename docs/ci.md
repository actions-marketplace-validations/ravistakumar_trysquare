# trysquare in CI (GitHub Actions)

The action runs `trysquare verify` on each pull request, writes the report
to the job summary, posts it as a sticky comment, and uploads the evidence
bundle as an artifact.

```yaml
name: trysquare
on:
  pull_request:
permissions:
  contents: read
  pull-requests: write # for the sticky comment
jobs:
  verify:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - uses: ravistakumar/trysquare@v0
```

The same file is in `examples/github-workflow.yml`.

## Inputs

| Input | Default | Meaning |
|---|---|---|
| `version` | `latest` | Release to install: `latest`, a tag such as `v0.1.0`, or `source` to build from the action's checkout. The download is checked against the release's `checksums.txt`. |
| `base` | the pull request's base commit | Commit to compare with. In a shallow checkout the action fetches it. |
| `args` | none | Extra `trysquare verify` flags, for example `--no-mutation` or `--max-mutants 20`. |
| `comment` | `true` | Post the report as a sticky comment: the action edits its own earlier comment (a bot comment that starts with `<!-- trysquare -->`) rather than adding one per push. |
| `fail-on-verdict` | `true` | Fail the job when the verdict is `fail`. |

## Outputs

`verdict` (pass, warn or fail), `status` (complete, incomplete or stale),
`run-id` and `report-path`.

## What fails the job

By default only newly failing tests and a broken build make the verdict
`fail`. Survivors, edited tests, uncovered lines and risk are warnings in
the report until the repository opts in, in `trysquare.yml` at the root:

```yaml
version: 1
fail_on:
  survivors: true        # any surviving mutant on a changed line
  test_edits: true       # pre-existing tests removed, skipped or rewritten
  uncovered_lines: true  # changed lines no test executes
  risk: high             # high risk together with a gap above
```

The config is read from the base commit, so a pull request cannot relax
its own checks; a change to `trysquare.yml` is listed in the report.

## Runs and trend

The action caches `.trysquare/runs` per branch, so each push is compared
with the previous one: the report's "Since previous run" row shows
survivors fixed, persisting and new.

## Pull requests from forks

GitHub gives fork pull requests a read-only token, so the action skips the
comment and says so in the job summary. The report and the evidence
artifact are still produced.

## Runners

Linux and macOS runners. The action runs tests in the checkout itself
(`--in-place`), since a CI checkout is disposable.
