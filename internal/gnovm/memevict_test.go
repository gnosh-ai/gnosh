package gnovm

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A mem call that goes past its memory while it writes keeps every item. The
// GnoVM's collection evicted objects the call had changed, and the store lost
// some that were still in use: built in batches of a thousand Ops and more, a
// mem of three thousand items could no longer be read whole
// (spec/DECISIONS.md item 493). (Not parallel: it lowers memCapBytes.)
func TestMemPastItsMemoryKeepsEveryItem(t *testing.T) {
	defer func(n int64) { memCapBytes = n }(memCapBytes)
	memCapBytes = 4 << 20
	r, err := openMemRealm(newBase(), t.TempDir())
	require.NoError(t, err)
	defer r.close()
	for batch := 0; batch < 8; batch++ {
		var ops []memOp
		for i := 0; i < 40; i++ {
			goal := "goal-" + strconv.Itoa(batch*40+i)
			ops = append(ops, memOp{Kind: "add", Name: goal, New: goal, By: "user"})
			for s := 1; s <= 4; s++ {
				ops = append(ops, memOp{Kind: "add", Name: goal + "/" + strconv.Itoa(s), New: "step", By: "user"})
			}
		}
		require.NoError(t, r.applyNow(ops, time.Now().Unix()))
	}
	memCapBytes = 128 << 20
	call, err := r.run(`print(mem.Check())`, "user")
	require.NoError(t, err)
	require.Empty(t, call.Output)
}
