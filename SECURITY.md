# Security policy

trysquare runs `go test` on code it did not write, including deliberately
broken mutants, and keeps that work away from your working tree. Reports
about it failing to do so are taken seriously.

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

## What counts

trysquare is not a sandbox. It runs the repository's tests, and mutants of
them, with your user's permissions, so only run it on code you would run
`go test` on yourself. Running it on a repository whose tests are malicious
is out of scope.

In scope, for example:

- trysquare itself writing to the working tree or `.git` outside
  `.trysquare/` (other than test runs with `--in-place`);
- a symlink in a snapshot that leads back into the live repository;
- a child process that outlives the run;
- the GitHub Action exposing its token to code from a fork, or its release
  checksum check being bypassable;
- the MCP server acting on a repository the client did not name.
