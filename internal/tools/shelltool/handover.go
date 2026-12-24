package shelltool

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"
)

// This file is the handover: how the commands a session runs in the
// background run on when gnosh starts again in the session (Jae, 7
// December 2026, of a /restart that was refused because a command ran in
// the background: "it should be easier to restart. i'd rather not have to
// do it manually on every one, nor to kill tasks").
//
// gnosh starts again in place of its own process (the app's Relaunch is an
// exec), so the process id stays, and with it everything the kernel keeps
// by process: the commands' shells are still its children, and a file
// descriptor that is not closed on exec is still open. That is all a
// handover needs. The manager that is about to go lets go of its
// background commands without stopping them (HandOver), writes down what
// it knows of them and opens its ends of their output pipes for the
// program that comes (Commit); the manager of the gnosh that starts reads
// that (ReadHandoff) and goes on where the other stopped (Adopt): it reads
// the same pipes into the same output files, waits for the same shells,
// and tells of their ends. A command never notices: nothing is sent to it,
// and what it prints meanwhile waits in its pipe.
//
// What cannot be handed over is said by Task.HandsOver, so that the caller
// can wait for it instead: a command in the sandbox, which the session's
// own proxy and folders serve.
//
// A Monitor's command is handed over as any other (Jae, 12 December 2026,
// of a /restart that waited for a Monitor watching for messages: "can't
// it restart immediately?"). Its lines are what the watcher passes on to
// the session: while the news is held (HoldNews, from the moment a restart
// is set) the watcher passes nothing on and keeps them, with what comes
// after, and the handover carries what it kept (handJob.Mon) to the
// watcher of the gnosh that takes over, which passes them on once that
// session's news is let go. The time the call gave the command runs on.
//
// The file is the handover: whoever removes it has what it names. The gnosh
// that takes over removes it as it reads it; the one that wrote it, when
// its start of the other fails, removes it and stops what it named
// (Abandon), as a session's end stops them. So nothing is taken twice, and
// nothing is left running that no gnosh follows.

// HandoffVersion is the form of the handover's file that this gnosh
// writes. A gnosh asked with HandoverCheckFlag says whether it takes over
// that form. Form 2 carries a Monitor's command that runs (handJob.Mon);
// form 1 had none, and a gnosh of form 2 takes it over as it is
// (readsForm), so a gnosh of form 1 still hands over to this one.
const HandoffVersion = 2

// readsForm reports whether this gnosh takes over a handover of form v:
// each form holds the ones before it.
func readsForm(v int) bool { return v >= 1 && v <= HandoffVersion }

// Handoff is what one manager hands to the next.
type Handoff struct {
	Version int `json:"version"`
	// Pid is the process that wrote it: the process that reads it is the
	// same one, become another program, and no other may.
	Pid int `json:"pid"`
	// Tag is the caller's word for whose commands these are (a session's
	// id), for the caller to check.
	Tag string `json:"tag,omitempty"`

	Mark     string         `json:"mark"`
	Dir      string         `json:"dir,omitempty"`
	Seq      int            `json:"seq"`
	BgSeq    int            `json:"bgSeq"`
	Order    []string       `json:"order,omitempty"`
	Ended    []string       `json:"ended,omitempty"`
	Jobs     []handJob      `json:"jobs,omitempty"`
	Detached []handSession  `json:"detached,omitempty"`
	Kept     []handKept     `json:"kept,omitempty"`
	CapRuns  map[string]int `json:"capRuns,omitempty"`
	// Lost says what could not be handed over and was stopped, a line for
	// each, for the model and the person.
	Lost []string `json:"lost,omitempty"`
	// Stops is the memory guard's news that was not told yet.
	Stops []GuardStop `json:"stops,omitempty"`

	m    *Manager // the manager that hands over; nil in the one that reads
	jobs []*job   // the commands of Jobs, in that order, in that manager
	open []bool   // which of them have their pipe open still
	path string   // the file it was written to; "" until Commit, and in the reader
	once sync.Once
}

// handJob is one command in a handover: one that runs in the background,
// one that has ended and is still listed, or one that has ended and left a
// process holding its output.
type handJob struct {
	ID          string    `json:"id,omitempty"`
	Command     string    `json:"command"`
	Description string    `json:"description,omitempty"`
	Owner       string    `json:"owner,omitempty"`
	Dir         string    `json:"dir,omitempty"`
	Started     time.Time `json:"started"`
	Pid         int       `json:"pid"`
	// Start is when the shell began, as the system counts it (procInfo), or
	// 0 when it was not found.
	Start uint64 `json:"start,omitempty"`
	// Fd is the reading end of the command's output pipe, as the process
	// that reads the file finds it open; -1 when the output has ended.
	Fd        int           `json:"fd"`
	Out       handOutput    `json:"out"`
	CwdFile   string        `json:"cwdFile,omitempty"`
	CmdFile   string        `json:"cmdFile,omitempty"`
	Offset    int64         `json:"offset,omitempty"`
	Announced bool          `json:"announced,omitempty"`
	Watched   bool          `json:"watched,omitempty"`
	Mon       *handWatch    `json:"mon,omitempty"` // what a Monitor's watcher had not passed on yet (form 2)
	LetGo     bool          `json:"letGo,omitempty"`
	Limit     time.Duration `json:"limit,omitempty"`
	Until     time.Time     `json:"until,omitzero"`
	// Exited is how the shell of a command that had not ended yet exited,
	// when the writer saw that before it went.
	Exited *handExit `json:"exited,omitempty"`
	// End is how the command ended; nil while it runs.
	End *handEnding `json:"end,omitempty"`
	// Lingering says the command is on the books of those whose output a
	// process they left still holds, with Left as those processes.
	Lingering bool       `json:"lingering,omitempty"`
	Left      []handProc `json:"left,omitempty"`
}

// handExit is a shell's exit status, or why it could not be read.
type handExit struct {
	Known bool   `json:"known"`
	Code  int    `json:"code"`
	Sig   int    `json:"sig,omitempty"`
	Err   string `json:"err,omitempty"`
}

// handOutput is a command's output as it stood: its file, and what is held
// of it in memory.
type handOutput struct {
	Path    string `json:"path"`
	Max     int64  `json:"max"`
	Where   string `json:"where,omitempty"`
	Spooled int64  `json:"spooled"`
	Err     string `json:"err,omitempty"`
	Keep    int    `json:"keep"`
	Head    []byte `json:"head,omitempty"`
	Ring    []byte `json:"ring,omitempty"`
	Next    int    `json:"next,omitempty"`
	Full    bool   `json:"full,omitempty"`
	Total   int64  `json:"total"`
	Lines   int64  `json:"lines,omitempty"`
}

// handEnding is an ending.
type handEnding struct {
	Reason      string        `json:"reason"`
	At          time.Time     `json:"at"`
	Limit       time.Duration `json:"limit,omitempty"`
	Reaped      bool          `json:"reaped,omitempty"`
	Code        int           `json:"code"`
	Sig         int           `json:"sig,omitempty"`
	WaitErr     string        `json:"waitErr,omitempty"`
	Alive       []handProc    `json:"alive,omitempty"`
	Held        bool          `json:"held,omitempty"`
	Left        []handProc    `json:"left,omitempty"`
	Detached    []handProc    `json:"detached,omitempty"`
	Escaped     bool          `json:"escaped,omitempty"`
	Swept       bool          `json:"swept,omitempty"`
	Unread      bool          `json:"unread,omitempty"`
	FinalDir    string        `json:"finalDir,omitempty"`
	Hidden      string        `json:"hidden,omitempty"`
	SandboxNote string        `json:"sandboxNote,omitempty"`
	Mem         *handMem      `json:"mem,omitempty"`
}

// handMem is a guardStop. (Its name and key are from when the memory guard
// was the only one; Kind is "disk" for the disk guard's.)
type handMem struct {
	Kind  string        `json:"kind,omitempty"`
	Held  int64         `json:"held"`
	Swap  int64         `json:"swap,omitempty"`
	Limit int64         `json:"limit"`
	Used  int64         `json:"used,omitempty"`
	Group bool          `json:"group,omitempty"`
	Wrote int64         `json:"wrote,omitempty"`
	Over  time.Duration `json:"over,omitempty"`
	Where string        `json:"where,omitempty"`
	Files []string      `json:"files,omitempty"`
}

// handStopOf and stopOf turn a guardStop into its record and back; nil stays
// nil.
func handStopOf(s *guardStop) *handMem {
	if s == nil {
		return nil
	}
	h := &handMem{Held: s.held, Swap: s.swap, Limit: s.bound.limit, Used: s.bound.used, Group: s.bound.group,
		Wrote: s.wrote, Over: s.over, Where: s.where, Files: s.files}
	if s.disk {
		h.Kind = "disk"
	}
	return h
}

func stopOf(h *handMem) *guardStop {
	if h == nil {
		return nil
	}
	return &guardStop{disk: h.Kind == "disk", held: h.Held, swap: h.Swap, bound: memBound{limit: h.Limit, used: h.Used, group: h.Group},
		wrote: h.Wrote, over: h.Over, where: h.Where, files: h.Files}
}

// handProc is a procInfo.
type handProc struct {
	Pid   int    `json:"pid"`
	Ppid  int    `json:"ppid,omitempty"`
	Pgid  int    `json:"pgid,omitempty"`
	Start uint64 `json:"start,omitempty"`
	Name  string `json:"name,omitempty"`
	Image string `json:"image,omitempty"`
}

// handSession is a session of an ended command in which something that let
// go of its output runs on (Manager.detached).
type handSession struct {
	Sid   int        `json:"sid"`
	Procs []handProc `json:"procs"`
}

// handKept is a keptFile.
type handKept struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

func handProcs(ps []procInfo) []handProc {
	out := make([]handProc, 0, len(ps))
	for _, p := range ps {
		out = append(out, handProc{Pid: p.pid, Ppid: p.ppid, Pgid: p.pgid, Start: p.start, Name: p.name, Image: p.image})
	}
	return out
}

func procsOf(hs []handProc) []procInfo {
	out := make([]procInfo, 0, len(hs))
	for _, p := range hs {
		out = append(out, procInfo{pid: p.Pid, ppid: p.Ppid, pgid: p.Pgid, start: p.Start, name: p.Name, image: p.Image})
	}
	return out
}

// reasonOf is the endReason a result spelled (endReason.String).
func reasonOf(s string) endReason {
	for r := endExited; r < endHanded; r++ {
		if r.String() == s {
			return r
		}
	}
	return endExited
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func textErr(s string) error {
	if s == "" {
		return nil
	}
	return errors.New(s)
}

// errNoHandover says a handover is not built for this system.
var errNoHandover = errors.New("shelltool: a handover is not built for this system")

// handedHere are the commands handed over in this process that had not
// ended, by the pid of their shell (*job). A manager that takes a handover
// over in the same process (a program that starts gnosh again without
// becoming it, as tests do) finds the goroutine that waits for the shell
// still there, and takes the exit status from it: two cannot wait for one
// process.
var handedHere sync.Map

// handsOver reports whether the command, when it runs in the background,
// runs on through a handover.
func (j *job) handsOver() bool {
	return canHandOver && j.host == nil && !j.sandboxed && j.taskID() != ""
}

// Carries reports whether a handover now would carry something a Close
// would stop: a background command that runs and hands over
// (Task.HandsOver), or what a finished command left running (LeftRunning).
func (m *Manager) Carries() bool {
	if !canHandOver {
		return false
	}
	m.mu.Lock()
	closed := m.closed
	left := len(m.lingering)+len(m.detached) > 0
	jobs := make([]*job, 0, len(m.running))
	for j := range m.running {
		jobs = append(jobs, j)
	}
	m.mu.Unlock()
	if closed {
		return false
	}
	for _, j := range jobs {
		if j.ending() == nil && j.handsOver() {
			return true
		}
	}
	return left && len(m.LeftRunning()) > 0
}

// HoldNews keeps the news of background commands that end from now on from
// Options.OnEnd, until ReleaseNews: they stay unannounced, and a handover
// carries them. It returns once no call of OnEnd is under way. A session
// about to close for a handover holds the news first, so that none is told
// to a session that is gone before the model reads it; a session that has
// just taken a handover over holds it until there is a model to tell.
func (m *Manager) HoldNews() {
	m.notes.hold(2 * time.Second)
}

// ReleaseNews ends HoldNews: the news that waits is passed on.
func (m *Manager) ReleaseNews() {
	m.notes.release()
}

// HandOver lets go of the manager's background commands without stopping
// them, for the manager of the gnosh that is about to take this process's
// place, and returns what that manager needs to go on with them. tag is
// the caller's word for whose they are.
//
// From HandOver on the manager starts nothing and passes no news on. What
// runs in the foreground, and what cannot be handed over (Task.HandsOver),
// is stopped as Close stops it, and Lost says so. Commit comes next, then
// the start of the other program; when that fails, Abandon (or Close)
// stops what was handed over.
func (m *Manager) HandOver(tag string) (*Handoff, error) {
	if !canHandOver {
		return nil, errNoHandover
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errClosed
	}
	m.closed = true
	running := make([]*job, 0, len(m.running))
	for j := range m.running {
		running = append(running, j)
	}
	m.mu.Unlock()
	m.stopQuit()
	m.notes.hold(2 * time.Second)

	h := &Handoff{Version: HandoffVersion, Pid: os.Getpid(), Tag: tag, Mark: m.mark, m: m}

	// What can go on is let go of; the rest is stopped.
	for _, j := range running {
		if j.handsOver() {
			close(j.hand)
			continue
		}
		j.ask(endClosed)
		if id := j.taskID(); id != "" {
			why := "it runs in the sandbox"
			if j.host != nil {
				why = "it runs on another machine"
			}
			h.Lost = append(h.Lost, fmt.Sprintf("%s was stopped: it could not be carried over the restart (%s)", j.label(), why))
		}
	}
	patience := time.NewTimer(m.opt.TermGrace + m.opt.KillWait + 2*m.opt.PipeGrace + drainWait + 5*time.Second)
	defer patience.Stop()
	expired := false
	for _, j := range running {
		if !expired {
			select {
			case <-j.parked:
				continue
			case <-j.done:
				continue
			case <-patience.C:
				expired = true
			}
		}
		if !closed(j.parked) && !closed(j.done) {
			// It neither let go nor ended in all that time: it is not
			// handed over half way.
			j.signalAll(syscall.SIGKILL)
			h.Lost = append(h.Lost, fmt.Sprintf("%s was stopped: it could not be let go of for the restart in time", j.label()))
		}
	}

	// The books, as they stand now that nothing moves. The memory guard
	// has been asked to end; a stop it is making is let finish, so that
	// its news goes with the rest (one that outlasts the wait is lost).
	waitFor(m.guardGone(), m.opt.KillWait+3*time.Second)
	h.Stops = m.notes.takeStops()
	m.mu.Lock()
	h.Dir, h.Seq, h.BgSeq = m.dir, m.seq, m.bgSeq
	h.Order = slices.Clone(m.order)
	h.Ended = slices.Clone(m.ended)
	for _, k := range m.kept {
		h.Kept = append(h.Kept, handKept{Path: k.path, Size: k.size})
	}
	h.CapRuns = maps.Clone(m.capRuns)
	for sid, procs := range m.detached {
		h.Detached = append(h.Detached, handSession{Sid: sid, Procs: handProcs(procs)})
	}
	jobs := make([]*job, 0, len(m.order)+len(m.lingering))
	for _, id := range m.order {
		jobs = append(jobs, m.tasks[id])
	}
	lingering := maps.Clone(m.lingering)
	for j := range lingering {
		if j.taskID() == "" {
			// What a command that ended in the foreground left.
			jobs = append(jobs, j)
		}
	}
	m.mu.Unlock()

	for _, j := range jobs {
		left, lingers := lingering[j]
		open := false
		if j.pipe != nil && !closed(j.pumped) && (lingers || closed(j.parked)) {
			// The pump stops reading: what the command prints from here on
			// waits in the pipe for the gnosh that takes over.
			if open = j.pauseIntake(); !open && !closed(j.pumped) {
				j.signalAll(syscall.SIGKILL)
				h.Lost = append(h.Lost, fmt.Sprintf("%s was stopped: its output could not be let go of for the restart", j.label()))
				continue
			}
		}
		if lingers && !open {
			// What held its output let go of it just now: what is still in
			// its session goes on the books of what did, as settle puts it
			// there while the manager runs.
			if now, err := m.procs(j.pid); err == nil && len(now) > 0 {
				j.letGo.Store(true)
				h.Detached = append(h.Detached, handSession{Sid: j.pid, Procs: handProcs(now)})
			}
		}
		r := j.handJob(m)
		r.Lingering, r.Left = lingers && open, handProcs(left)
		if j.mon != nil {
			// A Monitor's: what its watcher had not passed on goes with it.
			// Its output is still by now; what its sink held yet is given
			// to the watcher first.
			if s := j.sink.Swap(nil); s != nil {
				s.closeWithin(5 * time.Second)
			}
			if w := j.mon.hand(); len(w.Lines) > 0 || w.Left > 0 || w.Part != "" {
				r.Mon = &w
			}
		}
		h.Jobs = append(h.Jobs, r)
		h.jobs = append(h.jobs, j)
		h.open = append(h.open, open)
	}
	m.mu.Lock()
	m.handoff = h
	m.mu.Unlock()
	return h, nil
}

// pauseIntake has the command's pump stop reading and leave the pipe open,
// with what is in it. It reports whether the pipe is open then: false when
// the output ended first, or the pump did not stop.
func (j *job) pauseIntake() bool {
	j.handing.Store(true)
	// A piece on its way from the pipe to the output is taken in first.
	j.intake.Lock()
	j.intake.Unlock() //nolint:staticcheck // (an empty critical section is the point: the wait)
	// The pump, when it waits for the pipe to have something, is woken.
	_ = j.pipe.SetReadDeadline(time.Now())
	wait := time.NewTimer(5 * time.Second)
	defer wait.Stop()
	select {
	case <-j.paused:
		_ = j.pipe.SetReadDeadline(time.Time{})
		return true
	case <-j.pumped:
	case <-wait.C:
	}
	return false
}

// handJob is the command as a handover carries it. Its Fd is set by
// Commit.
func (j *job) handJob(m *Manager) handJob {
	j.mu.Lock()
	r := handJob{
		ID:          j.id,
		Command:     j.command,
		Description: j.description,
		Owner:       j.owner,
		Dir:         j.dir,
		Started:     j.started,
		Pid:         j.pid,
		Fd:          -1,
		CwdFile:     j.cwdFile,
		CmdFile:     j.cmdFile,
		Announced:   j.announced,
		Watched:     j.mon != nil || j.watched,
		LetGo:       j.letGo.Load(),
		Limit:       j.limit,
		Until:       j.until,
	}
	e := j.end
	j.mu.Unlock()
	j.readMu.Lock()
	r.Offset = j.offset
	j.readMu.Unlock()
	r.Out = j.out.hand()
	if e != nil {
		r.End = &handEnding{
			Reason:      e.reason.String(),
			At:          e.at,
			Limit:       e.limit,
			Reaped:      e.reaped,
			Code:        e.code,
			Sig:         int(e.sig),
			WaitErr:     errText(e.waitErr),
			Alive:       handProcs(e.alive),
			Held:        e.held,
			Left:        handProcs(e.left),
			Detached:    handProcs(e.detached),
			Escaped:     e.escaped,
			Swept:       e.swept,
			Unread:      e.unread,
			FinalDir:    e.finalDir,
			Hidden:      e.hidden,
			SandboxNote: e.sandboxNote,
			Mem:         handStopOf(e.guard),
		}
		return r
	}
	// A pid may be handed out again once its process is reaped; with the
	// moment the shell began it names one process for good.
	if procs, err := m.procs(j.pid); err == nil {
		for _, p := range procs {
			if p.pid == j.pid {
				r.Start = p.start
			}
		}
	}
	return r
}

// hand is the output as a handover carries it.
func (o *output) hand() handOutput {
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.cap
	r := handOutput{
		Path:    o.path,
		Max:     o.max,
		Where:   o.where,
		Spooled: o.spooled,
		Err:     errText(o.err),
		Keep:    c.keep,
		Head:    slices.Clone(c.head),
		Next:    c.next,
		Full:    c.full,
		Total:   c.total,
		Lines:   c.lines,
	}
	if c.full {
		r.Ring = slices.Clone(c.ring)
	} else if c.next > 0 {
		r.Ring = slices.Clone(c.ring[:c.next])
	}
	return r
}

// output is the output a handover carried, to be written on when writing
// is set: its file is opened again where the other gnosh stopped.
func (r handOutput) output(writing bool) *output {
	c := newCapture(r.Keep)
	c.head = slices.Clone(r.Head)
	if len(c.head) > c.keep {
		c.head = c.head[:c.keep]
	}
	held := len(c.head)
	if len(r.Ring) > 0 {
		// The ring as it was: all of it when it had wrapped, and else its
		// start, as far as it was written.
		c.ring = make([]byte, c.keep)
		switch n := copy(c.ring, r.Ring); {
		case r.Full && n == c.keep:
			c.full, c.next = true, min(max(r.Next, 0), c.keep-1)
			held += c.keep
		case n >= c.keep:
			c.full = true
			held += c.keep
		default:
			c.next = n
			held += n
		}
	}
	// (Never less than what is held: the views count back from the total.)
	c.total, c.lines = max(r.Total, int64(held)), max(r.Lines, 0)
	o := &output{path: r.Path, max: r.Max, where: r.Where, cap: c, spooled: r.Spooled, err: textErr(r.Err)}
	if writing && o.err == nil {
		f, err := os.OpenFile(r.Path, os.O_WRONLY, 0)
		if err == nil {
			_, err = f.Seek(r.Spooled, 0)
		}
		if err != nil {
			if f != nil {
				f.Close()
			}
			// The output is still counted and shown; the file has what it
			// had.
			o.err = err
		} else {
			o.file = f
		}
	}
	return o
}

// Commit makes the handover ready for the program that is about to take
// this process's place: the pipes of the commands that run on are opened
// for it, how each shell stands is looked at once more, and the file is
// written. It returns the file's path, which the caller passes on. Nothing
// may be started between Commit and the start of the other program, which
// would inherit the pipes as well.
func (h *Handoff) Commit() (string, error) {
	if h.m == nil {
		return "", errors.New("shelltool: a handover that was read cannot be handed on")
	}
	for i, j := range h.jobs {
		r := &h.Jobs[i]
		if h.open[i] {
			fd, err := dupPipe(j.pipe)
			if err != nil {
				return "", fmt.Errorf("shelltool: opening the output of %s for the handover: %w", j.label(), err)
			}
			r.Fd = fd
		}
		if r.End != nil {
			continue
		}
		if closed(j.exited) {
			st, ok := j.exitStatus()
			r.Exited = &handExit{Known: ok, Code: st.code, Sig: int(st.sig), Err: errText(j.waitErr)}
		}
		handedHere.Store(j.pid, j)
	}
	data, err := json.Marshal(h)
	if err != nil {
		return "", fmt.Errorf("shelltool: writing the handover: %w", err)
	}
	dir := h.Dir
	if dir == "" {
		if dir = h.m.opt.SpoolDir; dir == "" {
			dir = os.TempDir()
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("shelltool: writing the handover: %w", err)
		}
	}
	f, err := os.CreateTemp(dir, "handover-*.json")
	if err != nil {
		return "", fmt.Errorf("shelltool: writing the handover: %w", err)
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("shelltool: writing the handover: %w", err)
	}
	h.path = f.Name()
	return h.path, nil
}

// ReadHandoff reads the handover the gnosh this process was before wrote
// at path, and removes the file: from then on what it names is the
// caller's, to Adopt or to Abandon. A file another process wrote, or one
// of a form this gnosh does not read, is refused and left where it is.
func ReadHandoff(path string) (*Handoff, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("shelltool: reading the handover: %w", err)
	}
	var h Handoff
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, fmt.Errorf("shelltool: reading the handover %s: %w", path, err)
	}
	if !readsForm(h.Version) {
		return nil, fmt.Errorf("shelltool: the handover %s is of form %d, and this gnosh reads forms 1 to %d", path, h.Version, HandoffVersion)
	}
	if h.Pid != os.Getpid() {
		return nil, fmt.Errorf("shelltool: the handover %s was written by process %d, and this is process %d", path, h.Pid, os.Getpid())
	}
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("shelltool: the handover %s was taken already (%w)", path, err)
	}
	return &h, nil
}

// Running lists the commands of the handover that had not ended, each as
// its id and what it is, for the caller's messages.
func (h *Handoff) Running() []string {
	var out []string
	for _, r := range h.Jobs {
		if r.End == nil && r.ID != "" {
			what := oneLine(r.Description, 80)
			if what == "" {
				what = firstLine(r.Command, 80)
			}
			out = append(out, r.ID+" ("+what+")")
		}
	}
	return out
}

// Abandon stops what the handover carries, as Close stops a session's
// commands, and removes their output files: for the gnosh that wrote it
// when the other program did not start, and for one that read it and found
// no session to give it to. In the one that wrote it, it does nothing when
// the file is gone: another gnosh has taken the handover, in this process,
// and what it names is that one's. It reports whether this call stopped
// what the handover named; it is safe to call more than once.
func (h *Handoff) Abandon() (stopped bool) {
	h.once.Do(func() {
		if h.path != "" {
			if err := os.Remove(h.path); err != nil {
				return
			}
		}
		h.abandon()
		stopped = true
	})
	return stopped
}

func (h *Handoff) abandon() {
	m := h.m
	if m == nil {
		// (In the reader: a manager for its graces and its ways of
		// stopping, which starts nothing.)
		m = New(Options{})
		m.mark = h.Mark
		defer m.Close()
	}
	var sweeps sync.WaitGroup
	for i, r := range h.Jobs {
		switch {
		case r.End == nil && h.m != nil:
			// In the manager that handed it over, whose goroutine still
			// waits for the shell: it is there until that has reaped it.
			if j := h.jobs[i]; !closed(j.exited) {
				sweeps.Go(func() { m.stopSession(r.Pid) })
			}
		case r.End == nil:
			sweeps.Go(func() {
				// Only a shell that is this process's child still, and
				// runs, is the command's for sure.
				if state, _, _ := childState(r.Pid); state == childRuns {
					m.stopSession(r.Pid)
					childState(r.Pid) // (reaped, now that it has gone)
				}
			})
		case r.Lingering:
			sweeps.Go(func() { m.sweep(r.Pid, procsOf(r.Left)) })
		}
	}
	for _, s := range h.Detached {
		sweeps.Go(func() { m.sweep(s.Sid, procsOf(s.Procs)) })
	}
	sweeps.Wait()
	for _, r := range h.Jobs {
		if r.Fd >= 0 {
			closeFd(r.Fd)
		}
	}
	if h.Dir != "" {
		os.RemoveAll(h.Dir)
	}
}

// stopSession stops everything in the session a shell of this process's
// leads, as kill does for a command: SIGTERM, and SIGKILL after the grace.
// The caller knows the shell is this process's child and not reaped, so
// its id is nobody else's.
func (m *Manager) stopSession(sid int) {
	procs, err := m.procs(sid)
	m.signalGroups(syscall.SIGTERM, procs, sid, true)
	if m.outwait(sid, nil, m.opt.TermGrace, syscall.SIGTERM, toldAll(procs), nil) {
		return
	}
	if procs, err = m.procs(sid); err != nil {
		procs = nil
	}
	m.signalGroups(syscall.SIGKILL, procs, sid, true)
	m.outwait(sid, nil, m.opt.KillWait, syscall.SIGKILL, toldAll(procs), nil)
}

// Adopt takes over what another manager handed over (ReadHandoff): the
// background commands that run are followed on, their output read on into
// the same files, their shells waited for; the ones that ended are listed
// as they were, and the news of an end that was not told yet is told
// (hold it with HoldNews until there is someone to tell); what finished
// commands left running is on the books again, to be stopped at Close. The
// manager must be new: nothing started yet.
//
// lost says, a line each, what did not come through: what the other
// manager could not hand over, and what this one could not take up, which
// is stopped where it is this process's to stop.
func (m *Manager) Adopt(h *Handoff) (lost []string) {
	lost = append(lost, h.Lost...)
	m.mu.Lock()
	if m.closed || m.seq != 0 || m.dir != "" || len(m.running) > 0 {
		m.mu.Unlock()
		h.abandon()
		return append(lost, "the commands the restart carried over were stopped: this session had started commands of its own before it could take them up")
	}
	m.mark = h.Mark
	m.dir = h.Dir
	m.seq, m.bgSeq = h.Seq, h.BgSeq
	for _, k := range h.Kept {
		m.kept = append(m.kept, keptFile{path: k.Path, size: k.Size})
		m.keptBytes += k.Size
	}
	if len(h.CapRuns) > 0 {
		m.capRuns = maps.Clone(h.CapRuns)
	}
	m.mu.Unlock()
	if m.dir != "" {
		_ = os.MkdirAll(m.dir, 0o700)
	}

	byID := make(map[string]*job, len(h.Jobs))
	var starts []func()
	for i := range h.Jobs {
		r := &h.Jobs[i]
		j, start, why := m.take(r)
		if why != "" {
			lost = append(lost, why)
		}
		if j == nil {
			continue
		}
		if r.ID != "" {
			byID[r.ID] = j
		}
		if start != nil {
			starts = append(starts, start)
		}
	}

	// The books first, then the goroutines: a command that has ended
	// already is taken off them by the one that sees it through.
	m.mu.Lock()
	for _, id := range h.Order {
		if j := byID[id]; j != nil {
			m.tasks[id] = j
			m.order = append(m.order, id)
		}
	}
	var untold []*job
	for _, id := range h.Ended {
		if j := byID[id]; j != nil && j.ending() != nil {
			m.ended = append(m.ended, id)
			// (A Monitor's last lines that were kept go out as the news
			// is passed on, even when its end was shown already.)
			if !j.isAnnounced() || j.mon.pending() {
				untold = append(untold, j)
			}
		}
	}
	for _, s := range h.Detached {
		if s.Sid > 1 && len(s.Procs) > 0 {
			m.detached[s.Sid] = procsOf(s.Procs)
		}
	}
	m.mu.Unlock()
	for _, j := range untold {
		m.notes.send(j)
	}
	for _, s := range h.Stops {
		m.notes.sendStop(s)
	}
	for _, start := range starts {
		start()
	}
	m.mu.Lock()
	if !m.closed && m.seq > 0 {
		m.watchMemory()
	}
	m.mu.Unlock()
	return lost
}

// take makes the command a handover carried one of this manager's. start,
// when not nil, starts the goroutines that follow it, once the manager's
// books are in place. j is nil when the command could not be taken up, and
// lost says what became of it.
func (m *Manager) take(r *handJob) (j *job, start func(), lost string) {
	j = &job{
		m:           m,
		command:     r.Command,
		description: r.Description,
		owner:       r.Owner,
		dir:         r.Dir,
		started:     r.Started,
		taken:       true,
		watched:     r.Watched,
		pid:         r.Pid,
		cwdFile:     r.CwdFile,
		cmdFile:     r.CmdFile,
		stop:        make(chan endReason, 1),
		move:        make(chan struct{}, 1),
		exited:      make(chan struct{}),
		pumped:      make(chan struct{}),
		done:        make(chan struct{}),
		hand:        make(chan struct{}),
		parked:      make(chan struct{}),
		paused:      make(chan struct{}),
		id:          r.ID,
		announced:   r.Announced,
		limit:       r.Limit,
		until:       r.Until,
		offset:      r.Offset,
	}
	j.letGo.Store(r.LetGo)
	j.launched.Store(true)
	name := j.label()

	var pipe *os.File
	var pipeErr error
	if r.Fd >= 0 {
		pipe, pipeErr = adoptPipe(r.Fd)
	}
	j.out = r.Out.output(pipe != nil)
	j.pipe = pipe

	if e := r.End; e != nil {
		// It had ended: it is listed as it was. What it left holding its
		// output is read on, and on the books to be stopped at Close.
		j.end = &ending{
			reason:      reasonOf(e.Reason),
			at:          e.At,
			limit:       e.Limit,
			reaped:      e.Reaped,
			code:        e.Code,
			sig:         syscall.Signal(e.Sig),
			waitErr:     textErr(e.WaitErr),
			alive:       procsOf(e.Alive),
			held:        e.Held,
			left:        procsOf(e.Left),
			detached:    procsOf(e.Detached),
			escaped:     e.Escaped,
			swept:       e.Swept,
			unread:      e.Unread,
			finalDir:    e.FinalDir,
			hidden:      e.Hidden,
			sandboxNote: e.SandboxNote,
			guard:       stopOf(e.Mem),
		}
		close(j.exited)
		close(j.done)
		if r.Mon != nil && m.opt.OnMonitor != nil {
			// A Monitor's that ended while the news was held: its last
			// lines go before the news of its end.
			j.mon = takeWatcher(j, m.opt.OnMonitor, *r.Mon, false)
		}
		if pipe == nil {
			close(j.pumped)
			if r.Lingering && pipeErr != nil {
				// Its output cannot be read on; what it left is stopped,
				// as it is at Close.
				m.wg.Go(func() { m.sweep(r.Pid, procsOf(r.Left)) })
				lost = fmt.Sprintf("what %s left running was stopped: its output could not be taken up after the restart (%v)", name, pipeErr)
			}
			return j, nil, lost
		}
		m.mu.Lock()
		if r.Lingering {
			m.lingering[j] = procsOf(r.Left)
		}
		m.mu.Unlock()
		return j, func() {
			m.wg.Add(1)
			go j.pump()
		}, ""
	}

	// It runs, as far as the other gnosh knew: its shell must be this
	// process's child still.
	var wait func()
	switch old, here := handedHere.LoadAndDelete(r.Pid); {
	case here && old.(*job).pid == r.Pid && old.(*job).started.Equal(r.Started):
		// Handed over in this very process: the goroutine that waits for
		// the shell is still there, and has its exit status.
		was := old.(*job)
		wait = func() {
			defer m.wg.Done()
			<-was.exited
			if st, ok := was.exitStatus(); ok {
				j.exit = &st
			} else {
				j.waitErr = was.waitErr
			}
			close(j.exited)
		}
	case r.Exited != nil:
		if r.Exited.Known {
			j.exit = &exitStatus{code: r.Exited.Code, sig: syscall.Signal(r.Exited.Sig)}
		} else {
			j.waitErr = textErr(r.Exited.Err)
		}
		close(j.exited)
	default:
		switch state, st, err := childState(r.Pid); state {
		case childRuns:
			wait = j.reapTaken
		case childExited:
			j.exit = &st
			close(j.exited)
		default:
			// Not this process's to wait for, so not this process's to
			// follow, or to stop.
			if pipe != nil {
				pipe.Close()
			}
			j.out.closeFile()
			return nil, nil, fmt.Sprintf("%s did not come through the restart: its shell (pid %d) is not this gnosh's to follow (%v). What it printed until then is in %s", name, r.Pid, err, r.Out.Path)
		}
	}
	if pipeErr != nil {
		lost = fmt.Sprintf("%s was stopped: its output could not be taken up after the restart (%v). What it printed until then is in %s", name, pipeErr, r.Out.Path)
	}
	if pipe == nil {
		// Its output has ended already (or cannot be read on).
		close(j.pumped)
	}
	if r.Watched && m.opt.OnMonitor != nil {
		// A Monitor's: its lines are passed on from here, the ones the
		// other gnosh's watcher had not passed on first. (A manager with
		// nowhere to pass lines to follows it as any background command:
		// what it prints is in its output file.)
		var kept handWatch
		if r.Mon != nil {
			kept = *r.Mon
		}
		j.mon = takeWatcher(j, m.opt.OnMonitor, kept, true)
		j.sink.Store(newProgressSink(j.mon.take, ""))
	}
	m.mu.Lock()
	m.running[j] = struct{}{}
	m.bgRunning++
	m.mu.Unlock()
	return j, func() {
		if pipe != nil {
			m.wg.Add(1)
			go j.pump()
		}
		if wait != nil {
			m.wg.Add(1)
			go wait()
		}
		if pipeErr != nil {
			j.ask(endStopped)
		}
		m.wg.Go(j.seeThrough)
	}, lost
}
