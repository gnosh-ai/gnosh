package memjoin

import (
	"net/url"

	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// mem's search reads the mem of the person's other projects besides this
// project's (gnovm's memreach.go, decisions 496 and 511), and what was said in
// past chats (chats.go, decision 515), unless the option memReads is "none".
// What is found there was not written for this project, and may be private in a
// way the project is not: a session shows it only to models of the person's own
// machine or network, unless the option is "hosted". The harness holds it back
// from a hosted model the conversation comes to later (app's private.go).

// apart reports whether the option keeps the project's mem and those of the
// others apart.
func apart(cfg *config.Config) bool { return cfg != nil && cfg.Options.MemReads.V == "none" }

// lasting reports whether what the option says is so for the next session in
// this one's folder too: no settings file was left out (--setting-sources),
// and the word is not of this run alone (--settings).
func (j *join) lasting() bool {
	return j.s.Invocation.SettingSources == nil && j.s.Config != nil && j.s.Config.Options.MemReads.Origin.Layer < config.LayerEnv
}

// heldBack reports whether the session's models may not be shown what is
// found elsewhere: one of them, at this moment, is hosted, and the option
// does not say so.
func (j *join) heldBack() bool {
	return (j.s.Config == nil || !j.s.Config.Options.ReadsHosted()) && (j.s.Hosted == nil || j.s.Hosted() != "")
}

// wide reports whether mem's search is to look elsewhere for the session.
func (j *join) wide() bool { return !apart(j.s.Config) && !j.heldBack() }

// events is the session's conversation laid out (layout) for the side
// questions gnosh asks a model about it: what mem's search found elsewhere
// held back as the options say (heldBack), and what the person's own
// computer showed held back from a hosted model whatever they say, as the
// session's own requests hold it back.
func (j *join) events() []event {
	events := layout(j.ts.Entries(), j.id)
	held, hosted := j.heldBack(), j.s.Hosted == nil || j.s.Hosted() != ""
	for i := range events {
		switch e := &events[i]; {
		case e.private && held:
			e.text, e.pictures = prompt.PrivateWithheld, 0
		case e.driven && hosted:
			e.text, e.pictures = prompt.DrivenWithheld, 0
		}
	}
	return events
}

// embedReads reports whether the embedding server may be sent what is
// elsewhere, whole rows of it: it is on the person's own machine or network
// and from their own settings, or the option is "hosted".
func embedReads(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	at := cfg.Options.MemEmbeddingsURL
	u, err := url.Parse(at.V)
	return err == nil && at.Origin.Layer != config.LayerProject &&
		(config.IsLocal(u.Hostname()) || cfg.Options.ReadsHosted())
}
