package ui

import (
	"context"
	"errors"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
)

// This file is the pictures of the session on their way to the person's own
// screen (spec/DECISIONS.md item 448), and its files of text (item 485). Over
// ssh the session makes them ready as what is to be written to the terminal,
// for gnosh ssh on the person's machine to open: as a turn of theirs ends
// that delivered some, and for /show. The interface decides when they go,
// and writes them.

// turnShower is a session that makes the pictures a turn delivered ready to
// be sent (app's controls.ShowTurn).
type turnShower interface {
	ShowTurn(ctx context.Context, turn string, front bool) (*app.PictureShow, error)
}

// atTerminal is how long after a key the person counts as being at this
// terminal: pictures then open in front of their windows, and later behind
// them, so that nothing comes up over what they have turned to.
const atTerminal = time.Minute

// inFront reports whether pictures may open in front of the person's windows
// now: they pressed a key here lately, and no key they press next is meant
// for something here. With a prompt half typed, or a view open, the window
// that came up would take those keys.
func (s *session) inFront() bool {
	return !s.lastInput.IsZero() && s.now().Sub(s.lastInput) < atTerminal && s.ed.IsEmpty() && s.view == nil && s.agents == nil
}

// showWait bounds making a turn's pictures ready.
const showWait = time.Minute

// caused reports whether the person caused a prompt: they typed it, or a
// command of theirs sent it (a skill, /review, what a !command printed).
// Prompts of /loop, of a schedule, of something that ran in the background
// and of the session's own work are not theirs.
func caused(ev *agent.PromptEvent) bool {
	return !ev.Own && ev.Prompt.Trigger == "" && (ev.Prompt.Hidden || ev.Prompt.Typed())
}

// showTurn sends the pictures that the turn that has ended delivered, when
// it was the person's.
func (s *session) showTurn(res agent.TurnResult) {
	theirs, handed := s.theirs, s.handed
	s.theirs, s.handed = false, false
	sh, ok := s.c.(turnShower)
	if !ok || !theirs || !handed || res.Turn == "" {
		return
	}
	front := s.inFront()
	s.host.spawn(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), showWait)
		defer cancel()
		show, err := sh.ShowTurn(ctx, res.Turn, front)
		return func() {
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				s.say("The pictures took too long to make ready, so they were not sent to your machine. /show tries again.")
			case err != nil:
				s.say("Not sent to your machine: " + err.Error() + ".")
			case show != nil:
				s.sendShow(show)
			}
		}
	})
}

// sendShow writes pictures to the terminal. Those of one show go after
// those of the one before: gnosh ssh joins one at a time.
func (s *session) sendShow(show *app.PictureShow) {
	s.shows = append(s.shows, show)
	if len(s.shows) == 1 {
		s.nextShow()
	}
}

// nextShow writes the next piece of the pictures that wait, and comes back
// for the one after it once the loop has seen to the keys and the screen:
// written in one go, some megabytes on a slow line would hold both.
func (s *session) nextShow() {
	for len(s.shows) > 0 {
		show := s.shows[0]
		if len(show.Pieces) == 0 {
			s.shows = s.shows[1:]
			if show.Said != "" {
				s.say(show.Said)
			}
			continue
		}
		piece := show.Pieces[0]
		show.Pieces = show.Pieces[1:]
		if err := s.host.request(piece); err != nil {
			s.shows = nil
			s.notice(agent.LevelWarning, "Not sent to your machine: "+err.Error())
			return
		}
		s.host.spawn(func() func() { return s.nextShow })
		return
	}
}
