# Design

## Pipeline

```
gh api ─▶ pr.Raw ─▶ hidden.Scan ─▶ layer.{FromManifest|Generate} ─▶ claims.{Extract,Tag} ─▶ risk.Tier ─▶ notchecked.Build ─▶ model.Tour
                                                                                                                        │
                                                      render.{HTML, Markdown, CodeTour, RDJSONL} ◀──────────────────────┘
                                                      browser state (localStorage@head) ─▶ decisions.json ─▶ publish.Pending (gh graphql, PENDING review)
```

`model.Tour` is the record. Every renderer reads it; nothing renders from the raw PR.

## Decisions

| Decision | Why | Rejected |
|---|---|---|
| No model in `build` | The page must be reproducible and safe on hostile input; a model would make it a findings feed, which the evidence says lowers line coverage | Model-grouped layers (CodeRabbit, Stage): non-deterministic, closed |
| Claims from the description, not from the diff | The description is where an agent makes promises; the diff is what the reviewer reads | Generating claims from the diff: that is the tool reviewing the code |
| Three claim states, "asserted" never shown as wrong | proofcheck, testreceipt and Aviator converged on verified / contradicted / no-evidence; a missing test is not a failed one | Confidence scores |
| Risk by rule with reasons | A reviewer can disagree with a rule; nobody can disagree with 0.7 | Learned or model risk scores |
| "Not checked" is mandatory and first-class | The only controlled experiment shows AI findings narrow where reviewers look | A findings-only summary |
| Cosmetic never escalates, except always-protected | `docs/auth.md` is prose; `CLAUDE.md` from a PR head is an attack surface | Path keyword matching alone |
| Manifest is data from the PR body, config is from the reviewer's cwd | A PR may order its reading; it may not change how it is judged | Reading `.reviewtour.json` from the head |
| Pending review, never submitted | The human is accountable; the tool should leave a trail, not a verdict | Auto-approve on green |
| Decisions keyed by head SHA, publish refuses a stale head | Ticks against commits that no longer exist are not a review | Free-floating notes |
| Go, stdlib only, `gh` for auth | One binary, no token handling, precompiled `gh` extension later | Python package, GitHub App |

## Roadmap

- v0.2: deterministic adversary: fail-to-pass by reverse-applying hunks against the base checkout; test-weakening rules (unconditional skip/xfail, lowered coverage gates); per-hunk "exercised by" from coverage contexts when a run is supplied.
- v0.3: GitHub Action that posts `summary.md` as a job summary and uploads the page as an artifact (same-repo PRs only).
- v0.4: optional model pass with a blind phase: it sees the claims and the base, proposes counterexamples per claim, never a verdict; false-oracle count shown.
- Evaluation: CR-Bench-Verified offline (does the top-3 reading order contain the defect hunk?), then a within-subject study with seeded defects.
