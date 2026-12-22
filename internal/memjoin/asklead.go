package memjoin

import (
	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the asked frame (spec/DECISIONS.md item 486, frames.md
// section 4.1 step 6): a todo gnosh filed for the person's message (an ask,
// item 435), entered for that message, begins at the message. A model told
// to do what was asked first (item 474) often looks first and enters the
// todo after: "read, and then gnovm_run mem.Frame("asked-…").Push() … and
// then pop. doesn't that defeat the point of the frame if it reads before
// frame?" It did: what it read stayed, and the frame held nothing to take
// out. So while nothing but looks has come after the message, the push of
// its todo names the message (transcript.AskedPushEntry), and the pop takes
// out everything since.
//
// Only a message that began a turn of its own: one that joined a running
// turn comes while the model is at work for the todo it stands in, whose
// next replies may be that work. And only looks: a call that changed
// something or moved the shell, or one the gate does not know to read only,
// may be the work of that todo, which must not leave with the ask. Nor may
// a line told once (a command's end, a message from another session), a
// summary, another frame entered or left, or a prompt the person did not
// type.

// askLead is the person's latest message while what came after it may
// still be the work of its todo's frame.
type askLead struct {
	// filed is the todo each message going out was filed as (fileAsk), by
	// the prompt's id, until the message's entry is stored. A message that
	// joined a running turn is not in it.
	filed map[string]string
	// prompt is the UUID of the message's entry, id the prompt's own id,
	// and ask the todo it was filed as: all empty once something came after
	// it that is no look.
	prompt, id, ask string
}

// mostFiled bounds filed: prompts filed and never stored are let go.
const mostFiled = 16

// fileLead notes the todo a message going out was filed as, for its frame
// to begin at the message when it is stored.
func (j *join) fileLead(info agent.LineInfo, filed string) {
	if filed == "" || info.Folded || info.ID == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lead.filed == nil || len(j.lead.filed) >= mostFiled {
		j.lead.filed = map[string]string{}
	}
	j.lead.filed[info.ID] = filed
}

// leadStored follows the person's latest message as the loop stores what
// comes after it. gate is what the permission gate found of a result's
// call, when known.
func (j *join) leadStored(e agent.Entry, written []transcript.Entry, gate app.Looked, known bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	l := &j.lead
	end := func() { l.prompt, l.id, l.ask = "", "", "" }
	switch e.Kind {
	case agent.EntryPrompt:
		ask := l.filed[e.ID]
		delete(l.filed, e.ID)
		end()
		if e.Typed() && ask != "" && len(written) > 0 {
			l.prompt, l.id, l.ask = written[0].UUID, e.ID, ask
		}
	case agent.EntryNote:
		// The message's own lines (the mem line, the frame line, what was
		// recalled) go with it; mem's reminders before a request may go
		// with the frame; any other line was told once.
		if e.Prompt != l.id && e.Source != srcReminder && e.Source != srcLargeStep {
			end()
		}
	case agent.EntryResult:
		if !known || !gate.Only || e.Result.Cwd != "" {
			end()
		}
	case agent.EntrySummary:
		end()
	}
}

// askedBy returns the UUID of the message whose todo id is, when its frame
// would begin at that message: nothing but looks came after it. It is ""
// for every other frame.
func (j *join) askedBy(id string) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if l := j.lead; l.prompt != "" && l.ask != "" && l.ask == id {
		return l.prompt
	}
	return ""
}

// endLead lets the latest message go: a frame was entered or left.
func (j *join) endLead() {
	j.mu.Lock()
	j.lead.prompt, j.lead.id, j.lead.ask = "", "", ""
	j.mu.Unlock()
}
