---
name: review
description: Open a guided review of a GitHub pull request in the user's browser with reviewtour. Use when the user asks to review a pull request with reviewtour, or wants to be walked through a pull request so they can review it themselves.
argument-hint: <pull request link> [ticket or document links]
allowed-tools: Bash(reviewtour review *) Bash(reviewtour doctor)
---

# Open a guided review

The person does the review, in their browser. You only start it. The request: $ARGUMENTS

1. **Find the pull request.** You need its full GitHub link. If it wasn't given but this conversation is
   clearly about one pull request, use that one and say so. Otherwise ask.
2. **Check that everything is ready:** run `reviewtour doctor` on its own. If the command is not found, try
   `~/.local/bin/reviewtour doctor` and use that path below. If it isn't there either, show the user this
   command and ask before running it:
   `curl -fsSL https://raw.githubusercontent.com/kunalArneja/reviewtour/main/install.sh | sh`
3. **Start it:**

   ```bash
   reviewtour review '<pull request link>' --link '<ticket or document link>' --note '<note>'
   ```

   - Put every value in single quotes. Repeat `--link` for each link.
   - Add links the user gave you or that this conversation used for this change. Leave out the rest.
   - Use `--note` only for facts or worries the user stated. Do not summarise the change, argue for it or
     pass on your own opinion. A separate Claude explains the change so that it is not influenced by you,
     above all when you wrote the code.
   - Use `--stacked-on '#<number>'` if the pull request builds on another open one.
   - If your commands run in a sandbox, this one needs network access and permission to start the app.
4. **If something needs fixing,** tell the user what `doctor` says. Signing in is theirs to do.
5. **Tell the user** that the review opens in their browser in a minute or two, and which links and notes
   you passed on. Then stop. Do not wait for it.

Never answer the review's questions for the user, choose their decisions, or send the review. If they ask
what you think of a step, answer, say what you did not check, and leave the decision to them.
