# How this was built

trysquare is Ravi Subedi's idea: when a coding agent writes both the code and
the tests, a green run says little, so check the tests themselves. The
decisions that shaped it:

- **Its own mutation engine,** not a wrapper around an existing one, so a
  report can show the exact mutant and how many tests ran without noticing
  it, and the evidence can track that mutant from one run to the next.
- **Changed lines only, in a fixed order,** with the last run's survivors
  first. At most one mutant per changed line and, by default, 40 per run, so
  results repeat unless a run hits its time limit.
- **The config comes from the base commit,** so a change cannot loosen it.
  Ignore comments that a change adds are reported.
- **Advisory by default.** Newly failing tests, a broken build or a package that
  crashes or times out fail a run. A person decides about the rest.

The design lists
[the alternatives](superpowers/specs/2026-12-05-trysquare-design.md#approaches-considered)
that were considered and why they were dropped.

How it is tested:

- **Tests first, and existing tests are not edited to make a change pass.**
  Both are rules in [AGENTS.md](../AGENTS.md); the second is what trysquare
  itself reports.
- **It checks itself.** CI runs trysquare on every pull request to this
  repository, and every push to `main` runs the published action at `@v0`.
  Run on its own v0.1.0 changes, it found a real gap: no test checked the
  tool version recorded in the evidence. One does now.

[Status](status.md) lists what has been checked and what has not.

If you find a place where the tests pass and the code is wrong, please open
an issue. That is the failure this tool exists to catch.
