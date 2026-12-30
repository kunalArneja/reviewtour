# Contributing

- Go standard library only. A dependency needs a reason in the PR body and a `go.sum` entry
  reviewed by a maintainer.
- Every change to layering, tagging, risk or hidden-content detection comes with a fixture under
  `testdata/` and a test. Hostile fixtures are welcome: if you found text that fools the page,
  add it.
- The deterministic path must keep working with no model and no network: `make demo` is the
  check.
- Keep the "Not checked" list honest. A change that makes the tool claim more than it ran is a
  bug.
- Commit messages: `type(scope): summary`, types feat, fix, docs, test, refactor, chore.
- By contributing you agree your work is licensed under Apache-2.0.
