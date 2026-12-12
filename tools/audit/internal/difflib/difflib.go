// Package difflib is the part of Python's difflib.SequenceMatcher that the
// audit's tools use, on sequences of lines: the matching blocks and the
// ratio. It is the same algorithm step for step (Python 3.12's
// Lib/difflib.py), the junk heuristic included, so that it finds the same
// blocks and gives the same ratio to the last digit.
package difflib

import "sort"

// Match is a block of equal elements: A[I:I+Size] == B[J:J+Size].
type Match struct{ I, J, Size int }

// SequenceMatcher compares two sequences of strings.
type SequenceMatcher struct {
	a, b     []string
	isJunk   func(string) bool
	autoJunk bool
	b2j      map[string][]int
	bJunk    map[string]bool
	bPopular map[string]bool
	blocks   []Match
}

// New is SequenceMatcher(isjunk, a, b, autojunk). isJunk may be nil.
func New(isJunk func(string) bool, a, b []string, autoJunk bool) *SequenceMatcher {
	m := &SequenceMatcher{a: a, b: b, isJunk: isJunk, autoJunk: autoJunk}
	m.chainB()
	return m
}

func (m *SequenceMatcher) chainB() {
	b := m.b
	m.b2j = map[string][]int{}
	for i, elt := range b {
		m.b2j[elt] = append(m.b2j[elt], i)
	}
	m.bJunk = map[string]bool{}
	if m.isJunk != nil {
		for elt := range m.b2j {
			if m.isJunk(elt) {
				m.bJunk[elt] = true
			}
		}
		for elt := range m.bJunk {
			delete(m.b2j, elt)
		}
	}
	m.bPopular = map[string]bool{}
	n := len(b)
	if m.autoJunk && n >= 200 {
		ntest := n/100 + 1
		for elt, idxs := range m.b2j {
			if len(idxs) > ntest {
				m.bPopular[elt] = true
			}
		}
		for elt := range m.bPopular {
			delete(m.b2j, elt)
		}
	}
}

// FindLongestMatch is find_longest_match(alo, ahi, blo, bhi).
func (m *SequenceMatcher) FindLongestMatch(alo, ahi, blo, bhi int) Match {
	a, b := m.a, m.b
	besti, bestj, bestsize := alo, blo, 0
	j2len := map[int]int{}
	for i := alo; i < ahi; i++ {
		newj2len := map[int]int{}
		for _, j := range m.b2j[a[i]] {
			if j < blo {
				continue
			}
			if j >= bhi {
				break
			}
			k := j2len[j-1] + 1
			newj2len[j] = k
			if k > bestsize {
				besti, bestj, bestsize = i-k+1, j-k+1, k
			}
		}
		j2len = newj2len
	}
	for besti > alo && bestj > blo && !m.bJunk[b[bestj-1]] && a[besti-1] == b[bestj-1] {
		besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi && !m.bJunk[b[bestj+bestsize]] && a[besti+bestsize] == b[bestj+bestsize] {
		bestsize++
	}
	for besti > alo && bestj > blo && m.bJunk[b[bestj-1]] && a[besti-1] == b[bestj-1] {
		besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
	}
	for besti+bestsize < ahi && bestj+bestsize < bhi && m.bJunk[b[bestj+bestsize]] && a[besti+bestsize] == b[bestj+bestsize] {
		bestsize++
	}
	return Match{besti, bestj, bestsize}
}

// MatchingBlocks is get_matching_blocks(): the blocks in order, adjacent
// ones joined, ending with the empty block (len(a), len(b), 0).
func (m *SequenceMatcher) MatchingBlocks() []Match {
	if m.blocks != nil {
		return m.blocks
	}
	la, lb := len(m.a), len(m.b)
	type span struct{ alo, ahi, blo, bhi int }
	queue := []span{{0, la, 0, lb}}
	var blocks []Match
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		x := m.FindLongestMatch(q.alo, q.ahi, q.blo, q.bhi)
		i, j, k := x.I, x.J, x.Size
		if k > 0 {
			blocks = append(blocks, x)
			if q.alo < i && q.blo < j {
				queue = append(queue, span{q.alo, i, q.blo, j})
			}
			if i+k < q.ahi && j+k < q.bhi {
				queue = append(queue, span{i + k, q.ahi, j + k, q.bhi})
			}
		}
	}
	sort.Slice(blocks, func(x, y int) bool {
		p, q := blocks[x], blocks[y]
		if p.I != q.I {
			return p.I < q.I
		}
		if p.J != q.J {
			return p.J < q.J
		}
		return p.Size < q.Size
	})
	i1, j1, k1 := 0, 0, 0
	var out []Match
	for _, x := range blocks {
		if i1+k1 == x.I && j1+k1 == x.J {
			k1 += x.Size
		} else {
			if k1 > 0 {
				out = append(out, Match{i1, j1, k1})
			}
			i1, j1, k1 = x.I, x.J, x.Size
		}
	}
	if k1 > 0 {
		out = append(out, Match{i1, j1, k1})
	}
	out = append(out, Match{la, lb, 0})
	m.blocks = out
	return out
}

// Ratio is ratio(): twice the matched elements over the elements of both,
// and 1 when both are empty.
func (m *SequenceMatcher) Ratio() float64 {
	matches := 0
	for _, x := range m.MatchingBlocks() {
		matches += x.Size
	}
	length := len(m.a) + len(m.b)
	if length == 0 {
		return 1.0
	}
	return 2.0 * float64(matches) / float64(length)
}
