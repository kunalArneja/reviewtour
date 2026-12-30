# Security

reviewtour reads untrusted input by design: a pull request written by an agent, possibly on a
fork. The rules it keeps:

- **No configuration from the PR head.** Rules come from `.reviewtour.json` in the reviewer's
  working directory. Agent configuration files in the diff (`CLAUDE.md`, `AGENTS.md`, `.claude/`,
  workflows) are always in the protected tier and are never read for instructions.
- **No model in the deterministic path.** `reviewtour build` runs no model. An agent using the
  skill reads the output; the output never instructs the agent.
- **The HTML page is an injection sink, treated as one.** Every string goes through
  `html/template`; the page carries `default-src 'none'` and makes no network request; the
  embedded record cannot close its own `<script>` block.
- **Hidden content is surfaced first.** HTML comments, zero-width and bidirectional characters,
  Unicode tag characters and long base64 runs in the body or diff produce a banner before the
  content.
- **Read-only generation, human write-back.** Building needs only read access through the
  user's `gh` login. `reviewtour publish` creates a *pending* review under that same login and
  never submits it.
- **No verdict.** The tool tags claims and tiers layers; it does not approve, score or
  recommend.

Report a vulnerability by opening a private security advisory on the repository.
