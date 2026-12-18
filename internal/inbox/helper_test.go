package inbox

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/cli"
)

// The test program runs as another machine's gnosh when it is started with
// helperEnv set: helperHome is the home folder it is to use, helperRelease
// the release it says it is (none when it is empty), and helperGnosh the
// path a line it writes names for gnosh (this program's own when it is
// empty).
const (
	helperEnv     = "INBOX_TEST_HELPER"
	helperHome    = "INBOX_TEST_HOME"
	helperRelease = "INBOX_TEST_RELEASE"
	helperGnosh   = "INBOX_TEST_GNOSH"
)

// TestInboxHelperProcess is not a test: it is gnosh, with the inbox, on a
// machine a test stands in for, as an sshd's forced command or a login
// there runs it, when the test program is started so (helperEnv). The
// words after "--" are gnosh's; SSH_ORIGINAL_COMMAND, what a sender asked
// for, is passed on, for gnosh to leave alone.
func TestInboxHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("run by the tests that stand in for another machine only")
	}
	at := slices.Index(os.Args, "--")
	home := os.Getenv(helperHome)
	code := app.Main(context.Background(), app.Options{
		Args:   os.Args[at+1:],
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Environ: []string{
			"HOME=" + home,
			"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
			"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
			"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
			"PATH=" + os.Getenv("PATH"),
			"SSH_ORIGINAL_COMMAND=" + os.Getenv("SSH_ORIGINAL_COMMAND"),
		},
		Cwd:      home,
		Features: []app.Feature{New(Options{Gnosh: os.Getenv(helperGnosh)})},
		Build:    cli.Build{Commit: "0123456789ab", Time: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), Release: os.Getenv(helperRelease)},
		BuildID:  "test-build",
	})
	os.Exit(code)
}
