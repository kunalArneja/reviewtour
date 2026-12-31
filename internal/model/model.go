// Package model holds the review record: what reviewtour knows about a pull request,
// pinned to one head commit. Everything a renderer shows comes from here, and the
// publish step refuses decisions recorded against a different head.
package model

import "time"

// Claim status values. "proven" needs executed evidence; "asserted" is a statement with
// no evidence found; "unverifiable" is a statement no test can establish (for example
// "no behaviour change"), which can at best be not contradicted.
const (
	Proven       = "proven"
	Asserted     = "asserted"
	Unverifiable = "unverifiable"
)

// Risk tiers for a layer. Protected means a human must read the code, whatever the evidence.
const (
	RiskProtected = "protected"
	RiskNormal    = "normal"
	RiskCosmetic  = "cosmetic"
)

// Tour is the whole record for one pull request at one head commit.
type Tour struct {
	Repo        string    `json:"repo"` // owner/name
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Author      string    `json:"author"`
	HeadSHA     string    `json:"head_sha"`
	BaseRef     string    `json:"base_ref"`
	GeneratedAt time.Time `json:"generated_at"`
	Body        string    `json:"body"`                   // raw PR body; rendered escaped, never as HTML
	Tickets     []string  `json:"tickets"`                // ticket keys or issue links found in title and body
	Manifest    string    `json:"manifest"`               // where the reading order came from: "pr-body", "file", or "generated"
	PlainTitle  string    `json:"plain_title,omitempty"`  // from the manifest
	WrittenBy   string    `json:"written_by,omitempty"`   // "Claude" when the app's Claude wrote the explanations
	Summary     string    `json:"summary,omitempty"`      // plain-language summary from the manifest; written, not derived
	LooseClaims []string  `json:"loose_claims,omitempty"` // claims that name no code in any step
	Layers      []Layer   `json:"layers"`
	Claims      []Claim   `json:"claims"`
	NotChecked  []string  `json:"not_checked"` // what this record does not establish; always non-empty
	Hidden      []Finding `json:"hidden"`      // hidden or non-printing content in body or diff
	Checks      []Check   `json:"checks"`
	Stats       Stats     `json:"stats"`
}

// Layer is one step of the reading order.
type Layer struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Why       string       `json:"why"`    // one sentence: why this layer comes here
	Prompt    string       `json:"prompt"` // one-line focus for the reviewer (a short focused prompt beats a checklist)
	Risk      string       `json:"risk"`
	RiskWhy   []string     `json:"risk_why"`
	Kind      string       `json:"kind"`                 // contract, code, test, config, docs, generated, unassigned
	Steps     []string     `json:"steps,omitempty"`      // pseudo-code from the manifest; written, not derived
	Found     []Lookup     `json:"found,omitempty"`      // what was looked up outside the diff
	Claims    []string     `json:"claims,omitempty"`     // IDs of the claims whose named code is mostly here
	StackedOn string       `json:"stacked_on,omitempty"` // set when every file here has the same patch in that PR
	Files     []FileChange `json:"files"`
}

// Lookup is something read in the rest of the repository. Says is written by Claude; Code is
// copied from the file by reviewtour, so the reader can compare the two.
type Lookup struct {
	Says string `json:"says"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Code string `json:"code,omitempty"`
	From int    `json:"from,omitempty"` // line number of the first line of Code
}

// FileChange is one file in the diff.
type FileChange struct {
	Path      string `json:"path"`
	Status    string `json:"status"` // added, modified, removed, renamed
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch,omitempty"` // unified diff body; empty for binary or oversized files
	Hunks     []Hunk `json:"hunks,omitempty"`
}

// Hunk is one @@ block of a patch.
type Hunk struct {
	OldStart int    `json:"old_start"`
	OldLines int    `json:"old_lines"`
	NewStart int    `json:"new_start"`
	NewLines int    `json:"new_lines"`
	Header   string `json:"header"`
	Body     string `json:"body"`
}

// Claim is a statement the PR description makes about the change.
type Claim struct {
	ID       string     `json:"id"`
	Text     string     `json:"text"`
	Status   string     `json:"status"`
	Reason   string     `json:"reason"` // why it got this status, in one sentence
	Evidence []Evidence `json:"evidence,omitempty"`
}

// Evidence is one executed or located piece of support for a claim.
type Evidence struct {
	Kind   string `json:"kind"` // test, check, file
	Ref    string `json:"ref"`  // test name, check name, or path
	URL    string `json:"url,omitempty"`
	Result string `json:"result,omitempty"` // success, failure, added, changed
}

// Check is a CI check run or commit status on the head commit.
type Check struct {
	Name       string `json:"name"`
	Status     string `json:"status"`     // queued, in_progress, completed
	Conclusion string `json:"conclusion"` // success, failure, neutral, cancelled, skipped, timed_out, action_required, or "" while running
	URL        string `json:"url,omitempty"`
}

// Finding is hidden or suspicious content the reviewer should know about before reading.
type Finding struct {
	Where  string `json:"where"` // "body" or a path
	Kind   string `json:"kind"`  // html-comment, zero-width, bidi, unicode-tag, base64-blob
	Detail string `json:"detail"`
}

// Stats summarises size.
type Stats struct {
	Files     int `json:"files"`
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
}

// Decisions is the reviewer's sidecar: ticks and dissent per claim or layer, pinned to a head.
type Decisions struct {
	Repo     string     `json:"repo"`
	Number   int        `json:"number"`
	HeadSHA  string     `json:"head_sha"`
	Reviewer string     `json:"reviewer,omitempty"`
	Items    []Decision `json:"items"`
}

// Decision is one recorded judgement. Target is "claim:<id>" or "layer:<id>".
// Verdict is "agree", "dissent" or "unsure", or "comment" for a note on a line. A decision
// with Path and Line becomes a review thread; the rest go into the review body.
type Decision struct {
	Target  string `json:"target"`
	Title   string `json:"title,omitempty"` // the step's title when it was decided
	Verdict string `json:"verdict"`
	Note    string `json:"note,omitempty"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
}
