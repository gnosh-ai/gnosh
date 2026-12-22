package apptest

import (
	"slices"
	"strings"
	"testing"
)

// What the scripted server that keeps save points does, on conversations
// small enough to work out by hand: every message is 1,000 tokens.
func TestKeep(t *testing.T) {
	type ask struct {
		messages string // each named by its role's letter and a number
		marks    []any  // cache_marks
		moves    bool   // the request asks for a move
		from     int    // the first message read anew
	}
	roles := map[byte]string{'s': "system", 'u': "user", 'a': "assistant", 't': "tool"}
	at := func(i ...float64) (out []any) {
		for _, v := range i {
			out = append(out, v)
		}
		return out
	}
	grown := "s1 u1 a1 t1 a2 t2 a3 t3"
	grows := func(marks []any) []ask {
		return []ask{
			{messages: "s1 u1", marks: marks},
			{messages: "s1 u1 a1 t1", marks: marks, from: 3},
			{messages: "s1 u1 a1 t1 a2 t2", marks: marks, from: 5},
			{messages: grown, marks: marks, from: 7},
		}
	}
	slid := append(grows(at(3, 8, 9)),
		ask{messages: grown + " a4 t4 a5 t5", marks: at(3, 8, 9), from: 9},
		ask{messages: "s1 u1 a1 t1 a3 t3 a4 t4 a5 t5 a6 t6", marks: at(3, 6, 7), moves: true, from: 11})
	for _, tt := range []struct {
		name string
		keep Keep
		asks []ask
	}{
		{"a stock server has only its newest save points: a cut before them is read from the start",
			Keep{Window: 2048, Stock: 4},
			append(grows(at(3)), ask{messages: "s1 u1 a1 t9"})},
		{"one that knows cache_marks goes on from the message named",
			Keep{Window: 2048, Stock: 4, Marks: 2},
			append(grows(at(3)), ask{messages: "s1 u1 a1 t9", from: 3})},
		{"or from the last named below the cut",
			Keep{Window: 2048, Stock: 4, Marks: 2},
			append(grows(at(1)), ask{messages: "s1 u1 a1 t9", from: 1})},
		{"past its limit it keeps the lowest and the highest",
			Keep{Window: 2048, Stock: 4, Marks: 2},
			append(grows(at(1, 3, 5)), ask{messages: "s1 u1 a1 t9", from: 1})},
		{"a request that names none ends that",
			Keep{Window: 2048, Stock: 4, Marks: 2},
			append(grows(at(3)), ask{messages: grown + " a4 t4", from: 9}, ask{messages: "s1 u1 a1 t9"})},
		{"a model that looks back over all of it needs no save point",
			Keep{Stock: 4},
			append(grows(nil), ask{messages: "s1 u1 a1 t9", from: 3})},
		{"what a slide keeps is moved, and with it a save point a window past the cut",
			Keep{Window: 2048, Stock: 4, Marks: 4, Moves: true},
			append(slices.Clone(slid), ask{messages: "s1 u1 a1 t1 a3 t3 a4 t9", marks: at(3), from: 7})},
		{"and not one that is nearer: from where the slide began",
			Keep{Window: 2048, Stock: 4, Marks: 4, Moves: true},
			append(slices.Clone(slid), ask{messages: "s1 u1 a1 t1 a3 t3 a9", marks: at(3), from: 3})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var reqs []Request
			for i, a := range tt.asks {
				names := strings.Fields(a.messages)
				var messages []any
				for _, name := range names {
					messages = append(messages, map[string]any{"role": roles[name[0]], "content": strings.Repeat(name, 2000)})
				}
				r := Request{JSON: map[string]any{"messages": messages, "tools": []any{}}}
				if a.marks != nil {
					r.JSON["cache_marks"] = a.marks
				}
				if a.moves {
					r.JSON["n_cache_reuse"], r.JSON["id_slot"] = 64.0, 0.0
				}
				if i+1 < len(tt.asks) {
					// Its reply: what the next request has first that it has not.
					next := strings.Fields(tt.asks[i+1].messages)
					if n := slices.IndexFunc(next, func(name string) bool { return !slices.Contains(names, name) }); n >= 0 && next[n][0] == 'a' {
						r.Reply.Text = strings.Repeat(next[n], 2000)
					}
				}
				reqs = append(reqs, r)
			}
			for i, rd := range tt.keep.Reads(reqs) {
				if rd.From != tt.asks[i].from || rd.Moved != tt.asks[i].moves {
					t.Errorf("%q is read anew from message %d (moved: %v), want %d (%v)", tt.asks[i].messages, rd.From, rd.Moved, tt.asks[i].from, tt.asks[i].moves)
				}
			}
		})
	}
}
