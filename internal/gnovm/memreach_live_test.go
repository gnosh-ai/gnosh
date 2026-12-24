// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMemReachLive shows what a real folder of notes (GNOSH_NOTES) gives for
// real prompts (GNOSH_PROMPTS, one a line) on a real embedding server
// (GNOSH_EMBEDDINGS), closest first with the scores, and how long it takes:
// memFarMargin and memFarStands were set by reading its output. The vectors it makes are kept in
// GNOSH_NOTES_DATA for the next run. Nothing of it leaves the machine.
func TestMemReachLive(t *testing.T) {
	notes, prompts, url := os.Getenv("GNOSH_NOTES"), os.Getenv("GNOSH_PROMPTS"), os.Getenv("GNOSH_EMBEDDINGS")
	if notes == "" || prompts == "" || url == "" {
		t.Skip("set GNOSH_NOTES, GNOSH_PROMPTS and GNOSH_EMBEDDINGS")
	}
	data := os.Getenv("GNOSH_NOTES_DATA")
	if data == "" {
		data = t.TempDir()
	}
	ctx, e := context.Background(), newMemEmbedder(url)
	n := openNoteFolder(data, notes)
	start := time.Now()
	rows := n.read(ctx).rows
	fmt.Printf("%d paragraphs read in %s\n", len(rows), time.Since(start).Round(time.Millisecond))
	start = time.Now()
	require.NoError(t, n.fillNow(ctx, rows, e))
	fmt.Printf("embedded in %s\n", time.Since(start).Round(time.Second))
	lookAgain(data, notes)
	r := newMemReach(Options{Dir: data, Embeddings: url, Reads: []string{notes}, EmbedReads: true}, t.TempDir())
	r.ready(ctx)
	places := r.places(ctx)
	f, err := os.Open(prompts)
	require.NoError(t, err)
	defer f.Close()
	var took []time.Duration
	asked, some, lines := 0, 0, 0
	for s := bufio.NewScanner(f); s.Scan(); {
		q := memQueryVecs{}
		var texts []string // as query asks, however long a busy server takes
		for _, part := range memQueries(s.Text()) {
			texts = append(texts, memQuery+memCut(part, memQueryMax))
		}
		q.vecs, q.model, err = e.embed(ctx, texts)
		require.NoError(t, err)
		start := time.Now()
		brought := nearFar(places, q, memRecallScore+memFarMargin, true, nil)
		took = append(took, time.Since(start))
		near := nearFar(places, q, memFindScore, false, nil)
		over := 0
		fmt.Printf("\n> %s\n", memLine(s.Text(), 200))
		brought = brought[:min(len(brought), memRecalls)]
		for i, r := range near[:min(len(near), memRecalls)] {
			mark := " "
			if slices.ContainsFunc(brought, func(b farRow) bool { return b.key() == r.key() }) {
				mark, over = "*", over+1
			}
			fmt.Printf("%s %d. %.3f %s", mark, i+1, r.score, strings.TrimPrefix(r.line(), "- note "+notes+"/"))
		}
		asked++
		lines += over
		if over > 0 {
			some++
		}
	}
	slices.Sort(took)
	fmt.Printf("\n%d prompts, %d given some, %d lines in all; ranking took %s at the middle, %s at most\n",
		asked, some, lines, took[len(took)/2].Round(time.Millisecond), took[len(took)-1].Round(time.Millisecond))
}
