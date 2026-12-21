package shelltool

import (
	"strings"
	"testing"
	"time"
)

// A filesystem's reserve: a sixty-fourth of it, and at least 1 GiB or an
// eighth of it, whichever is less; at most 4 GiB.
func TestDiskGuardReserve(t *testing.T) {
	const mib, gib = int64(1) << 20, int64(1) << 30
	for _, c := range []struct{ size, reserve int64 }{
		{300 * mib, 300 * mib / 8},
		{20 * gib, gib},
		{100 * gib, 100 * gib / 64},
		{931 * gib, 4 * gib},
	} {
		if got := (diskBound{size: c.size}).reserve(); got != c.reserve {
			t.Errorf("the reserve of %s is %s, want %s", byteSize(c.size), byteSize(got), byteSize(c.reserve))
		}
	}
}

// A disk fills fast when it loses 1 MiB a second or more and would be full
// within a minute at that rate; one that sits nearly full, or fills
// slowly, does not.
func TestDiskGuardFillingFast(t *testing.T) {
	const mib, gib = int64(1) << 20, int64(1) << 30
	for _, c := range []struct {
		free, gone int64
		over       time.Duration
		want       bool
	}{
		{2 * gib, 100 * mib, time.Second, true},    // full in 20 s
		{4 * gib, 50 * mib, time.Second, false},    // full in 82 s
		{100 * mib, 4 * mib, time.Second, true},    // full in 25 s
		{100 * mib, 512 << 10, time.Second, false}, // half a MiB a second: a log
		{3 * gib, 48 << 10, time.Second, false},    // a git status on a disk nearly full
		{100 * mib, 0, time.Second, false},         // it lost nothing
		{100 * mib, 10 * mib, 0, false},            // no time between the looks
	} {
		if got := filling(c.free, c.gone, c.over); got != c.want {
			t.Errorf("filling(%s free, %s gone in %v) = %v, want %v", byteSize(c.free), byteSize(c.gone), c.over, got, c.want)
		}
	}
}

// What is stopped: the session whose files on the disk grew the most
// between two looks, if they grew by at least half of what it lost. A file
// first seen at the second look, or on another disk, is not counted.
func TestDiskGuardPicksTheFiller(t *testing.T) {
	const mib = int64(1) << 20
	ws := []weighed{{sid: 10}, {sid: 20}}
	last := map[fileKey]fileSeen{
		{1, 100}: {disk: 1, size: 10 * mib, sid: 10, path: "/d/a.bin"},
		{1, 101}: {disk: 1, size: 5 * mib, sid: 10, path: "/d/b.log"},
		{1, 200}: {disk: 1, size: 0, sid: 20, path: "/d/c.bin"},
		{2, 300}: {disk: 2, size: 0, sid: 20, path: "/other/x.bin"},
	}
	now := map[fileKey]fileSeen{
		{1, 100}: {disk: 1, size: 90 * mib, sid: 10, path: "/d/a.bin"},
		{1, 101}: {disk: 1, size: 25 * mib, sid: 10, path: "/d/b.log"},
		{1, 200}: {disk: 1, size: 40 * mib, sid: 20, path: "/d/c.bin"},
		{1, 201}: {disk: 1, size: 900 * mib, sid: 20, path: "/d/new.bin"},    // first seen now
		{2, 300}: {disk: 2, size: 5000 * mib, sid: 20, path: "/other/x.bin"}, // another disk
	}
	i, grew, files, ok := filler(ws, last, now, 1, 150*mib)
	if !ok || i != 0 || grew != 100*mib {
		t.Fatalf("filler = %d, %s, %v; want the first session, 100 MiB", i, byteSize(grew), ok)
	}
	if strings.Join(files, "; ") != "/d/a.bin (90 MiB); /d/b.log (25 MiB)" {
		t.Errorf("its files: %q", files)
	}
	if _, _, _, ok := filler(ws, last, now, 1, 250*mib); ok {
		t.Errorf("picked a filler of 100 MiB when 250 MiB went: what fills the disk is not gnosh's")
	}
	if _, _, _, ok := filler(nil, last, now, 1, mib); ok {
		t.Errorf("picked a filler of no sessions")
	}
}

// What the model is told of a disk stop says what it wrote, in how long,
// where, what was left, and the files; and what to do.
func TestDiskGuardSaysWhy(t *testing.T) {
	const mib, gib = int64(1) << 20, int64(1) << 30
	s := &guardStop{disk: true, wrote: 2*gib + gib/10, over: time.Second, where: "/home",
		bound: memBound{limit: 931 * gib, used: 931*gib - 800*mib}, files: []string{"/home/dev/project/out.bin (35 GiB)"}}
	want := "it wrote 2.1 GiB in 1 s to the disk mounted at /home, which had 800 MiB left of 931 GiB; its files there: /home/dev/project/out.bin (35 GiB)"
	if got := s.why(); got != want {
		t.Errorf("why = %q\nwant %q", got, want)
	}
	if !strings.HasPrefix(s.advice(), "what it wrote is still there: remove what of it is not needed") || !strings.HasPrefix((&guardStop{}).advice(), "near a memory limit") {
		t.Errorf("the advice: %q, %q", s.advice(), (&guardStop{}).advice())
	}
	if back := stopOf(handStopOf(s)); back == nil || back.why() != s.why() || !back.disk {
		t.Errorf("a disk stop came back from its record as %+v", back)
	}
	if got := reasonOf(ReasonDisk); got != endDisk {
		t.Errorf("reasonOf(%q) = %v, want endDisk", ReasonDisk, got)
	}
}
