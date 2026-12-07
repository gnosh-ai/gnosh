package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
)

// This file is the restart that waits, and the restart gnosh does by
// itself (Jae, 7 December 2026, of the Studio's sessions after a newer
// gnosh was installed there: "it should be easier to restart. i'd rather
// not have to do it manually on every one, nor to kill tasks").
//
// /restart, and the model's Restart, were refused while a turn or work in
// the background ran, which a restart stops: the person was to stop the
// work, or to watch for its end and ask again, in every session. Now a
// restart that cannot happen yet is kept, and happens by itself once
// nothing is in its way: no turn, no work in the background, nothing the
// person sent that the model has not read. Nothing is stopped for it.
//
// And a session starts again by itself in a gnosh that was installed since
// it started, the same way: the person installs once, and every session
// goes over to it when it can. The program file is tried first (Starts):
// a gnosh that does not start is not gone over to.
//
// The moment is the front end's to pick (RestartEvent.Auto): it closes the
// session only when the person loses nothing by it, with nothing typed and
// not sent, no question open and no key just pressed, and asks RestartNow
// as it does.

// waitingRestart is a restart that is to happen once nothing is in its
// way.
type waitingRestart struct {
	// own says gnosh wants it for itself: a newer gnosh was installed.
	own bool
	// asked is the reason of the model's Restart call that asked for it
	// ("1" for none); "" when the model did not ask.
	asked string
}

// restartWaits is the session's restart that waits, with what guards it.
type restartWaits struct {
	mu sync.Mutex
	// want is the restart that waits; nil for none.
	want *waitingRestart
	// offered says the front end was handed the wish (RestartEvent with
	// Auto) and has not answered it with RestartNow yet.
	offered bool
	// tried is the program file that was found not to start, as programKey
	// names it, so that it is tried and said once.
	tried string
	// loopSaid says the person was told that a /loop holds the session's
	// own restart back.
	loopSaid bool
	// timer looks again while the session lives.
	timer *time.Timer
}

// restartLookEvery is how often a session that sits idle looks whether a
// newer gnosh was installed, or what its restart waits for has ended, when
// no turn ends to make it look (Options.RestartLook).
const restartLookEvery = 5 * time.Second

// restartEvery is restartLookEvery, or what the program was given.
func (l *live) restartEvery() time.Duration {
	if d := l.p.o.RestartLook; d > 0 {
		return d
	}
	return restartLookEvery
}

// restartHolds lists what a restart would stop or lose now: a turn that
// runs, work in the background, and what the person sent that the model
// has not read. A command in the background that a restart carries over
// (handover.go) is not among it.
func (l *live) restartHolds() []string {
	return l.restartHoldsWith(l.carries(true))
}

// restartHoldsWith is restartHolds for a restart that carries the
// session's background commands over, or does not (carry).
func (l *live) restartHoldsWith(carry bool) []string {
	var holds []string
	if l.agent == nil {
		return holds
	}
	st := l.agent.State()
	if st.Busy {
		holds = append(holds, "the turn that runs")
	}
	holds = append(holds, l.heldWork(carry)...)
	// What has ended in the background, and the model has not been told
	// of yet: its end comes to the model as a turn of its own, and a
	// session that closed first would lose it (a command's end), or the
	// whole of it (a sub-agent's report). (A restart that carries the
	// commands over carries the news of their ends too, held from the
	// moment the restart is set: planHandover.)
	if l.shell != nil && !carry {
		for _, t := range l.shell.Tasks() {
			if !t.Running && !t.Announced {
				holds = append(holds, t.ID+", which has ended and is still to be told of")
			}
		}
		if l.shell.Telling() {
			holds = append(holds, "the news of a command that has ended")
		}
	}
	if l.bgEnding.Load() > 0 {
		holds = append(holds, "the report of a sub-agent that has ended")
	}
	if st.Queued > 0 {
		holds = append(holds, "what you sent that the model has not read yet")
	}
	return holds
}

// waitToRestart keeps a restart that cannot happen yet. One the person or
// the model asked for stands over gnosh's own.
func (l *live) waitToRestart(w waitingRestart) {
	r := &l.restartWait
	r.mu.Lock()
	if r.want == nil || r.want.own {
		r.want = &w
	}
	r.mu.Unlock()
}

// restartWaiting reports whether a restart waits.
func (l *live) restartWaiting() bool {
	r := &l.restartWait
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.want != nil
}

// watchRestart has the session look, while it lives, whether it is to
// start again: an idle session has no turn that ends to make it look.
func (l *live) watchRestart() {
	if !l.interactive || l.p.o.Relaunch == nil {
		return
	}
	r := &l.restartWait
	var look func()
	look = func() {
		if l.closing.Load() {
			return
		}
		l.offerRestart()
		r.mu.Lock()
		if !l.closing.Load() {
			r.timer = time.AfterFunc(l.restartEvery(), look)
		}
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.timer = time.AfterFunc(l.restartEvery(), look)
	r.mu.Unlock()
}

// unwatchRestart ends watchRestart's looking, as the session closes.
func (l *live) unwatchRestart() {
	r := &l.restartWait
	r.mu.Lock()
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.mu.Unlock()
}

// programKey names a program file as it stands: another file in its place,
// or other contents, give another key.
func programKey(fi os.FileInfo) string {
	return fmt.Sprintf("%d %d", fi.ModTime().UnixNano(), fi.Size())
}

// offerRestart is called as a turn ends, and from time to time while the
// session sits idle. When a newer gnosh was installed, the session wants
// to start again in it, and the person is told once. When a restart waits
// and nothing is in its way, the front end is handed the wish, once until
// it answers; it picks the moment (RestartEvent.Auto).
func (l *live) offerRestart() {
	if !l.interactive || l.p.o.Relaunch == nil || l.agent == nil || l.closing.Load() {
		return
	}
	r := &l.restartWait
	// Whether a restart carries the background commands over is asked
	// here, before the lock: the program file may take a moment to say
	// (handsOverTo), and the front end's RestartNow must not wait on it.
	// It is asked only when a restart is wanted, or about to be.
	carry := (l.restartWaiting() || l.p.newBuild()) && l.carries(true)
	r.mu.Lock()
	if r.want == nil && l.p.newBuild() {
		// Its own: gnosh goes over to the newer one, unless a self-paced
		// /loop runs, which a restart ends and the person started.
		if l.currentLoop() != nil {
			said := r.loopSaid
			r.loopSaid = true
			r.mu.Unlock()
			if !said && l.newBuildSaid.CompareAndSwap(false, true) {
				l.notice(agent.LevelInfo, "restart", "A newer gnosh has been installed since this one started. This session has a self-paced /loop, which a restart ends, so it does not start again by itself: /restart runs the newer one.")
			}
			return
		}
		if !l.newBuildSettled() {
			r.mu.Unlock()
			return
		}
		if fi, err := os.Stat(l.p.o.Executable); err != nil || programKey(fi) == r.tried {
			// Gone again, or tried and found not to start: it is not
			// gone over to by itself.
			r.mu.Unlock()
			return
		}
		r.want = &waitingRestart{own: true}
		if l.newBuildSaid.CompareAndSwap(false, true) {
			r.mu.Unlock()
			if carried := l.carriedWork(carry); len(carried) > 0 {
				l.notice(agent.LevelInfo, "restart", "A newer gnosh has been installed since this one started: this session starts again in it by itself, once no turn runs and nothing is typed. Nothing is stopped for it."+carriedNote(carried))
			} else {
				l.notice(agent.LevelInfo, "restart", "A newer gnosh has been installed since this one started: this session starts again in it by itself, once nothing runs in it and nothing is typed. Nothing is stopped for it.")
			}
			r.mu.Lock()
		}
	}
	if r.want == nil || r.offered {
		r.mu.Unlock()
		return
	}
	if len(l.restartHoldsWith(carry)) > 0 || r.want.own && l.currentLoop() != nil {
		// It waits: for what runs to end, or, gnosh's own, for the
		// person's /loop.
		r.mu.Unlock()
		return
	}
	r.offered = true
	r.mu.Unlock()
	l.deliver(&RestartEvent{Auto: true})
}

// newBuildSettled reports whether the program file that took the place of
// the one gnosh started from has been as it is for a moment: an install
// that writes the file in place is not gone over to half written.
func (l *live) newBuildSettled() bool {
	fi, err := os.Stat(l.p.o.Executable)
	if err != nil {
		return false
	}
	settle := min(2*time.Second, l.restartEvery())
	return l.p.now().Sub(fi.ModTime()) >= settle
}

// startsWait is how long the program file's own word that it starts may
// take.
const startsWait = 10 * time.Second

// programStarts tries the program file gnosh would start again from: its
// --version must run. nil when it does.
func programStarts(program string) error {
	ctx, cancel := context.WithTimeout(context.Background(), startsWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--version")
	cmd.Stdin = nil
	out, err := cmd.CombinedOutput()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("it did not answer --version in %s", startsWait)
	case err != nil:
		return fmt.Errorf("--version: %v", err)
	case strings.TrimSpace(string(out)) == "":
		return fmt.Errorf("--version printed nothing")
	}
	return nil
}

// restartNow is Controls.RestartNow: the front end holds the wish for a
// restart and would close the session now. The restart must still stand,
// with nothing in its way, and for gnosh's own the newer program must
// start. Then the command line to start again with is set, as /restart
// sets it, and why says what the person is told.
func (l *live) restartNow() (why string, ok bool) {
	r := &l.restartWait
	r.mu.Lock()
	r.offered = false
	want := r.want
	r.mu.Unlock()
	if want == nil || l.closing.Load() || l.p.o.Relaunch == nil {
		return "", false
	}
	// (What the program file said of a handover is known by now:
	// offerRestart asked, and the front end is not kept waiting.)
	carry := l.planHandover(false)
	if len(l.restartHoldsWith(carry)) > 0 {
		l.unplanHandover(carry)
		return "", false
	}
	newer := l.p.newBuild()
	if want.own {
		if !newer {
			// The file is as it was again: there is nothing to go over to.
			l.unplanHandover(carry)
			l.dropRestart(want)
			return "", false
		}
		if l.currentLoop() != nil {
			l.unplanHandover(carry)
			return "", false
		}
		if err := l.tryProgram(); err != nil {
			l.unplanHandover(carry)
			l.dropRestart(want)
			return "", false
		}
	}
	args, err := l.goOnWith()
	if err != nil {
		l.unplanHandover(carry)
		l.dropRestart(want)
		l.notice(agent.LevelWarning, "restart", "gnosh did not start again: "+err.Error()+".")
		return "", false
	}
	carried := carriedNote(l.carriedWork(carry))
	p := l.p
	p.restartMu.Lock()
	p.restart = args
	p.handing = carry
	if want.asked != "" {
		p.restartAsking = want.asked
	}
	l.carryTreeLocked()
	p.restartMu.Unlock()
	l.dropRestart(want)
	switch {
	case want.asked != "":
		why = "gnosh starts again in this session, at the model's call"
		if want.asked != "1" {
			why += " (" + want.asked + ")"
		}
		why += ": what it waited for has ended."
	case want.own:
		why = "gnosh starts again in this session by itself, in the newer one that was installed."
	case newer:
		why = "gnosh starts again, the newer one, in this session: what /restart waited for has ended."
	default:
		why = "gnosh starts again, in this session: what /restart waited for has ended."
	}
	return why + carried + l.loopEndsNote(), true
}

// dropRestart takes the restart that waits off, when it is still w.
func (l *live) dropRestart(w *waitingRestart) {
	r := &l.restartWait
	r.mu.Lock()
	if r.want == w {
		r.want = nil
	}
	r.mu.Unlock()
}

// tryProgram tries the program file as it stands, once for each file put
// in its place: one that does not start is said once, and is not gone
// over to by itself.
func (l *live) tryProgram() error {
	fi, err := os.Stat(l.p.o.Executable)
	if err != nil {
		return err
	}
	key := programKey(fi)
	r := &l.restartWait
	r.mu.Lock()
	tried := r.tried == key
	r.mu.Unlock()
	if tried {
		return fmt.Errorf("it did not start when it was tried")
	}
	starts := l.p.o.Starts
	if starts == nil {
		starts = programStarts
	}
	if err := starts(l.p.o.Executable); err != nil {
		r.mu.Lock()
		r.tried = key
		r.mu.Unlock()
		l.notice(agent.LevelWarning, "restart", "The newer gnosh that was installed does not start ("+err.Error()+"), so this session stays in the one it runs. /restart goes over to it all the same.")
		return err
	}
	return nil
}
