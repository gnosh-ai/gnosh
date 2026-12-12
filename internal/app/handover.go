package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
)

// This file carries the session's background commands over a restart
// (Jae, 7 December 2026, of a /restart that was refused because a command
// ran in the background: "it should be easier to restart. i'd rather not
// have to do it manually on every one, nor to kill tasks").
//
// A restart waited for a command in the background to end (restartwait.go),
// because the command ended with the session: its output came through a
// pipe the process held, and nothing was left to follow it. A computation
// of hours held a restart back for hours, and with it a newer gnosh that
// was installed. Now the command runs on: gnosh starts again in place of
// its own process, so the command's shell is its child still, and the
// shell tool hands the command, its output and the news of its end to the
// gnosh that starts (shelltool's handover.go). A restart then waits only
// for what cannot be carried: a turn, a sub-agent, a command in the
// sandbox. A Monitor's command is carried as well, with the lines it
// printed that the model has not been passed yet (Jae, 12 December 2026,
// of a /restart that waited for a Monitor watching for messages from other
// machines: "can't it restart immediately?").
//
// It is done only where it is known to work: the program file gnosh would
// start from is asked first (shelltool.HandoverCheckFlag), and answers by
// doing a handover, there and then, on that system. A program that says
// no, or is too old to know the question, is restarted into as before:
// once the command has ended.
//
// The order of things, in the gnosh that goes:
//
//   - What sets a restart (/restart, the Restart tool, the session's own
//     restart) asks carries, and with a yes holds the news of commands that
//     end from then on (planHandover): an end told to a session that
//     closes before the model reads it would be lost, and held news is
//     carried over instead.
//   - The session closes without stopping its commands (endShell): its
//     shell manager is kept by the program, running.
//   - With everything else closed, the program lets go of the commands and
//     writes the handover (program.handOver), names its file to the gnosh
//     it starts (HandoffEnv), and starts it.
//
// A restart that fails stops nothing either. When the other gnosh does not
// start, or starts and does not come to open the session, the commands
// have no session to follow them: the program that has them then stays
// with them until they have ended, and says so (keepCarried).
//
// And in the gnosh that starts: the handover is read as the program starts
// (newProgram), the session it is of takes it up as its shell manager is
// made (takeHandover), and once there is a model to tell, the person is
// shown what runs on, the model is told what did not come through, and the
// news that waited goes out (handoverTold).

// HandoffEnv names, for the gnosh /restart starts, the file in which the
// gnosh it takes over from handed it the session's background commands. As
// with RestartedEnv, gnosh takes it out of its environment as it starts.
const HandoffEnv = "GNOSH_HANDOVER"

// handedShell is the shell manager of a session that closed for a restart
// that carries its background commands over, with the session's id.
type handedShell struct {
	m       *shelltool.Manager
	session string
}

// handsOverWait is how long the program file's own word on a handover may
// take: it starts a command, starts itself again and sees the command end.
const handsOverWait = 30 * time.Second

// programHandsOver asks the program file whether a handover to it works
// here: nil when it does.
func programHandsOver(program string) error {
	ctx, cancel := context.WithTimeout(context.Background(), handsOverWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, shelltool.HandoverCheckFlag+"="+strconv.Itoa(shelltool.HandoffVersion))
	cmd.Stdin = nil
	out, err := cmd.CombinedOutput()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("it did not answer in %s", handsOverWait)
	case err != nil:
		said := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(said, '\n'); i >= 0 {
			said = said[i+1:]
		}
		return errors.New(firstOf(oneLine(said, 200), err.Error()))
	}
	return nil
}

// errNotSettled says the program file was written a moment ago, and may
// not be whole yet.
var errNotSettled = errors.New("the program file was put in place a moment ago")

// handsOverTo reports whether the program file gnosh would start again
// from takes a handover over: nil when it does. The file is asked once,
// and again when another is put in its place; ask says whether it may be
// asked now, which takes a moment (false: only what is known already).
func (l *live) handsOverTo(ask bool) error {
	p := l.p
	exe := p.o.Executable
	if exe == "" {
		return errors.New("the program's own file is not known")
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return err
	}
	key := exe + " " + programKey(fi)
	p.handsOverMu.Lock()
	known, found := p.handsOver[key]
	p.handsOverMu.Unlock()
	if found {
		return known
	}
	if !ask {
		return errors.New("the program file has not been asked yet")
	}
	if p.newBuild() && !l.newBuildSettled() {
		// (An install that writes the file in place: not asked half
		// written, and not remembered.)
		return errNotSettled
	}
	check := p.o.HandsOver
	if check == nil {
		check = programHandsOver
	}
	err = check(exe)
	p.handsOverMu.Lock()
	if p.handsOver == nil {
		p.handsOver = map[string]error{}
	}
	p.handsOver[key] = err
	p.handsOverMu.Unlock()
	if err != nil {
		l.flog.logf("restart", "a restart does not carry background commands over: %s says no to a handover (%v)", exe, err)
	}
	return err
}

// carries reports whether a restart now would carry the session's
// background commands over instead of waiting for them: gnosh can start
// itself again here, the commands run outside a sandbox (whose proxy and
// folders are the session's), there is something to carry, and the program
// file says a handover to it works. ask is handsOverTo's.
func (l *live) carries(ask bool) bool {
	if l.shell == nil || !l.interactive || l.p.o.Relaunch == nil || l.sandboxed {
		return false
	}
	if !l.shell.Carries() {
		return false
	}
	return l.handsOverTo(ask) == nil
}

// taskWords names a background command in a message: its id and what it
// is.
func taskWords(t shelltool.Task) string {
	return t.ID + " (" + oneLine(firstOf(t.Description, firstLine(t.Command)), 80) + ")"
}

// heldWork lists the work in the background that a restart waits for:
// what runningWork lists, without the commands a restart carries over
// (carry says it does).
func (l *live) heldWork(carry bool) []string {
	var held []string
	if l.shell != nil {
		for _, t := range l.shell.Tasks() {
			if t.Running && !(carry && t.HandsOver) {
				held = append(held, taskWords(t))
			}
		}
	}
	for _, b := range l.backgroundAgents() {
		held = append(held, b.id+" ("+oneLine(b.desc, 80)+")")
	}
	return held
}

// carriedWork lists the commands that run in the background and that a
// restart carries over.
func (l *live) carriedWork(carry bool) []string {
	var carried []string
	if l.shell != nil && carry {
		for _, t := range l.shell.Tasks() {
			if t.Running && t.HandsOver {
				carried = append(carried, taskWords(t))
			}
		}
	}
	return carried
}

// carriedNote is the sentence that names what a restart carries over, with
// a space before it, or "".
func carriedNote(carried []string) string {
	if len(carried) == 0 {
		return ""
	}
	return " In the background " + strings.Join(carried, ", ") + " " + map[bool]string{true: "runs", false: "run"}[len(carried) == 1] + " on through it."
}

// planHandover is called by what is about to set a restart. It reports
// whether the restart carries the session's background commands over, and
// with a yes holds the news of commands that end from here on, to be
// carried too: the caller looks at what holds the restart back after it,
// and calls unplanHandover when the restart does not come about.
func (l *live) planHandover(ask bool) bool {
	carry := l.carries(ask)
	if carry {
		l.shell.HoldNews()
	}
	return carry
}

// unplanHandover takes planHandover back.
func (l *live) unplanHandover(carry bool) {
	if carry && l.shell != nil {
		l.shell.ReleaseNews()
	}
}

// endShell is closeShell for the session's end. When the session closes for
// a restart that carries its background commands over, nothing is stopped:
// the shell manager goes to the program, running, to be handed over as the
// program starts again. And a session that took such commands over and did
// not come to open stops none either: the program stays with them
// (keepCarried).
func (l *live) endShell() {
	if l.shell == nil {
		return
	}
	p := l.p
	p.restartMu.Lock()
	if p.handing && p.restart != nil && p.handed == nil {
		p.handed = &handedShell{m: l.shell, session: l.sessionID()}
	}
	if l.handoverTaken && !l.handoverDone && p.orphans == nil {
		p.orphans = l.shell
	}
	kept := p.handed != nil && p.handed.m == l.shell || p.orphans == l.shell
	p.restartMu.Unlock()
	if kept {
		return
	}
	l.closeShell()
}

// handOver makes the handover of the session that closed, as the program is
// about to start again: its file's path, for HandoffEnv, and the handover.
// Both are zero when nothing is carried.
func (p *program) handOver() (*shelltool.Handoff, string) {
	p.restartMu.Lock()
	hd := p.handed
	p.handed = nil
	p.restartMu.Unlock()
	if hd == nil {
		return nil, ""
	}
	h, err := hd.m.HandOver(hd.session)
	if err == nil {
		var path string
		if path, err = h.Commit(); err == nil {
			return h, path
		}
	}
	p.warnf("the commands that ran in the background could not be carried over the restart (%v): they are stopped.", err)
	if err := hd.m.Close(); err != nil {
		p.warnf("not everything the session's commands started could be stopped: %v", err)
	}
	return nil, ""
}

// takeBack is called when the gnosh that was to take the handover at file
// over did not start: this one takes it up again, and stays with the
// commands until they have ended. It does nothing when the handover was
// taken (its file is gone).
func (p *program) takeBack(file string) {
	h, err := shelltool.ReadHandoff(file)
	if err != nil {
		return
	}
	p.keepHandoff(h)
}

// keepHandoff takes a handover up with no session to follow it, and stays
// with its commands until they have ended.
func (p *program) keepHandoff(h *shelltool.Handoff) {
	m := shelltool.New(shelltool.Options{})
	for _, line := range m.Adopt(h) {
		p.warnf("%s.", line)
	}
	p.keepCarried(m)
}

// dropHandover sees, as the program ends, to the background commands that
// no session follows any more. Those of a session that closed for a
// restart, when the program then ends without starting again (a signal
// came, or the front end failed), are stopped as any session's are at its
// end. Those a gnosh handed to this one that no session took up, and those
// of a session that took them up and did not come to open, are a restart
// that failed: none is stopped for it, and the program stays until they
// have ended (keepCarried).
func (p *program) dropHandover() {
	p.restartMu.Lock()
	hd, h, orphans := p.handed, p.handoff, p.orphans
	p.handed, p.handoff, p.orphans = nil, nil, nil
	p.restartMu.Unlock()
	if hd != nil {
		if err := hd.m.Close(); err != nil {
			p.warnf("not everything the session's commands started could be stopped: %v", err)
		}
	}
	if h != nil {
		p.keepHandoff(h)
	}
	if orphans != nil {
		p.keepCarried(orphans)
	}
}

// keepLook is how often keepCarried looks whether the commands have ended.
const keepLook = 100 * time.Millisecond

// keepCarried stays with background commands whose session is gone, when
// the gnosh that was to follow them did not come about: a restart that
// failed must not cost a command that ran for hours. Nothing is stopped.
// The program says which commands still run and where their output goes,
// waits until they have ended, and closes the manager, which stops what
// they left behind as a session's end does; their output files stay,
// since nobody has read how they ended. A signal stops them at once, as it
// stops a session's commands.
func (p *program) keepCarried(m *shelltool.Manager) {
	running := func() (names, files []string) {
		for _, t := range m.Tasks() {
			if t.Running {
				names = append(names, taskWords(t))
				files = append(files, t.OutputFile)
			}
		}
		return names, files
	}
	closeIt := func() {
		if err := m.CloseKeepingOutput(); err != nil {
			p.warnf("not everything the session's commands started could be stopped: %v", err)
		}
	}
	names, files := running()
	if len(names) == 0 {
		closeIt()
		return
	}
	p.errf("in the background %s still %s, and nothing is stopped: gnosh stays here until that has ended (a signal, Ctrl+C, stops it). The output goes on into %s, and stays there.",
		strings.Join(names, ", "), map[bool]string{true: "runs", false: "run"}[len(names) == 1], strings.Join(files, ", "))
	p.setLastStop(closeIt)
	tick := time.NewTicker(keepLook)
	defer tick.Stop()
	for {
		select {
		case <-p.o.Signals:
			closeIt()
			return
		case <-tick.C:
			if names, _ := running(); len(names) == 0 {
				closeIt()
				return
			}
		}
	}
}

// takeHandover takes up, as the session's shell manager is made, the
// background commands the gnosh this one took over from handed on, when
// this is the session they are of. The news of their ends waits until
// handoverTold.
func (l *live) takeHandover() {
	p := l.p
	p.restartMu.Lock()
	h, err := p.handoff, p.handoffErr
	p.handoff, p.handoffErr = nil, nil
	p.restartMu.Unlock()
	switch {
	case err != nil:
		l.handoverLost = append(l.handoverLost, "what ran in the background could not be taken up, and what became of it is not known ("+err.Error()+")")
		return
	case h == nil:
		return
	case h.Tag != l.sessionID():
		// Another session's: nobody is left to follow them.
		h.Abandon()
		return
	}
	l.shell.HoldNews()
	l.handoverLost = l.shell.Adopt(h)
	l.handoverTaken = true
}

// handoverTold is called once the session that took background commands
// over has a model to tell: the person is shown what runs on, the model
// (and the person) what did not come through, and the news of ends that
// waited goes out.
func (l *live) handoverTold() {
	l.handoverDone = true
	if !l.handoverTaken && len(l.handoverLost) == 0 {
		return
	}
	l.noteBackground()
	if runs := l.carriedWork(true); len(runs) > 0 {
		l.notice(agent.LevelInfo, "restart", "Through the restart "+strings.Join(runs, ", ")+" went on running in the background.")
	}
	if len(l.handoverLost) > 0 {
		text := "Not everything in the background came through the restart: " + strings.Join(l.handoverLost, "; ") + "."
		_ = l.agent.Tell(agent.Note{Source: "restart", Text: prompt.Wrap(text), Notice: text, Wake: true})
	}
	if l.handoverTaken {
		l.shell.ReleaseNews()
	}
	l.handoverLost = nil
}
