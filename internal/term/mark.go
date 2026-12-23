package term

import "strings"

// A Mark is a stretch of a line that is drawn in a style of its own, over
// the line's: a match of a search.
type Mark struct {
	// From and To are the bytes of the line's plain text it takes, from
	// From up to, not including, To.
	From, To int
	// On is the sequence that turns the style on.
	On string
}

// SetMarks says which stretches of what was committed are marked: marks is
// asked for each line the screen shows, counted from 0, whenever it is
// drawn, and returns them from left to right, none over another. It must
// not call the panel. With nil there are none.
func (p *Panel) SetMarks(marks func(line int) []Mark) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.marks = marks
	return p.paintLocked()
}

// withMarks is a line's text as it is drawn with the marks on it: after each
// the line's own styles go on as they were.
func withMarks(line string, marks []Mark) string {
	var b strings.Builder
	var own []string // the line's own styles since it last reset them
	at, on := 0, false
	off := func() {
		b.WriteString(StyleReset)
		for _, seq := range own {
			b.WriteString(seq)
		}
		on = false
	}
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			seq, kind := scanEscape(line[i:])
			i += len(seq)
			if kind != seqStyle {
				b.WriteString(seq)
				continue
			}
			if seq == StyleReset || seq == "\x1b[0m" {
				own = own[:0]
			} else {
				own = append(own, seq)
			}
			if !on {
				b.WriteString(seq)
			}
			continue
		}
		// The plain text up to the next escape sequence.
		j := strings.IndexByte(line[i:], 0x1b)
		if j < 0 {
			j = len(line) - i
		}
		for j > 0 {
			for len(marks) > 0 && at >= marks[0].To {
				if on {
					off()
				}
				marks = marks[1:]
			}
			n := j
			switch {
			case len(marks) == 0:
			case at < marks[0].From:
				n = min(n, marks[0].From-at)
			default:
				if !on {
					b.WriteString(marks[0].On)
					on = true
				}
				n = min(n, marks[0].To-at)
			}
			b.WriteString(line[i : i+n])
			i, at, j = i+n, at+n, j-n
		}
	}
	if on {
		off()
		if len(own) > 0 {
			b.WriteString(StyleReset)
		}
	}
	return b.String()
}
