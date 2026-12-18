package inbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// clock is a clock a test moves by hand.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// testBox is an inbox in a folder of the test's own, on a clock the test
// moves, that ticks a millisecond at each look so that no two messages
// share a time.
func testBox(t *testing.T) (*Box, *clock) {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	b := Open(data)
	c := newClock()
	b.Now = func() time.Time { c.add(time.Millisecond); return c.Now() }
	return b, c
}

// mustPut keeps a message, failing the test when it is refused.
func mustPut(t *testing.T, b *Box, from, text string) Message {
	t.Helper()
	m, err := b.Put(context.Background(), from, text)
	if err != nil {
		t.Fatalf("Put(%q, %.30q): %v", from, text, err)
	}
	return m
}

// files lists the names in a folder.
func files(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, d := range list {
		out = append(out, d.Name())
	}
	return out
}

func TestPutKeepsAMessageWholeAndPrivate(t *testing.T) {
	b, _ := testBox(t)
	m := mustPut(t, b, "box2", "the backup is done\nfiles in ~/out")
	if !idRule.MatchString(m.ID) || m.From != "box2" || m.Told {
		t.Fatalf("the message kept: %+v", m)
	}
	for _, dir := range []string{b.Dir, b.newDir(), b.readDir(), b.tmpDir()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Errorf("%s is %v, want 0700", dir, info.Mode().Perm())
		}
	}
	if got := files(t, b.tmpDir()); len(got) != 0 {
		t.Errorf("tmp holds %v after the message was kept", got)
	}
	info, err := os.Lstat(filepath.Join(b.newDir(), m.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Errorf("the message's file is %v, want a plain file of 0600", info.Mode())
	}
	all, skipped, err := b.List()
	if err != nil || skipped != 0 || len(all) != 1 {
		t.Fatalf("List = %v, %d, %v", all, skipped, err)
	}
	if got := all[0]; got.ID != m.ID || got.Text != m.Text || got.From != "box2" || !got.At.Equal(m.At) || got.Told {
		t.Errorf("List gives %+v, want %+v", got, m)
	}
}

func TestPutRefusesWhatIsNoMessage(t *testing.T) {
	b, _ := testBox(t)
	for _, c := range []struct{ from, text string }{
		{"AI2", "hi"},
		{"box2/../x", "hi"},
		{"", "hi"},
		{"box2", ""},
		{"box2", strings.Repeat("x", MaxText+1)},
		{"box2", "\x1b]52;c;aGVsbG8=\a"},
		{"box2", "bad \xff byte"},
	} {
		if _, err := b.Put(context.Background(), c.from, c.text); err == nil {
			t.Errorf("Put(%q, %.20q) kept it", c.from, c.text)
		}
	}
	if got := files(t, b.newDir()); len(got) != 0 {
		t.Errorf("new holds %v after only refusals", got)
	}
}

func TestASenderIsHeldToItsRate(t *testing.T) {
	b, c := testBox(t)
	b.Limits.SenderWaiting = 100 // the rate alone, here
	for i := range 10 {
		mustPut(t, b, "box2", "message "+string(rune('a'+i)))
	}
	_, err := b.Put(context.Background(), "box2", "the eleventh in a minute")
	var limit *LimitError
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "minute") {
		t.Fatalf("the eleventh in a minute: %v, want a LimitError about the minute", err)
	}
	// Another sender is not held by box2's count.
	mustPut(t, b, "desk", "mine is separate")

	// Past the minute, up to sixty in the hour.
	for i := range 50 {
		if i%10 == 0 {
			c.add(time.Minute)
		}
		mustPut(t, b, "box2", "more")
	}
	c.add(time.Minute)
	_, err = b.Put(context.Background(), "box2", "the sixty-first in an hour")
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "hour") {
		t.Fatalf("the sixty-first in an hour: %v, want a LimitError about the hour", err)
	}
	c.add(time.Hour)
	mustPut(t, b, "box2", "an hour later it goes in")
}

// One sender may have so much waiting that no session was told, and leave
// so many bytes an hour: one machine cannot fill the room every sender
// shares, and the others still get in.
func TestASenderIsHeldToItsShare(t *testing.T) {
	b, _ := testBox(t)
	b.Limits.PerMinute, b.Limits.PerHour = 1000, 1000
	b.Limits.SenderWaiting = 3
	var limit *LimitError
	var first Message
	for i := range 3 {
		m := mustPut(t, b, "box2", "waiting")
		if i == 0 {
			first = m
		}
	}
	if _, err := b.Put(context.Background(), "box2", "a fourth waiting"); !errors.As(err, &limit) || !strings.Contains(err.Error(), "3 messages here that no session was told yet") {
		t.Fatalf("a fourth waiting from one machine: %v", err)
	}
	if err := b.Admit("box2"); !errors.As(err, &limit) {
		t.Errorf("Admit lets in a sender whose share is full: %v", err)
	}
	mustPut(t, b, "desk", "another machine still gets in")
	if err := b.Told(first.ID); err != nil {
		t.Fatal(err)
	}
	mustPut(t, b, "box2", "one more, once one was read")

	// The bytes that wait, and the bytes of an hour.
	b2, _ := testBox(t)
	b2.Limits.SenderWaitingBytes = 5000
	mustPut(t, b2, "box2", strings.Repeat("x", 3000))
	if _, err := b2.Put(context.Background(), "box2", strings.Repeat("y", 3000)); !errors.As(err, &limit) || !strings.Contains(err.Error(), "KiB here that no session was told yet") {
		t.Fatalf("past the bytes one machine may have waiting: %v", err)
	}
	b3, c3 := testBox(t)
	b3.Limits.BytesPerHour = 5000
	m := mustPut(t, b3, "box2", strings.Repeat("x", 3000))
	if err := b3.Told(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := b3.Put(context.Background(), "box2", strings.Repeat("y", 3000)); !errors.As(err, &limit) || !strings.Contains(err.Error(), "KiB in the last hour") {
		t.Fatalf("past the bytes of an hour: %v", err)
	}
	c3.add(time.Hour)
	mustPut(t, b3, "box2", strings.Repeat("y", 3000))
}

// A take holds its place without waiting: one at a time from each machine,
// takeAtOnce in all, and a refusal at once when there is none.
func TestATakeHoldsItsPlaceWithoutWaiting(t *testing.T) {
	b, _ := testBox(t)
	release, err := b.TakePlace("box2")
	if err != nil {
		t.Fatal(err)
	}
	var limit *LimitError
	if _, err := b.TakePlace("box2"); !errors.As(err, &limit) || !strings.Contains(err.Error(), "a message from box2 is being taken now") {
		t.Errorf("a second take from box2 at once: %v", err)
	}
	var held []func()
	for _, from := range []string{"desk", "ai", "ai2"} {
		r, err := b.TakePlace(from)
		if err != nil {
			t.Fatalf("%s: %v", from, err)
		}
		held = append(held, r)
	}
	if _, err := b.TakePlace("studio"); !errors.As(err, &limit) || !strings.Contains(err.Error(), "taking 4 messages now") {
		t.Errorf("a fifth take at once: %v", err)
	}
	release()
	r, err := b.TakePlace("studio")
	if err != nil {
		t.Errorf("a take once a place came free: %v", err)
	} else {
		r()
	}
	for _, r := range held {
		r()
	}
}

func TestTheInboxHasRoomForSoMuch(t *testing.T) {
	b, c := testBox(t)
	b.Limits.MaxCount = 3
	first := mustPut(t, b, "box2", "one")
	c.add(time.Hour)
	mustPut(t, b, "box2", "two")
	mustPut(t, b, "box2", "three")
	_, err := b.Put(context.Background(), "box2", "four")
	var limit *LimitError
	if !errors.As(err, &limit) || !strings.Contains(err.Error(), "full") {
		t.Fatalf("a fourth in an inbox of three untold: %v, want it refused as full", err)
	}
	// Once a session was told the oldest, it makes room for the next.
	if err := b.Told(first.ID); err != nil {
		t.Fatal(err)
	}
	mustPut(t, b, "box2", "four")
	all, _, err := b.List()
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, m := range all {
		texts = append(texts, m.Text)
	}
	if strings.Join(texts, ",") != "two,three,four" {
		t.Errorf("the inbox holds %v, want two, three and four: the oldest told made room", texts)
	}

	// The bytes are held as the count is.
	b2, _ := testBox(t)
	b2.Limits.MaxBytes = 3000
	mustPut(t, b2, "box2", strings.Repeat("x", 1500))
	if _, err := b2.Put(context.Background(), "box2", strings.Repeat("y", 1500)); !errors.As(err, &limit) {
		t.Fatalf("past the inbox's bytes: %v, want it refused", err)
	}
}

func TestTheInboxFollowsNoLink(t *testing.T) {
	t.Run("the folder new is a link", func(t *testing.T) {
		b, _ := testBox(t)
		mustPut(t, b, "box2", "first")
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.Mkdir(elsewhere, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(b.newDir()); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, b.newDir()); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Put(context.Background(), "box2", "second"); err == nil || !strings.Contains(err.Error(), "link") {
			t.Errorf("Put through a link: %v, want a refusal that names the link", err)
		}
		if got := files(t, elsewhere); len(got) != 0 {
			t.Errorf("the folder the link points at got %v", got)
		}
		if _, _, err := b.List(); err == nil {
			t.Error("List read through the link")
		}
	})
	t.Run("the inbox itself is a link", func(t *testing.T) {
		data := filepath.Join(t.TempDir(), "data")
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		for _, d := range []string{data, elsewhere} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(elsewhere, filepath.Join(data, "inbox")); err != nil {
			t.Fatal(err)
		}
		b := Open(data)
		if _, err := b.Put(context.Background(), "box2", "hello"); err == nil {
			t.Error("Put kept a message through a link")
		}
		if got := files(t, elsewhere); len(got) != 0 {
			t.Errorf("the folder the link points at got %v", got)
		}
	})
	t.Run("a link in new", func(t *testing.T) {
		b, _ := testBox(t)
		real := mustPut(t, b, "box2", "a real one")
		secret := filepath.Join(t.TempDir(), "secret.json")
		if err := os.WriteFile(secret, []byte(`{"from":"box2","at":"2026-12-18T10:00:00Z","text":"read me"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(b.newDir(), "01797587200000000000-box2-00000000.json")
		if err := os.Symlink(secret, link); err != nil {
			t.Fatal(err)
		}
		all, skipped, err := b.List()
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != 1 || all[0].ID != real.ID || skipped != 1 {
			t.Errorf("List = %d messages (%v), %d skipped; want the real one and the link skipped", len(all), all, skipped)
		}
	})
	t.Run("a link where the message is written", func(t *testing.T) {
		b, _ := testBox(t)
		mustPut(t, b, "box2", "makes the folders")
		target := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(target, []byte("untouched"), 0o600); err != nil {
			t.Fatal(err)
		}
		b.nonce = func() string { return "0badc0de" }
		at := b.Now().Add(time.Millisecond) // the next time the clock gives
		name := filepath.Join(b.tmpDir(), formatID(at, "box2", "0badc0de")+".json")
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
		// A file left in tmp is taken out under the lock, a link as a link;
		// were it there still, O_EXCL would refuse it. Either way nothing
		// is written through it.
		m, err := b.Put(context.Background(), "box2", "through the link?")
		if data, _ := os.ReadFile(target); string(data) != "untouched" {
			t.Errorf("the link's target now holds %q", data)
		}
		if err == nil {
			info, lerr := os.Lstat(filepath.Join(b.newDir(), m.ID+".json"))
			if lerr != nil || !info.Mode().IsRegular() {
				t.Errorf("the message kept is %v, %v; want a plain file", info.Mode(), lerr)
			}
		}
		if got := files(t, b.tmpDir()); len(got) != 0 {
			t.Errorf("tmp holds %v", got)
		}
	})
}

func TestWhatATakeLeftHalfwayIsSwept(t *testing.T) {
	b, _ := testBox(t)
	mustPut(t, b, "box2", "makes the folders")
	left := filepath.Join(b.tmpDir(), "01797587200000000000-box2-00000000.json")
	if err := os.WriteFile(left, []byte(`{"from":"box2","te`), 0o600); err != nil {
		t.Fatal(err)
	}
	mustPut(t, b, "box2", "the next one")
	if got := files(t, b.tmpDir()); len(got) != 0 {
		t.Errorf("tmp still holds %v", got)
	}
	if all, skipped, _ := b.List(); len(all) != 2 || skipped != 0 {
		t.Errorf("List = %d messages, %d skipped; the half one must not count", len(all), skipped)
	}
}

// formatID is a message's name as Put makes it.
func formatID(at time.Time, from, nonce string) string {
	return fmt.Sprintf("%020d-%s-%s", at.UnixNano(), from, nonce)
}

func TestALooseFolderIsClosed(t *testing.T) {
	b, _ := testBox(t)
	if err := os.MkdirAll(b.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(b.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustPut(t, b, "box2", "hi")
	info, err := os.Stat(b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("the inbox is %v after a message, want 0700", info.Mode().Perm())
	}
}

func TestToldMovesAMessageOnce(t *testing.T) {
	b, _ := testBox(t)
	m := mustPut(t, b, "box2", "hi")
	for range 2 {
		if err := b.Told(m.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := files(t, b.newDir()); len(got) != 0 {
		t.Errorf("new holds %v", got)
	}
	if got := files(t, b.readDir()); len(got) != 1 || got[0] != m.ID+".json" {
		t.Errorf("read holds %v", got)
	}
	all, _, _ := b.List()
	if len(all) != 1 || !all[0].Told {
		t.Errorf("List = %+v, want one message, told", all)
	}
	for _, bad := range []string{"../../etc/passwd", "x", m.ID + "/..", ""} {
		if err := b.Told(bad); err == nil {
			t.Errorf("Told(%q) = nil, want a refusal", bad)
		}
	}
}

func TestAFileThatIsNoMessageIsNotRead(t *testing.T) {
	b, _ := testBox(t)
	mustPut(t, b, "box2", "makes the folders")
	for name, body := range map[string]string{
		"01797587200000000001-box2-00000001.json": `not json`,
		"01797587200000000002-box2-00000002.json": `{"from":"desk","at":"2026-12-18T10:00:00Z","text":"the name says box2"}`,
		"01797587200000000003-box2-00000003.json": "{\"from\":\"box2\",\"at\":\"2026-12-18T10:00:00Z\",\"text\":\"\\u001b[2J\"}",
		"notes.txt": "a stray file",
	} {
		if err := os.WriteFile(filepath.Join(b.newDir(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	all, skipped, err := b.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || skipped != 4 {
		t.Errorf("List = %d messages, %d skipped; want 1 and 4", len(all), skipped)
	}
}

func TestTakesAtOnceCountAsOne(t *testing.T) {
	b, _ := testBox(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	kept, refused := map[string]bool{}, 0
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := b.Put(context.Background(), "box2", "at once")
			mu.Lock()
			defer mu.Unlock()
			var limit *LimitError
			switch {
			case err == nil:
				kept[m.ID] = true
			case errors.As(err, &limit):
				refused++
			default:
				t.Errorf("Put: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(kept) != 10 || refused != 20 {
		t.Errorf("of 30 at once, %d were kept and %d refused; want 10 and 20", len(kept), refused)
	}
	if got := files(t, b.newDir()); len(got) != 10 {
		t.Errorf("new holds %d files, want 10", len(got))
	}
}
