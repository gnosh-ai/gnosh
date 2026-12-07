package app

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/instructions"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// A session is given its instruction files once, ahead of its first
// prompt. They were read again only after a summary, and a session that
// stands in frames slides instead of summarizing: it may run for days and
// never have one. So a rule its person added meanwhile never reached it,
// in the running process or in a later one that took the conversation up
// again. (A Mac Studio session, 7 December: its person had rules written
// into his GNOSH.md at 04:21, and at 04:43 the session, at work since
// days, did what the first of them forbids.)
//
// instructionsChanged closes that: before each request it looks at the
// files, as settingsChanged looks at the settings, and tells the model
// what is no longer as it was given.

// instrWatch is what a session keeps between two looks at its instruction
// files.
type instrWatch struct {
	mu sync.Mutex
	// looked says this process has made its first look, the one that
	// compares the files with what the conversation holds of them.
	looked bool
	// failed is the files whose change could not be read, so that the
	// same trouble is said once and not before every request.
	failed string
}

// instructionsChanged is a moment before each request to the model. When
// an instruction file in effect from the start has changed on disk since
// it was read, the files are read again and the model is told what
// changed: a file that grew at its end by what was added, any other edit
// by the whole file, a file that went by its name. The first look of a
// process, when the session is one taken up again, is at the conversation
// itself: a file it does not hold as the file is now is given whole.
//
// The files given along the way stay given. Reading again forgets them,
// so each is looked up once more where the model first met it; one that
// reads the same is not said twice, and one that changed is told with the
// rest.
func (l *live) instructionsChanged(ctx context.Context, info agent.RequestInfo) ([]agent.Part, error) {
	if l.instr == nil || l.cfg.Context.Off {
		return nil, nil
	}
	w := &l.instrWatch
	w.mu.Lock()
	first := !w.looked
	w.looked = true
	w.mu.Unlock()

	var changes []instructions.Change
	if first {
		changes = l.instructionsNotHeld(ctx)
	}
	if paths := l.instr.Changed(ctx); len(paths) > 0 {
		before := l.instr.Files()
		fresh, err := l.instr.Reload(ctx)
		if err != nil {
			if key := strings.Join(paths, "\n"); ctx.Err() == nil && l.instrTrouble(key) {
				l.notice(agent.LevelWarning, "instructions", fmt.Sprintf(
					"%s changed, and the instruction files could not be read again (%v): the session keeps the ones it was given.",
					l.tildes(paths), err))
			}
			return l.changedParts(changes), nil
		}
		l.instrTrouble("")
		for _, x := range fresh {
			l.notice(agent.LevelWarning, "instructions", x.Text)
		}
		changes = mergeChanges(changes, instructions.Changes(before, l.instr.Files()))
		changes = mergeChanges(changes, l.lateAgain(ctx, before))
	}
	return l.changedParts(changes), nil
}

// instrTrouble notes the trouble a look at the instruction files met, and
// reports whether it is another than the last one noted.
func (l *live) instrTrouble(key string) bool {
	w := &l.instrWatch
	w.mu.Lock()
	defer w.mu.Unlock()
	other := w.failed != key
	w.failed = key
	return other
}

// instructionsNotHeld is the files in effect from the start that the
// conversation does not hold as they are now: every one of them, each
// whole, in a session that was closed while its files were changed. A
// conversation with nothing in it yet holds none and is told none: its
// first prompt carries them.
func (l *live) instructionsNotHeld(ctx context.Context) []instructions.Change {
	if l.log == nil {
		return nil
	}
	v, err := l.log.View(ctx)
	if err != nil || len(v.Messages) == 0 {
		return nil
	}
	var b strings.Builder
	var add func([]core.Block)
	add = func(blocks []core.Block) {
		for _, blk := range blocks {
			b.WriteString(blk.Text)
			b.WriteByte('\n')
			add(blk.Content)
		}
	}
	for _, m := range v.Messages {
		add(m.Blocks)
	}
	seen := b.String()
	var out []instructions.Change
	for _, f := range l.instr.Files() {
		if f.Late {
			continue
		}
		one := instructions.Block(f)
		// (As it was stored: between gnosh's marks, with what Wrap does
		// to a tag in a file's text.)
		if one == "" || instructions.Holds(seen, prompt.Untrusted(one), prompt.Close) {
			continue
		}
		kind := instructions.ChangeAdded
		if strings.Contains(seen, prompt.Untrusted(instructions.Shown(f))) {
			kind = instructions.ChangeEdited
		}
		out = append(out, instructions.Change{Kind: kind, File: f})
	}
	return out
}

// lateAgain marks the files given along the way as given once more, after
// a reading that forgot them: each is looked up where the model first met
// it. It returns those that no longer read as they were given.
func (l *live) lateAgain(ctx context.Context, before []instructions.File) []instructions.Change {
	was := map[string]instructions.File{}
	var triggers []string
	asked := map[string]bool{}
	for _, f := range before {
		if !f.Late {
			continue
		}
		was[lateKey(f)] = f
		if f.Trigger != "" && !asked[f.Trigger] {
			asked[f.Trigger] = true
			triggers = append(triggers, f.Trigger)
		}
	}
	var out []instructions.Change
	for _, trigger := range triggers {
		files, _ := l.instr.ForPath(ctx, trigger)
		for _, f := range files {
			old, had := was[lateKey(f)]
			switch {
			case !had:
				out = append(out, instructions.Change{Kind: instructions.ChangeAdded, File: f})
			case instructions.Block(old) != instructions.Block(f):
				out = append(out, instructions.Change{Kind: instructions.ChangeEdited, File: f})
			}
		}
	}
	return out
}

// lateKey tells one instruction file from another: by its path with
// every link followed.
func lateKey(f instructions.File) string {
	if f.RealPath != "" {
		return f.RealPath
	}
	return f.Path
}

// mergeChanges adds more to changes, a file the list already tells of
// left as the list has it.
func mergeChanges(changes, more []instructions.Change) []instructions.Change {
	for _, c := range more {
		told := false
		for _, have := range changes {
			if lateKey(have.File) == lateKey(c.File) {
				told = true
				break
			}
		}
		if !told {
			changes = append(changes, c)
		}
	}
	return changes
}

// changedParts is what the model is told of changes, with a line for the
// person and the InstructionsLoaded hooks for the files read anew.
func (l *live) changedParts(changes []instructions.Change) []agent.Part {
	text := instructions.RenderChanges(changes)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var paths []string
	var read []instructions.File
	for _, c := range changes {
		paths = append(paths, c.File.Path)
		if c.Kind != instructions.ChangeRemoved {
			read = append(read, c.File)
		}
	}
	l.flog.logf("instructions", "%s changed: the model is told", strings.Join(paths, ", "))
	l.notice(agent.LevelInfo, "instructions", fmt.Sprintf("%s changed on disk: the model is told what changed before its next reply.", l.tildes(paths)))
	l.instructionsLoaded(read, "", "")
	return []agent.Part{{Source: "instructions", Text: prompt.Wrap(text)}}
}

// tildes names files for a line to the person: each from the home
// directory where it is under it, the first three and a count of the rest.
func (l *live) tildes(paths []string) string {
	const shown = 3
	names := make([]string, 0, shown)
	for i, p := range paths {
		if i == shown {
			break
		}
		names = append(names, l.tilde(p))
	}
	s := strings.Join(names, ", ")
	if more := len(paths) - shown; more > 0 {
		s += fmt.Sprintf(" and %d more", more)
	}
	return s
}
