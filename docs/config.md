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

## What it looks like

These are real runs on the demo change from
[docs/usage.md](usage.md), after the base commit added this config:

```yaml
version: 1
fail_on:
  survivors: true
```

The surviving mutant now fails the run (exit code 1). The other reasons stay
warnings:

```text
$ trysquare verify
## trysquare: fail, 2 places to look first
base d6e1a82 (main) → head bb74562 · 2 files, +10 −7 · complete in 2s
…
### Why fail
- **warn:** 1 pre-existing test edited.
- **fail:** 1 surviving mutant on changed lines.
- **warn:** The change is high risk and has gaps in its tests.
…
```

If the change itself relaxes the rule (`survivors: false`), the run still
uses the base's config and says so:

```text
$ trysquare verify
## trysquare: fail, 3 places to look first
base d6e1a82 (main) → head bb74562 (dirty) · 3 files, +11 −8 · complete in 1s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive area, changes the verification rules; ignored for this run |
…
### Why fail
- **warn:** 1 pre-existing test edited.
- **fail:** 1 surviving mutant on changed lines.
- **warn:** The change is high risk and has gaps in its tests.
- **warn:** The change edits trysquare.yaml; this run used the base commit's config.

### Look here first
…
3. trysquare.yaml:3: changes the verification rules; ignored for this run
```

A mistyped key stops the run with exit code 2 and names the line:

```text
$ trysquare verify --no-mutation
trysquare: snapshot: fingerprinting the head
trysquare: changes: resolving base
trysquare: config at base 79705f8dee4a: trysquare.yaml: line 3: unknown key "survivor"
```

The config is read from the base, so a broken config on the base branch has
to be fixed there.
