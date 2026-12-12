package memjoin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is /forget <text>: take a text out of this session entirely —
// the person's prompts, the model's replies, the tool calls and their
// results included — so that no later request of this session holds it
// again, and no /new is needed to be rid of it.
//
// /mem redact takes a secret out of mem's own copies and leaves what the
// person saw as it was (erase.go). /forget is the other way round: the
// person wants the words gone from the conversation itself. Everything
// the session holds goes through the same transcript.Redact rewrite —
// the file stays append-only in shape, every entry keeps its id, parent
// and time — and the visible messages are scrubbed too, not only the
// hidden copies of mem's text.
//
// What /forget takes out, it takes out of this session alone. A text in
// another session of the project stays there; /mem redact with the same
// text reaches those.

// forgetSlash is /forget <text> [literal]: erase the text from this
// session's conversation, visible messages included. By default the
// conversation AROUND the text goes too: the turns that spoke of it, and
// the turns beside them the model judges to belong to the same thread
// (deepForget). "literal" takes the word alone, as this command first did.
func (j *join) forgetSlash(ctx context.Context, c *app.SlashContext) error {
	rest := strings.TrimSpace(c.Args)
	if rest == "" {
		c.Say("/forget <text> takes a text and the conversation around it out of this session entirely — your words, the replies, the tool calls and results included. /forget <text> literal takes the text alone. /mem redact <text> is the one for a secret in mem's own copies.")
		return nil
	}
	literal := false
	if strings.HasSuffix(strings.ToLower(rest), " literal") {
		literal = true
		rest = strings.TrimSpace(rest[:len(rest)-len("literal")])
	}
	if len(rest) < minErased {
		return fmt.Errorf("/forget takes a text of at least %d characters (a shorter one would mangle text that never held it)", minErased)
	}
	if j.s != nil && j.s.Agent != nil {
		if a := j.s.Agent(); a != nil && a.State().Busy {
			return errors.New("a turn is running. Stop it first, then forget")
		}
	}
	var told string
	if !literal {
		told = j.deepForget(ctx, rest)
	}
	e := gnovm.MemErasure{Texts: map[string]string{rest: redactedMark}}
	done := j.scrubVisible(ctx, e)
	if done.files == 0 && told == "" {
		c.Say("Nothing changed: the text is not in this session's conversation.")
		return nil
	}
	if told != "" {
		c.Say("%s", told)
		return nil
	}
	c.Say("Forgotten: the text was taken out of this session's conversation (%d entr%s rewritten). It is not in the session's file, and no later request of this session holds it.", done.files, plural(done.files, "y", "ies"))
	return nil
}

// plural is y/ies for one/many.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// scrubVisible is scrub with the visible messages scrubbed as well: the
// same walk over every session of the project, but edit scrubs what the
// person sees too, and only this session is rewritten — the others are
// left as they are, for /mem redact to reach.
func (j *join) scrubVisible(ctx context.Context, e gnovm.MemErasure) scrubbed {
	var out scrubbed
	if len(e.Texts) == 0 {
		return out
	}
	sc := &scrubber{e: e, scrubVisibleBlocks: true}
	changed, err := j.ts.Redact(sc.edit)
	var locked *transcript.LockedError
	switch {
	case errors.As(err, &locked):
		out.left = append(out.left, sc.name(j.id))
	case err == nil && changed > 0:
		out.files++
	}
	j.reload()
	return out
}
