# Command line and manifests

The app does all of this for you. Use the command line to build a review as a file, to write the
explanations yourself, or to run without Claude: `reviewtour build` never calls a model, and the page
it writes makes no network requests.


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

## Author-written reading order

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

## Configuration

Rules are read from `.reviewtour.json` in the directory you run from, never from the PR. See
`.reviewtour.example.json`. Defaults are in `internal/config/config.go`.
`ignore_checks` drops check runs that never conclude on feature branches (deploy workflows
filtered by branch) so they neither block a claim nor count as evidence; they are listed under
"Not checked".

## Try it offline

```bash
make demo
```

Builds pages from two fixtures: a realistic PR and a hostile one (script tags, HTML comments,
Unicode tag text, an agent configuration file added by the PR).
