// Command manifest writes the release.json of a release of gnosh: the
// small file that says what the release is, which every gnosh reads to
// learn of it (internal/update). tools/release/build.sh runs it once the
// programs are built.
//
//	go run ./tools/release/manifest -version 1.1.0 -count 2 -commit <hash> \
//	    -time <RFC 3339> -go go1.27.1 -changes changes.txt -dir dist
//
// -version is the release's version and -count its place in the row of
// releases, 1 for the first: the file holds both, since the gnosh of the
// first release reads the count alone (internal/update).
//
// The folder -dir names holds each program twice, as build.sh leaves them:
// gnosh-<os>-<arch>, the program itself, and gnosh-<os>-<arch>.gz, the
// same packed with gzip. The sizes and the SHA-256 written down are read
// from those files and from nowhere else. The file -changes names holds
// the subjects of the commits the release has that the one before it had
// not, the newest first, one a line.
//
// What it writes is read back with the reader gnosh itself uses, and a
// file that reader refuses is not written. Beside release.json it writes
// SHA256SUMS, the SHA-256 of every file of the release, and notes.md,
// the release's page.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/update"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "manifest:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
	version := fs.String("version", "", "the release's version, as 1.1.0")
	count := fs.Int("count", 0, "the release's place in the row of releases, 1 for the first")
	commit := fs.String("commit", "", "the commit the release was built from, by its full hash")
	at := fs.String("time", "", "that commit's time, in RFC 3339")
	released := fs.String("released", "", "when the release is made, in RFC 3339 (default: now)")
	goVersion := fs.String("go", "", "the Go toolchain the programs were built with")
	changes := fs.String("changes", "", "a file of the release's changes, the newest first, one a line")
	dir := fs.String("dir", "", "the folder the programs are in, and the files are written to")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" {
		return fmt.Errorf("-dir names no folder")
	}
	r := update.Release{Semver: *version, Count: *count, Commit: *commit, Go: *goVersion, Files: map[string]update.File{}}
	var err error
	if r.Time, err = time.Parse(time.RFC3339, *at); err != nil {
		return fmt.Errorf("-time %q is no time in RFC 3339: %w", *at, err)
	}
	r.Time = r.Time.UTC()
	r.Released = time.Now().UTC().Truncate(time.Second)
	if *released != "" {
		if r.Released, err = time.Parse(time.RFC3339, *released); err != nil {
			return fmt.Errorf("-released %q is no time in RFC 3339: %w", *released, err)
		}
		r.Released = r.Released.UTC()
	}
	if *changes != "" {
		if r.Changes, err = lines(*changes); err != nil {
			return err
		}
	}
	if r.Changes == nil {
		r.Changes = []string{}
	}

	packed, err := filepath.Glob(filepath.Join(*dir, "gnosh-*.gz"))
	if err != nil {
		return err
	}
	sort.Strings(packed)
	var sums []string
	for _, gz := range packed {
		name := filepath.Base(gz)
		program := strings.TrimSuffix(gz, ".gz")
		platform := strings.TrimPrefix(strings.TrimSuffix(name, ".gz"), "gnosh-")
		size, sum, err := measure(program)
		if err != nil {
			return fmt.Errorf("%s has no program beside it to measure: %w", name, err)
		}
		packedSize, packedSum, err := measure(gz)
		if err != nil {
			return err
		}
		r.Files[platform] = update.File{Name: name, Size: size, SHA256: sum, Packed: packedSize}
		sums = append(sums, packedSum+"  "+name, sum+"  "+strings.TrimSuffix(name, ".gz"))
	}
	if len(r.Files) == 0 {
		return fmt.Errorf("%s holds no gnosh-<os>-<arch>.gz to write down", *dir)
	}

	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	// What every gnosh will read is read here first, the same way.
	read, err := update.Parse(data)
	if err != nil {
		return fmt.Errorf("the file would be one gnosh refuses: %w", err)
	}
	r.Number = read.Number
	if err := os.WriteFile(filepath.Join(*dir, update.Manifest), data, 0o644); err != nil {
		return err
	}
	_, manifestSum, err := measure(filepath.Join(*dir, update.Manifest))
	if err != nil {
		return err
	}
	sums = append(sums, manifestSum+"  "+update.Manifest)
	if err := os.WriteFile(filepath.Join(*dir, "SHA256SUMS"), []byte(strings.Join(sums, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(*dir, "notes.md"), []byte(notes(&r)), 0o644)
}

// lines reads a file's lines, without the empty ones.
func lines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			out = append(out, line)
		}
	}
	return out, sc.Err()
}

// measure returns a file's length and its SHA-256 in hex.
func measure(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(sum.Sum(nil)), nil
}

// notes is the release's page: what it is, what changed, and what each
// program measures, for whoever would rather check than trust.
func notes(r *update.Release) string {
	var b strings.Builder
	fmt.Fprintf(&b, "gnosh %s, built from commit %s (%s)", r.Number, r.Commit, r.Time.Format("2 January 2006"))
	if r.Go != "" {
		fmt.Fprintf(&b, " with %s", r.Go)
	}
	b.WriteString(".\n\n")
	b.WriteString("A gnosh that runs learns of this release by itself, says so, and asks before it fetches anything; `gnosh update` asks at once. ")
	b.WriteString("To install it by hand, unpack the file for your machine, make it a program, and put it where your shell finds it:\n\n")
	b.WriteString("    gunzip gnosh-linux-amd64.gz && chmod 755 gnosh-linux-amd64 && mv gnosh-linux-amd64 ~/.local/bin/gnosh\n\n")
	if len(r.Changes) > 0 {
		b.WriteString("## What changed\n\n")
		for _, c := range r.Changes {
			fmt.Fprintf(&b, "- %s\n", c)
		}
		b.WriteString("\n")
	}
	b.WriteString("## The programs\n\n")
	b.WriteString("Each is built from the commit above by `tools/release/build.sh`, which anybody can run again to compare: the SHA-256 is of the program itself, unpacked.\n\n")
	b.WriteString("| machine | file | bytes | SHA-256 |\n|---|---|---|---|\n")
	for _, platform := range r.Platforms() {
		f := r.Files[platform]
		fmt.Fprintf(&b, "| %s | %s | %d | `%s` |\n", platform, f.Name, f.Size, f.SHA256)
	}
	return b.String()
}
