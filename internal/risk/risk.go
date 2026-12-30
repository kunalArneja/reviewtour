// Package risk assigns a deterministic tier to a set of files. There is no model and no
// score: a tier is the strongest rule any file in the layer matches, and the reasons are
// listed so the reviewer can disagree with the rule rather than with a number.
package risk

import (
	"fmt"
	"regexp"

	"github.com/kunalarneja/reviewtour/internal/config"
	"github.com/kunalarneja/reviewtour/internal/model"
)

// Rules is a compiled config.
type Rules struct {
	always    []*regexp.Regexp
	protected []*regexp.Regexp
	cosmetic  []*regexp.Regexp
	generated []*regexp.Regexp
}

// Compile turns the config patterns into rules. Patterns are case-insensitive.
func Compile(cfg config.Config) (*Rules, error) {
	r := &Rules{}
	var err error
	if r.always, err = compile(cfg.AlwaysProtected); err != nil {
		return nil, err
	}
	if r.protected, err = compile(cfg.Protected); err != nil {
		return nil, err
	}
	if r.cosmetic, err = compile(cfg.Cosmetic); err != nil {
		return nil, err
	}
	if r.generated, err = compile(cfg.Generated); err != nil {
		return nil, err
	}
	return r, nil
}

func compile(pats []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(pats))
	for _, p := range pats {
		re, err := regexp.Compile("(?i)" + p)
		if err != nil {
			return nil, fmt.Errorf("pattern %q: %w", p, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// Generated says whether a path is generated or vendored and should not be read.
func (r *Rules) Generated(path string) bool {
	return any(r.generated, path)
}

// Tier returns the tier for a set of files and the reasons. A removed file is protected
// on its own: a deletion is the change most often made without being asked.
func (r *Rules) Tier(files []model.FileChange) (string, []string) {
	var reasons []string
	tier := model.RiskCosmetic
	for _, f := range files {
		switch {
		case f.Status == "removed":
			tier = model.RiskProtected
			reasons = append(reasons, f.Path+": file removed")
		case any(r.always, f.Path):
			tier = model.RiskProtected
			reasons = append(reasons, f.Path+": always protected (agent configuration or CI definition)")
		case any(r.cosmetic, f.Path):
			// prose cannot change what runs, whatever its path says
		case any(r.protected, f.Path):
			tier = model.RiskProtected
			reasons = append(reasons, f.Path+": matches a protected pattern")
		default:
			if tier == model.RiskCosmetic {
				tier = model.RiskNormal
			}
		}
	}
	if len(files) == 0 {
		return model.RiskNormal, nil
	}
	return tier, reasons
}

func any(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
