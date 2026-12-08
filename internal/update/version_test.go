package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseVersion(t *testing.T) {
	for s, want := range map[string]Version{
		"1.0.0":    {1, 0, 0},
		"1.12.3":   {1, 12, 3},
		"0.1.0":    {0, 1, 0},
		"10.20.30": {10, 20, 30},
	} {
		got, err := ParseVersion(s)
		if err != nil || got != want || got.String() != s {
			t.Errorf("ParseVersion(%q) = %v (%q), %v; want %v", s, got, got, err, want)
		}
	}
	for _, s := range []string{"", "1", "1.2", "1.2.3.4", "v1.2.3", "1.2.x", "01.2.3", "1.2.03", " 1.2.3", "1.2.3 ", "1.2.3-rc1", "1.2.3+dirty", "-1.2.3", "0.0.0", "1.2.9999999999"} {
		if v, err := ParseVersion(s); err == nil {
			t.Errorf("ParseVersion(%q) = %v, want it refused", s, v)
		}
	}
	if !(Version{}).IsZero() || (Version{0, 0, 1}).IsZero() {
		t.Error("IsZero does not tell the version that is none from one that is")
	}
}

func TestVersionOrder(t *testing.T) {
	row := []Version{{0, 9, 9}, {1, 0, 0}, {1, 0, 1}, {1, 0, 10}, {1, 1, 0}, {1, 2, 0}, {1, 10, 0}, {2, 0, 0}, {10, 0, 0}}
	for i, v := range row {
		for j, w := range row {
			got := v.Compare(w)
			switch {
			case i < j && got >= 0, i > j && got <= 0, i == j && got != 0:
				t.Errorf("%v against %v is %d", v, w, got)
			}
		}
	}
}

func TestVersionNext(t *testing.T) {
	v := Version{1, 4, 7}
	for kind, want := range map[string]Version{"patch": {1, 4, 8}, "minor": {1, 5, 0}, "major": {2, 0, 0}} {
		if got, err := v.Next(kind); err != nil || got != want {
			t.Errorf("after %v the next %s release is %v, %v; want %v", v, kind, got, err, want)
		}
	}
	if _, err := v.Next("huge"); err == nil {
		t.Error("a kind of release that is none was taken")
	}
}

// The first release was numbered with a whole number, and the gnosh of
// that release knows a release by such a number alone. Its release.json,
// as it was published on 8 December 2026, is read as release 1.0.0 with
// the tag v1; and a later release's file, read the way that gnosh reads
// one (the count under "version", nothing else of a number), still says
// it is newer and where its program is fetched from.
func TestTheFirstRelease(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "release-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if r.Number != (Version{1, 0, 0}) || r.Count != 1 || r.Semver != "" || r.Tag() != "v1" {
		t.Errorf("the first release is read as %v (count %d, %q), tag %s", r.Number, r.Count, r.Semver, r.Tag())
	}
	if len(r.Files) != 4 || r.Files["linux-amd64"].SHA256 != "4e7c83e469500999f53a6c2b27cfb9feee9236d1fec2fd88fcc5cfc50bddf729" {
		t.Errorf("the first release's programs are read as %+v", r.Files)
	}
	// The release itself, and a build made from an older commit.
	if r.Newer(Build{Release: Version{1, 0, 0}, Time: r.Time}) {
		t.Error("the first release is newer than itself")
	}
	if !r.Newer(Build{Time: r.Time.Add(-1)}) {
		t.Error("the first release is not newer than a build of an older commit")
	}

	later, err := Parse([]byte(`{"version":2,"semver":"1.1.0","commit":"0123456789abcdef0123456789abcdef01234567","time":"2026-12-10T00:00:00Z","changes":[],"files":{"linux-amd64":{"name":"gnosh-linux-amd64.gz","size":1,"sha256":"0000000000000000000000000000000000000000000000000000000000000000"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if later.Count <= r.Count {
		t.Errorf("the second release's count is %d: the gnosh of the first, which reads nothing else, would not take it for newer", later.Count)
	}
	if later.Number != (Version{1, 1, 0}) || later.Tag() != "v1.1.0" || !later.Newer(Build{Release: r.Number}) {
		t.Errorf("the second release is read as %v, tag %s", later.Number, later.Tag())
	}
}
