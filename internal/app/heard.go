package app

import (
	"context"
	"time"
)

// A message the person sends while a turn runs is handed to the model at
// the boundary between two rounds (agent.foldQueued). A command of the
// model's in the foreground holds that boundary off for as long as it
// runs: ten minutes with the longest time limit, in which the person reads
// nothing. (Jae, 8 December 2026, of a session on his local model: "i
// asked ssh studio are you working, and it seems to take forever to
// respond"; on 26 November he had asked that the session's work on its own
// not "affect my UX in terms of responsiveness".)
//
// A turn the session started on its own while the person was away stops
// for their message (awayYield); while a standing order holds, the command
// it waits on goes to the background first and runs on (awayKeepRunning).
// In any other turn the message is heard with nothing stopped: while it
// waits, a command that a call of the session's own has waited on for
// heardAfter goes to the background, as Ctrl+B sends it. The round ends
// there, the model reads the message with its next request, and it is told
// when the command ends, as of any command in the background.

// heardAfter is how long a command of the model's may keep its call
// waiting while a message of the person's waits for the turn. A short
// command ends within it, and the model has the result it asked for.
const heardAfter = 3 * time.Second

// hearSoon sees to it that the prompt with this id, sent while a turn
// runs, does not wait behind a command in the foreground. It returns at
// once; the watching ends when the prompt has gone out or was taken back.
func (l *live) hearSoon(id string) {
	if l.shell == nil || l.agent == nil || id == "" {
		return
	}
	l.background(func(ctx context.Context) {
		t := time.NewTicker(time.Second / 2)
		defer t.Stop()
		said := false
		for l.promptWaits(id) {
			if n := l.shell.BackgroundOwn(heardAfter); n > 0 && !said {
				said = true
				l.flog.logf("heard", "a message of the person's waits for the turn: what ran in the foreground goes to the background")
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
}

// promptWaits reports whether the prompt with this id still waits for its
// turn.
func (l *live) promptWaits(id string) bool {
	for _, q := range l.agent.Queued() {
		if q.ID == id {
			return true
		}
	}
	return false
}
