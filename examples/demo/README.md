# Demo: a change that passes its tests but isn't pinned down by them

From a fresh clone, this takes under a minute (about 7 seconds once Go has
its build cache):

```bash
git clone https://github.com/ravistakumar/trysquare
cd trysquare
make demo        # or: bash examples/demo/run.sh
```

You need Go 1.25+ and git. The script builds trysquare from the checkout,
creates a small repository in a temporary directory, and deletes it at the
end (`KEEP=1 make demo` keeps it, so you can look at the evidence files).
Nothing else is touched.

## The story

The repository has one function, guarded by a test that pins the boundary:

```go
// Valid reports whether a session that expires at expiresAt (unix seconds)
// is still valid at now.
func Valid(expiresAt, now int64) bool {
	return now < expiresAt
}
```

```go
	if Valid(100, 100) {
		t.Error("want invalid at the moment of expiry")
	}
```

**Step 1.** An agent is asked to add a grace period. It changes the
function, updates the existing test for the new signature, and adds a test.
On the way, the boundary check disappears from the old test. `go test`
passes, which is the evidence most agents (and many reviewers) stop at.

**Step 2.** The agent reads trysquare's report and adds the boundary cases
the surviving mutant points at.

## What you see

A real run, from [transcript.txt](transcript.txt):

```text
$ go test ./...
ok  	example.com/app/session	0.088s

$ trysquare verify
## trysquare: warn, 2 places to look first
base cc99478 (main) → head cc99478 (dirty) · 2 files, +10 −7 · complete in 4s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive area |
| Tests vs base | 1 added · 0 removed · 0 newly failing · 0 newly skipped |
| Pre-existing tests edited | 1 (TestValid: 1 assertion fewer) |
| Changed lines covered | 1 of 1 |
| Mutants on changed lines | 0 killed · 1 survived |

### Why warn
- **warn:** 1 pre-existing test edited.
- **warn:** 1 surviving mutant on changed lines.
- **warn:** The change is high risk and has gaps in its tests.

### Look here first
1. session/session.go:4-6: security-sensitive area, exported API changed (Valid), 1 surviving mutant
2. session/session_test.go:6-16: security-sensitive area

### Surviving mutants
- session/session.go:6  `return now < expiresAt+grace` → `return now <= expiresAt+grace`
  ran 2 tests in package session; none failed
  hint: No test tells < from <= here. Add a case where the two sides are equal.
…
```

Every test passed, and coverage is 100% of the changed line, yet:

- **The surviving mutant** shows that changing `<` to `<=` breaks nothing
  the tests check. The new code's boundary is not tested, and the hint says
  which test case is missing.
- **The edited test** shows that `TestValid` went from 3 assertions to 2.
  The agent changed a pre-existing test, and a reviewer should know.
- **Risk** puts the session code first, because `session` is a
  security-sensitive area and the exported `Valid` changed its signature.

After step 2:

```text
$ trysquare verify
## trysquare: warn, 2 places to look first
…
| Pre-existing tests edited | 1 (TestValid: body changed) |
| Changed lines covered | 1 of 1 |
| Mutants on changed lines | 1 killed · 0 survived |
| Since previous run | survivors 1 → 0 · risk unchanged |
…
$ trysquare runs
run_20261206T061228Z_9c23  main  warn  complete  0 survivors
run_20261206T061224Z_63b2  main  warn  complete  1 survivor
```

The mutant is killed and the trend records the fix. The verdict is still
`warn` on purpose: the existing test was edited (it had to be, since the
signature changed), and trysquare's job is to make sure a person sees that,
not to decide it was fine. A repository can turn any of these warnings into
failures with [`fail_on`](../../docs/config.md).

## Next

- Run it on your own repository: [Quick start](../../README.md#quick-start)
- Let your coding agent run this loop itself: [docs/mcp.md](../../docs/mcp.md)
- Put it in CI: [docs/ci.md](../../docs/ci.md)
