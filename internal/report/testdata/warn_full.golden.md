## trysquare: warn, 2 gaps to look at
base 3f2a1c9 (origin/main) → head 9b7e4d2 · 6 files, +142 −37 · complete in 1m48s

| Signal | Result |
|---|---|
| Risk | high: security-sensitive path, error check removed |
| Tests vs base | 4 added · 0 removed · 0 newly failing · 1 newly skipped |
| Pre-existing tests edited | 1 (TestRefund: 2 assertions fewer) |
| Changed lines covered | 41 of 43 |
| Mutants on changed lines | 19 killed · 2 survived · 1 not covered · 3 not run |
| Since previous run | survivors 5 → 2 · risk unchanged |

### Why warn
- **warn:** 1 test newly skipped.
- **warn:** 1 pre-existing test edited.
- **warn:** 2 surviving mutants on changed lines.
- **warn:** 2 changed lines not covered by any test.
- **warn:** The change is high risk and has gaps in its tests.

### Look here first
1. auth/session.go:41-58: security-sensitive, 2 surviving mutants
2. store/wal.go:120-131: error check removed, 2 changed lines not covered by any test

### Surviving mutants
- auth/session.go:47  `if expiry < now {` → `if expiry <= now {`
  ran 14 tests in package auth; none failed
  hint: No test tells \< from \<= here. Add a case where expiry equals now.
- auth/session.go:52  `return renewed && valid` → `return renewed || valid`
  ran 14 tests in package auth; none failed
  hint: No test tells \< from \<= here. Add a case where expiry equals now.

### What was verified, per file
| File | Changed lines | Covered | Mutants killed / run |
|---|---|---|---|
| auth/session.go | 31 | 31 | 19 / 21 |
| store/wal.go | 12 | 10 | — |

<details><summary>Test changes</summary>

- newly skipped: example.com/shop/store TestWALFsync
- edited: auth/session\_test.go TestRefund (assertions 5 → 3)
- added: example.com/shop/auth TestExpiry
- added: example.com/shop/auth TestRenew
- added: example.com/shop/store TestWALReplay
- added: example.com/shop/store TestWALTruncate

</details>

<details><summary>What was not checked</summary>

- 1 binary file: docs/logo.png
- 1 file not mutated: store/wal\_linux.go (excluded by build constraints on this platform)
- 3 mutants not run: over the limit of 40 mutants per run
- store/wal.go:124-125: not covered by any test

</details>

<details><summary>Run</summary>

- run run\_20261205T181203Z\_9b7e
- head fingerprint sha256:1111
- schema trysquare.evidence/v1

</details>

