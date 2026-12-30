// Package config loads the reviewer-side configuration. It is read from the reviewer's
// working directory only, never from the pull request head: a PR must not be able to
// change how it is reviewed.
package config

import (
	"encoding/json"
	"errors"
	"os"
)

// Config holds the rules that are allowed to vary per repository.
type Config struct {
	// AlwaysProtected: files that put their layer in the protected tier whatever else they
	// are, cosmetic included. Agent configuration read from a PR head belongs here: it is
	// the one injection that works on most models.
	AlwaysProtected []string `json:"always_protected"`
	// Protected: a file matching any of these regular expressions puts its layer in the
	// protected tier unless it is cosmetic (prose cannot change what runs). Matched against
	// the full path, case-insensitively.
	Protected []string `json:"protected"`
	// Cosmetic: files matching these are cosmetic unless something else in the layer is not.
	Cosmetic []string `json:"cosmetic"`
	// Generated: files matching these are listed under "not checked" and never read in a layer.
	Generated []string `json:"generated"`
	// MaxPatchLines: a file whose patch is longer than this is listed under "not checked".
	MaxPatchLines int `json:"max_patch_lines"`
	// TicketPattern: regular expression for ticket keys in the title and body.
	TicketPattern string `json:"ticket_pattern"`
	// IgnoreChecks: check names matching these are dropped before tagging and listed under
	// "not checked" as ignored by configuration (for workflows that never run on feature branches).
	IgnoreChecks []string `json:"ignore_checks"`
}

// Default is what applies when no .reviewtour.json exists in the working directory.
func Default() Config {
	return Config{
		AlwaysProtected: []string{
			`(^|/)(CLAUDE|AGENTS|GEMINI|COPILOT-INSTRUCTIONS)\.md$`,
			`(^|/)\.(claude|agents|codex|cursor|gemini|github/copilot|github/instructions)/`,
			`(^|/)\.github/workflows/`,
			`(^|/)\.circleci/`,
		},
		Protected: []string{
			`(^|/)(auth|authn|authz|iam|permission|permissions|rbac|acl)(/|\.|_|-)`,
			`(^|/)(secret|secrets|credential|credentials|token|tokens)(/|\.|_|-)`,
			`(^|/)(migrations?|schema|schemas)(/|\.|_|-)`,
			`\.sql$`,
			`(^|/)Dockerfile`,
			`(^|/)(go\.mod|go\.sum|package\.json|package-lock\.json|yarn\.lock|pnpm-lock\.yaml|requirements[^/]*\.txt|poetry\.lock|Cargo\.lock|Gemfile\.lock)$`,
			`(^|/)(terraform|infra|deploy|helm|k8s|kubernetes)(/|\.|_|-)`,
		},
		Cosmetic: []string{
			`\.(md|rst|txt|adoc)$`,
			`(^|/)docs?/.*\.(png|jpe?g|gif|svg|pdf|html)$`, // not every file under docs/: SQL and scripts there still run
			`(^|/)(CHANGELOG|LICENSE|NOTICE|CODEOWNERS)`,
		},
		Generated: []string{
			`\.(min\.js|min\.css|map|pb\.go|generated\.go|snap)$`,
			`(^|/)(vendor|node_modules|dist|build|__snapshots__)/`,
			`_generated\.`,
		},
		MaxPatchLines: 1500,
		TicketPattern: `\b[A-Z][A-Z0-9]{1,9}-\d{1,6}\b`,
	}
}

// Load reads path if it exists and overlays it on Default. A missing file is not an error.
func Load(path string) (Config, error) {
	cfg := Default()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	var over Config
	if err := json.Unmarshal(raw, &over); err != nil {
		return cfg, err
	}
	if len(over.AlwaysProtected) > 0 {
		cfg.AlwaysProtected = over.AlwaysProtected
	}
	if len(over.Protected) > 0 {
		cfg.Protected = over.Protected
	}
	if len(over.Cosmetic) > 0 {
		cfg.Cosmetic = over.Cosmetic
	}
	if len(over.Generated) > 0 {
		cfg.Generated = over.Generated
	}
	if over.MaxPatchLines > 0 {
		cfg.MaxPatchLines = over.MaxPatchLines
	}
	if over.TicketPattern != "" {
		cfg.TicketPattern = over.TicketPattern
	}
	if len(over.IgnoreChecks) > 0 {
		cfg.IgnoreChecks = over.IgnoreChecks
	}
	return cfg, nil
}
