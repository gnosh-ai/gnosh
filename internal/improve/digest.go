package improve

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// What a run hands the model of the machine's sessions: for each session
// written to since the last run, what happened in it since then, as lines a
// reader takes in at once: what the person typed, what gnosh told them, how
// each turn ended, the prompts gnosh sent for itself and why, the model's
// replies and the tools it called, the tool calls that failed, and the moves
// in mem. The output of a tool that did not fail is left out: it is the
// person's files and the rest of their world, and says little of gnosh.

// Bounds of a digest.
const (
	maxSessions     = 12
	maxSessionChars = 24000
	maxDigestChars  = 150000
	maxLineChars    = 600
)

// Digest is what a run hands the model, and the texts it was made of.
type Digest struct {
	// Text is the lines, session by session, newest session first.
	Text string
	// Private is every text the lines quote: what may hold the person's
	// matter, which nothing published may copy (package privacy).
	Private []string
	// Sessions counts the sessions it holds, and Lines their lines.
	Sessions, Lines int
}

// loopFields is what gnosh keeps of an entry beside the session file's own
// fields (internal/app's loopFields): the part a digest reads.
type loopFields struct {
	Hidden bool   `json:"hidden"`
	Source string `json:"src"`
	Level  string `json:"level"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
	Tool   string `json:"tool"`
}

// ReadSessions makes the digest of the sessions under the state directory
// state written to after since: every project's, newest first, at most
// maxSessions of them.
func ReadSessions(ctx context.Context, state string, since time.Time) (Digest, error) {
	files, err := sessionFiles(state, since)
	if err != nil {
		return Digest{}, err
	}
	var d Digest
	var b strings.Builder
	for _, f := range files {
		lines, private := readSession(ctx, f.path, since)
		if len(lines) == 0 {
			continue
		}
		text := strings.Join(lines, "\n")
		if len(text) > maxSessionChars {
			// The end of a long session: what it came to. (A character cut
			// in two is left out.)
			text = "…\n" + strings.ToValidUTF8(text[len(text)-maxSessionChars:], "")
		}
		block := fmt.Sprintf("=== session %s (project %s), last written %s ===\n%s\n\n", f.id, f.project, f.mod.UTC().Format("2006-01-02 15:04 UTC"), text)
		if b.Len()+len(block) > maxDigestChars {
			break
		}
		b.WriteString(block)
		d.Private = append(d.Private, private...)
		d.Sessions++
		d.Lines += len(lines)
	}
	d.Text = b.String()
	return d, nil
}

// sessionFile is one session file and where it lies.
type sessionFile struct {
	path, id, project string
	mod               time.Time
}

// sessionFiles are the session files of every project under state written
// to after since, newest first, at most maxSessions.
func sessionFiles(state string, since time.Time) ([]sessionFile, error) {
	projects := filepath.Join(state, "projects")
	dirs, err := os.ReadDir(projects)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []sessionFile
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(projects, dir.Name()))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.ModTime().After(since) {
				continue
			}
			out = append(out, sessionFile{
				path:    filepath.Join(projects, dir.Name(), e.Name()),
				id:      strings.TrimSuffix(e.Name(), ".jsonl"),
				project: dir.Name(),
				mod:     info.ModTime(),
			})
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].mod.After(out[k].mod) })
	if len(out) > maxSessions {
		out = out[:maxSessions]
	}
	return out, nil
}

// readSession is the lines of the session file at path after since, and
// the texts they quote.
func readSession(ctx context.Context, path string, since time.Time) (lines, private []string) {
	tools := map[string]string{}
	add := func(at time.Time, who, text string) {
		text = oneLine(text)
		if text == "" {
			return
		}
		private = append(private, text)
		if len(text) > maxLineChars {
			text = strings.ToValidUTF8(text[:maxLineChars], "") + "…"
		}
		lines = append(lines, fmt.Sprintf("%s %s: %s", at.UTC().Format("15:04:05"), who, text))
	}
	for e, err := range transcript.ReadFile(ctx, path, nil) {
		if err != nil {
			break
		}
		// The names of tool calls, for the results that come after them.
		if e.Type == transcript.TypeAssistant {
			for _, blk := range e.Message.Blocks {
				if blk.Type == core.BlockToolUse {
					tools[blk.ID] = blk.Name
				}
			}
		}
		if !e.Timestamp.After(since) {
			continue
		}
		var f loopFields
		if raw, ok := e.Extra["loop"]; ok {
			_ = json.Unmarshal(raw, &f)
		}
		switch {
		case e.Type == transcript.TypeUser && e.Source == transcript.SourcePrompt && !f.Hidden && (f.Source == "" || f.Source == "prompt"):
			add(e.Timestamp, "PERSON", textOf(e.Message))
		case e.Type == transcript.TypeUser && e.Source == transcript.SourcePrompt:
			add(e.Timestamp, "PROMPT SENT FOR THE PERSON ("+f.Source+")", textOf(e.Message))
		case e.Type == transcript.TypeUser && e.Source == transcript.SourceNotice && f.Source == "inbox":
			// A message from another of the person's machines (item 456):
			// its words are neither the person's nor gnosh's, and the
			// digest goes to other models, so they are left out.
			add(e.Timestamp, "A MESSAGE FROM ANOTHER MACHINE WAS TOLD TO THE MODEL", "its words are left out")
		case e.Type == transcript.TypeUser && e.Source == transcript.SourceNotice:
			add(e.Timestamp, "GNOSH TO THE MODEL ("+firstNonEmpty(f.Source, "note")+")", textOf(e.Message))
		case e.Type == transcript.TypeUser && e.Source == transcript.SourceToolResults:
			for _, blk := range e.Message.Blocks {
				if blk.Type == core.BlockToolResult && blk.IsError {
					add(e.Timestamp, "TOOL FAILED ("+firstNonEmpty(tools[blk.ToolUseID], "a tool")+")", blockText(blk.Content))
				}
			}
		case e.Type == transcript.TypeAssistant:
			var called []string
			for _, blk := range e.Message.Blocks {
				if blk.Type == core.BlockToolUse {
					called = append(called, blk.Name)
				}
			}
			text := textOf(e.Message)
			if len(called) > 0 {
				text = strings.TrimSpace(text + " [calls " + strings.Join(called, ", ") + "]")
			}
			add(e.Timestamp, "MODEL", text)
		case e.Type == "notice" && f.Source == "inbox":
			// The person's line of a message from another machine quotes
			// its start: left out, as its block is.
			add(e.Timestamp, "GNOSH TOLD THE PERSON ("+firstNonEmpty(f.Level, "info")+")", "a line of the inbox; its words are left out")
		case e.Type == "notice":
			add(e.Timestamp, "GNOSH TOLD THE PERSON ("+firstNonEmpty(f.Level, "info")+")", f.Text)
		case e.Type == "turn":
			add(e.Timestamp, "TURN ENDED", strings.TrimSpace(f.Reason+" "+f.Text))
		case e.Type == transcript.TypeFrame:
			add(e.Timestamp, "MEM "+string(e.Op), strings.TrimSpace(e.Frame+" "+firstNonEmpty(e.Label, e.Result)))
		}
	}
	return lines, private
}

// textOf is the text blocks of a message, joined.
func textOf(m core.Message) string {
	var parts []string
	for _, blk := range m.Blocks {
		if blk.Type == core.BlockText && strings.TrimSpace(blk.Text) != "" {
			parts = append(parts, blk.Text)
		}
	}
	return strings.Join(parts, " ")
}

// blockText is the text of a tool result's blocks.
func blockText(blocks []core.Block) string {
	var parts []string
	for _, blk := range blocks {
		if blk.Text != "" {
			parts = append(parts, blk.Text)
		}
	}
	return strings.Join(parts, " ")
}

// oneLine is s with its runs of white space made single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// firstNonEmpty is the first of ss that is not empty, or "".
func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
