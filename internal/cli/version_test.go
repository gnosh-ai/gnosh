package cli

import (
	"runtime/debug"
	"testing"
	"time"
)

func TestVersionLine(t *testing.T) {
	at := time.Date(2026, 11, 13, 1, 5, 22, 0, time.FixedZone("PST", -8*3600))
	for _, c := range []struct {
		b    Build
		want string
	}{
		{Build{Time: at, Commit: "bfdb0d9"}, "2026-11-13T09:05:22Z bfdb0d9 (gnosh)"},
		{Build{Time: at, Commit: "bfdb0d9", Modified: true}, "2026-11-13T09:05:22Z bfdb0d9+changes (gnosh)"},
		{Build{Commit: "bfdb0d9"}, "unknown-time bfdb0d9 (gnosh)"},
		{Build{Time: at}, "2026-11-13T09:05:22Z unknown-commit (gnosh)"},
		{Build{}, "unknown-time unknown-commit (gnosh)"},
		{Build{Modified: true}, "unknown-time unknown-commit+changes (gnosh)"},
		// A release says its version after the name; the time and the
		// commit stay where what installs gnosh reads them.
		{Build{Time: at, Commit: "bfdb0d9", Release: "1.1.0"}, "2026-11-13T09:05:22Z bfdb0d9 (gnosh 1.1.0)"},
		{(Build{Time: at, Commit: "bfdb0d9"}).WithRelease("2.12.3"), "2026-11-13T09:05:22Z bfdb0d9 (gnosh 2.12.3)"},
		{(Build{Time: at, Commit: "bfdb0d9"}).WithRelease(""), "2026-11-13T09:05:22Z bfdb0d9 (gnosh)"},
		{(Build{Time: at, Commit: "bfdb0d9", Release: "1.3.0"}).WithRelease(""), "2026-11-13T09:05:22Z bfdb0d9 (gnosh 1.3.0)"},
	} {
		if got := VersionLine(c.b); got != c.want {
			t.Errorf("VersionLine(%+v) = %q, want %q", c.b, got, c.want)
		}
	}
}

func TestBuildFromInfo(t *testing.T) {
	if got := BuildFromInfo(nil); got != (Build{}) {
		t.Errorf("BuildFromInfo(nil) = %+v, want the empty Build", got)
	}
	info := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "GOOS", Value: "linux"},
		{Key: "vcs", Value: "git"},
		{Key: "vcs.revision", Value: "bfdb0d9c0ffee1234567890abcdef1234567890a"},
		{Key: "vcs.time", Value: "2026-11-13T09:05:22Z"},
		{Key: "vcs.modified", Value: "true"},
	}}
	got := BuildFromInfo(info)
	want := Build{Time: time.Date(2026, 11, 13, 9, 5, 22, 0, time.UTC), Commit: "bfdb0d9c0ffe", Modified: true}
	if !got.Time.Equal(want.Time) || got.Commit != want.Commit || got.Modified != want.Modified {
		t.Errorf("BuildFromInfo = %+v, want %+v", got, want)
	}
	if line := VersionLine(got); line != "2026-11-13T09:05:22Z bfdb0d9c0ffe+changes (gnosh)" {
		t.Errorf("VersionLine = %q", line)
	}
	// Records that are missing or unreadable leave the Build saying so.
	got = BuildFromInfo(&debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "abc"},
		{Key: "vcs.time", Value: "yesterday"},
		{Key: "vcs.modified", Value: "false"},
	}})
	if !got.Time.IsZero() || got.Commit != "abc" || got.Modified {
		t.Errorf("BuildFromInfo = %+v", got)
	}
	// Installed from a module (go install ...@latest) there is no commit
	// recorded, and the pseudo-version names it and its time, in each of
	// its forms; a tagged version names neither.
	for v, want := range map[string]string{
		"v0.0.0-20261116052125-e0bf8238c6f6":        "2026-11-16T05:21:25Z e0bf8238c6f6 (gnosh)",
		"v1.2.4-0.20261116052125-e0bf8238c6f6":      "2026-11-16T05:21:25Z e0bf8238c6f6 (gnosh)",
		"v1.3.0-rc.1.0.20261116052125-e0bf8238c6f6": "2026-11-16T05:21:25Z e0bf8238c6f6 (gnosh)",
		"v0.0.0-20261116052125-e0bf8238c6f6+dirty":  "2026-11-16T05:21:25Z e0bf8238c6f6 (gnosh)",
		"v1.2.3":                            "unknown-time unknown-commit (gnosh)",
		"(devel)":                           "unknown-time unknown-commit (gnosh)",
		"v0.0.0-2026111605212-e0bf8238c6f6": "unknown-time unknown-commit (gnosh)",
		"v0.0.0-20261116052125-e0bf8238c6f6-something": "unknown-time unknown-commit (gnosh)",
	} {
		info := &debug.BuildInfo{Main: debug.Module{Path: "github.com/gnosh-ai/gnosh", Version: v}}
		if line := VersionLine(BuildFromInfo(info)); line != want {
			t.Errorf("installed at %s: VersionLine = %q, want %q", v, line, want)
		}
	}
}

// A time given at link time fills in a build that has none of its own,
// and never one that has.
func TestWithLinkedTime(t *testing.T) {
	when := time.Date(2026, 11, 15, 9, 30, 0, 0, time.UTC)
	if got := (Build{Commit: "abc"}).WithLinkedTime("2026-11-15T09:30:00Z"); !got.Time.Equal(when) {
		t.Errorf("a build with no time: %v", got.Time)
	}
	own := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := (Build{Time: own}).WithLinkedTime("2026-11-15T09:30:00Z"); !got.Time.Equal(own) {
		t.Errorf("a build with a time of its own: %v", got.Time)
	}
	for _, bad := range []string{"", "yesterday", "2026-11-15"} {
		if got := (Build{}).WithLinkedTime(bad); !got.Time.IsZero() {
			t.Errorf("WithLinkedTime(%q) = %v", bad, got.Time)
		}
	}
	if line := VersionLine((Build{Commit: "3e8878f"}).WithLinkedTime("2026-11-15T01:30:00-08:00")); line != "2026-11-15T09:30:00Z 3e8878f (gnosh)" {
		t.Errorf("VersionLine = %q", line)
	}
}
