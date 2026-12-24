package memjoin

import (
	"net/url"

	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// The option memReads has mem's search read folders of the person's notes,
// and their other projects' mem, besides this project's (gnovm's
// memreach.go, decision 496). What is found there was not written for this
// project, and may be private in a way the project is not: a session shows
// it only to models of the person's own machine or network, unless the
// option says "hosted". The harness holds it back from a hosted model the
// conversation comes to later (app's private.go).

// reads is what the option names, for mem.
func reads(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	var out []string
	for _, it := range cfg.Options.MemReads {
		out = append(out, it.V)
	}
	return out
}

// heldBack reports whether the session's models may not be shown what is
// found elsewhere: one of them, at this moment, is hosted, and the option
// does not say so.
func (j *join) heldBack() bool {
	return (j.s.Config == nil || !j.s.Config.Options.ReadsHosted()) && (j.s.Hosted == nil || j.s.Hosted() != "")
}

// wide reports whether mem's search is to look elsewhere for the session.
func (j *join) wide() bool {
	return len(reads(j.s.Config)) > 0 && !j.heldBack()
}

// events is the session's conversation laid out (layout) for the side
// questions gnosh asks a model about it.
func (j *join) events() []event {
	events := layout(j.ts.Entries(), j.id)
	if j.heldBack() {
		for i := range events {
			if e := &events[i]; e.private {
				e.text, e.pictures = prompt.PrivateWithheld, 0
			}
		}
	}
	return events
}

// embedReads reports whether the embedding server may be sent what is
// elsewhere, whole paragraphs of it: it is on the person's own machine or
// network and from their own settings, or the option says "hosted".
func embedReads(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	at := cfg.Options.MemEmbeddingsURL
	u, err := url.Parse(at.V)
	return err == nil && at.Origin.Layer != config.LayerProject &&
		(config.IsLocal(u.Hostname()) || cfg.Options.ReadsHosted())
}
