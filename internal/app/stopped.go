package app

import (
	"context"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// What the model is told of a reply that was stopped (spec/DECISIONS.md
// item 476).
//
// A reply the person stops (Esc, or a prompt taken back) is kept as far as
// it came. Until now the model was told nothing of the stop, and it was
// sent nothing of a thought that was cut off: a reply that held only that
// thought is kept out of its view, and a provider is sent a thought whole,
// with the signature that ends it, or not at all. So when the person asked
// about what it had been thinking, or told it to go on, it did not know
// what they meant (Jae, 21 December 2026: "it seems to not know what i'm
// talking about when i refer to its previous interrupted thought").
//
// Now the prompt that goes out after the stop carries gnosh's notice of it,
// ahead of the prompt's own words, and after the notice what the model had
// thought of the reply, its start and its end when it is long
// (prompt.Set.Stopped). The notice says who stopped it: the person, or
// gnosh, when the session was closed while the turn ran (the turn's record
// says agent.SessionClosed). With a prompt the person typed it says to go
// by their words; with one gnosh sends for itself (a background command
// that ended, the person away) it says they have not asked to go on. It is
// worked out from the session's file as the prompt goes out, so a stop is
// told after a restart too.

// stoppedLines is a PromptLines moment: when the last reply of the
// conversation is one that was stopped, and no prompt has gone out since,
// the prompt that goes out now carries the notice, once.
func (l *live) stoppedLines(ctx context.Context, info agent.LineInfo) ([]agent.Part, error) {
	if l.ts == nil || l.texts == nil {
		return nil, nil
	}
	st, uuid, ok := stoppedReply(l.ts.Entries())
	if !ok {
		return nil, nil
	}
	l.stopMu.Lock()
	told := l.stopTold == uuid
	l.stopTold = uuid
	l.stopMu.Unlock()
	if told {
		return nil, nil
	}
	st.Typed = info.Prompt.Typed()
	return []agent.Part{{Source: StoppedSource, Text: l.texts.Stopped(st), Before: true}}, nil
}

// StoppedSource names the notice of a stop among what goes with a prompt.
// It goes ahead of the prompt, with the prompt's turn: a front end that
// reads turns from the conversation (the answers view) passes over it.
const StoppedSource = "stopped"

// stoppedReply looks back from the end of a session file's entries for the
// last reply or prompt. ok says it is a reply that was stopped, with no
// prompt after it; uuid is its entry, and st says who stopped it and what
// it had thought. A rewind met on the way back ends the look: what it cut
// is not the conversation's.
func stoppedReply(entries []transcript.Entry) (st prompt.Stop, uuid string, ok bool) {
	st.By = prompt.UserStopped
	for i := len(entries) - 1; i >= 0; i-- {
		e := &entries[i]
		f, ours := loopOf(e)
		switch {
		case e.Type == transcript.TypeRewind:
			return st, "", false
		case e.Type == transcript.TypeTurn && ours:
			// The turn's own record of how it ended, written after its
			// reply: the session closed under it is no stop of the
			// person's.
			if f.Reason == agent.EndInterrupted || f.Text == agent.SessionClosed {
				st.By = prompt.GnoshStopped
			}
		case e.Type == transcript.TypeAssistant:
			if e.Stop != core.StopCancelled {
				return st, "", false
			}
			blocks := e.Message.Blocks
			if ours && f.Silent && len(blocks) == 0 {
				// Kept out of the model's view: the blocks are gnosh's
				// record alone (encode, in log.go).
				blocks = f.Blocks
			}
			st.Thought = thinkingOf(blocks)
			return st, e.UUID, true
		case ours && f.Kind == agent.EntryPrompt:
			return st, "", false
		}
	}
	return st, "", false
}

// thinkingOf is the reasoning among blocks (thoughtsOf), its parts a blank
// line apart.
func thinkingOf(blocks []core.Block) string {
	var parts []string
	for _, b := range thoughtsOf(blocks) {
		parts = append(parts, strings.TrimSpace(b.Text))
	}
	return strings.Join(parts, "\n\n")
}
