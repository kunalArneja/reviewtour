# Set up reviewtour

You need a Mac or Linux computer, a GitHub account and Claude Code. It takes about five minutes.

## 1. Install the two tools it uses

- **GitHub command line:** install it from [cli.github.com](https://cli.github.com), then run `gh auth login`.
- **Claude Code:** install it from [claude.com/claude-code](https://claude.com/claude-code), then run `claude auth login`.

reviewtour uses your own sign-in for both. It never asks for a password or key.

## 2. Install reviewtour

```bash
curl -fsSL https://raw.githubusercontent.com/kunalArneja/reviewtour/main/install.sh | sh
```

This puts one file in `~/.local/bin`. If it tells you to add that folder to your path, do that and open
a new terminal.

## 3. Check that everything is ready

```bash
reviewtour doctor
```

If something is missing, it tells you what to run.

## 4. Review your first pull request

```bash
reviewtour ui
```

Your browser opens. Paste a pull request link and press **Prepare review**. If you have a ticket or a
design document, add it under **Add context**.

![Paste a pull request link](images/start.png)

A minute or two later the review opens. Each step has one question, a short explanation and the code.
Choose **Looks right**, **Problem** or **Not sure**. Click a line number to comment on that line.

![One step of a review](images/step.png)

On the last screen press **Preview review**. You see exactly what will be sent. Save it as a draft that
only you can see, or post it as a comment. reviewtour never approves a pull request for you.

![The preview](images/preview.png)

## Use it from Claude Code

Install the plugin once, inside Claude Code:

```
/plugin install reviewtour --marketplace kunalArneja/reviewtour
```

Then start a review with:

```
/reviewtour:review https://github.com/owner/repo/pull/12
```

Claude starts the app and the review opens in your browser. A separate Claude writes the walkthrough, so
it is not influenced by the conversation you were having.

## Good to know

- **What leaves your computer:** Claude reads the pull request, the code around it and any documents you
  add. Check that this is allowed where you work. Your review goes to GitHub only when you send it.
- **Where your work is:** `~/reviewtour`, as plain files.
- **Stop it:** `reviewtour stop`
- **Update it:** run the install command again, then `reviewtour stop` and `reviewtour ui`.
- **Remove it:** delete `~/.local/bin/reviewtour`, and `~/reviewtour` if you no longer want your reviews.

## If something goes wrong

| What you see | What to do |
|---|---|
| "command not found: reviewtour" | Open a new terminal. If that doesn't help, run the install command again and follow its last lines. |
| "Open reviewtour from the address it printed" | The app was restarted. Run `reviewtour ui` to open a fresh tab. |
| A Jira, Confluence or Google Drive link could not be read | Connect that service to Claude in your claude.ai settings, or paste the text under **Notes**. |
| "could not start on port 7420" | Something else uses that port. Try `reviewtour ui --port 7421`. |
