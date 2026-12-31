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
- **Read-only generation, human write-back.** Preparing a review needs only read access through your
  `gh` login. Nothing is sent until you press **Send to GitHub** or run `reviewtour publish`. The
  result is a draft only you can see or, if you choose it in the app, a plain comment.
- **The app is local.** It listens on 127.0.0.1, checks the host and origin of every request, and
  needs the key in the address it opened.
- **Claude's work is split.** Reading documents uses restricted mode with a fixed list of read-only
  connector tools, in a folder with only copies of the attached files, and never sees the PR. Writing
  the walkthrough sees the PR and can only read and search a temporary copy of that repository: no
  connectors, commands or network. Links and agent instruction files (`CLAUDE.md`, `AGENTS.md`,
  `.claude/` and similar) are left out of the copy, and it is deleted afterwards. Text in a PR can still mislead the explanation, which
  is why the page shows it beside the code and says nothing checked it.
- **What you preview is what is sent.** Sending is refused if the text changed after the preview or
  the PR has new commits.
- **No verdict.** The tool tags claims and tiers layers; it does not approve, score or
  recommend.

Report a vulnerability by opening a private security advisory on the repository.
