// Package improve is gnosh's work on itself (spec/DECISIONS.md item 443).
//
// Jae, 13 December 2026: "capped at 100 a day. is there space in studio for
// it? on the third lane or something? and it should be configurable for
// gnosh but ai/ai2 uses models that can't do it right so... i dunno maybe
// you put a whitelist of models that can propose improvements as PRs, and
// you grant studio ability to merge those PRs for improvement. make a
// sytem. and how often will it run? like once every four hours or so
// right?"
//
// Every improveEvery minutes (four hours unless set), while the person is
// away, a run takes the machine's gnosh sessions since the last run and
// hands what they show of gnosh's own behaviour to a model on the allowlist
// (improveModels), through gnosh -p in a work tree of gnosh's source: it
// looks for one fault of gnosh's, and writes the fix with a test that fails
// without it. gnosh itself then runs the tests on the machine named by
// improveCI, holds the change and the pull request's words to the privacy
// check (package privacy: the repository is public, and the sessions are
// the person's), and opens a pull request labelled "improve". On a machine
// with improveMerge, a run also takes each open "improve" pull request: a
// second allowed model, another than the one that wrote it, reviews it; the
// tests and the privacy check run again on what would be merged; and the
// pull request is merged when all pass, or left with what failed. Nothing
// is released: a release is the person's word, as ever. What it spends is
// counted at the provider's list prices and kept per day; it stops for the
// day at improveBudget dollars.
//
// The model writes code and nothing else: it has the file tools of the
// work tree and no shell, so the machine's keys, which push to GitHub and
// reach the person's servers, stay with gnosh's own code. The model that
// reviews has only the read tools.
package improve

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/config"
)

// Label marks the pull requests of gnosh's work on itself.
const Label = "improve"

// DefaultModels is the allowlist when improveModels sets none: the models
// that do this work right.
var DefaultModels = []string{"claude-opus-5-5", "claude-fable-5-2"}

// Settings are the improve options as a run reads them.
type Settings struct {
	On      bool
	Every   time.Duration
	Budget  float64 // dollars a day
	Models  []string
	Propose string // the model ref that writes fixes
	Review  string // the model ref that reviews them
	Merge   bool
	Repo    string // owner/name
	Source  string // a git checkout of gnosh
	CI      string // a declared host's name
	CIAddr  string // its destination as the hosts declare it, when it is declared
	Token   string // the token file
	Private []string
}

// FromConfig reads the improve options of cfg, with the declared hosts for
// improveCI's address.
func FromConfig(cfg *config.Config) Settings {
	o := cfg.Options
	s := Settings{
		On:      o.Improve.V,
		Every:   time.Duration(o.ImproveEvery.V) * time.Minute,
		Budget:  float64(o.ImproveBudget.V),
		Propose: o.ImprovePropose.V,
		Review:  o.ImproveReview.V,
		Merge:   o.ImproveMerge.V,
		Repo:    o.ImproveRepo.V,
		Source:  home(o.ImproveSource.V),
		CI:      o.ImproveCI.V,
		Token:   home(o.ImproveToken.V),
	}
	for _, m := range o.ImproveModels {
		s.Models = append(s.Models, m.V)
	}
	if len(s.Models) == 0 {
		s.Models = slices.Clone(DefaultModels)
	}
	for _, w := range o.ImprovePrivate {
		s.Private = append(s.Private, w.V)
	}
	if s.CI != "" {
		for _, h := range cfg.Hosts {
			if h.Name == s.CI {
				s.CIAddr = h.SSH
			}
		}
	}
	return s
}

// home puts the home directory for a leading ~.
func home(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, rest)
		}
	}
	return p
}

// modelID is a model ref's id: what follows the provider's name, as in
// "anthropic/claude-opus-5-5".
func modelID(ref string) string {
	return ref[strings.LastIndexByte(ref, '/')+1:]
}

// Allowed reports whether the model ref is on the allowlist.
func (s Settings) Allowed(ref string) bool {
	return ref != "" && slices.Contains(s.Models, modelID(ref))
}

// Problems says what keeps a run from proposing, and from merging: an
// empty list for each that can run.
func (s Settings) Problems() (propose, merge []string) {
	if !s.On {
		propose = append(propose, "improve is off")
	}
	if !s.Allowed(s.Propose) {
		propose = append(propose, fmt.Sprintf("improvePropose %q is not on improveModels %v", s.Propose, s.Models))
	}
	if s.Source == "" {
		propose = append(propose, "improveSource names no checkout of gnosh")
	}
	if !strings.Contains(s.Repo, "/") {
		propose = append(propose, fmt.Sprintf("improveRepo %q is not owner/name", s.Repo))
	}
	merge = slices.Clone(propose)
	if !s.Merge {
		merge = append(merge, "improveMerge is off on this machine")
	}
	if !s.Allowed(s.Review) {
		merge = append(merge, fmt.Sprintf("improveReview %q is not on improveModels %v", s.Review, s.Models))
	}
	if modelID(s.Review) == modelID(s.Propose) {
		merge = append(merge, "improveReview is the model that writes the fixes: a fix is reviewed by another")
	}
	if s.CIAddr == "" {
		merge = append(merge, fmt.Sprintf("improveCI %q is no declared host: nothing is merged untested", s.CI))
	}
	return propose, merge
}
