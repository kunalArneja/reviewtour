# reviewtour

Turn a pull request into something a human can review in the time they have.

Agents write more code than people can read. reviewtour re-presents a PR as a **review record**
pinned to one head commit, and renders it as a self-contained page:

- **A reading order**, not a file list. The author (or their agent) can write it in the PR body;
  otherwise it is generated: contracts and migrations first, then code by package, then tests,
  then configuration, then docs. An author's order is validated against the diff and can never
  hide a file.
- **Claims tagged by evidence.** Every statement in the PR description becomes a row:
  `proven` only when a named test the diff touches, or a named check, ran green on the head;
  `asserted` when nothing supports or contradicts it; `unverifiable` for the statements no test
  can establish ("no behaviour change", "backwards compatible"). "Asserted" is never shown as
  "wrong".
- **A "Not checked" list** on every page: what the tool did not run, which files it did not
  place, which claims have no evidence, which checks did not finish. Reviewers who see only
  findings read fewer lines; this list is what keeps attention on the rest.
- **Risk tiers from rules, not scores.** `protected` (auth, schema, migrations, dependencies,
  CI, agent configuration, deletions), `normal`, `cosmetic`. Each tier names the rule that set
  it, so you can disagree with the rule.
- **Hidden content first.** HTML comments, zero-width and bidirectional characters, Unicode tag
  characters and base64 blobs in the body or diff are flagged before anything else is shown.
- **Your ticks and dissent, exported.** Decisions live in your browser, keyed by head SHA, and
  export to a file. `reviewtour publish` turns the file into a **pending** GitHub review under
  your own `gh` login. You submit it. The tool never approves anything.

No model runs in the default path. No network call leaves the page. No token is stored.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/kunalArneja/reviewtour/main/install.sh | sh
reviewtour doctor
```

`doctor` checks that `gh` and Claude Code are installed and signed in, and says how to fix what is
missing. **[The setup guide](docs/setup.md)** goes from nothing to your first review in five minutes,
and shows how to use reviewtour from Claude Code.

With Go: `go install github.com/kunalarneja/reviewtour/cmd/reviewtour@latest`

## Use the app

```bash
reviewtour ui
```

Paste a PR link and press **Prepare review**. The app fetches the latest commit, your local Claude
writes the walkthrough, and the review opens when it is ready. Go through the steps, then press
**Preview review** to see exactly what will be sent. You can save it as a draft on GitHub that only
you can see, or post it as a comment. It never approves or blocks a PR.

Needs the `claude` command, signed in (`claude auth login`). If Claude is unavailable you can continue
without it and get generic questions instead.

**Add context** takes:

- links to Jira, Confluence, Google Drive or Claude Docs, read through the connectors your Claude
  already has;
- files: PDF, saved web pages, images, text. Published Claude artifacts cannot be opened by the
  command line, so save the page and attach it;
- notes, and the PR this one is stacked on. "Stacked on #12" in the description is picked up too.

Claude also gets a temporary, read-only copy of the repository at the PR's commit, so it can check
callers and matching code before it asks. What it looked up is shown with the real lines, which
reviewtour copies from the file itself; a reference that points at no such line is dropped.

If something cannot be read, the review says so.

Everything is plain files in `~/reviewtour/<owner>/<repo>/<number>/`, with one folder per commit. When
a PR gets new commits the review page offers to prepare the new version. Comments on files that did
not change are carried over; step decisions are not, because the steps are written afresh.

Per-repository rules go in `~/reviewtour/<owner>/<repo>/.reviewtour.json`.

## Use the command line

```bash
reviewtour build https://github.com/acme/api/pull/421
```

Writes `.reviewtour/421/`:

| file | what it is |
|---|---|
| `index.html` | the guided review: one step per screen, then what was not checked, then your decisions |
| `summary.md` | the same as GitHub-flavoured Markdown, for a comment or a job summary |
| `tour.json` | the review record; everything else is rendered from it |
| `codetour.tour` | a VS Code CodeTour, pinned to the head commit |
| `findings.rdjsonl` | reviewdog diagnostics for hidden content and protected files |

Open `index.html`. It shows one step at a time: the question to answer and how the code works on
the left, the diff on the right. Choose **Looks right**, **Problem** or **Not sure**, click a line
number to comment on that line, and move with the arrow keys. On the last screen, press
**Export decisions** and:

```bash
reviewtour publish reviewtour-decisions-421.json --dry-run   # shows the review body
reviewtour publish reviewtour-decisions-421.json             # creates a PENDING review; you submit it
```

Publishing refuses a decisions file recorded against a different head commit.

### Author-written reading order

Put a fenced `reviewtour` block in the PR body:

````markdown
```reviewtour
{"layers":[
  {"title":"Schema first","why":"The table defines what the limiter can count.","files":["db/migrations/0042_rate_limits.sql"]},
  {"title":"Limiter and endpoint","files":["internal/auth/*.go"]},
  {"title":"Tests","files":["internal/auth/limiter_test.go"]}
]}
```
````

A manifest can also carry the explanations the page shows. `title` and `summary` go at the top
level; each layer takes a `question` and `steps` (short pseudo-code, indentation kept). This text
is written, not derived from the code, and the page says so. Without it, each step shows a generic
question for its kind of file. Pass a file with `--manifest FILE` to use your own.

For a stacked PR, add `--stacked-on owner/repo#n`. Files whose patch is identical in that PR move to
an optional last step; anything that differs stays in the review.

Exact paths win over globs across layers. Files the manifest does not place land in a final
"Unassigned" layer and are named under "Not checked".

### Configuration

Rules are read from `.reviewtour.json` in the directory you run from, never from the PR. See
`.reviewtour.example.json`. Defaults are in `internal/config/config.go`.
`ignore_checks` drops check runs that never conclude on feature branches (deploy workflows
filtered by branch) so they neither block a claim nor count as evidence; they are listed under
"Not checked".

### Try it offline

```bash
make demo
```

Builds pages from two fixtures: a realistic PR and a hostile one (script tags, HTML comments,
Unicode tag text, an agent configuration file added by the PR).

## Use it from Claude Code

```
/plugin install reviewtour --marketplace kunalArneja/reviewtour
/reviewtour:review https://github.com/owner/repo/pull/12
```

Claude starts the app and the review opens in your browser. It passes on the links and notes you gave
it, and nothing else: a separate Claude writes the walkthrough, so a conversation that wrote the code
does not also explain it.

## What it does not do

- It does not review the code. It orders it, tags what the description claims, and says what it
  did not check.
- It does not run tests or mutants. A claim is proven by the head commit's checks, not by
  reviewtour.
- It does not post anything without you. Generation is read-only; publishing creates a pending
  review that you finish in GitHub.

## Why these choices

The design follows the research in [docs/research.md](docs/research.md): the one controlled
experiment on AI-assisted review found reviewers given AI findings reported more issues but found
no more injected defects and read fewer lines; a one-sentence focused instruction beat
checklists; most agentic PRs get no human comment at all. So: no findings feed, a focus line per
layer, a "Not checked" panel, and the reviewer's own decisions as the output.
[docs/design.md](docs/design.md) has the architecture and the decisions.

## License

Apache-2.0. See [TRADEMARK.md](TRADEMARK.md) for the name.
