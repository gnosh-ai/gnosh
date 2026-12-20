package inbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A machine the person marks as trusted (gnosh inbox trust NAME) is one
// whose messages start no inbox hold: a session told one goes on in its
// own permission mode, as for the person's own words. It is for machines
// the person fully controls and wants to drive each other unattended; and
// a prompt injection on such a machine can then act here with this
// session's full mode. Trust is the receiver's to give, kept by name in
// the inbox's own folder (trustedFile), which the model can neither read
// nor change, and read as each message is told, so that taking trust away
// holds every message told after it, those already waiting too. A name is
// bound to one key by its line in authorized_keys: another key for it
// goes in only with --replace, which is itself a change only the person
// makes. trust and untrust are refused to gnosh's own shell tool, and the
// permission engine asks about them in every mode, as about every change
// to the inbox (spec/DECISIONS.md item 471).

// trustedFile is the file, in the inbox's folder, of the names of the
// machines the person trusts, one a line.
const trustedFile = "trusted"

// maxTrusted is how large the file of trusted names may be read.
const maxTrusted = 16 << 10

// Trusted returns the names of the machines the person trusts, sorted. A
// file that is not there trusts none; one that is a link, or not a plain
// file, is refused.
func (b *Box) Trusted() ([]string, error) {
	path := filepath.Join(b.Dir, trustedFile)
	f, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the inbox's list of trusted machines could not be read: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("the inbox's list of trusted machines, %s, is not a plain file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxTrusted+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTrusted {
		return nil, fmt.Errorf("the inbox's list of trusted machines, %s, is larger than %d bytes", path, maxTrusted)
	}
	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		if name := strings.TrimSpace(line); nameRule.MatchString(name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// IsTrusted reports whether the person trusts the machine name. A list
// that cannot be read trusts nobody.
func (b *Box) IsTrusted(name string) bool {
	names, err := b.Trusted()
	return err == nil && slices.Contains(names, name)
}

// SetTrusted puts the machine name on the list of trusted machines, or
// takes it off, under the inbox's lock, and reports whether that changed
// the list.
func (b *Box) SetTrusted(ctx context.Context, name string, trusted bool) (changed bool, err error) {
	if !nameRule.MatchString(name) {
		return false, fmt.Errorf("%q is not a machine's name: names are a-z, 0-9 and -, 32 at most, and start with a letter or a digit", name)
	}
	release, err := b.lock(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	names, err := b.Trusted()
	if err != nil {
		return false, err
	}
	has := slices.Contains(names, name)
	if has == trusted {
		return false, nil
	}
	if trusted {
		names = append(names, name)
		slices.Sort(names)
	} else {
		names = slices.DeleteFunc(names, func(n string) bool { return n == name })
	}
	path := filepath.Join(b.Dir, trustedFile)
	tmp, err := os.CreateTemp(b.Dir, ".trusted-*")
	if err != nil {
		return false, err
	}
	text := ""
	if len(names) > 0 {
		text = strings.Join(names, "\n") + "\n"
	}
	_, werr := tmp.WriteString(text)
	if cerr := tmp.Close(); werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return false, errors.Join(werr, cerr)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return false, err
	}
	return true, nil
}
