package update

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Fetch gets the release's program for platform and writes it into dir,
// under a name of its own, as a file only its owner can read. The bytes
// are counted and hashed as they arrive, and a program that is not the
// length and the SHA-256 the release names is thrown away: Fetch then
// returns an error and leaves nothing behind. progress, when not nil, is
// told now and then how many of the bytes to fetch have come.
//
// The file it returns is not yet a program anyone runs: Install puts it in
// place.
func (s Source) Fetch(ctx context.Context, r *Release, platform, dir string, progress func(got, of int64)) (path string, err error) {
	f, ok := r.Files[platform]
	if !ok {
		return "", fmt.Errorf("release %d has no gnosh for %s (it has one for: %s)", r.Version, platform, strings.Join(r.Platforms(), ", "))
	}
	address := s.base() + "/download/" + r.Tag() + "/" + f.Name
	body, err := s.open(ctx, address)
	if errors.Is(err, errNotThere) {
		return "", fmt.Errorf("release %d names a program for %s that is not there to fetch (%s): nothing was installed", r.Version, platform, address)
	}
	if err != nil {
		return "", err
	}
	defer body.Close()

	out, err := os.CreateTemp(dir, ".gnosh-fetched-*")
	if err != nil {
		return "", fmt.Errorf("no file could be made in %s for the new gnosh: %w", dir, err)
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(out.Name())
		}
	}()

	// What is fetched is counted before it is unpacked, and never read
	// past what the release says there is.
	most := f.Packed
	if most == 0 {
		most = programMost
	}
	counted := &counter{r: io.LimitReader(body, most+1), of: f.Packed, tell: progress}
	var in io.Reader = counted
	if strings.HasSuffix(f.Name, ".gz") {
		z, zerr := gzip.NewReader(counted)
		if zerr != nil {
			return "", fmt.Errorf("%s is not packed as its name says: %w", address, zerr)
		}
		defer z.Close()
		in = z
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, sum), io.LimitReader(in, f.Size+1))
	switch {
	case err != nil:
		return "", fmt.Errorf("the new gnosh did not arrive whole from %s: %w", address, err)
	case f.Packed > 0 && counted.got > f.Packed:
		return "", fmt.Errorf("%s is longer than the %d bytes release %d names: nothing was installed", address, f.Packed, r.Version)
	case n != f.Size:
		return "", fmt.Errorf("the program from %s is not the %d bytes release %d names (%s): nothing was installed", address, f.Size, r.Version, lengthOf(n, f.Size))
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != f.SHA256 {
		return "", fmt.Errorf("the program from %s is not the one release %d names: its SHA-256 is %s, and the release says %s. Nothing was installed", address, r.Version, got, f.SHA256)
	}
	if err = out.Sync(); err != nil {
		return "", fmt.Errorf("the new gnosh could not be written to %s: %w", dir, err)
	}
	if err = out.Close(); err != nil {
		return "", fmt.Errorf("the new gnosh could not be written to %s: %w", dir, err)
	}
	return out.Name(), nil
}

// lengthOf says how a length that is not the one wanted differs from it.
func lengthOf(n, want int64) string {
	if n > want {
		return "it is longer"
	}
	return fmt.Sprintf("%d bytes came", n)
}

// counter counts what is read through it, and tells of it.
type counter struct {
	r    io.Reader
	got  int64
	of   int64
	told int64
	tell func(got, of int64)
}

// tellEvery is how many bytes come between two words of progress.
const tellEvery = 1 << 20

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.got += int64(n)
	if c.tell != nil && (c.got-c.told >= tellEvery || err == io.EOF && c.got != c.told) {
		c.told = c.got
		c.tell(c.got, c.of)
	}
	return n, err
}

// Installed reports whether the program file at exe is the release's
// program f already: the same bytes, by their SHA-256.
func Installed(exe string, f File) bool {
	file, err := os.Open(exe)
	if err != nil {
		return false
	}
	defer file.Close()
	if fi, err := file.Stat(); err != nil || fi.Size() != f.Size {
		return false
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return false
	}
	return hex.EncodeToString(sum.Sum(nil)) == f.SHA256
}

// Dir is the folder a program for exe is to be fetched into, so that
// Install can put it in exe's place by rename: the folder the program
// file itself is in, behind any link that leads to it.
func Dir(exe string) (string, error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("the program file %s could not be found: %w", exe, err)
	}
	return filepath.Dir(real), nil
}

// Install puts the program at fetched, which Fetch wrote into Dir(exe), in
// the place of the program file exe, by rename: whoever starts gnosh finds
// the old program or the new one, never half of one. The program it
// replaces is kept beside it, under its name with ".before-" and stamp
// after it, and kept is where; a gnosh that runs from the old file runs
// on. Where exe is a link, the file it leads to is the one replaced.
func Install(fetched, exe, stamp string) (kept string, err error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("the program file %s could not be found: %w", exe, err)
	}
	mode := os.FileMode(0o755)
	if fi, err := os.Stat(real); err == nil {
		// The new program may be run by whoever could run the old one.
		mode = fi.Mode().Perm() | 0o500
	}
	if err := os.Chmod(fetched, mode); err != nil {
		return "", fmt.Errorf("the new gnosh could not be made a program (%s): %w", fetched, err)
	}
	kept, err = keep(real, stamp)
	if err != nil {
		return "", err
	}
	if err := os.Rename(fetched, real); err != nil {
		os.Remove(kept)
		return "", fmt.Errorf("the new gnosh could not be put in the place of %s: %w. Nothing changed", real, err)
	}
	return kept, nil
}

// keep keeps the program file at path beside itself, under a name no file
// has yet, and returns the name. A link to the same file is tried first,
// which costs no room; where the folder takes no links, it is copied.
func keep(path, stamp string) (string, error) {
	for i := 0; ; i++ {
		name := path + ".before-" + stamp
		if i > 0 {
			name = fmt.Sprintf("%s-%d", name, i+1)
		}
		err := os.Link(path, name)
		switch {
		case err == nil:
			return name, nil
		case errors.Is(err, os.ErrExist):
			if i < 100 {
				continue
			}
		}
		if cerr := copyFile(path, name); cerr != nil {
			return "", fmt.Errorf("the gnosh that runs now could not be kept as %s: %w. Nothing changed", name, cerr)
		}
		return name, nil
	}
}

// copyFile copies the file at from to a new file at to, with from's mode.
func copyFile(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(to)
		}
	}()
	_, err = io.Copy(out, in)
	return err
}
