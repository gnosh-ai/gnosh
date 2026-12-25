package ui

import (
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/text"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
)

// How gnosh's bar looks (sidepane.go; spec/DECISIONS.md items 466 and 470).
// Closed, it is one row: the GNOSH wordmark at its left, and at its right
// the newest artifact (its mark, its name, and where it is, which is a link
// to its address), how many artifacts there are, and the day and the time
// where gnosh runs, with ▾:
//
//	 GNOSH         ✦ demo video  demo.mp4 ↗   3 artifacts   Sat Dec 19 17:31 PST ▾
//
// Open, it drops down into a card at the top right: the day in full, the
// day in the Hebrew calendar (hebrew.go), the last login (lastlogin.go), and
// the artifacts, the newest first:
//
//	╭─ GNOSH ─────────────────────────────────────── ▴ ─╮
//	│ Saturday, December 19, 2026 · 17:31 PST            │
//	│ 9 Tevet 5787 · 5952 with the missing years         │
//	│ Last login: Sat Dec 19 17:02 from 198.51.100.4     │
//	├─ 3 artifacts ──────────────────────────────────────┤
//	│ ✧ next video             working…                  │
//	│ ✦ demo video             demo.mp4 ↗         1.1 MB │
//	│ ✦ gno.land page          gno.land/r/demo ↗         │
//	╰─ click copies an address · ▴ closes ───────────────╯
//
// With tmux's mouse off, as it is unless the person turned it on, no click
// reaches the card while the keys are in gnosh's pane. Its foot then says what
// the keys do, once tmux's own have taken them there:
//
//	╰─ q closes ─────────────────────────────────────────╯
//
// The colours are gnosh's own: the GNOSH wordmark's fade, the reply's green
// for a file, the prompt mark's blue-green for an address and the marks
// that act, the prompt's white for names, the fade's gold for the Hebrew
// date, grey for the rest. A pending artifact's mark twinkles through the
// wordmark's colours, and now and then a glint runs over the wordmark
// (sideView's glint). With fewer colours each is the nearest the terminal
// has (theme.go), and the glint lights a letter at a time; with none, the
// marks and the words say it all, and nothing glints. An address is
// underlined, and where the terminal knows links (OSC 8) the place shown is
// a link to it, which the terminal's own click opens; elsewhere a click
// copies it.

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
const sideCardMost = 18

// sideCardWidth and sideCardLeast are the widest and the narrowest the open
// dropdown is: between them, as wide as what it says needs.
const (
	sideCardWidth = 64
	sideCardLeast = 44
)

// barClocks are the ways the closed bar says the day and the time, the
// longest first: it takes the longest it has room for.
var barClocks = []string{"Mon Jan 2 15:04 MST", "Mon Jan 2 15:04", "Mon 15:04", "15:04"}

// sideStyle is the strip's look, made from the session's theme.
type sideStyle struct {
	th *Theme
	// file and link are the marks of a delivered file and of a link;
	// address is a place to open; name an artifact's name; accent the
	// marks that act (the count, ▾ and ▴); good what a copy says; gold the
	// Hebrew date; border the card's frame.
	file, link, address, name, accent, good, gold, border, quiet, italic text.Style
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
		gold:    plain.Fg(pal.Sun),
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

// logo is the wordmark with a glint at x, counted in letters from its first
// (NaN for none): in full colour the letters near it are lit towards the
// prompt's white, and with fewer colours the letter under it takes the
// names' style. With no colour nothing glints. With no glint it is the
// wordmark as the session's header draws it.
func (st sideStyle) logo(x float64) string {
	th := st.th
	if math.IsNaN(x) || th.Profile == text.NoColor || th.Name == "" {
		return th.wordmark()
	}
	var letters []string
	for g := range text.Graphemes(th.Name) {
		letters = append(letters, g)
	}
	n := len(letters)
	full := th.Profile == text.TrueColor && len(th.WordmarkStops) > 0
	var out strings.Builder
	for i, g := range letters {
		d := float64(i) - x
		near := math.Exp(-d * d / 1.2)
		switch {
		case full:
			// The fade's own colour there, as the wordmark has it, lit.
			base := stopAt(th.WordmarkStops, float64(i)/float64(max(n-1, 1)))
			out.WriteString(th.Wordmark.Fg(text.Blend(base, th.Palette.Prompt, 0.8*near)).Render(g))
		case near > 0.5:
			out.WriteString(st.name.Render(g))
		case len(th.WordmarkPlain) > 0:
			out.WriteString(th.WordmarkPlain[min(i, len(th.WordmarkPlain)-1)].Render(g))
		default:
			out.WriteString(th.Wordmark.Render(g))
		}
	}
	return out.String()
}

// stopAt is the colour at, from 0 to 1, along stops spread evenly, as the
// wordmark's fade has it there.
func stopAt(stops []text.Color, at float64) text.Color {
	if len(stops) == 1 {
		return stops[0]
	}
	at = min(max(at, 0), 1) * float64(len(stops)-1)
	i := min(int(at), len(stops)-2)
	return text.Blend(stops[i], stops[i+1], at-float64(i))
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
	case n < 999_500: // (What would round to 1000 KB is 1.0 MB.)
		return fmt.Sprintf("%.0f KB", float64(n)/1000)
	case n < 999_950_000: // (What would round to 1000.0 MB is 1.0 GB.)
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

// dayLines are what the open bar says of the day, from its top: the day and
// the time where gnosh runs, with its zone; the day in the Hebrew calendar;
// and login, the last login as lastLogin says it, when it is known.
func dayLines(now time.Time, login string) []string {
	lines := []string{now.Format("Monday, January 2, 2006 · 15:04 MST")}
	if h := hebrewText(now); h != "" {
		lines = append(lines, h)
	}
	if login != "" {
		lines = append(lines, login)
	}
	return lines
}

// sideBadge lays out the bar closed: one row cols wide, with the wordmark at
// its left, and at its right the newest artifact, how many there are, and
// the day and the time at now, with ▾. The wordmark, the count and the time
// open the dropdown, and a click on the artifact copies it. note, when not
// "", stands in the newest artifact's place; glint is where a glint is on
// the wordmark (NaN for none).
func sideBadge(th *Theme, m text.Metrics, items []sideItem, cols, frame int, note string, now time.Time, glint float64) (string, []sideHit) {
	st := newSideStyle(th)
	type part struct {
		text   string
		item   int
		toggle bool
	}
	// A way to lay the row out: how much of the newest artifact's name it
	// shows (0 for none of it), whether its place and the count, and the
	// count's words; which of barClocks (one past them for none); and
	// whether the wordmark.
	type try struct {
		nameW              int
		where, count, long bool
		clock              int
		logo               bool
	}
	lay := func(t try) (left, right []part) {
		if t.logo {
			left = append(left, part{text: " " + st.logo(glint), item: -1, toggle: true})
		}
		gap := func() {
			if len(right) > 0 {
				right = append(right, part{text: "   ", item: -1})
			}
		}
		switch {
		case t.nameW == 0:
		case note != "":
			right = append(right, part{text: st.good.Render(oneLine(note)), item: -1})
		case len(items) > 0:
			n := len(items) - 1
			it := items[n]
			s := st.mark(it, frame) + " " + st.name.Render(cut(m, oneLine(it.Label), t.nameW))
			if t.where {
				s += "  " + st.place(m, it, 30)
			}
			right = append(right, part{text: s, item: n})
		}
		if t.count && len(items) > 0 {
			c := fmt.Sprint(len(items))
			if t.long {
				c = artifactCount(len(items))
			}
			gap()
			right = append(right, part{text: st.accent.Render(c), item: -1, toggle: true})
		}
		gap()
		tail := st.accent.Render("▾")
		if t.clock < len(barClocks) {
			tail = st.quiet.Render(now.Format(barClocks[t.clock])) + " " + tail
		}
		right = append(right, part{text: tail, item: -1, toggle: true}, part{text: " ", item: -1})
		return left, right
	}
	width := func(ps []part) int {
		w := 0
		for _, p := range ps {
			w += m.VisibleWidth(p.text)
		}
		return w
	}
	// What does not fit goes, the least needed first: the artifact's
	// place, the zone, the count's words and the date, the artifact, the
	// count, the wordmark, and last the time.
	var left, right []part
	for _, t := range []try{
		{28, true, true, true, 0, true},
		{16, true, true, true, 0, true},
		{16, false, true, true, 0, true},
		{16, false, true, true, 1, true},
		{10, false, true, false, 2, true},
		{0, false, true, false, 2, true},
		{0, false, false, false, 3, true},
		{0, false, false, false, 3, false},
		{0, false, false, false, len(barClocks), false},
	} {
		left, right = lay(t)
		gapW := 0
		if len(left) > 0 {
			gapW = 1
		}
		if width(left)+gapW+width(right) <= cols {
			break
		}
	}
	row := ""
	at := 0
	var hits []sideHit
	put := func(p part) {
		w := m.VisibleWidth(p.text)
		if (p.item >= 0 || p.toggle) && at < cols {
			hits = append(hits, sideHit{row: 1, from: at + 1, to: min(at+w, cols), toggle: p.toggle, item: p.item})
		}
		row += p.text
		at += w
	}
	for _, p := range left {
		put(p)
	}
	if blank := cols - width(left) - width(right); blank > 0 {
		row += strings.Repeat(" ", blank)
		at += blank
	}
	for _, p := range right {
		put(p)
	}
	// (A pane narrower than ▾ cuts it.)
	return fit(m, row, cols), hits
}

// cardRows splits the open card's rows between the day and the artifacts:
// of rows in all, the day's lines it shows (no more than day, and none that
// would leave the artifacts without a row), and the artifacts' rows.
func cardRows(rows, day int) (shown, body int) {
	room := max(rows-2, 1)
	shown = min(day, max(room-2, 0))
	if shown == 0 {
		return 0, room
	}
	// (The rule between the day and the artifacts takes a row.)
	return shown, room - shown - 1
}

// sideCard lays out the bar open: rows rows cols wide, with a card at the
// top right that heads them (the wordmark, and ▴, which closes it), says the
// day (day, dayLines' lines), lists the artifacts under how many there are,
// the newest first from the top'th, and ends with what a click does, or what
// the keys do where mouse says that tmux's is off, or note. glint is where a
// glint is on the wordmark (NaN for none).
func sideCard(th *Theme, m text.Metrics, items []sideItem, cols, rows, top, frame int, note string, day []string, glint float64, mouse bool) ([]string, []sideHit) {
	st := newSideStyle(th)
	// As wide as what it says needs, from sideCardLeast to sideCardWidth.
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
	need := 4 + 2 + needName + 2 + needPlace + sizeW
	for _, l := range day {
		need = max(need, 4+m.Width(l))
	}
	w := min(cols-1, sideCardWidth, max(need, sideCardLeast))
	if w < 24 {
		w = cols
	}
	x0 := max(cols-w-1, 0)
	lead := strings.Repeat(" ", x0)
	inner := w - 4
	var lines []string
	var hits []sideHit
	row := func(s string) { lines = append(lines, lead+s) }
	inside := func(s string) { row(st.border.Render("│ ") + pad(m, s, inner) + st.border.Render(" │")) }
	fill := func(n int) string { return st.border.Render(strings.Repeat("─", max(n, 1))) }

	// The head: the wordmark, and ▴.
	left := st.border.Render("╭─ ") + st.logo(glint) + " "
	right := " " + st.accent.Render("▴") + st.border.Render(" ─╮")
	row(left + fill(w-m.VisibleWidth(left)-m.VisibleWidth(right)) + right)
	hits = append(hits, sideHit{row: 1, from: x0 + 1, to: x0 + w, toggle: true, item: -1})

	// The day: the day and the time, the Hebrew date, the last login.
	shown, body := cardRows(rows, len(day))
	for i, l := range day[:shown] {
		switch i {
		case 0:
			inside(st.name.Render(cut(m, l, inner)))
		case 1:
			inside(st.gold.Render(cut(m, l, inner)))
		default:
			inside(st.quiet.Render(cut(m, l, inner)))
		}
	}
	if shown > 0 {
		label := st.border.Render("├─ ") + st.accent.Render(artifactCount(len(items))) + " "
		row(label + fill(w-m.VisibleWidth(label)-1) + st.border.Render("┤"))
	}

	// The artifacts, a row each. The places stand in a column after the
	// names: as wide as the widest needs, unless the names would get less
	// than they need and the places more than 45 in a hundred of the room.
	rest := inner - 2 - sizeW
	placeW := min(needPlace, max(rest*45/100, rest-2-needName))
	nameW := rest - placeW - 2
	for i := range body {
		n := len(items) - 1 - (top + i)
		switch {
		case len(items) == 0 && i == 0:
			inside(st.quiet.Render("none yet: what gnosh delivers comes here"))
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
			inside(s)
			hits = append(hits, sideHit{row: len(lines), from: x0 + 1, to: x0 + w, item: n})
		}
	}

	// The foot: what a click and the wheel do here. (No click leaves the
	// keys with the card, so it names none.) With tmux's mouse off, what the
	// keys do, once tmux's own have taken them here. (A click gets here then
	// too, but it gives the keys back, and the next gets nowhere.)
	hint := st.quiet.Render("▴ closes")
	switch more := len(items) > top+body || top > 0; {
	case !mouse && more:
		hint = st.quiet.Render("↑↓ more · q closes")
	case !mouse:
		hint = st.quiet.Render("q closes")
	case more:
		hint = st.quiet.Render("wheel ↑↓ · click copies · ▴ closes")
	case len(items) > 0:
		hint = st.quiet.Render("click copies an address · ▴ closes")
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

// sideRows is how many rows the bar wants: one closed; open, the card's two
// borders, day lines of the day and the rule under them, and a row for each
// artifact (one for none); at most sideCardMost and half of most, the rows
// of the window it shares.
func sideRows(open bool, day, items, most int) int {
	if !open {
		return 1
	}
	n := 2 + max(items, 1)
	if day > 0 {
		n += day + 1
	}
	return max(min(n, sideCardMost, most/2), 3)
}
