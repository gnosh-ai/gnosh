package inbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/gnosh-ai/gnosh/internal/filelock"
)

// Limits are how much an inbox takes.
type Limits struct {
	// PerMinute and PerHour are the most messages one sender may leave in
	// the minute and in the hour before a new one, and BytesPerHour the
	// most bytes its messages of that hour may take.
	PerMinute, PerHour int
	BytesPerHour       int64
	// SenderWaiting and SenderWaitingBytes are the most messages, and
	// bytes, that one sender may have in the inbox that no session was
	// told yet: so that one machine cannot fill the room every sender
	// shares, and shut the others out.
	SenderWaiting      int
	SenderWaitingBytes int64
	// MaxCount and MaxBytes are the most messages the inbox keeps, and the
	// most bytes their files take, in all.
	MaxCount int
	MaxBytes int64
}

// DefaultLimits are an inbox's limits unless a test says otherwise.
var DefaultLimits = Limits{
	PerMinute: 10, PerHour: 60, BytesPerHour: 256 << 10,
	SenderWaiting: 32, SenderWaitingBytes: 256 << 10,
	MaxCount: 500, MaxBytes: 4 << 20,
}

// senderUse is what one sender has in the inbox, as the names and sizes of
// its files say: no file is read.
type senderUse struct {
	minute, hour int
	hourBytes    int64
	waiting      int
	waitingBytes int64
}

// use is what the sender from has among the files all, at the time now.
func use(all []entry, from string, now time.Time) senderUse {
	var u senderUse
	for _, e := range all {
		if e.from != from {
			continue
		}
		age := now.Sub(e.at)
		if age < time.Minute {
			u.minute++
		}
		if age < time.Hour {
			u.hour++
			u.hourBytes += e.size
		}
		if !e.told {
			u.waiting++
			u.waitingBytes += e.size
		}
	}
	return u
}

// over says which of the sender's limits a message of size bytes more
// would pass, as a *LimitError, or nil.
func (b *Box) over(from string, u senderUse, size int64) error {
	switch {
	case u.minute >= b.Limits.PerMinute:
		return &LimitError{fmt.Sprintf("%s has left %d messages in the last minute, the most it may: try again in a minute", from, u.minute)}
	case u.hour >= b.Limits.PerHour:
		return &LimitError{fmt.Sprintf("%s has left %d messages in the last hour, the most it may: try again later", from, u.hour)}
	case u.hourBytes+size > b.Limits.BytesPerHour:
		return &LimitError{fmt.Sprintf("%s has left %d KiB in the last hour, and may leave %d KiB an hour at most: try again later", from, u.hourBytes>>10, b.Limits.BytesPerHour>>10)}
	case u.waiting >= b.Limits.SenderWaiting:
		return &LimitError{fmt.Sprintf("%s has %d messages here that no session was told yet, the most one machine may have waiting: try again once they are read", from, u.waiting)}
	case u.waitingBytes+size > b.Limits.SenderWaitingBytes:
		return &LimitError{fmt.Sprintf("%s has %d KiB here that no session was told yet, and one machine may have %d KiB waiting at most: try again once they are read", from, u.waitingBytes>>10, b.Limits.SenderWaitingBytes>>10)}
	}
	return nil
}

// Admit says, before a message from from is read, whether one could be
// kept now, by the sender's counts and the room it may take as the names
// and sizes of the files say. It reads no message and takes no lock: Put
// holds the message to the same limits again under the inbox's lock.
func (b *Box) Admit(from string) error {
	if err := CheckName(from); err != nil {
		return err
	}
	all, err := b.entries()
	if err != nil {
		return err
	}
	return b.over(from, use(all, from, b.now()), 1)
}

// takeAtOnce is the most messages the inbox takes at once, from every
// sender together. Each take is a process of its own, started by sshd for
// a connection, and holds its place while the message comes in.
const takeAtOnce = 4

// TakePlace holds a place for a message from from while it is read and
// kept, and refuses at once, never waiting, when the sender has another
// message being taken (one at a time from each machine) or when
// takeAtOnce messages are being taken. release gives the place up.
func (b *Box) TakePlace(from string) (release func(), err error) {
	if err := CheckName(from); err != nil {
		return nil, err
	}
	if err := b.ready(); err != nil {
		return nil, err
	}
	mine, err := filelock.TryFile(filepath.Join(b.Dir, "take-from-"+from+".lock"))
	if errors.Is(err, filelock.ErrContended) {
		return nil, &LimitError{fmt.Sprintf("a message from %s is being taken now, and one is taken at a time from each machine: try again in a moment", from)}
	}
	if err != nil {
		return nil, err
	}
	for i := range takeAtOnce {
		slot, err := filelock.TryFile(filepath.Join(b.Dir, fmt.Sprintf("take-slot-%d.lock", i)))
		if err == nil {
			return func() { slot(); mine() }, nil
		}
		if !errors.Is(err, filelock.ErrContended) {
			mine()
			return nil, err
		}
	}
	mine()
	return nil, &LimitError{fmt.Sprintf("the inbox is taking %d messages now, the most it takes at once: try again in a moment", takeAtOnce)}
}

// Drop takes the message id out of the inbox, told or not.
func (b *Box) Drop(ctx context.Context, id string) error {
	release, err := b.lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	e, err := b.find(id)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no message %s is in the inbox", oneLine(id, 80))
	}
	if err != nil {
		return err
	}
	return os.Remove(e.path)
}

// Clear takes every message out of the inbox, or every one from the
// sender from when from is not "", and says how many it took out.
func (b *Box) Clear(ctx context.Context, from string) (int, error) {
	if from != "" {
		if err := CheckName(from); err != nil {
			return 0, err
		}
	}
	release, err := b.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	all, err := b.entries()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range all {
		if e.id == "" || from != "" && e.from != from {
			continue
		}
		if err := os.Remove(e.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return n, err
		}
		n++
	}
	return n, nil
}

// ReadAll marks every message no session was told yet as told, so that no
// session is told it, and says how many it marked.
func (b *Box) ReadAll(ctx context.Context) (int, error) {
	release, err := b.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	all, err := b.entries()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range all {
		if e.id == "" || e.told {
			continue
		}
		if err := b.Told(e.id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// lock takes the inbox's lock, which keeps two changes from counting the
// same room.
func (b *Box) lock(ctx context.Context) (func(), error) {
	if err := b.ready(); err != nil {
		return nil, err
	}
	release, err := filelock.File(ctx, filepath.Join(b.Dir, "lock"))
	if err != nil {
		return nil, fmt.Errorf("the inbox could not be locked: %w", err)
	}
	return release, nil
}

// Box is a machine's inbox: the folder in gnosh's data folder that the
// messages from the person's other machines come to.
type Box struct {
	// Dir is the inbox's folder.
	Dir string
	// Limits are how much it takes.
	Limits Limits
	// Now reads the clock; nil is time.Now.
	Now func() time.Time
	// nonce, in tests, stands in for the random part of a new message's
	// name.
	nonce func() string
}

// Open returns the inbox kept in the data folder dataDir.
func Open(dataDir string) *Box {
	return &Box{Dir: filepath.Join(dataDir, "inbox"), Limits: DefaultLimits}
}

// Message is a message in the inbox.
type Message struct {
	// ID is its file's name without .json.
	ID string
	// From is the machine it came from, as the line of its key named it;
	// At is when it came, by this machine's clock.
	From string
	At   time.Time
	// Text is the message.
	Text string
	// Told says a session was told it: its file is in read.
	Told bool
}

// stored is a message's file.
type stored struct {
	From string    `json:"from"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// maxFile is the most a message's file may be: its text with every byte
// written as a six-byte escape, and room for the rest.
const maxFile = 6*MaxText + 4096

// idRule is what a message's name is: the time it came in nanoseconds since
// 1970, twenty digits so that the names sort as the times do; the sender's
// name, so that a sender's messages are counted without being read; and
// eight random hexadecimal digits, so that two that come in one nanosecond
// never share a name.
var idRule = regexp.MustCompile(`^([0-9]{20})-([a-z0-9][a-z0-9-]{0,31})-([0-9a-f]{8})$`)

// The folders of an inbox.
func (b *Box) newDir() string  { return filepath.Join(b.Dir, "new") }
func (b *Box) readDir() string { return filepath.Join(b.Dir, "read") }
func (b *Box) tmpDir() string  { return filepath.Join(b.Dir, "tmp") }

func (b *Box) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// LimitError is a message refused because a limit was reached: the
// sender's, or the inbox's room.
type LimitError struct{ Why string }

func (e *LimitError) Error() string { return e.Why }

// Put keeps the message text from the machine from, and returns it as kept.
// It is refused, with an error that says why, when the name or the text is
// not right, when the sender has left as many messages as it may in the
// last minute or hour (a *LimitError), or when the inbox has no room left
// but what messages no session was told take (a *LimitError too).
func (b *Box) Put(ctx context.Context, from, text string) (Message, error) {
	if err := CheckName(from); err != nil {
		return Message{}, err
	}
	if err := CheckText(text); err != nil {
		return Message{}, err
	}
	release, err := b.lock(ctx)
	if err != nil {
		return Message{}, err
	}
	defer release()
	b.sweepTmp()

	now := b.now()
	m := Message{From: from, At: now.UTC(), Text: text}
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(stored{From: m.From, At: m.At, Text: m.Text}); err != nil {
		return Message{}, err
	}

	all, err := b.entries()
	if err != nil {
		return Message{}, err
	}
	if err := b.over(from, use(all, from, now), int64(data.Len())); err != nil {
		return Message{}, err
	}
	if err := b.makeRoom(all, int64(data.Len())); err != nil {
		return Message{}, err
	}

	nonce := b.nonce
	if nonce == nil {
		nonce = randomNonce
	}
	m.ID = fmt.Sprintf("%020d-%s-%s", now.UnixNano(), from, nonce())
	if !idRule.MatchString(m.ID) {
		return Message{}, fmt.Errorf("the message could not be named (%q)", m.ID)
	}
	if err := b.write(m.ID, data.Bytes()); err != nil {
		return Message{}, fmt.Errorf("the message could not be kept: %w", err)
	}
	return m, nil
}

// makeRoom takes out the oldest messages some session was told until one
// of size bytes more fits, and refuses when it would not fit without one no
// session was told.
func (b *Box) makeRoom(all []entry, size int64) error {
	count, total := len(all)+1, size
	for _, e := range all {
		total += e.size
	}
	fits := func() bool { return count <= b.Limits.MaxCount && total <= b.Limits.MaxBytes }
	for _, e := range all {
		if fits() {
			return nil
		}
		if !e.told {
			continue
		}
		if err := os.Remove(e.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("room could not be made in the inbox: %w", err)
		}
		count--
		total -= e.size
	}
	if fits() {
		return nil
	}
	return &LimitError{fmt.Sprintf("the inbox is full: it keeps %d messages and %d KiB at most, and the messages there have not been told to a session yet", b.Limits.MaxCount, b.Limits.MaxBytes>>10)}
}

// write puts the file of the message id into new whole: it is written in
// tmp, with a name nothing else has (O_EXCL) and through no link
// (O_NOFOLLOW), made to last, and then renamed into new, so that nobody
// who reads new ever finds half of it.
func (b *Box) write(id string, data []byte) (err error) {
	tmp := filepath.Join(b.tmpDir(), id+".json")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|noFollow, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	final := filepath.Join(b.newDir(), id+".json")
	if _, lerr := os.Lstat(final); lerr == nil {
		return fmt.Errorf("%s is there already", final)
	}
	if err = os.Rename(tmp, final); err != nil {
		return err
	}
	syncDir(b.newDir())
	return nil
}

// sweepTmp takes out what a take that ended halfway left in tmp. Only the
// holder of the inbox's lock writes there, so with the lock held, all of
// it is left over. A link is taken out, not followed.
func (b *Box) sweepTmp() {
	list, err := os.ReadDir(b.tmpDir())
	if err != nil {
		return
	}
	for _, d := range list {
		if !d.IsDir() {
			_ = os.Remove(filepath.Join(b.tmpDir(), d.Name()))
		}
	}
}

// syncDir makes a rename in dir last through a power cut, where the file
// system allows it.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// randomNonce is eight random hexadecimal digits.
func randomNonce() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ready makes the inbox's folders where they are missing, open to its
// person alone, and checks the ones that are there (holds).
func (b *Box) ready() error {
	if err := os.MkdirAll(filepath.Dir(b.Dir), 0o700); err != nil {
		return fmt.Errorf("gnosh's data folder could not be made: %w", err)
	}
	for _, d := range []string{b.Dir, b.newDir(), b.readDir(), b.tmpDir()} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("the inbox's folder %s could not be made: %w", d, err)
		}
		if err := holds(d); err != nil {
			return err
		}
	}
	return nil
}

// holds checks that the inbox's folder dir is one to keep messages in: a
// folder and no link, this account's own, and open to nobody else. One that
// others may open is made this account's alone.
func holds(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("the inbox's folder %s is a link, which the inbox does not follow: take it out, and gnosh makes the folder anew", dir)
	case !info.IsDir():
		return fmt.Errorf("the inbox's folder %s is not a folder", dir)
	case !mine(info):
		return fmt.Errorf("the inbox's folder %s belongs to another account", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("the inbox's folder %s is open to others and could not be closed: %w", dir, err)
		}
	}
	return nil
}

// entry is a message's file as its name and the folder it is in say,
// before it is read.
type entry struct {
	id, from, path string
	at             time.Time
	size           int64
	told           bool
}

// entries lists the messages' files in new and read, oldest first, by
// their names alone. What is not a plain file is left out: a link is
// never followed. A name that is not a message's counts for the room it
// takes (with an empty id), and for nothing else. A folder that is not
// there holds nothing.
func (b *Box) entries() ([]entry, error) {
	if _, err := os.Lstat(b.Dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err := holds(b.Dir); err != nil {
		return nil, err
	}
	var out []entry
	for _, folder := range []struct {
		dir  string
		told bool
	}{{b.newDir(), false}, {b.readDir(), true}} {
		if _, err := os.Lstat(folder.dir); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := holds(folder.dir); err != nil {
			return nil, err
		}
		list, err := os.ReadDir(folder.dir)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if !d.Type().IsRegular() {
				continue
			}
			info, err := d.Info()
			if err != nil {
				continue
			}
			e := entry{path: filepath.Join(folder.dir, d.Name()), size: info.Size(), told: folder.told}
			if id, ok := cutJSON(d.Name()); ok {
				e.id, e.from, e.at = b.named(id)
			}
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(x, y entry) int {
		switch {
		case x.at.Before(y.at):
			return -1
		case y.at.Before(x.at):
			return 1
		}
		return 0
	})
	return out, nil
}

// errNotMessage says a file in the inbox is no message: not a plain file,
// too long, or not what gnosh inbox take writes.
var errNotMessage = errors.New("is not a message's file")

// seenAfter says whether a message whose read ended with err is looked at
// no more: one that was read, or that is no message, is; one that could
// not be read for now (it moved or went meanwhile) is looked at again.
func seenAfter(err error) bool { return err == nil || errors.Is(err, errNotMessage) }

// aheadAllowed is how far past this machine's clock the time a message's
// name gives may be, for a clock set back a little since it came.
const aheadAllowed = 10 * time.Minute

// named reads a message's name: its id, its sender and when it came. A
// name that is no message's, or whose time cannot be read or lies ahead of
// the clock, gives no id: such a file is no message, since the names are
// what the inbox sorts, counts a sender's messages and tells them by.
func (b *Box) named(id string) (string, string, time.Time) {
	m := idRule.FindStringSubmatch(id)
	if m == nil {
		return "", "", time.Time{}
	}
	ns, err := strconv.ParseInt(m[1], 10, 64)
	at := time.Unix(0, ns).UTC()
	if err != nil || ns <= 0 || at.After(b.now().Add(aheadAllowed)) {
		return "", "", time.Time{}
	}
	return id, m[2], at
}

// find is the message named id, in new or in read, as entries lists it.
func (b *Box) find(id string) (entry, error) {
	name, from, at := b.named(id)
	if name == "" {
		return entry{}, fmt.Errorf("%s is not a message's name", oneLine(id, 80))
	}
	for _, folder := range []struct {
		dir  string
		told bool
	}{{b.newDir(), false}, {b.readDir(), true}} {
		path := filepath.Join(folder.dir, name+".json")
		if info, err := os.Lstat(path); err == nil {
			return entry{id: name, from: from, path: path, at: at, size: info.Size(), told: folder.told}, nil
		}
	}
	return entry{}, fs.ErrNotExist
}

// cutJSON is name without its ".json", and whether it had one.
func cutJSON(name string) (string, bool) {
	if len(name) > 5 && name[len(name)-5:] == ".json" {
		return name[:len(name)-5], true
	}
	return "", false
}

// List returns the messages in the inbox, oldest first, and how many
// files in its folders were left out as no message's: not plain files, or
// not what a message's file holds.
func (b *Box) List() ([]Message, int, error) {
	all, err := b.entries()
	if err != nil {
		return nil, 0, err
	}
	skipped, err := b.strays()
	if err != nil {
		return nil, 0, err
	}
	var out []Message
	for _, e := range all {
		if e.id == "" {
			skipped++
			continue
		}
		m, err := readEntry(e)
		if err != nil {
			skipped++
			continue
		}
		out = append(out, m)
	}
	return out, skipped, nil
}

// strays counts what in new and read is not a plain file.
func (b *Box) strays() (int, error) {
	n := 0
	for _, dir := range []string{b.newDir(), b.readDir()} {
		list, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		for _, d := range list {
			if !d.Type().IsRegular() {
				n++
			}
		}
	}
	return n, nil
}

// readEntry reads the message whose file e is. The file is opened through no
// link and must be a plain file of maxFile bytes at most, and what it holds
// must be a message from the sender its name says, as CheckText would take
// it: a file that came in some other way than gnosh inbox take is held to
// the same rules. A file that is no message gives errNotMessage; any other
// error is one of reading it now, which may pass (it moved or went).
func readEntry(e entry) (Message, error) {
	f, err := os.OpenFile(e.path, os.O_RDONLY|noFollow|noWait, 0)
	if err != nil && !e.told && errors.Is(err, fs.ErrNotExist) {
		// A session told it meanwhile, and it moved to read.
		e.path = filepath.Join(filepath.Dir(filepath.Dir(e.path)), "read", filepath.Base(e.path))
		e.told = true
		f, err = os.OpenFile(e.path, os.O_RDONLY|noFollow|noWait, 0)
	}
	if err != nil {
		return Message{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Message{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return Message{}, fmt.Errorf("%s %w", e.path, errNotMessage)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return Message{}, err
	}
	if len(data) > maxFile {
		return Message{}, fmt.Errorf("%s %w", e.path, errNotMessage)
	}
	var s stored
	if err := json.Unmarshal(data, &s); err != nil {
		return Message{}, fmt.Errorf("%s %w: %v", e.path, errNotMessage, err)
	}
	if s.From != e.from || CheckText(s.Text) != nil {
		return Message{}, fmt.Errorf("%s %w", e.path, errNotMessage)
	}
	return Message{ID: e.id, From: s.From, At: e.at, Text: s.Text, Told: e.told}, nil
}

// Told moves the message id from new to read: a session was told it. One
// that is in read already, or gone, is left as it is.
func (b *Box) Told(id string) error {
	if !idRule.MatchString(id) {
		return fmt.Errorf("%q is not a message's name", id)
	}
	if err := b.ready(); err != nil {
		return err
	}
	err := os.Rename(filepath.Join(b.newDir(), id+".json"), filepath.Join(b.readDir(), id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
