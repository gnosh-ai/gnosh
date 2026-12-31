package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
)

// This file is the change of a prompt in place (Jae, 30 December 2026:
// "when i type up to modify the last prompt being worked on, it doesn't
// edit the prompt in place, a new prompt gets queued. also shouldn't it
// like do some optimization where if it hadn't yet read my whole prompt,
// and i only edit the last bit of my prompt, it doesn't need to lose any
// time?").
//
// Up in an empty box, while a turn works on a prompt the person typed and
// nothing of theirs waits, takes that prompt back into the box. The turn
// goes on meanwhile, so a prompt left as it is, or a box emptied, loses
// nothing. Enter with the prompt changed puts it in place of the old one:
// the turn stops, the conversation goes back to before the old prompt, as
// Esc Esc takes it back (the conversation only: the files stay as they
// are), and the changed one goes out. The model reads it as though it had
// been typed so in the first place. A turn that ended meanwhile is taken
// back too, answer and all; once another turn has begun after it, the box's
// text is a new prompt again, and so is an entry of the history sent from
// the box.
//
// Until the change has gone out it counts as a turn: prompts sent meanwhile
// are held, and go out after it, and commands wait for its turn; /clear,
// or another session behind the controls, puts it back into the box. A
// turn that begins meanwhile is stopped. Whatever came into the
// conversation after the old prompt goes back with it, as Esc Esc takes it
// back: gnosh's own news among it (a command in the background that ended,
// a message from another machine) is not told again.
//
// Nor is the reading a model server on the person's own machine had done
// lost: the changed prompt's request names the slot the stopped one was in
// (the app's slotname.go carries that through the rewind), and the server
// goes on from what it had read, reading anew only from where the change
// begins (on a model whose layers look back over a window, from its save
// point at or before that). A change made while the server still read the
// conversation before the prompt costs none of that reading.
//
// What holds a rewind back, such as a command running in the background
// that opening the session again would stop, does not hold the change
// back: it goes out after the old prompt, as a new one, and a line says
// why the old one stays.

// editInPlace takes the person's prompt that the turn works on back into
// the box, to be changed in place.
func (s *session) editInPlace() {
	s.inPlace = s.working
	s.restore(s.working.draft)
}

// replace puts d in place of in, the prompt Up took back: the turn that
// runs stops, and once the session is idle replaceNow does the rest.
// Unchanged, the prompt goes on as it was.
func (s *session) replace(in *gonePrompt, d editor.Draft) {
	if d.Text == in.draft.Text && slices.Equal(d.Pastes, in.draft.Pastes) && len(s.attach) == 0 {
		s.flash("Unchanged: your prompt goes on as it was.")
		return
	}
	s.replacing = &replacement{of: in.id, draftOut: draftOut{d, append(slices.Clip(in.attach), s.attach...)}}
	s.attach = nil
	s.tellTakeBack()
	if s.busy {
		s.stopping = true
		s.c.Interrupt()
		s.dirty = true
		return
	}
	s.nextCommand()
}

// replaceNow takes the conversation back to before the prompt replacing
// replaces, away from the loop, and then sends what goes in its place. A
// turn that begins meanwhile is stopped (handle, TurnStartEvent), and a
// rewind it held back is tried again once the session is idle.
func (s *session) replaceNow() {
	r := s.replacing
	rw, ok := s.c.(rewinder)
	if !ok {
		s.replacing = nil
		s.replaced(r, 0, errors.New("going back to an earlier prompt is not joined to this build yet"))
		return
	}
	// (Commands typed meanwhile wait for it, as for a command.)
	s.cmdRun, r.going = "/rewind", true
	s.host.spawn(func() func() {
		files, err := 0, errors.New("it is not in this conversation any more")
		for _, p := range rw.RewindPoints() {
			if p.Prompt == r.of {
				files = len(p.Files)
				_, err = rw.Rewind(context.Background(), p.ID)
				break
			}
		}
		return func() {
			s.cmdRun, r.going = "", false
			switch {
			case s.replacing != r:
				// Let go meanwhile (/clear): it is back in the box.
				if err == nil {
					s.anew()
					s.catchUp()
				}
			case err != nil && r.retry:
				r.retry = false
			case err != nil:
				s.replacing = nil
				s.replaced(r, files, err)
			default:
				s.replacing = nil
				s.anew()
				s.catchUp()
				s.replaced(r, files, nil)
			}
			s.nextCommand()
		}
	})
}

// replaced sends what goes in place of the person's prompt, and then what
// they sent while it waited, after a line that says what became of the old
// one: taken out of the conversation, with files files changed since it
// went out, or kept in it for the reason err gives. When the change cannot
// be sent, nothing goes, and the change and what waited behind it are back
// in the box.
func (s *session) replaced(r *replacement, files int, err error) {
	switch {
	case err != nil:
		s.notice(agent.LevelWarning, "Your prompt could not be taken out of the conversation, so your change goes after it: "+err.Error())
	case files > 0:
		s.say(fmt.Sprintf("Your prompt is changed in place: the model starts over from the one below.\nThe files stay as they are now: %s changed since that prompt.", count(files, "file", "files")))
	default:
		s.say("Your prompt is changed in place: the model starts over from the one below.")
	}
	// (What the box holds now keeps what goes with it.)
	typing := s.attach
	s.attach = r.attach
	if serr := s.submit(r.draft); serr != nil {
		s.attach = typing
		s.putBack(append([]draftOut{r.draftOut}, r.after...))
		s.notice(agent.LevelWarning, "Your changed prompt was not sent: "+serr.Error()+"\nIt is back in the prompt box, with what you sent after it.")
		return
	}
	// The session works on it now, as its own events will say: what is
	// typed next waits for its turn.
	s.goBusy()
	for _, p := range r.after {
		s.attach = p.attach
		s.send(p.draft)
	}
	s.attach = typing
}

// replacementBack lets a prompt changed in place that has not gone out go,
// and puts it back into the box with what was sent behind it: /clear leaves
// the session it was for, or another session stands behind the controls.
func (s *session) replacementBack() {
	r := s.replacing
	if r == nil {
		return
	}
	s.replacing = nil
	s.putBack(append([]draftOut{r.draftOut}, r.after...))
}

// putBack puts prompts that were to go out back into the box as one, with
// what goes with them, in front of what has been typed since.
func (s *session) putBack(drafts []draftOut) {
	var d editor.Draft
	for _, p := range drafts {
		appendDraft(&d, p.draft.Text, p.draft.Pastes)
		s.attach = append(s.attach, p.attach...)
	}
	s.restore(d)
	s.tellTakeBack()
}
