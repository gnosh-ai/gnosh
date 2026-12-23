package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// longChat is a conversation of that many replies, each with a thought, an
// answer and a command with a hundred lines of output: about 8 KB a reply.
func longChat(replies int) []app.TranscriptEntry {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	words := strings.Fields("the server keeps a save point at every cut so that the next request reads only what is new and the sandbox stops the command before it can write anything outside of its own folder while the person is away from the machine")
	say := func(n, seed int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			b.WriteString(words[(i*7+seed)%len(words)])
			if i%17 == 16 {
				b.WriteString(".\n")
			} else {
				b.WriteByte(' ')
			}
		}
		return b.String()
	}
	var out []app.TranscriptEntry
	for i := range replies {
		t := at.Add(time.Duration(i) * time.Minute)
		if i%12 == 0 {
			out = append(out, app.TranscriptEntry{Kind: "prompt", Time: t, Message: core.UserText("please look into " + say(120, i))})
		}
		id := fmt.Sprintf("c%d", i)
		out = append(out, app.TranscriptEntry{Kind: "reply", Time: t, Model: "local/model", Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
			{Type: core.BlockThinking, Text: say(800, i)},
			core.Text("## Step " + fmt.Sprint(i) + "\n\n" + say(600, i+3) + "\n\n- one `code` item\n- **two**\n"),
			core.ToolUse(id, "Bash", json.RawMessage(`{"command":"go test ./internal/`+words[i%len(words)]+`/... 2>&1 | tail -100","timeout":120000}`)),
		}}})
		var r strings.Builder
		for l := range 100 {
			fmt.Fprintf(&r, "%s:%d: %s\n", "internal/ui/file.go", l, say(40, i+l))
		}
		out = append(out, app.TranscriptEntry{Kind: "results", Time: t, Message: core.Message{Role: core.RoleUser, Blocks: []core.Block{
			core.ToolResultBlock(id, core.ToolResult{Content: []core.Block{core.Text(r.String())}}),
		}}})
	}
	return out
}

// BenchmarkTranscript lays a session of 2000 replies (16 MB) out for the
// transcript view, whole; adds the last reply and its result to the rest,
// already laid out, as the view does while the session works; and searches it,
// for the first time and again.
func BenchmarkTranscript(b *testing.B) {
	th := DefaultTheme(text.TrueColor)
	look := transcriptLook{th: &th, width: 134, all: true}
	entries := longChat(2000)
	b.Run("open", func(b *testing.B) {
		for b.Loop() {
			l := transcriptLog{look: look}
			l.update(entries)
			b.ReportMetric(float64(len(l.lines)), "rows")
		}
	})
	l := transcriptLog{look: look}
	l.update(entries)
	b.Run("grow", func(b *testing.B) {
		for b.Loop() {
			l.update(entries[:len(entries)-2])
			l.update(entries)
		}
	})
	for _, opt := range []findOptions{{}, {regex: true}} {
		search := func(query string) (n int) {
			pt, err := newPattern(query, opt)
			if err != nil {
				b.Fatal(err)
			}
			for _, p := range l.passages {
				p.make(text.Metrics{})
				n += len(pt.in(p))
			}
			return n
		}
		b.Run(fmt.Sprintf("find first/regex=%v", opt.regex), func(b *testing.B) {
			for b.Loop() {
				for _, p := range l.passages {
					p.made, p.lower = false, ""
				}
				b.ReportMetric(float64(search("sandbox")), "matches")
			}
		})
		b.Run(fmt.Sprintf("find again/regex=%v", opt.regex), func(b *testing.B) {
			for b.Loop() {
				search("sandbox stops")
			}
		})
	}
}
