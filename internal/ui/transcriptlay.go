package ui

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/markdown"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// How the transcript view (transcript.go) lays the conversation out: its
// rows, and where on them the words are that the find bar searches
// (findtext.go).

// viewTail lays out the reply that is arriving, its reasoning and what there
// is of its answer, and says where their words are on the rows, the first of
// them row row of the view.
func (s *session) viewTail(width, row int) (lines []string, words []*passage) {
	think, said := s.reply.think.String(), s.reply.said.String()
	if strings.TrimSpace(think+said) == "" {
		return nil, nil
	}
	lines = []string{s.th.Quiet.Render(fit(s.m, "─ now ─", width))}
	add := func(kind passageKind, rows []string, runs []text.Run) {
		if len(runs) > 0 {
			words = append(words, &passage{kind: kind, entry: len(s.view.log.entries), piece: len(words) + 1, arriving: true,
				lines: rows, row: row + len(lines), runs: runs})
		}
		lines = append(lines, rows...)
	}
	rows, runs := thoughtRuns(&s.th, s.m, think, width)
	add(passThought, rows, runs)
	if strings.TrimSpace(said) != "" {
		rows, runs = markdown.RenderRuns(said, s.transcriptLook(width, true).markdown())
		add(passWords, rows, runs)
	}
	return lines, words
}

// thoughtLines lays out reasoning, its blank lines left out.
func thoughtLines(th *Theme, m text.Metrics, words string, width int) []string {
	lines, _ := thoughtRuns(th, m, words, width)
	return lines
}

// thoughtRuns is thoughtLines, with where the words are on the lines.
func thoughtRuns(th *Theme, m text.Metrics, words string, width int) ([]string, []text.Run) {
	return wordRows(m, words, th.Thinking.Render, width, th.Quiet.Render(th.ThinkMark)+" ", "  ", true)
}

// wordRows lays out outside text, safe to draw, a row per line of it,
// wrapped: first leads its first row and rest the others. With prose, blank
// lines are left out. The runs are where its words are on the rows, with
// those of first (a label) and without its marks.
func wordRows(m text.Metrics, words string, style func(string) string, width int, first, rest string, prose bool) (lines []string, runs []text.Run) {
	lead := first
	for _, l := range safeLines(words) {
		if prose && strings.TrimSpace(l) == "" {
			continue
		}
		rows, on := wrapRuns(m, style(l), width, lead, rest)
		if len(lines) == 0 {
			on[0].From = marksWidth(m, first)
		}
		for i := range on {
			on[i].Line += len(lines)
		}
		lines, runs = append(lines, rows...), append(runs, on...)
		lead = rest
	}
	return lines, runs
}

// marksWidth is how many cells the marks and blanks at the start of lead
// take, up to its first word if it has any.
func marksWidth(m text.Metrics, lead string) int {
	plain := text.Strip(lead)
	if i := strings.IndexFunc(plain, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }); i >= 0 {
		plain = plain[:i]
	}
	return m.Width(plain)
}

// transcriptLines lays entries out at width: their lines, and the rows
// the person's prompts start at. With all, nothing is cut.
func (s *session) transcriptLines(entries []app.TranscriptEntry, width int, all bool) (lines []string, prompts []int) {
	l := transcriptLog{look: s.transcriptLook(width, all)}
	l.update(entries)
	return l.lines, l.prompts
}

// layTranscript is transcriptLines in the look th. showAll is the key
// that shows a long part whole, named under one that is cut, or "".
func layTranscript(th *Theme, m text.Metrics, entries []app.TranscriptEntry, width int, all bool, showAll string) (lines []string, prompts []int) {
	l := transcriptLog{look: transcriptLook{th: th, m: m, width: width, all: all, showAll: showAll}}
	l.update(entries)
	return l.lines, l.prompts
}

// transcriptLook is how the transcript is laid out: layTranscript.
type transcriptLook struct {
	th      *Theme
	m       text.Metrics
	width   int
	all     bool
	showAll string
}

// markdown is the look of an answer.
func (l transcriptLook) markdown() markdown.Options {
	return markdown.Options{Width: l.width, Profile: l.th.Profile, Theme: l.th.Markdown, Metrics: l.m}
}

// transcriptLook is the session's look at width.
func (s *session) transcriptLook(width int, all bool) transcriptLook {
	return transcriptLook{th: &s.th, m: s.m, width: width, all: all, showAll: s.keyHint("transcript:toggleShowAll", "Ctrl+E")}
}

// transcriptLog is the conversation laid out for the transcript view, an
// entry at a time. An entry stays laid out while more is added after it, so
// that a long session costs no more to follow, or to search, than a short
// one.
type transcriptLog struct {
	look    transcriptLook
	entries []laidEntry
	// lines are the rows of all of them, passages what a search reads there,
	// prompts the rows the person's prompts start at, and at where each of
	// those is in the entries.
	lines       []string
	passages    []*passage
	prompts, at []int
}

// laidEntry is one entry as it was laid out: from what, the results of its
// calls among it, and where its rows and its passages begin in the log's.
type laidEntry struct {
	entry      app.TranscriptEntry
	results    []core.Block
	row, first int
}

// update lays out what is new in entries, and anew what changed: from the
// first entry on that is not as it was.
func (l *transcriptLog) update(entries []app.TranscriptEntry) {
	// Each call is shown with its result, which comes in the entry after
	// the reply that made the call.
	results := map[string]core.Block{}
	for i := range entries {
		if entries[i].Kind != "results" {
			continue
		}
		for _, b := range entries[i].Message.Blocks {
			if b.Type == core.BlockToolResult {
				results[b.ToolUseID] = b
			}
		}
	}
	y := laying{transcriptLook: l.look, results: results, shown: map[string]bool{}, log: l}
	y.width = max(y.width, 10)
	kept := 0
	for kept < len(l.entries) && kept < len(entries) {
		had := resultsOf(&entries[kept], results)
		if e := &l.entries[kept]; !sameEntry(&e.entry, &entries[kept]) || !sameBlocks(e.results, had) {
			break
		}
		for i := range had {
			y.shown[had[i].ToolUseID] = true
		}
		kept++
	}
	if kept < len(l.entries) {
		e := l.entries[kept]
		l.lines, l.passages, l.entries = l.lines[:e.row], l.passages[:e.first], l.entries[:kept]
		for n := len(l.at); n > 0 && l.at[n-1] >= kept; n-- {
			l.prompts, l.at = l.prompts[:n-1], l.at[:n-1]
		}
	}
	for i := kept; i < len(entries); i++ {
		e := &entries[i]
		l.entries = append(l.entries, laidEntry{entry: *e, results: resultsOf(e, results), row: len(l.lines), first: len(l.passages)})
		if e.Kind == "prompt" {
			l.prompts, l.at = append(l.prompts, len(l.lines)), append(l.at, i)
		}
		y.entry(e)
	}
}

// resultsOf are the results of the calls an entry made, those that are
// there.
func resultsOf(e *app.TranscriptEntry, results map[string]core.Block) (out []core.Block) {
	if e.Kind != "reply" {
		return nil
	}
	for i := range e.Message.Blocks {
		if b := &e.Message.Blocks[i]; b.Type == core.BlockToolUse {
			if r, ok := results[b.ID]; ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// sameEntry reports whether two entries say the same. What an entry says is
// not changed once it is written, so where both keep it in the same place
// that is seen at once, however long it is.
func sameEntry(a, b *app.TranscriptEntry) bool {
	return a.Kind == b.Kind && a.Time.Equal(b.Time) && a.Text == b.Text &&
		a.Hidden == b.Hidden && a.Source == b.Source && a.Model == b.Model &&
		a.Level == b.Level && a.Op == b.Op && a.Frame == b.Frame && a.Label == b.Label &&
		a.Stop == b.Stop && a.Closed == b.Closed && sameBlocks(a.Message.Blocks, b.Message.Blocks)
}

// sameBlocks is sameEntry for blocks.
func sameBlocks(a, b []core.Block) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 || &a[0] == &b[0] {
		return true
	}
	for i := range a {
		x, y := &a[i], &b[i]
		if x.Type != y.Type || x.Text != y.Text || x.ID != y.ID || x.Name != y.Name || x.ToolUseID != y.ToolUseID ||
			x.IsError != y.IsError || x.MediaType != y.MediaType || !bytes.Equal(x.Input, y.Input) || !sameBlocks(x.Content, y.Content) {
			return false
		}
	}
	return true
}

// laying lays entries out, and adds them to the log.
type laying struct {
	transcriptLook
	// results are the results of the calls, by the call's id, and shown the
	// calls that were shown with theirs.
	results map[string]core.Block
	shown   map[string]bool
	log     *transcriptLog
	// piece is how many texts the entry has so far (passage.piece).
	piece int
}

// add adds rows with no words a search is for.
func (y *laying) add(rows ...string) { y.log.lines = append(y.log.lines, rows...) }

// say adds rows, and the words on them as a passage of a kind.
func (y *laying) say(kind passageKind, rows []string, runs []text.Run) {
	if len(runs) > 0 {
		y.log.passages = append(y.log.passages, &passage{kind: kind, entry: len(y.log.entries) - 1, piece: y.piece, lines: rows, row: len(y.log.lines), runs: runs})
	}
	y.piece++
	y.add(rows...)
}

// part is say for a long part, cut at viewPart rows until everything is
// shown.
func (y *laying) part(kind passageKind, rows []string, runs []text.Run) {
	if y.all || len(rows) <= viewPart {
		y.say(kind, rows, runs)
		return
	}
	for len(runs) > 0 && runs[len(runs)-1].Line >= viewPart {
		runs = runs[:len(runs)-1]
	}
	y.say(kind, rows[:viewPart:viewPart], runs)
	more := "    … " + count(len(rows)-viewPart, "more line", "more lines")
	if y.showAll != "" {
		more += ": " + y.showAll + " shows all"
	}
	y.add(y.th.Quiet.Render(more))
}

// words is wordRows at the view's width.
func (y *laying) words(words string, style func(string) string, first, rest string, prose bool) ([]string, []text.Run) {
	return wordRows(y.m, words, style, y.width, first, rest, prose)
}

// asIs draws words in no style of their own.
func asIs(l string) string { return l }

// call adds a call, with its input and its result.
func (y *laying) call(b core.Block) {
	th := y.th
	rows, runs := wrapRuns(y.m, th.Tool.Render(th.ToolMark)+" "+th.ToolName.Render(oneLine(b.Name)), y.width, "", "  ")
	runs[0].From = y.m.Width(th.ToolMark) + 1
	y.say(passTool, rows, runs)
	rows, runs = y.words(viewJSON(b.Input), th.Quiet.Render, "    ", "    ", false)
	y.part(passTool, rows, runs)
	r, ok := y.results[b.ID]
	if !ok {
		y.piece++ // (Its place, for when it comes.)
		return
	}
	y.shown[b.ID] = true
	style, first := asIs, "  "+th.ResultMark+" "
	if r.IsError {
		style, first = th.Fail.Render, "  "+th.Fail.Render(th.FailMark)+" "
	}
	rows, runs = y.words(resultText(r), style, first, "    ", false)
	if len(rows) == 0 {
		y.add("  " + th.ResultMark + " " + th.Quiet.Render("(nothing)"))
		y.piece++
		return
	}
	y.part(passTool, rows, runs)
}

// entry adds an entry.
func (y *laying) entry(e *app.TranscriptEntry) {
	y.piece = 0
	th, m, quiet := y.th, y.m, y.th.Quiet.Render
	when := e.Time.Local().Format("15:04:05")
	switch e.Kind {
	case "prompt":
		texts := blockTexts(e.Message)
		mark := th.Prompt.Render(th.PromptMark)
		if e.Hidden {
			mark = quiet(th.PromptMark)
		}
		if len(texts) == 0 {
			y.add(mark + quiet(when))
			return
		}
		rows, runs := y.words(texts[0], asIs, mark, strings.Repeat(" ", m.Width(th.PromptMark)), false)
		y.say(passWords, rows, runs)
		// The rest came with the prompt: what gnosh and the hooks added.
		for _, t := range texts[1:] {
			rows, runs := y.words(unwrapped(t), quiet, "  + ", "    ", false)
			y.part(passWords, rows, runs)
		}
	case "reply":
		y.head(e, when)
		for _, b := range e.Message.Blocks {
			switch b.Type {
			case core.BlockThinking:
				rows, runs := thoughtRuns(th, m, b.Text, y.width)
				y.say(passThought, rows, runs)
			case core.BlockText:
				rows, runs := markdown.RenderRuns(b.Text, y.markdown())
				y.say(passWords, rows, runs)
			case core.BlockToolUse:
				y.call(b)
			}
		}
	case "results":
		// A result whose call the view did not show (its reply was cut
		// off), and what came with the results.
		for _, b := range e.Message.Blocks {
			switch {
			case b.Type == core.BlockToolResult && !y.shown[b.ToolUseID]:
				rows, runs := y.words(resultText(b), asIs, quiet("  "+th.ResultMark+" "+oneLine(b.ToolUseID)+": "), "    ", false)
				y.part(passTool, rows, runs)
			case b.Type == core.BlockText:
				rows, runs := y.words(unwrapped(b.Text), quiet, "  + ", "    ", false)
				y.part(passWords, rows, runs)
			}
		}
	case "hook":
		for _, t := range blockTexts(e.Message) {
			rows, runs := y.words(unwrapped(t), quiet, "  hook: ", "    ", false)
			y.part(passWords, rows, runs)
		}
	case "notice":
		if e.Text != "" {
			label := th.NoteLabel.Render("note:")
			switch e.Level {
			case agent.LevelWarning:
				label = th.WarnLabel.Render("warning:")
			case agent.LevelError:
				label = th.ErrorLabel.Render("error:")
			}
			rows, runs := y.words(e.Text, asIs, label+" ", "  ", true)
			y.say(passWords, rows, runs)
			return
		}
		for _, t := range blockTexts(e.Message) {
			rows, runs := y.words(unwrapped(t), quiet, "  gnosh: ", "    ", false)
			y.part(passWords, rows, runs)
		}
	case "summary":
		rows, runs := y.words(e.Text, quiet, "※ what came before, in short: ", "  ", true)
		y.part(passWords, rows, runs)
	case "frame":
		var rows []string
		var runs []text.Run
		switch e.Op {
		case "push":
			rows, runs = y.words(e.Frame+": "+strings.TrimPrefix(e.Label, "asked: "), quiet, "⇥ step ", "  ", true)
		case "pop":
			rows, runs = y.words(e.Frame+" done: "+e.Text, quiet, "⇤ step ", "  ", true)
		case "aside":
			rows, runs = y.words(e.Label, quiet, "⋯ a side question left what the model is sent: ", "  ", true)
		case "move":
			rows, runs = y.words(e.Frame+" is now "+e.Text, quiet, "⇄ step ", "  ", true)
		default:
			rows = []string{quiet(fit(m, "⋯ older work slid out of what the model is sent", y.width))}
		}
		y.say(passWords, rows, runs)
	}
}

// head adds the row over a reply: when it was written, the model, and how it
// ended when it was cut short. A search reads the time and the end, and not
// the model's name, which would be a match over every reply.
func (y *laying) head(e *app.TranscriptEntry, when string) {
	const mark = "─ "
	m, sep := y.m, y.th.Sep
	head, end := mark+when, ""
	if e.Model != "" {
		head += sep + e.Model
	}
	switch {
	case e.Stop == core.StopCancelled && e.Closed:
		end = "cut off when the session closed"
	case e.Stop == core.StopCancelled:
		// What arrived before the person stopped it: often a thought cut
		// off half way (spec/DECISIONS.md item 476).
		end = "stopped by you"
	case e.Stop == core.StopError:
		end = "cut off when the request failed"
	}
	at := m.Width(mark)
	runs := []text.Run{{From: at, To: at + len(when)}}
	if end != "" {
		at = m.Width(head + sep)
		runs = append(runs, text.Run{From: at, To: at + len(end)})
		head += sep + end
	}
	y.say(passWords, []string{y.th.Quiet.Render(fit(m, head+" ─", y.width))}, runs)
}
