package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// A session is told which skills its person keeps with its first prompt,
// and again after a summary. A session that stands in frames slides
// instead of summarizing: it may run for days and never have one. So a
// skill its person added meanwhile never reached it, in the running
// process or in a later one that took the conversation up again, though
// the Skill tool would have loaded it by its name. And what it was told
// inside a todo left its context when the todo was popped.
//
// That left one way to tell a session that runs for days what it should
// know: write it into an instruction file, which every session is then
// given whole, for good. (A Mac Studio session, 8 December: its person's
// own instruction file had grown from 4 KB to 16 KB in seventeen days,
// each addition a note on one kind of work, and he asked for "a general
// way of sending it messages or giving it info without polluting the
// prompts".) A skill is that way: a line in the list, and its text only
// when the work calls for it.
//
// skillsChanged closes the gap: before a request it looks at the skills
// the model may load and at the conversation as the model holds it, and
// tells the model of each skill whose line the conversation does not
// hold: one that is new, one that is described anew, and by name the ones
// that are gone since the last look.

// skillWatch is what a session keeps between two looks at its skills.
type skillWatch struct {
	mu sync.Mutex
	// looked says this process has made its first look.
	looked bool
	// list is the list of skills as the last look found it, names the
	// skills in it, and used the size of the conversation at that look, in
	// tokens: a conversation that has not shrunk since holds what it held.
	list  string
	names map[string]bool
	used  int
	// told is the line each skill was last told to the model with by a
	// look of this process, by the skill's name: a skill described anew
	// and then as before is told again, though the conversation still
	// holds its first line.
	told map[string]string
	// held says the person was told that skills came which this session
	// cannot load, having begun with none and so without the Skill tool.
	held bool
}

// due notes how the list of skills and the conversation stand at a look,
// and reports whether the conversation is to be read for what it holds of
// the list: at the first look of a process, when the list is not as it
// was, when the conversation is smaller than it was (a pop, a slide, a
// summary or a rewind took something out of it, and that may have been
// where a skill was named), and at the first request of every turn, since
// the size alone does not show a cut that was made up for since. It
// returns the names that were in the list at the last look, too.
func (w *skillWatch) due(list string, names map[string]bool, info agent.RequestInfo) (bool, map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	due := !w.looked || list != w.list || info.Used < w.used || info.Round <= 1
	was := w.names
	w.looked, w.list, w.names, w.used = true, list, names, info.Used
	return due, was
}

// skillsChanged is a moment before each request to the model. A skill the
// model may load whose line the conversation does not hold is told to it:
// one the person added since the list was given, one whose description
// changed, and one whose line left the context with a todo that was
// popped. Skills that are gone since the last look are named. What is
// told is the list's news in a line a skill, never a skill's text.
//
// A session that began with no skill for the model has no Skill tool, and
// the tools of a session are those it began with: its person is told,
// once, that the skills that came can be loaded after a restart.
func (l *live) skillsChanged(ctx context.Context, info agent.RequestInfo) ([]agent.Part, error) {
	if l.log == nil || l.skillsOff() {
		return nil, nil
	}
	w := &l.skillWatch
	if !slices.Contains(l.toolNames(), skillToolName) {
		if l.engine == nil || !l.engine.ToolEnabled(skillToolName) {
			// (The person's rules keep the tool from the model: there is
			// nothing a restart would bring.)
			return nil, nil
		}
		var names []string
		for _, sk := range l.forModel() {
			names = append(names, sk.Name)
		}
		w.mu.Lock()
		say := len(names) > 0 && !w.held
		w.held = w.held || say
		w.mu.Unlock()
		if say {
			l.notice(agent.LevelInfo, "skills", fmt.Sprintf(
				"Skills the model may load came since this session began (%s). It began with none, so it has no Skill tool: it is told of them, and can load them, once it has started again (/restart).",
				strings.Join(names, ", ")))
		}
		return nil, nil
	}
	list, lines := l.skillsList()
	names := make(map[string]bool, len(list))
	for _, sk := range list {
		names[sk.Name] = true
	}
	due, was := w.due(strings.Join(lines, "\n"), names, info)
	if !due {
		return nil, nil
	}
	var gone []string
	for name := range was {
		if !names[name] {
			gone = append(gone, name)
		}
	}
	slices.Sort(gone)
	var added, changed []string
	if len(list) > 0 {
		seen, any := l.conversationText(ctx)
		if !any {
			// (Nothing in the conversation yet: its first prompt carries
			// the list.)
			return nil, nil
		}
		w.mu.Lock()
		if w.told == nil {
			w.told = map[string]string{}
		}
		for i, sk := range list {
			switch skillHeld(seen, sk.Name, lines[i], w.told[sk.Name]) {
			case skillNew:
				added = append(added, lines[i])
			case skillAnew:
				changed = append(changed, lines[i])
			default:
				continue
			}
			w.told[sk.Name] = lines[i]
		}
		w.mu.Unlock()
	}
	text := skillNews(added, changed, gone)
	if text == "" {
		return nil, nil
	}
	var what []string
	for _, part := range []struct {
		word  string
		lines []string
	}{{"new", added}, {"described anew", changed}} {
		if len(part.lines) > 0 {
			what = append(what, part.word+": "+strings.Join(skillLineNames(part.lines), ", "))
		}
	}
	if len(gone) > 0 {
		what = append(what, "gone: "+strings.Join(gone, ", "))
	}
	said := strings.Join(what, "; ")
	l.flog.logf("skills", "the list of skills is not as the conversation holds it (%s): the model is told", said)
	l.notice(agent.LevelInfo, "skills", "The skills are not as the model was told of them ("+said+"): it is told before its next reply.")
	return []agent.Part{{Source: "skills", Text: prompt.Wrap(text)}}, nil
}

// conversationText is the conversation as the model reads it, as one
// text, and whether there is anything in it.
func (l *live) conversationText(ctx context.Context) (string, bool) {
	v, err := l.log.View(ctx)
	if err != nil || len(v.Messages) == 0 {
		return "", false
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
	return b.String(), true
}

// How a conversation stands to a skill's line in the list.
const (
	// skillKept: the conversation holds the line as it reads now.
	skillKept = iota
	// skillAnew: it names the skill, described otherwise.
	skillAnew
	// skillNew: it does not name the skill.
	skillNew
)

// skillHeld says how seen, a conversation as the model reads it, stands
// to the line a skill has in the list now. The line counts as kept only
// as a whole line of what gnosh wrote, so a description that lost its end
// is not taken for the longer one the conversation holds; a skill the
// list names without its description (the person's setting, or the
// descriptions together being too long) is kept wherever the conversation
// names it. told is the line a look of this process last told the model,
// or "": the newest word on a skill is that one, whatever the conversation
// holds from before it.
func skillHeld(seen, name, line, told string) int {
	mark := prompt.Untrusted("- `" + name + "`")
	as := prompt.Untrusted(line)
	named := holdsLine(seen, mark) || strings.Contains(seen, mark+": ")
	switch {
	case as == mark && named:
		return skillKept
	case as != mark && holdsLine(seen, as) && (told == "" || told == line):
		return skillKept
	case named:
		return skillAnew
	}
	return skillNew
}

// holdsLine reports whether text holds line as a whole line of something
// gnosh wrote: after it comes a line break, the mark that closes what
// gnosh wrote, or the end.
func holdsLine(text, line string) bool {
	if line == "" {
		return false
	}
	for at := 0; at < len(text); {
		i := strings.Index(text[at:], line)
		if i < 0 {
			return false
		}
		rest := text[at+i+len(line):]
		if rest == "" || rest[0] == '\n' || strings.HasPrefix(rest, prompt.Close) {
			return true
		}
		at += i + 1
	}
	return false
}

// skillNewsLead is the sentence the news of the list begins with.
const skillNewsLead = "The skills the user keeps are not all as they were named to you. This is news of the list and asks nothing of you now: go on with what you were doing."

// skillNews words what a model is told when the list of skills is not as
// its conversation holds it: the lines of the skills that are new and of
// the ones described anew, as the list gives them, and the names of the
// ones that are gone. With nothing to tell it is "".
func skillNews(added, changed, gone []string) string {
	if len(added)+len(changed)+len(gone) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(skillNewsLead)
	if len(added) > 0 {
		b.WriteString("\nNew. When a task matches one, load it with the Skill tool before you start on the task, as with the skills named before:\n")
		b.WriteString(strings.Join(added, "\n"))
	}
	if len(changed) > 0 {
		b.WriteString("\nDescribed anew, and its text may have changed with it. If you loaded one before, load it again before you next rely on it:\n")
		b.WriteString(strings.Join(changed, "\n"))
	}
	if len(gone) > 0 {
		b.WriteString("\nGone, so no longer to be loaded: `" + strings.Join(gone, "`, `") + "`")
	}
	return b.String()
}

// skillLineNames are the names of the skills whose lines of the list
// these are.
func skillLineNames(lines []string) []string {
	names := make([]string, 0, len(lines))
	for _, line := range lines {
		name := strings.TrimPrefix(line, "- `")
		if i := strings.IndexByte(name, '`'); i >= 0 {
			name = name[:i]
		}
		names = append(names, name)
	}
	return names
}
