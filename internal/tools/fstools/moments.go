package fstools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/shellquote"
)

// This file shows a model what moves (spec/DECISIONS.md item 450). A model
// is shown one still picture at a time, and of a GIF its server reads the
// first frame: the moment before anything has moved. An agent asked to
// make an animation better, which then read the GIF it had made, saw a
// still and could say nothing of the motion. So Read hands on a GIF of
// more than one frame as moments of it: up to momentsMost frames, spread
// evenly over its length from the first to the last, side by side in one
// picture, each with its time under it. One picture, and not one for each
// moment, because a model's count of tokens grows with the pictures, and
// because their order then needs no telling.
//
// The frames are decoded one at a time, each laid over what the frames
// before it left, so that what is held is the picture as it stands and one
// frame, however many frames there are; what a GIF may cost is bounded by
// the pixels of all its frames together (gifPixelsMost), which is the work
// of decoding them.
//
// A video Go does not decode, and Read runs no decoder of somebody else's
// on a file it is only asked to read. It is refused as before, and the
// refusal now says what the file is and gives the command that makes the
// same picture of moments, which the agent runs as any other command,
// under the person's permissions.

const (
	// momentsMost is the most moments one picture holds.
	momentsMost = 9
	// gifFramesMost is the most frames of a GIF that is shown as moments.
	gifFramesMost = 4000
	// momentsGap is the room between two moments and around them.
	momentsGap = 8
	// momentsDot is how many pixels wide and high a dot of a time's marks
	// is, and momentsStrip the height of the strip a time stands in.
	momentsDot   = 2
	momentsStrip = 7*momentsDot + 8
	// momentsPNGMost is the size from which the picture of moments is kept
	// as a JPEG when that is smaller: moments of a photograph are several
	// megabytes as a PNG, which every later request would carry.
	momentsPNGMost = 600 << 10
)

// gifPixelsMost is the most pixels, of all its frames together, of a GIF
// that is shown as moments: each is decoded and laid over the picture, at
// some tens of millions a second. A larger GIF is shown as its first
// frame, and Read says so. A variable, for tests.
var gifPixelsMost int64 = 250_000_000

// momentsBack is the ground of the picture of moments, and momentsInk what
// the times are written in.
var (
	momentsBack = color.NRGBA{R: 0x2a, G: 0x2a, B: 0x2a, A: 0xff}
	momentsInk  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// moments is a moving picture as Read hands it on: one picture of several
// moments of it.
type moments struct {
	data          []byte
	media         string
	width, height int       // the picture of moments
	fromW, fromH  int       // the moving picture
	frames        int       // how many frames it has
	length        float64   // how long it runs, in seconds
	times         []float64 // when each moment shown begins, in seconds
}

// gifPart is one frame of a GIF as its file holds it.
type gifPart struct {
	// bytes are the frame's own: the extensions before its picture, which
	// say how long it is shown and what becomes of it after, and the
	// picture.
	bytes []byte
	// delay is how long it is shown, in hundredths of a second.
	delay int
}

// gifParts walks the blocks of a GIF without decoding its pictures. It
// returns the bytes all frames share (the header, the size of the picture
// and its colours), each frame's own, and the pixels of the frames
// together. ok is false for data that is not laid out as a GIF is, to its
// end: parts then holds the frames that are whole.
func gifParts(data []byte) (head []byte, parts []gifPart, pixels int64, ok bool) {
	if len(data) < 13 {
		return nil, nil, 0, false
	}
	p := 13
	if data[10]&0x80 != 0 {
		p += 3 << (uint(data[10]&7) + 1)
	}
	if p > len(data) {
		return nil, nil, 0, false
	}
	head = data[:p]
	// skip passes the sub-blocks of a block: each a length and that many
	// bytes, ended by a length of zero.
	skip := func(p int) (int, bool) {
		for p < len(data) {
			n := int(data[p])
			p++
			if n == 0 {
				return p, true
			}
			p += n
		}
		return p, false
	}
	start, delay := p, 0
	for p < len(data) {
		switch data[p] {
		case 0x3B: // the trailer
			return head, parts, pixels, len(parts) > 0
		case 0x21: // an extension: its label, then sub-blocks
			// The graphic control extension (label F9, four bytes) holds
			// the delay of the frame that follows it.
			if p+6 <= len(data) && data[p+1] == 0xF9 && data[p+2] == 4 {
				delay = int(data[p+4]) | int(data[p+5])<<8
			}
			if p, ok = skip(p + 2); !ok {
				return head, parts, pixels, false
			}
		case 0x2C: // an image: its place and size, a colour table, the data
			if p+10 > len(data) {
				return head, parts, pixels, false
			}
			w := int64(data[p+5]) | int64(data[p+6])<<8
			h := int64(data[p+7]) | int64(data[p+8])<<8
			flags := data[p+9]
			p += 10
			if flags&0x80 != 0 {
				p += 3 << (uint(flags&7) + 1)
			}
			if p, ok = skip(p + 1); !ok {
				return head, parts, pixels, false
			}
			parts = append(parts, gifPart{bytes: data[start:p], delay: delay})
			pixels += w * h
			start, delay = p, 0
		default:
			return head, parts, pixels, false
		}
	}
	return head, parts, pixels, false
}

// gifMoments makes the picture of moments of a GIF: at most momentsMost of
// its frames, the first and the last among them and the others spread
// evenly over its length, each as the GIF shows at that moment (its frames
// laid over one another as each says), no longer than edge on a side and no
// larger than limit bytes together. ok is false for a GIF of one frame, and
// for one that is not shown so: with more frames or pixels than are
// decoded here, cut short, or not read by Go's decoder. frames then says
// how many frames it has, for Read to say that it shows the first only.
func gifMoments(ctx context.Context, data []byte, edge int, limit int64) (m moments, ok bool, err error) {
	head, parts, pixels, laid := gifParts(data)
	n := len(parts)
	m.frames = n
	if !laid || n < 2 || n > gifFramesMost || pixels > gifPixelsMost {
		return m, false, nil
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > int64(imagePixelsMost) {
		return m, false, nil
	}
	m.fromW, m.fromH = cfg.Width, cfg.Height
	select {
	case shrinking <- struct{}{}:
		defer func() { <-shrinking }()
	case <-ctx.Done():
		return m, false, context.Cause(ctx)
	}

	// When each frame begins. A delay of nothing is shown by browsers as
	// a tenth of a second, and so it counts as one here.
	starts := make([]float64, n)
	t := 0.0
	for i, part := range parts {
		starts[i] = t
		d := part.delay
		if d < 2 {
			d = 10
		}
		t += float64(d) / 100
	}
	m.length = t

	// The frames shown: evenly over the time from the first frame's
	// beginning to the last one's, each frame at most once.
	count := min(n, momentsMost)
	want := make([]bool, n)
	at := 0
	for k := range count {
		target := starts[n-1] * float64(k) / float64(count-1)
		for at+1 < n && starts[at+1] <= target {
			at++
		}
		want[at] = true
	}
	want[0], want[n-1] = true, true
	shown := 0
	for _, w := range want {
		if w {
			shown++
		}
	}

	// The size of a moment: three columns for a picture wider than it is
	// tall and four for a tall one, each moment as large as the room lets
	// it be and never larger than the GIF. A column is at least as wide as
	// the time written under it.
	cols := 3
	if m.fromH > m.fromW {
		cols = 4
	}
	cols = min(cols, shown)
	rows := (shown + cols - 1) / cols
	cw := min(m.fromW, (edge-(cols+1)*momentsGap)/cols)
	ch := max(1, m.fromH*cw/m.fromW)
	if most := (edge-(rows+1)*momentsGap)/rows - momentsStrip; ch > most {
		ch = max(1, most)
		cw = max(1, m.fromW*ch/m.fromH)
	}
	slot := max(cw, len("00.00s")*6*momentsDot)

	// Each frame is laid over what the frames before it left, as the GIF
	// says: a frame may cover a part of the picture only, and may ask that
	// its part be cleared, or put back as it was, before the next. What a
	// frame costs is its own part of the picture, never the whole of it.
	canvas := image.NewNRGBA(image.Rect(0, 0, m.fromW, m.fromH))
	var kept []byte
	var cells []*image.NRGBA
	one := make([]byte, 0, len(head)+1024)
	for i, part := range parts {
		if ctx.Err() != nil {
			return m, false, context.Cause(ctx)
		}
		// One frame is decoded as a GIF of its own: what all frames share,
		// the frame, and the trailer.
		one = append(append(append(one[:0], head...), part.bytes...), 0x3B)
		g, derr := gif.DecodeAll(bytes.NewReader(one))
		if derr != nil || len(g.Image) != 1 {
			return m, false, nil
		}
		frame := g.Image[0]
		where := frame.Bounds().Intersect(canvas.Rect)
		dispose := byte(0)
		if len(g.Disposal) == 1 {
			dispose = g.Disposal[0]
		}
		if dispose == gif.DisposalPrevious {
			kept = keepRect(kept, canvas, where)
		}
		overPaletted(canvas, frame)
		if want[i] {
			cells = append(cells, boxScale(canvas, cw, ch))
			m.times = append(m.times, starts[i])
			if len(cells) == shown {
				break
			}
		}
		switch dispose {
		case gif.DisposalBackground:
			clearRect(canvas, where)
		case gif.DisposalPrevious:
			putRect(canvas, where, kept)
		}
	}

	sheet := image.NewNRGBA(image.Rect(0, 0, cols*slot+(cols+1)*momentsGap, rows*(ch+momentsStrip)+(rows+1)*momentsGap))
	fill(sheet, sheet.Rect, momentsBack)
	for k, cell := range cells {
		x := momentsGap + (k%cols)*(slot+momentsGap)
		y := momentsGap + (k/cols)*(ch+momentsStrip+momentsGap)
		overWhite(sheet, x, y, cell)
		writeSmall(sheet, x, y+ch+4, momentsDot, fmt.Sprintf("%.2fs", m.times[k]))
	}
	m.width, m.height = sheet.Rect.Dx(), sheet.Rect.Dy()

	var b bytes.Buffer
	m.media = "image/png"
	if err := png.Encode(&b, sheet); err != nil {
		return m, false, err
	}
	out := b.Bytes()
	if len(out) > momentsPNGMost {
		var j bytes.Buffer
		if err := jpeg.Encode(&j, onWhite(sheet), &jpeg.Options{Quality: jpegQuality}); err != nil {
			return m, false, err
		}
		if j.Len() < len(out) {
			out, m.media = j.Bytes(), "image/jpeg"
		}
	}
	if int64(len(out)) > limit {
		return m, false, errors.New("its moments, in one picture, are still too large")
	}
	m.data = out
	return m, true, nil
}

// overPaletted lays a frame of a GIF over dst, where the frame stands: a
// pixel of its clear colour leaves what is under it.
func overPaletted(dst *image.NRGBA, frame *image.Paletted) {
	var pal [256][4]uint8
	for i, c := range frame.Palette {
		if i > 255 {
			break
		}
		n := color.NRGBAModel.Convert(c).(color.NRGBA)
		pal[i] = [4]uint8{n.R, n.G, n.B, n.A}
	}
	b := frame.Bounds().Intersect(dst.Bounds())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		src := frame.Pix[frame.PixOffset(b.Min.X, y):]
		out := dst.Pix[dst.PixOffset(b.Min.X, y):]
		for x := range b.Dx() {
			c := &pal[src[x]]
			if c[3] == 0 {
				continue
			}
			copy(out[4*x:4*x+4], c[:])
		}
	}
}

// keepRect copies the part r of img into buf, row after row, and returns
// it; putRect writes it back, and clearRect makes the part clear.
func keepRect(buf []byte, img *image.NRGBA, r image.Rectangle) []byte {
	buf = buf[:0]
	for y := r.Min.Y; y < r.Max.Y; y++ {
		o := img.PixOffset(r.Min.X, y)
		buf = append(buf, img.Pix[o:o+4*r.Dx()]...)
	}
	return buf
}

func putRect(img *image.NRGBA, r image.Rectangle, buf []byte) {
	n := 4 * r.Dx()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		o := img.PixOffset(r.Min.X, y)
		copy(img.Pix[o:o+n], buf[(y-r.Min.Y)*n:])
	}
}

func clearRect(img *image.NRGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		o := img.PixOffset(r.Min.X, y)
		clear(img.Pix[o : o+4*r.Dx()])
	}
}

// fill makes the part r of img the colour c.
func fill(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := img.Pix[img.PixOffset(r.Min.X, y):]
		for x := range r.Dx() {
			row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = c.R, c.G, c.B, c.A
		}
	}
}

// overWhite draws cell on img with its corner at x, y. What shows through
// the cell is white, as on a page.
func overWhite(img *image.NRGBA, x, y int, cell *image.NRGBA) {
	r := cell.Rect.Add(image.Pt(x, y).Sub(cell.Rect.Min)).Intersect(img.Rect)
	for py := r.Min.Y; py < r.Max.Y; py++ {
		src := cell.Pix[cell.PixOffset(cell.Rect.Min.X+r.Min.X-x, cell.Rect.Min.Y+py-y):]
		out := img.Pix[img.PixOffset(r.Min.X, py):]
		for i := range r.Dx() {
			a := uint32(src[4*i+3])
			for k := range 3 {
				out[4*i+k] = uint8((uint32(src[4*i+k])*a + 255*(255-a) + 127) / 255)
			}
			out[4*i+3] = 0xff
		}
	}
}

// smallGlyphs are the marks a time is written with, five dots wide and
// seven high: the digits, the point and the s of seconds.
var smallGlyphs = map[rune][7]string{
	'0': {" ### ", "#   #", "#  ##", "# # #", "##  #", "#   #", " ### "},
	'1': {"  #  ", " ##  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "},
	'2': {" ### ", "#   #", "    #", "   # ", "  #  ", " #   ", "#####"},
	'3': {" ### ", "#   #", "    #", "  ## ", "    #", "#   #", " ### "},
	'4': {"   # ", "  ## ", " # # ", "#  # ", "#####", "   # ", "   # "},
	'5': {"#####", "#    ", "#### ", "    #", "    #", "#   #", " ### "},
	'6': {" ### ", "#    ", "#    ", "#### ", "#   #", "#   #", " ### "},
	'7': {"#####", "    #", "   # ", "  #  ", " #   ", " #   ", " #   "},
	'8': {" ### ", "#   #", "#   #", " ### ", "#   #", "#   #", " ### "},
	'9': {" ### ", "#   #", "#   #", " ####", "    #", "    #", " ### "},
	'.': {"     ", "     ", "     ", "     ", "     ", " ##  ", " ##  "},
	's': {"     ", "     ", " ####", "#    ", " ### ", "    #", "#### "},
}

// writeSmall writes s on img from x, y on, each dot of a mark dot pixels
// wide and high. A mark it has no shape for is left out.
func writeSmall(img *image.NRGBA, x, y, dot int, s string) {
	for _, r := range s {
		g, ok := smallGlyphs[r]
		if !ok {
			continue
		}
		for row, line := range g {
			for col, mark := range line {
				if mark == '#' {
					fill(img, image.Rect(x+col*dot, y+row*dot, x+(col+1)*dot, y+(row+1)*dot), momentsInk)
				}
			}
		}
		x += 6 * dot
	}
}

// momentTimes writes the times of the moments shown for a line: "0.00,
// 0.40 and 0.80 s".
func momentTimes(times []float64) string {
	parts := make([]string, len(times))
	for i, t := range times {
		parts[i] = fmt.Sprintf("%.2f", t)
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0] + " s"
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1] + " s"
}

// animatedStill reports whether a PNG or a WebP is an animated one, of
// which a model's server, and Go, read the first frame only: a PNG with
// an animation chunk (acTL) before its picture data, a WebP whose header
// says it holds an animation.
func animatedStill(data []byte, media string) bool {
	switch media {
	case "image/png":
		for p := 8; p+8 <= len(data); {
			n := int(data[p])<<24 | int(data[p+1])<<16 | int(data[p+2])<<8 | int(data[p+3])
			switch string(data[p+4 : p+8]) {
			case "acTL":
				return true
			case "IDAT", "IEND":
				return false
			}
			if n < 0 || n > len(data) {
				return false
			}
			p += 12 + n
		}
	case "image/webp":
		return len(data) >= 21 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0
	}
	return false
}

// videoKind says what kind of video a file is: "MP4", "QuickTime", "WebM
// or Matroska", "AVI", "MPEG". It goes by how the file begins; by the
// ending of its name only for the kinds whose beginning does not tell, or
// where the beginning agrees with the name (a file named .ts that does not
// begin as an MPEG stream does is something else). It is "" for anything
// else.
func videoKind(head []byte, name string) string {
	switch {
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		if string(head[8:10]) == "qt" {
			return "QuickTime"
		}
		return "MP4"
	case len(head) >= 8 && (string(head[4:8]) == "moov" || string(head[4:8]) == "mdat" || string(head[4:8]) == "wide"):
		return "QuickTime"
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "WebM or Matroska"
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "AVI ":
		return "AVI"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v":
		return "MP4"
	case ".mov":
		return "QuickTime"
	case ".webm", ".mkv":
		return "WebM or Matroska"
	case ".avi":
		return "AVI"
	case ".mpg", ".mpeg":
		// A program stream begins with a start code.
		if bytes.HasPrefix(head, []byte{0, 0, 1}) {
			return "MPEG"
		}
	case ".ts", ".m2ts":
		// A transport stream's packets begin with the byte 47, the first
		// of them at once or after four bytes of time.
		if len(head) > 4 && (head[0] == 0x47 || head[4] == 0x47) {
			return "MPEG"
		}
	}
	return ""
}

// momentsCommand is the shell command that makes one picture of moments
// of the video at path: twelve of them, two a second, with ffmpeg. The
// agent runs it as any command, and reads the picture it names.
func momentsCommand(path string) string {
	return "ffmpeg -v error -y -i " + shellquote.Word(path) + ` -vf "fps=2,scale=480:-1,tile=4x3" -frames:v 1 /tmp/moments.png`
}
