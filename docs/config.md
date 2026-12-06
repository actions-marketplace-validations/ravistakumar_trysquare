# Configuration: trysquare.yaml

trysquare works without a config file. To change its defaults, add
`trysquare.yaml` at the repository root. Every key is optional. Unknown
keys are errors, so a typo cannot silently switch a check off.

A complete example is in [examples/trysquare.yaml](../examples/trysquare.yaml).

## Read from the base commit

The config is read from the base commit, not from the change being
verified. A change that edits `trysquare.yaml` (to raise a limit, ignore a
directory or relax `fail_on`) is checked under the old rules, and the
report lists the edit under the reason `config_changed`. Otherwise a
change could switch off its own checks. The new rules apply once the change
is merged and becomes the base.

`trysquare.yaml` itself is never ignored, whatever `ignore` says.

## Keys

| Key | Default | Meaning |
|---|---|---|
| `version` | `1` | Format version. Must be 1. |
| `ignore` | none | Patterns of changed files to leave out of every check. They are listed in the report as not checked. |
| `test.flags` | none | Extra `go test` flags for every run, for example `-tags=integration`. trysquare sets `-run`, `-json`, `-overlay`, `-coverprofile` and `-count` itself; those are refused. |
| `test.timeout` | `10m` | Timeout of each `go test` run. |
| `mutation.max_per_run` | `40` | Most mutants per run, 1 to 500, spread across files by risk. |
| `mutation.timeout` | `15m` | Wall-clock limit for the mutation stage. A run that hits it is marked incomplete. |
| `mutation.disable` | none | Operators to skip: `ROR_BOUNDARY`, `ROR_NEGATE`, `ERR`, `LCR`, `UOI`, `AOR`, `SBR` (see [how it works](how-it-works.md)). |
| `fail_on.survivors` | `false` | Fail when a mutant survives on a changed line. |
| `fail_on.test_edits` | `false` | Fail when a pre-existing test is removed, skipped, weakened or rewritten, or `testdata/` changes. |
| `fail_on.uncovered_lines` | `false` | Fail when a changed line is executed by no test. |
| `fail_on.risk` | none | `low`, `medium` or `high`: fail when the change is at least this risky and has survivors or uncovered lines. |
| `risk.paths` | none | Extra path rules: each has `pattern`, `level` (`low`, `medium`, `high`) and an optional `reason`. |

Newly failing tests and a broken build always fail the verdict.

## Patterns

Patterns use `/` separators. `*` and the other `path.Match` forms work
within one path segment; `**` matches any number of segments, including
none. A pattern without `/` matches the file name anywhere in the tree.

| Pattern | Matches |
|---|---|
| `go.mod` | every `go.mod` |
| `*.pb.go` | every file ending in `.pb.go` |
| `internal/billing/**` | everything under `internal/billing` |
| `**/testdata/**` | every file under any `testdata` directory |

## Example

```yaml
version: 1
ignore:
  - "**/*.pb.go"
mutation:
  max_per_run: 60
fail_on:
  survivors: true
  test_edits: true
risk:
  paths:
    - pattern: "internal/billing/**"
      level: high
      reason: "moves money"
```
