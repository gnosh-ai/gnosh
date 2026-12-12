package py

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
)

// The values ReadPickle makes. A Python int is an int64 when it fits one,
// else a uint64 when it fits one, else a *big.Int; a str is a string; bytes
// are []byte; a float is a float64; True and False are bools; None is nil.

// List is a pickled list.
type List struct{ Items []any }

// Set is a pickled set or frozenset, its items in the order they were
// written.
type Set struct{ Items []any }

// PDict is a pickled dict: its keys and values in the order they were
// written.
type PDict struct {
	Keys []any
	Vals []any
}

// ReadPickle reads one pickled value of plain data: the containers and
// scalars above, written with any protocol from 2 to 5. It is how the tools
// read the corpus files the earlier inventory wrote with Python's pickle; it
// makes no objects of classes and calls nothing.
func ReadPickle(r io.Reader) (any, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var stack []any
	var marks []int
	memo := map[int]any{}
	pop := func() any {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		return v
	}
	popMark := func() ([]any, error) {
		if len(marks) == 0 {
			return nil, errors.New("pickle: no mark")
		}
		m := marks[len(marks)-1]
		marks = marks[:len(marks)-1]
		items := append([]any(nil), stack[m:]...)
		stack = stack[:m]
		return items, nil
	}
	readN := func(n int) ([]byte, error) {
		b := make([]byte, n)
		_, err := io.ReadFull(br, b)
		return b, err
	}
	readU := func(n int) (uint64, error) {
		b, err := readN(n)
		if err != nil {
			return 0, err
		}
		var v uint64
		for i := n - 1; i >= 0; i-- {
			v = v<<8 | uint64(b[i])
		}
		return v, nil
	}
	for {
		op, err := br.ReadByte()
		if err != nil {
			return nil, fmt.Errorf("pickle: %w", err)
		}
		switch op {
		case 0x80: // PROTO
			if _, err := br.ReadByte(); err != nil {
				return nil, err
			}
		case 0x95: // FRAME
			if _, err := readN(8); err != nil {
				return nil, err
			}
		case '.': // STOP
			if len(stack) != 1 {
				return nil, fmt.Errorf("pickle: %d values at the end", len(stack))
			}
			return stack[0], nil
		case '(': // MARK
			marks = append(marks, len(stack))
		case '0': // POP
			pop()
		case '1': // POP_MARK
			if _, err := popMark(); err != nil {
				return nil, err
			}
		case '2': // DUP
			stack = append(stack, stack[len(stack)-1])
		case '}': // EMPTY_DICT
			stack = append(stack, &PDict{})
		case ']': // EMPTY_LIST
			stack = append(stack, &List{})
		case ')': // EMPTY_TUPLE
			stack = append(stack, Tuple{})
		case 0x8f: // EMPTY_SET
			stack = append(stack, &Set{})
		case 's': // SETITEM
			v := pop()
			k := pop()
			d, ok := stack[len(stack)-1].(*PDict)
			if !ok {
				return nil, errors.New("pickle: SETITEM on a non-dict")
			}
			d.Keys = append(d.Keys, k)
			d.Vals = append(d.Vals, v)
		case 'u': // SETITEMS
			items, err := popMark()
			if err != nil {
				return nil, err
			}
			d, ok := stack[len(stack)-1].(*PDict)
			if !ok || len(items)%2 != 0 {
				return nil, errors.New("pickle: SETITEMS on a non-dict")
			}
			for i := 0; i < len(items); i += 2 {
				d.Keys = append(d.Keys, items[i])
				d.Vals = append(d.Vals, items[i+1])
			}
		case 'a': // APPEND
			v := pop()
			l, ok := stack[len(stack)-1].(*List)
			if !ok {
				return nil, errors.New("pickle: APPEND on a non-list")
			}
			l.Items = append(l.Items, v)
		case 'e': // APPENDS
			items, err := popMark()
			if err != nil {
				return nil, err
			}
			l, ok := stack[len(stack)-1].(*List)
			if !ok {
				return nil, errors.New("pickle: APPENDS on a non-list")
			}
			l.Items = append(l.Items, items...)
		case 0x90: // ADDITEMS
			items, err := popMark()
			if err != nil {
				return nil, err
			}
			s, ok := stack[len(stack)-1].(*Set)
			if !ok {
				return nil, errors.New("pickle: ADDITEMS on a non-set")
			}
			s.Items = append(s.Items, items...)
		case 0x91: // FROZENSET
			items, err := popMark()
			if err != nil {
				return nil, err
			}
			stack = append(stack, &Set{Items: items})
		case 't': // TUPLE
			items, err := popMark()
			if err != nil {
				return nil, err
			}
			stack = append(stack, Tuple(items))
		case 0x85, 0x86, 0x87: // TUPLE1, TUPLE2, TUPLE3
			n := int(op - 0x84)
			items := append(Tuple(nil), stack[len(stack)-n:]...)
			stack = stack[:len(stack)-n]
			stack = append(stack, items)
		case 'J': // BININT
			v, err := readU(4)
			if err != nil {
				return nil, err
			}
			stack = append(stack, int64(int32(uint32(v))))
		case 'K': // BININT1
			v, err := readU(1)
			if err != nil {
				return nil, err
			}
			stack = append(stack, int64(v))
		case 'M': // BININT2
			v, err := readU(2)
			if err != nil {
				return nil, err
			}
			stack = append(stack, int64(v))
		case 0x8a, 0x8b: // LONG1, LONG4
			size := 1
			if op == 0x8b {
				size = 4
			}
			n, err := readU(size)
			if err != nil {
				return nil, err
			}
			b, err := readN(int(n))
			if err != nil {
				return nil, err
			}
			stack = append(stack, long(b))
		case 'G': // BINFLOAT
			b, err := readN(8)
			if err != nil {
				return nil, err
			}
			stack = append(stack, math.Float64frombits(binary.BigEndian.Uint64(b)))
		case 0x8c, 'X', 0x8d: // SHORT_BINUNICODE, BINUNICODE, BINUNICODE8
			size := map[byte]int{0x8c: 1, 'X': 4, 0x8d: 8}[op]
			n, err := readU(size)
			if err != nil {
				return nil, err
			}
			b, err := readN(int(n))
			if err != nil {
				return nil, err
			}
			stack = append(stack, string(b))
		case 'C', 'B', 0x8e: // SHORT_BINBYTES, BINBYTES, BINBYTES8
			size := map[byte]int{'C': 1, 'B': 4, 0x8e: 8}[op]
			n, err := readU(size)
			if err != nil {
				return nil, err
			}
			b, err := readN(int(n))
			if err != nil {
				return nil, err
			}
			stack = append(stack, b)
		case 'N': // NONE
			stack = append(stack, nil)
		case 0x88: // NEWTRUE
			stack = append(stack, true)
		case 0x89: // NEWFALSE
			stack = append(stack, false)
		case 0x94: // MEMOIZE
			memo[len(memo)] = stack[len(stack)-1]
		case 'q', 'r': // BINPUT, LONG_BINPUT
			size := 1
			if op == 'r' {
				size = 4
			}
			i, err := readU(size)
			if err != nil {
				return nil, err
			}
			memo[int(i)] = stack[len(stack)-1]
		case 'h', 'j': // BINGET, LONG_BINGET
			size := 1
			if op == 'j' {
				size = 4
			}
			i, err := readU(size)
			if err != nil {
				return nil, err
			}
			v, ok := memo[int(i)]
			if !ok {
				return nil, fmt.Errorf("pickle: no memo %d", i)
			}
			stack = append(stack, v)
		default:
			return nil, fmt.Errorf("pickle: opcode 0x%02x is not plain data", op)
		}
	}
}

// long reads a little-endian two's-complement integer.
func long(b []byte) any {
	if len(b) == 0 {
		return int64(0)
	}
	neg := b[len(b)-1]&0x80 != 0
	if len(b) <= 8 {
		var v uint64
		for i := len(b) - 1; i >= 0; i-- {
			v = v<<8 | uint64(b[i])
		}
		if neg {
			v |= ^uint64(0) << (8 * uint(len(b)))
		}
		return int64(v)
	}
	be := make([]byte, len(b))
	for i := range b {
		be[len(b)-1-i] = b[i]
	}
	x := new(big.Int).SetBytes(be)
	if neg {
		x.Sub(x, new(big.Int).Lsh(big.NewInt(1), uint(8*len(b))))
	}
	if x.IsInt64() {
		return x.Int64()
	}
	if x.Sign() > 0 && x.IsUint64() {
		return x.Uint64()
	}
	return x
}

// Uint64 is a pickled integer as the 64 bits Go keeps it in: an int64's
// bits, or a uint64.
func Uint64(v any) (uint64, bool) {
	switch x := v.(type) {
	case int64:
		return uint64(x), true
	case uint64:
		return x, true
	}
	return 0, false
}
