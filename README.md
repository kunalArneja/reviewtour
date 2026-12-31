# reviewtour

A guided way to review pull requests, for when there is more code than you can read.

Paste a PR link. Claude Code, running on your computer with your own sign-in, reads the change and the
code around it and splits it into a few steps. Each step has one question, a short explanation and the
code. You decide, leave comments, and send your review to GitHub.

![One step of a review: a question and explanation beside the code](docs/images/step.png)

Why I built it: [I couldn't keep up with reviewing AI-written code, so I built a tool for it](https://medium.com/@arnejakunal96/i-couldnt-keep-up-with-reviewing-ai-written-code-so-i-built-a-tool-for-it-d037ec908bc5).

It is early. If you get stuck or give up, please [open an issue](https://github.com/kunalArneja/reviewtour/issues) and say where.

## Install

For macOS and Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/kunalArneja/reviewtour/main/install.sh | sh
reviewtour doctor
```

You need the [GitHub command line](https://cli.github.com) and
[Claude Code](https://claude.com/claude-code). `doctor` tells you what is missing and how to fix it. The
**[setup guide](docs/setup.md)** goes from nothing to your first review.

## Use it

```bash
reviewtour ui
```

Paste a link and press **Prepare review**. It has been taking a minute or two. Go through the steps, then
press **Preview review** to see exactly what will be sent. You can save it as a draft on GitHub that only
you can see, or post it as a comment.

Under **Add context** you can give Claude:

- links to Jira, Confluence, Google Drive or Claude Docs, if your Claude is connected to them
- files: PDF, saved web pages, images or text
- notes, and the PR this one is stacked on

If something could not be read, the review says so. When a PR gets new commits, the app offers to prepare
it again. Comments on unchanged files are kept; decisions on steps are not, because the steps are new.

### From Claude Code

```
/plugin install reviewtour --marketplace kunalArneja/reviewtour
/reviewtour:review https://github.com/owner/repo/pull/12
```

The review opens in your browser. A separate Claude writes the explanation, so one that wrote the code
does not also explain it.

## What to know before you rely on it

- **Claude can be wrong.** It writes the explanations and picks the questions, so it also steers what you
  look at. The real code is always beside them, and the last pages list what was not checked.
- **It does not run the code**, and it never approves or blocks a PR.
- **The PR is sent to Claude**, with the code around it and any documents you add. Check that this is
  allowed where you work. Nothing goes to GitHub until you send it.
- **It has not been measured.** I don't know yet whether it helps people find more problems.

Your reviews are plain files in `~/reviewtour`. How it handles untrusted PRs is in
[SECURITY.md](SECURITY.md).

## More

- [Command line and manifests](docs/command-line.md): build a review as a file, or without Claude
- [Design](docs/design.md) and the [research](docs/research.md) behind it
- [Contributing](CONTRIBUTING.md)

Apache-2.0. See [TRADEMARK.md](TRADEMARK.md) for the name.
