// Package improve is gnosh's work on itself (spec/DECISIONS.md item 443).
//
// Jae, 13 December 2026: "capped at 100 a day ... it should be configurable
// for gnosh but ai/ai2 uses models that can't do it right so... i dunno
// maybe you put a whitelist of models that can propose improvements as PRs,
// and you grant [that machine] ability to merge those PRs for improvement.
// make a sytem. and how often will it run? like once every four hours or so
// right?"; and, shown a first cut that sent the sessions to a hosted model:
// "wait, i want self improvement using the model, not anthropic. [the
// machine] using itself to improve itself. and it should use anthropic opus
// 5.5 max for review/audit. anthropic should NOT be seeing [its]
// transcripts, only the PR changes to gnosh, and, the PR should NOT leak
// conversation topics/prompts. nice try, spy."
//
// Every improveEvery minutes (four hours unless set), while the person is
// away, a run takes the machine's gnosh sessions since the last run and
// hands what they show of gnosh's own behaviour to the machine's own model
// (improvePropose, which must be on the allowlist improveModels and must
// have no price: a hosted model would carry the sessions off the machine),
// through gnosh -p in a work tree of gnosh's source, on its own lane of the
// model server (improveSlot), with its side requests on the same model. It
// looks for one fault of gnosh's, and writes the fix with a test that fails
// without it. gnosh itself then holds the change and the pull request's
// words to the privacy check (package privacy: the repository is public,
// and nothing of the sessions may show in it, not their words and not
// their topics), runs the tests on the machine named by improveCI, and
// opens a pull request labelled "improve".
//
// On a machine with improveMerge, a run also takes each open "improve" pull
// request: the privacy check and the tests run again on it as it would be
// merged, and improveReview, an Anthropic model at its highest effort,
// audits it. The audit runs in a gnosh of its own, with a home, a config and
// a data folder made for it alone, its own API key (improveReviewKey), and
// the read tools of the pull request's work tree: it is shown the change to
// gnosh and gnosh's public code, and nothing of the machine's sessions,
// memory, instructions or settings. The pull request is merged when all
// pass, or told what failed. Nothing is released: a release is the
// person's word, as ever. What the audits spend is counted at the list
// prices and kept per day; they stop for the day at improveBudget dollars.
//
// The proposing model writes code and nothing else: it has the file tools
// of the work tree and no shell, so the machine's keys, which push to
// GitHub and reach the person's servers, stay with gnosh's own code.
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

// authorName and authorEmail are the name on the commits of gnosh's work on
// itself.
const (
	authorName  = "gnosh"
	authorEmail = "gnosh@users.noreply.github.com"
)

// Settings are the improve options as a run reads them.
type Settings struct {
	On      bool
	Every   time.Duration
	Budget  float64 // dollars a day
	Models  []string
	Propose string // the machine's own model ref, which writes fixes
	Slot    int    // its lane of the model server; -1 for none
	Review  string // the Anthropic model id that audits them
	// ReviewKey is the file of the audits' Anthropic API key.
	ReviewKey string
	Merge     bool
	Repo      string // owner/name
	Source    string // a git checkout of gnosh
	CI        string // a declared host's name
	CIAddr    string // its destination as the hosts declare it, when it is declared
	Token     string // the GitHub token file
	Private   []string
}

// FromConfig reads the improve options of cfg, with the declared hosts for
// improveCI's address.
func FromConfig(cfg *config.Config) Settings {
	o := cfg.Options
	s := Settings{
		On:        o.Improve.V,
		Every:     time.Duration(o.ImproveEvery.V) * time.Minute,
		Budget:    float64(o.ImproveBudget.V),
		Propose:   o.ImprovePropose.V,
		Slot:      o.ImproveSlot.V,
		Review:    o.ImproveReview.V,
		ReviewKey: home(o.ImproveReviewKey.V),
		Merge:     o.ImproveMerge.V,
		Repo:      o.ImproveRepo.V,
		Source:    home(o.ImproveSource.V),
		CI:        o.ImproveCI.V,
		Token:     home(o.ImproveToken.V),
	}
	for _, m := range o.ImproveModels {
		s.Models = append(s.Models, m.V)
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
// "glm/glm-5.3-flash".
func modelID(ref string) string {
	return ref[strings.LastIndexByte(ref, '/')+1:]
}

// provider is a model ref's provider: what comes before its id, or "".
func provider(ref string) string {
	p, _, ok := strings.Cut(ref, "/")
	if !ok {
		return ""
	}
	return p
}

// Allowed reports whether the model ref may propose: it is on the
// allowlist.
func (s Settings) Allowed(ref string) bool {
	return ref != "" && slices.Contains(s.Models, modelID(ref))
}

// Problems says what keeps a run from proposing, and from merging: an
// empty list for each that can run.
func (s Settings) Problems() (propose, merge []string) {
	var both []string
	if !s.On {
		both = append(both, "improve is off")
	}
	if s.Source == "" {
		both = append(both, "improveSource names no checkout of gnosh")
	}
	if !strings.Contains(s.Repo, "/") {
		both = append(both, fmt.Sprintf("improveRepo %q is not owner/name", s.Repo))
	}
	propose = slices.Clone(both)
	switch {
	case s.Propose == "":
		propose = append(propose, "improvePropose names none of this machine's models")
	case Priced(s.Propose):
		propose = append(propose, fmt.Sprintf("improvePropose %q is a hosted model, which would carry the sessions off this machine: it is this machine's own", s.Propose))
	case !s.Allowed(s.Propose):
		propose = append(propose, fmt.Sprintf("improvePropose %q is not on improveModels %v", s.Propose, s.Models))
	}
	merge = slices.Clone(both)
	if !s.Merge {
		merge = append(merge, "improveMerge is off on this machine")
	}
	if !Priced(s.Review) {
		merge = append(merge, fmt.Sprintf("improveReview %q is no Anthropic model gnosh knows the price of, so its spending could not be capped", s.Review))
	}
	if info, err := os.Stat(s.ReviewKey); err != nil || info.IsDir() {
		merge = append(merge, fmt.Sprintf("improveReviewKey %q holds no key for the audits", s.ReviewKey))
	}
	if s.CIAddr == "" {
		merge = append(merge, fmt.Sprintf("improveCI %q is no declared host: nothing is merged untested", s.CI))
	}
	return propose, merge
}
