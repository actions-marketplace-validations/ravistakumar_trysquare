# Security policy

trysquare runs `go test` on code it did not write, including deliberately
broken mutants. Outside `--in-place` it keeps that work in snapshot copies,
away from your working tree. Reports about it failing to do what this page
says are taken seriously.

## Reporting a vulnerability

Please do not open a public issue. Report privately through GitHub's
private vulnerability reporting: open the repository's
[Security tab](https://github.com/ravistakumar/trysquare/security/advisories/new)
and choose **Report a vulnerability**. Only the maintainers can see it.

Include the trysquare version (`trysquare version`), your OS, and steps or a
repository that reproduces the problem. We aim to acknowledge a report within
3 working days and to agree on a fix and disclosure date with you.

## Supported versions

Until 1.0, only the latest release gets security fixes.

## Trust model

**trysquare is not a sandbox.** It runs the repository's tests, and mutants
of its code, as your user, with your files, network and environment. A
snapshot copy protects your working tree from accidents, not from code that
means harm. Only run trysquare on code you would run `go test` on yourself.

**In CI, a pull request controls its own job.** The action runs the pull
request's tests in the checkout (`--in-place`). Code in a pull request can
therefore do anything a step of that job can: make its own tests pass, end
the process early, change files in the checkout, or print a report of its
choosing into the log. trysquare's verdict tells a reviewer about an honest
change; it does not stop a contributor who sets out to deceive it. Read the
diff of a pull request from someone you do not trust before you trust its
green check.

So that hostile code gets no more than that:

- Run the action on `pull_request`, never on `pull_request_target` or
  `workflow_run` with a checkout of the pull request's code: those give the
  code a token that can write to your repository, and your secrets.
- Do not run it on self-hosted runners for pull requests from people you do
  not trust: the code would run on your machine, and could stay there.
- Use `persist-credentials: false` on `actions/checkout`, as the example
  workflow does, so the tests cannot read the job's git credentials.
- Keep `permissions` to `contents: read` and `pull-requests: write`.

**What trysquare does on its side:**

- The rules (`trysquare.yaml`) are read from the base commit, so a change
  cannot switch off its own checks; a change to them is listed in the report.
- A run store that the repository tracks in git, or that contains a symlink
  (the store itself, `runs/`, `snapshots/`, `cache/`, `lock`,
  `.gitignore`), is refused. Files in a stored run are read without following
  symlinks, and only regular files are read. A repository cannot plant a
  cached result, a previous run, or a link to a file outside the store.
- With `--in-place`, neither a stored run nor cached base results are
  reused; the tests always run. The report written to the job summary is
  rendered from the run in memory. A previous run that the tests planted can
  still change the trend line and the order mutants are tried in, not the
  verdict.
- Tests are not given the CI runner's command-file paths or tokens
  (`GITHUB_OUTPUT`, `GITHUB_ENV`, `GITHUB_PATH`, `GITHUB_STATE`,
  `GITHUB_STEP_SUMMARY`, `ACTIONS_*`). This keeps a test from changing the
  step's outputs by accident; it is not a boundary, since code running as
  the same user can find those files on disk.
- A base that starts with `-` is refused, so it cannot become a git option.
- The action passes its inputs to shell scripts as environment variables,
  never inside the script text, and does not expand `*` or `?` in `args`.
  It skips the comment for pull requests from forks, and it edits only a
  comment that `github-actions[bot]` posted and that starts with
  `<!-- trysquare -->`.
- Names from the repository (files, packages, tests) are escaped in the
  Markdown report where they could start formatting, and written to JSON as
  plain strings. They are not stripped of `@mentions` or links: anyone who
  can push to the pull request can already write those into a comment.
- The MCP server needs an absolute path inside a git work tree for every
  call, answers about a run only in the repository that run belongs to, and
  runs at most two verifications at a time.
- `install.sh` checks the archive against the `checksums.txt` of the same
  release. That catches a damaged download, not a tampered release.

**What the evidence bundle holds.** `evidence.json` and `report.md` hold
snippets (changed lines and each mutant), not whole files.
`base-tests.json` and `head-tests.json` also hold the last lines of output of
failing tests. If your tests print secrets when they fail, those lines end up
in the bundle, and the action uploads the bundle as an artifact.

## What counts

Running trysquare on a repository whose tests are malicious is out of scope,
as above. In scope, for example:

- trysquare itself writing to the working tree or `.git` outside
  `.trysquare/` (other than test runs with `--in-place`);
- a symlink in a snapshot that leads back into the live repository;
- trysquare reading or writing outside the run store through a link in it;
- a repository changing trysquare's verdict without running its tests, for
  example through a planted run store or config;
- a child process that outlives the run;
- the GitHub Action exposing its token to code from a fork, running
  attacker-chosen text as a command, or its release checksum check being
  bypassable;
- the MCP server acting on, or reporting about, a repository the client did
  not name.
