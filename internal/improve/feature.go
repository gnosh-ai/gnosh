package improve

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/improve/ghapi"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// How gnosh's work on itself is joined to gnosh: the subcommand `gnosh
// improve`, which does a run or says how it stands; in each session a
// person is in, a look every lookEvery at whether a run is due, which
// starts one as a program of its own while the person is away; a line for
// them when they are back about what runs did meanwhile; and /improve,
// which lists the last runs.

// lookEvery is how often a session looks whether a run is due, and
// awayFor how long it must have been idle for the person to count as away.
const (
	lookEvery = 10 * time.Minute
	awayFor   = 30 * time.Minute
)

// Options are the feature's options, for tests.
type Options struct {
	// start, in tests, is handed the command line of a run a session
	// would start, in place of starting it.
	start func(exe string, args []string)
}

// New is the feature.
func New(o Options) app.Feature {
	f := &feature{o: o}
	return app.Feature{
		Name:     "improve",
		Built:    []string{string(cli.CmdImprove)},
		Commands: []app.Command{{Command: cli.CmdImprove, Run: f.command}},
		Session:  f.session,
	}
}

type feature struct{ o Options }

// command is `gnosh improve [status | run | propose | merge | log]`.
func (f *feature) command(ctx context.Context, c *app.CommandContext) int {
	if c.Config == nil || c.Dirs.State == "" {
		fmt.Fprintln(c.Stderr, "gnosh improve: gnosh's config or data directory could not be read")
		return 1
	}
	s := FromConfig(c.Config)
	store := Open(c.Dirs.State)
	what := "status"
	if len(c.Invocation.Args) > 0 {
		what = c.Invocation.Args[0]
	}
	switch what {
	case "status":
		status(c.Stdout, s, store, time.Now())
		return 0
	case "log":
		runs, err := store.Runs(20)
		if err != nil {
			fmt.Fprintln(c.Stderr, "gnosh improve:", err)
			return 1
		}
		fmt.Fprint(c.Stdout, runLines(runs))
		return 0
	case "set":
		if err := set(c, c.Invocation.Args[1:]); err != nil {
			fmt.Fprintln(c.Stderr, "gnosh improve set:", err)
			return 1
		}
		fmt.Fprintln(c.Stdout, "Saved, for the next run and every session started from now on; gnosh improve status shows how it stands.")
		return 0
	case "run", "propose", "merge":
	default:
		fmt.Fprintf(c.Stderr, "gnosh improve: %q is not one of status, run, propose, merge, log, set\n", what)
		return 2
	}
	token, err := ghapi.LoadToken(c.Getenv, s.Token)
	if err != nil {
		fmt.Fprintln(c.Stderr, "gnosh improve:", err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(c.Stderr, "gnosh improve:", err)
		return 1
	}
	r := &Runner{
		S: s, Store: store, State: c.Dirs.State, Exe: exe, Log: c.Stdout,
		GitHub: &ghapi.Client{Token: token, Repo: s.Repo},
	}
	if err := r.Run(ctx, what); err != nil {
		fmt.Fprintln(c.Stderr, "gnosh improve:", err)
		return 1
	}
	return 0
}

// set saves improve options given as key=value in the person's state
// file, as /config does: the person's own, outranking their gnosh.json.
func set(c *app.CommandContext, pairs []string) error {
	return setOptions(config.OS{}, c.Config.Paths.StateFile, pairs)
}

// listOptions are the improve options that hold a list, given to set as
// a,b,c.
var listOptions = []string{"improveModels", "improvePrivate"}

// setOptions saves the improve options of pairs in the state file at
// path. Only the improve options are taken; nothing is saved unless all
// of them are right.
func setOptions(fsys config.WriteFS, path string, pairs []string) error {
	if len(pairs) == 0 {
		return fmt.Errorf("give improve options as key=value, such as improve=true improveSource=~/src/gnosh")
	}
	type change struct {
		key string
		raw json.RawMessage
	}
	var changes []change
	for _, p := range pairs {
		key, text, ok := strings.Cut(p, "=")
		if !ok || !strings.HasPrefix(key, "improve") {
			return fmt.Errorf("%q is not an improve option as key=value", p)
		}
		var raw json.RawMessage
		var err error
		if slices.Contains(listOptions, key) {
			items := []string{}
			for _, it := range strings.Split(text, ",") {
				if it = strings.TrimSpace(it); it != "" {
					items = append(items, it)
				}
			}
			if raw, err = json.Marshal(items); err == nil {
				err = config.CheckOption(key, raw)
			}
		} else {
			raw, err = config.ParseOption(key, text)
		}
		if err != nil {
			return err
		}
		changes = append(changes, change{key, raw})
	}
	var failed error
	err := config.UpdateState(fsys, path, func(st *config.State) {
		for _, ch := range changes {
			if err := st.SetOption(ch.key, ch.raw); err != nil && failed == nil {
				failed = err
			}
		}
	})
	if err != nil {
		return err
	}
	return failed
}

// status tells w how gnosh's work on itself stands on this machine.
func status(w io.Writer, s Settings, store *Store, now time.Time) {
	propose, merge := s.Problems()
	st, _ := store.State()
	spent, _ := store.SpentOn(now)
	fmt.Fprintf(w, "gnosh's work on itself: %s\n", onOff(s.On))
	lane := ""
	if s.Slot >= 0 {
		lane = fmt.Sprintf(", on lane %d", s.Slot)
	}
	fmt.Fprintf(w, "  proposes: %s\n", reasons(propose, "yes, with this machine's "+modelID(s.Propose)+lane+"; its sessions stay here"))
	fmt.Fprintf(w, "  merges:   %s\n", reasons(merge, "yes, audited by "+modelID(s.Review)+" at max effort, shown the change alone, and tested on "+s.CI))
	fmt.Fprintf(w, "  every %s while you are away; the audits spent today $%.2f of $%.0f\n", strings.TrimSuffix(strings.TrimSuffix(s.Every.String(), "0s"), "0m"), spent, s.Budget)
	switch {
	case store.Running():
		fmt.Fprintln(w, "  a run is under way")
	case st.LastRun.IsZero():
		fmt.Fprintln(w, "  it has not run on this machine")
	default:
		fmt.Fprintf(w, "  last run %s; the next is due %s\n", st.LastRun.Local().Format("Jan 2 15:04"), st.LastRun.Add(s.Every).Local().Format("Jan 2 15:04"))
	}
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off (the option improve)"
}

func reasons(problems []string, ok string) string {
	if len(problems) == 0 {
		return ok
	}
	return "no: " + strings.Join(problems, "; ")
}

// runLines are runs as lines.
func runLines(runs []Run) string {
	if len(runs) == 0 {
		return "No run of gnosh's work on itself is recorded on this machine.\n"
	}
	var b strings.Builder
	for _, r := range runs {
		fmt.Fprintf(&b, "%s  %-7s %s", r.At.Local().Format("Jan 2 15:04"), r.Kind, r.Outcome)
		if r.URL != "" {
			fmt.Fprintf(&b, "  %s", r.URL)
		}
		if r.Dollars > 0 {
			fmt.Fprintf(&b, "  $%.2f", r.Dollars)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// session joins a session a person is in: the look for a due run, the
// line about runs on their return, and /improve.
func (f *feature) session(_ context.Context, s *app.Session) (*app.Contribution, error) {
	if s.SubAgent || !s.Interactive || s.Config == nil {
		return &app.Contribution{}, nil
	}
	j := &join{f: f, s: s, store: Open(s.Dirs.State), stop: make(chan struct{})}
	return &app.Contribution{
		Slash: []app.SlashCommand{{
			Name:    "improve",
			Summary: "What gnosh's work on itself did lately: the fixes proposed, reviewed and merged, and what they cost.",
			InRun:   true,
			Run:     j.slash,
		}},
		Ready: j.ready,
		Close: j.close,
	}, nil
}

// join is the feature in one session.
type join struct {
	f     *feature
	s     *app.Session
	store *Store
	stop  chan struct{}
	once  sync.Once
	// told is when the person was last told of runs.
	told time.Time
}

func (j *join) now() time.Time {
	if j.s.Now != nil {
		return j.s.Now()
	}
	return time.Now()
}

// ready starts the session's look for a due run, and tells the person of
// the runs since the session began, when there are any.
func (j *join) ready(*agent.Agent) {
	j.told = j.now()
	if !FromConfig(j.s.Config).On {
		return
	}
	go func() {
		t := time.NewTicker(lookEvery)
		defer t.Stop()
		for {
			select {
			case <-j.stop:
				return
			case <-t.C:
				j.look()
			}
		}
	}()
}

// close ends the session's look.
func (j *join) close(context.Context) { j.once.Do(func() { close(j.stop) }) }

// look starts a run when one is due, the person is away and the session
// idle; and tells the person of what runs did when they are back.
func (j *join) look() {
	s := FromConfig(j.s.Config)
	if !s.On {
		return
	}
	a := j.s.Agent()
	if a == nil {
		return
	}
	idle := !a.State().Busy && j.quietFor() >= awayFor
	if !idle {
		j.tellRuns()
		return
	}
	st, err := j.store.State()
	if err != nil || !Due(st, s.Every, j.now()) || j.store.Running() {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	j.start(exe, []string{"improve", "run"})
}

// quietFor is how long ago the person last typed in the session: the
// session's own work while they are away writes to it too, so its file's
// time says nothing of them.
func (j *join) quietFor() time.Duration {
	if j.s.Transcript == nil {
		return 0
	}
	entries := j.s.Transcript.Entries()
	for i := len(entries) - 1; i >= 0; i-- {
		e := &entries[i]
		if e.Type != transcript.TypeUser || e.Source != transcript.SourcePrompt {
			continue
		}
		var f loopFields
		if raw, ok := e.Extra["loop"]; ok {
			_ = json.Unmarshal(raw, &f)
		}
		if !f.Hidden && (f.Source == "" || f.Source == "prompt") {
			return j.now().Sub(e.Timestamp)
		}
	}
	return awayFor
}

// start starts a run as a program of its own, which outlives the session,
// with its output in the store's log.
func (j *join) start(exe string, args []string) {
	if j.f.o.start != nil {
		j.f.o.start(exe, args)
		return
	}
	if os.MkdirAll(j.store.Dir(), 0o700) != nil {
		return
	}
	log, err := os.OpenFile(filepath.Join(j.store.Dir(), "run.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer log.Close()
	cmd := exec.Command(exe, args...)
	cmd.Dir = j.s.Dirs.Cwd
	cmd.Stdout, cmd.Stderr = log, log
	setGroup(cmd)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// tellRuns tells the person, in a line, of the runs since they were last
// told: what was opened and merged.
func (j *join) tellRuns() {
	runs, err := j.store.Runs(50)
	if err != nil || j.s.Notice == nil {
		return
	}
	var opened, merged int
	var spent float64
	for _, r := range runs {
		if !r.At.After(j.told) {
			continue
		}
		spent += r.Dollars
		switch {
		case r.Kind == "propose" && r.PR > 0:
			opened++
		case r.Kind == "merge" && strings.HasPrefix(r.Outcome, "merged"):
			merged++
		}
	}
	if opened+merged == 0 {
		return
	}
	j.told = j.now()
	j.s.Notice(agent.LevelInfo, "improve", fmt.Sprintf("gnosh's work on itself while you were away: %d fix(es) proposed, %d merged, $%.2f spent. /improve lists them.", opened, merged, spent))
}

// slash is /improve: how it stands, and the last runs.
func (j *join) slash(_ context.Context, c *app.SlashContext) error {
	var b strings.Builder
	status(&b, FromConfig(j.s.Config), j.store, j.now())
	runs, err := j.store.Runs(10)
	if err != nil {
		return err
	}
	b.WriteString("\n")
	b.WriteString(runLines(runs))
	c.Say("%s", strings.TrimRight(b.String(), "\n"))
	j.told = j.now()
	return nil
}
