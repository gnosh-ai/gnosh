package picture

import "encoding/binary"

// Moves reports whether a picture is an animation: a GIF of more than one
// frame, an animated PNG or an animated WebP. It looks at how the file is
// laid out and decodes none of it, and goes by what is there of one that is
// cut short: a browser plays it as far as it goes.
func Moves(data []byte) bool {
	switch Type(data) {
	case "image/gif":
		return gifMoves(data)
	case "image/png":
		// An animated PNG says so in a chunk of its own (acTL), which comes
		// before the data of its picture.
		for p := 8; p+8 <= len(data); {
			n := int64(binary.BigEndian.Uint32(data[p:]))
			switch string(data[p+4 : p+8]) {
			case "acTL":
				return true
			case "IDAT", "IEND":
				return false
			}
			if n > int64(len(data)) {
				return false
			}
			p += 12 + int(n)
		}
	case "image/webp":
		// A WebP says so in the flags of its header.
		return len(data) >= 21 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0
	}
	return false
}

// gifMoves reports whether a GIF has a second frame, by going from block to
// block of it.
func gifMoves(data []byte) bool {
	// colours is the length of the colour table that flags announce.
	colours := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (flags&7 + 1)
	}
	if len(data) < 13 {
		return false
	}
	frames := 0
	for p := 13 + colours(data[10]); p < len(data); {
		switch data[p] {
		case 0x21: // an extension: what it is, and then its data
			p += 2
		case 0x2C: // a frame: where it stands, its colours, and its data
			if frames++; frames > 1 {
				return true
			}
			if p+9 >= len(data) {
				return false
			}
			p += 11 + colours(data[p+9])
		default:
			return false
		}
		// The data comes in pieces, each with its length in front; one of no
		// length ends it.
		for p < len(data) && data[p] != 0 {
			p += 1 + int(data[p])
		}
		p++
	}
	return false
}
