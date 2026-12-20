package ui

import (
	"fmt"
	"path"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/text"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
)

// How the artifacts strip looks (sidepane.go; spec/DECISIONS.md item 466).
// Closed, it is one row, and at its right stand the newest artifact (its
// mark, its name, and where it is, which is a link to its address) and how
// many artifacts there are, with ▾:
//
//	                          ✦ demo video  demo.mp4 ↗   3 artifacts ▾
//
// Open, it drops down into a card at the top right, the newest first:
//
//	╭─ GNOSH · artifacts ─────────────────── 3 ▴ ─╮
//	│ ✦ demo video             demo.mp4 ↗  1.1 MB │
//	│ ✦ gno.land page          gno.land/r/demo ↗  │
//	│ ✧ next video             working…           │
//	╰─ click copies an address · q closes ────────╯
//
// The colours are gnosh's own: the GNOSH wordmark's fade, the reply's
// green for a file, the prompt mark's blue-green for an address and the
// marks that act, the prompt's white for names, grey for the rest. A
// pending artifact's mark twinkles through the wordmark's colours. With
// fewer colours each is the nearest the terminal has (theme.go); with none,
// the marks and the words say it all. An address is underlined, and where
// the terminal knows links (OSC 8) the place shown is a link to it, which
// the terminal's own click opens; elsewhere a click copies it.

// sideHit is a part of the strip a click acts on: on row (from 1), from
// column from to column to (from 1, both included).
type sideHit struct {
	row, from, to int
	// toggle opens or closes the dropdown; item is the artifact a click
	// copies, by its place in the list, or -1.
	toggle bool
	item   int
}

// hitAt is the hit at col, row, if there is one.
func hitAt(hits []sideHit, col, row int) (sideHit, bool) {
	for _, h := range hits {
		if h.row == row && col >= h.from && col <= h.to {
			return h, true
		}
	}
	return sideHit{}, false
}

// sideCardMost is the most rows the open dropdown takes, its two borders
// included.
const sideCardMost = 14

// sideCardWidth and sideCardLeast are the widest and the narrowest the open
// dropdown is: between them, as wide as its artifacts need.
const (
	sideCardWidth = 64
	sideCardLeast = 44
)

// sideStyle is the strip's look, made from the session's theme.
type sideStyle struct {
	th *Theme
	// file and link are the marks of a delivered file and of a link;
	// address is a place to open; name an artifact's name; accent the
	// marks that act (the count, ▾ and ▴); good what a copy says; border
	// the card's frame.
	file, link, address, name, accent, good, border, quiet, italic text.Style
}

func newSideStyle(th *Theme) sideStyle {
	plain := text.Style{}.In(th.Profile)
	pal := th.Palette
	st := sideStyle{
		th:      th,
		file:    plain.Fg(pal.Reply),
		link:    plain.Fg(pal.Aqua),
		address: plain.Fg(pal.Aqua).Underline(),
		name:    plain.Fg(pal.Prompt).Bold(),
		accent:  plain.Fg(pal.Aqua).Bold(),
		good:    plain.Fg(pal.Reply).Bold(),
		border:  th.Quiet,
		quiet:   th.Quiet,
		italic:  th.Quiet.Italic(),
	}
	if th.Profile == text.TrueColor {
		// A frame of the prompt mark's blue-green, half gone to grey.
		st.border = plain.Fg(text.Blend(pal.Aqua, pal.Grey, 0.6))
	}
	return st
}

// twinkle is the mark of a pending artifact at frame: it turns between ✧ and
// ✦ through the wordmark's colours.
func (st sideStyle) twinkle(frame int) string {
	mark := st.th.PendingMark
	if frame%2 == 1 {
		mark = st.th.DeliverMark
	}
	stops := st.th.WordmarkStops
	if len(stops) == 0 || st.th.Profile == text.NoColor {
		return st.quiet.Render(mark)
	}
	return text.Style{}.In(st.th.Profile).Fg(stops[frame%len(stops)]).Render(mark)
}

// mark is an artifact's mark at frame.
func (st sideStyle) mark(it sideItem, frame int) string {
	switch {
	case !it.Delivered() || it.Pending:
		return st.twinkle(frame)
	case it.Link():
		return st.link.Render(st.th.DeliverMark)
	}
	return st.file.Render(st.th.DeliverMark)
}

// sideWhere is where an artifact is, as few words as say it: its file's
// name, or for a link its address without the scheme; "" for a claim.
func sideWhere(it sideItem) string {
	switch {
	case it.Path != "" && it.Host != "":
		return editor.Visible(path.Base(it.Path)) + " on " + oneLine(it.Host)
	case it.Path != "":
		return editor.Visible(path.Base(it.Path))
	case it.URL != "":
		u := strings.TrimPrefix(strings.TrimPrefix(it.URL, "https://"), "http://")
		return editor.Visible(strings.TrimSuffix(u, "/"))
	}
	return ""
}

// bytesText says how big a file is, in a few characters.
func bytesText(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.0f KB", float64(n)/1000)
	case n < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// cut is plain text in at most w cells, with … at its end when it was cut.
func cut(m text.Metrics, s string, w int) string {
	if w <= 0 {
		return ""
	}
	if m.Width(s) <= w {
		return s
	}
	return m.Truncate(s, w, "…")
}

// pad is styled text made w cells wide with blanks at its end.
func pad(m text.Metrics, s string, w int) string {
	if n := m.VisibleWidth(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// place draws where an artifact is, in at most w cells: underlined, a link
// to its address where it has one, with ↗ after it; "working…" for one that
// is pending.
func (st sideStyle) place(m text.Metrics, it sideItem, w int) string {
	if !it.Delivered() || it.Pending && it.URL == "" {
		return st.italic.Render(cut(m, "working…", w))
	}
	where := sideWhere(it)
	if it.URL == "" {
		return st.quiet.Render(cut(m, where, w))
	}
	shown := st.address.Render(cut(m, where, w-2)) + st.link.Render(" ↗")
	if strings.HasPrefix(it.URL, "http://") || strings.HasPrefix(it.URL, "https://") {
		shown = st.th.Profile.Hyperlink(it.URL, shown)
	}
	return shown
}

// count says how many artifacts there are.
func artifactCount(n int) string {
	if n == 1 {
		return "1 artifact"
	}
	return fmt.Sprintf("%d artifacts", n)
}

// sideBadge lays out the strip closed: one row cols wide, with the newest
// artifact and how many there are at its right, the count opening the
// dropdown. note, when not "", stands in the newest artifact's place.
func sideBadge(th *Theme, m text.Metrics, items []sideItem, cols, frame int, note string) (string, []sideHit) {
	st := newSideStyle(th)
	type part struct {
		text   string
		item   int
		toggle bool
	}
	lay := func(nameW int, where, long bool) []part {
		var ps []part
		switch {
		case note != "":
			ps = append(ps, part{text: st.good.Render(oneLine(note)), item: -1})
		case len(items) == 0:
			ps = append(ps, part{text: st.quiet.Render("no artifacts yet"), item: -1})
		default:
			n := len(items) - 1
			it := items[n]
			s := st.mark(it, frame) + " " + st.name.Render(cut(m, oneLine(it.Label), nameW))
			if where {
				s += "  " + st.place(m, it, 30)
			}
			ps = append(ps, part{text: s, item: n})
		}
		count := fmt.Sprint(len(items))
		if long {
			count = artifactCount(len(items))
		}
		ps = append(ps, part{text: "   " + st.accent.Render(count+" ▾") + " ", item: -1, toggle: true})
		return ps
	}
	var ps []part
	width := func() int {
		w := 0
		for _, p := range ps {
			w += m.VisibleWidth(p.text)
		}
		return w
	}
	// What does not fit goes, the least needed first.
	for _, try := range []struct {
		nameW       int
		where, long bool
	}{{28, true, true}, {16, true, true}, {16, false, true}, {10, false, false}, {0, false, false}} {
		ps = lay(try.nameW, try.where, try.long)
		if width() <= cols {
			break
		}
	}
	if width() > cols {
		ps = ps[len(ps)-1:]
	}
	at := max(cols-width(), 0)
	row := strings.Repeat(" ", at)
	var hits []sideHit
	for _, p := range ps {
		w := m.VisibleWidth(p.text)
		if (p.item >= 0 || p.toggle) && at < cols {
			hits = append(hits, sideHit{row: 1, from: at + 1, to: min(at+w, cols), toggle: p.toggle, item: p.item})
		}
		row += p.text
		at += w
	}
	// (A pane narrower than the count cuts it.)
	return fit(m, row, cols), hits
}

// sideCard lays out the strip open: rows rows cols wide, with a card at the
// top right that heads them (the wordmark, how many artifacts there are and
// ▴, which closes it), lists the artifacts, the newest first from the top'th,
// and ends with what a click does, or note.
func sideCard(th *Theme, m text.Metrics, items []sideItem, cols, rows, top, frame int, note string) ([]string, []sideHit) {
	st := newSideStyle(th)
	// As wide as the artifacts need, from sideCardLeast to sideCardWidth.
	sizeW := 0
	needName, needPlace := 8, m.Width("working…")
	for _, it := range items {
		sizeW = max(sizeW, len(bytesText(it.Size)))
		needName = max(needName, m.Width(oneLine(it.Label)))
		needPlace = max(needPlace, m.Width(sideWhere(it))+2)
	}
	if sizeW > 0 {
		sizeW++ // (a blank before it)
	}
	w := min(cols-1, sideCardWidth, max(4+2+needName+2+needPlace+sizeW, sideCardLeast))
	if w < 24 {
		w = cols
	}
	x0 := max(cols-w-1, 0)
	lead := strings.Repeat(" ", x0)
	inner := w - 4
	var lines []string
	var hits []sideHit
	row := func(s string) { lines = append(lines, lead+s) }
	fill := func(n int) string { return st.border.Render(strings.Repeat("─", max(n, 1))) }

	// The head.
	left := st.border.Render("╭─ ") + th.wordmark() + st.quiet.Render(" · ") + st.name.Render("artifacts") + " "
	right := " " + st.accent.Render(fmt.Sprintf("%d ▴", len(items))) + st.border.Render(" ─╮")
	row(left + fill(w-m.VisibleWidth(left)-m.VisibleWidth(right)) + right)
	hits = append(hits, sideHit{row: 1, from: x0 + 1, to: x0 + w, toggle: true, item: -1})

	// The artifacts, a row each. The places stand in a column after the
	// names: as wide as the widest needs, unless the names would get less
	// than they need and the places more than 45 in a hundred of the room.
	body := max(rows-2, 1)
	rest := inner - 2 - sizeW
	placeW := min(needPlace, max(rest*45/100, rest-2-needName))
	nameW := rest - placeW - 2
	for i := range body {
		n := len(items) - 1 - (top + i)
		switch {
		case len(items) == 0 && i == 0:
			row(st.border.Render("│ ") + pad(m, st.quiet.Render("none yet: what gnosh delivers comes here"), inner) + st.border.Render(" │"))
		case n < 0:
			row(st.border.Render("│") + strings.Repeat(" ", w-2) + st.border.Render("│"))
		default:
			it := items[n]
			s := st.mark(it, frame) + " " + pad(m, st.name.Render(cut(m, oneLine(it.Label), nameW)), nameW) + "  " +
				pad(m, st.place(m, it, placeW), placeW)
			if sizeW > 0 {
				size := bytesText(it.Size)
				s += strings.Repeat(" ", sizeW-len(size)) + st.quiet.Render(size)
			}
			row(st.border.Render("│ ") + pad(m, s, inner) + st.border.Render(" │"))
			hits = append(hits, sideHit{row: len(lines), from: x0 + 1, to: x0 + w, item: n})
		}
	}

	// The foot.
	hint := st.quiet.Render("click copies an address · q closes")
	if len(items) > top+body || top > 0 {
		hint = st.quiet.Render("↑↓ more · click copies · q closes")
	}
	if note != "" {
		hint = st.good.Render(oneLine(note))
	}
	hint = fit(m, hint, w-6)
	foot := st.border.Render("╰─ ") + hint + " "
	row(foot + fill(w-m.VisibleWidth(foot)-1) + st.border.Render("╯"))
	// (A pane narrower than a card can be cuts it.)
	for i, l := range lines {
		lines[i] = fit(m, l, cols)
	}
	return lines, hits
}

// sideRows is how many rows the strip wants: one closed; open, the card's
// two borders and a row for each artifact, at most sideCardMost and half of
// most, the rows of the window it shares.
func sideRows(open bool, items, most int) int {
	if !open {
		return 1
	}
	return max(min(2+max(items, 1), sideCardMost, most/2), 3)
}
