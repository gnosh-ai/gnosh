package memjoin

import (
	"fmt"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is what the agent saw with its own eyes (spec/DECISIONS.md item
// 450). Jae, 16 December 2026, of a chat on a machine at home: "I have
// repeatedly asked [it] to make the animations more realistic, but none of
// them are. don't look at the content of the prompts but I want you to
// figure out what is wrong with gnosh or is it the model?"
//
// What was wrong with gnosh: the check of the person's messages (asks.go)
// took "an edit or a write of what it needs" as showing a message done. For
// a message that asks for a change in how something looks or moves, an edit
// shows that something was changed and nothing of how it looks now. So the
// model changed some numbers, said the result was better, and gnosh told
// the person "Done", of a result nobody had looked at: not the model, and
// not gnosh. Nothing steered the next try either, since each began from the
// same blindness.
//
// A model that can take pictures can look: its tools show it a picture a
// file holds (Read), and what moves as several moments of it (the tools'
// own package). Whether it did look is no matter of judgement. gnosh counts
// the pictures the agent's tools showed it since the person typed the
// message, and how many of them came after its last call that may have
// changed something, and tells the check both. The check is told to trust
// that count, as the close review trusts gnosh's lists of files and
// commands: for a message about how something looks or moves, no picture
// after the last change is "not done", and the agent is sent back to make
// pictures of the result and to look at them. A model that takes no
// pictures cannot look, and the check is told that too: such an agent has to
// say that nobody looked, and to ask the person to.

// sight is the pictures the agent's tools showed it since a message of the
// person's.
type sight struct {
	// pictures is how many there were, and after how many of them came
	// after the agent's last call that may have changed something.
	pictures, after int
}

// subAgentTool is the name of the tool that starts a sub-agent, which is
// Claude Code's (internal/app/subagent.go).
const subAgentTool = "Agent"

// changes reports whether a call of tool may have changed what the person
// would look at: a command, an edit or a write, or the work of a sub-agent.
// A tool that is not named here only looks, as far as gnosh knows, so a
// picture seen before it still counts as seen after the last change: that
// errs towards the agent, as the check did before it counted at all.
func changes(tool string) bool {
	return shellTool(tool) || editTool(tool) || tool == subAgentTool
}

// quietWords are commands that change nothing a person would look at: they
// list, show and count. quietGit are git's that keep books and leave the
// files as they are.
var (
	quietWords = map[string]bool{"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "echo": true,
		"pwd": true, "cd": true, "stat": true, "file": true, "du": true, "df": true, "date": true, "true": true}
	quietGit = map[string]bool{"add": true, "commit": true, "push": true, "status": true, "log": true, "diff": true,
		"show": true, "tag": true}
)

// quietOps splits a command line at what joins commands.
var quietOps = strings.NewReplacer("&&", "\x00", "||", "\x00", ";", "\x00", "|", "\x00", "&", "\x00")

// quiet reports whether a command line surely changes nothing of what the
// agent may have looked at: each of its commands is one of quietWords, or
// git with one of quietGit. An agent that looks at its result and then
// commits it has still looked. A line with a redirect, a substitution, a
// variable or more than one line is not asked: anything unsure is a
// change, which costs the agent one more look and no false "done".
func quiet(line string) bool {
	if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "<>`$\n\\") {
		return false
	}
	for _, piece := range strings.Split(quietOps.Replace(line), "\x00") {
		words := strings.Fields(piece)
		switch {
		case len(words) == 0:
			return false
		case quietWords[words[0]]:
		case words[0] == "git" && len(words) > 1 && quietGit[words[1]]:
		default:
			return false
		}
	}
	return true
}

// picturesIn is how many pictures a tool's result holds.
func picturesIn(content []core.Block) int {
	n := 0
	for _, b := range content {
		if b.Type == core.BlockImage {
			n++
		}
	}
	return n
}

// withPictures says, in a laid-out conversation, that a call's result came
// with pictures: a judge reads only its words.
func withPictures(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return ", with 1 picture"
	}
	return fmt.Sprintf(", with %d pictures", n)
}

// sightSince counts the pictures the agent's tools showed it since the
// person typed words: from the newest prompt of theirs that holds those
// words, or from their newest prompt when none does (a message cut short as
// it was kept, or one that reached the model in other words).
func sightSince(events []event, words string) sight {
	words = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(words), "…"))
	from, last := -1, -1
	for i := range events {
		if events[i].kind != evPrompt {
			continue
		}
		last = i
		if words != "" && strings.Contains(events[i].text, words) {
			from = i
		}
	}
	if from < 0 {
		from = last
	}
	var s sight
	for i := from + 1; i < len(events); i++ {
		e := &events[i]
		if e.kind != evCall {
			continue
		}
		if changes(e.tool) && !(shellTool(e.tool) && quiet(command(e.input))) {
			s.after = 0
		}
		if e.answered && !e.failed {
			s.pictures += e.pictures
			s.after += e.pictures
		}
	}
	return s
}

// takesNoPictures reports whether the model the agent's requests go to is
// sent no pictures: its server refused them, so each picture in the
// conversation goes to it as a line that says it was left out
// (core.ImageDropper). Such an agent has looked at nothing.
func takesNoPictures(a *agent.Agent) bool {
	m := a.Model()
	d, ok := m.Provider.(core.ImageDropper)
	return ok && d.LeavesOutImages(m.Info.ID)
}
