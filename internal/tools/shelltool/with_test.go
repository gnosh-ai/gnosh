package shelltool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// What Options.With says goes over each of the model's commands on this
// machine: a folder first on the PATH, whatever the environment file makes of
// it, and variables. The person's own commands have none of it.
func TestWith(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "env.sh")
	if err := os.WriteFile(envFile, []byte("export PATH=/usr/bin:/bin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := dir
	m := newManager(t, Options{EnvFile: envFile, With: func(command string) (string, []string) {
		if !strings.Contains(command, "PUSHES") {
			return "", nil
		}
		return first, []string{"PUSHES=on"}
	}})
	env := newEnv(t)
	const ask = `echo "$PATH ${PUSHES-none} $#"`
	say := func(tool core.Tool, command string) string {
		t.Helper()
		res, err := tool.Run(t.Context(), core.ToolCall{ID: "c", Name: BashName, Input: mustJSON(t, args{argCommand: command})}, env)
		if err != nil {
			t.Fatal(err)
		}
		return core.TextOf(res.Content)
	}
	bash := toolNamed(t, m, BashName)
	for _, tt := range []struct {
		tool          core.Tool
		command, want string
	}{
		{bash, ask, "\n" + dir + ":/usr/bin:/bin on 0"},
		{bash, ask + " # " + strings.Repeat("x", longCommand), "\n" + dir + ":/usr/bin:/bin on 0"},
		{bash, `echo "$PATH $#"`, "\n/usr/bin:/bin 0"},
		{m.PersonsBash(), ask, "\n/usr/bin:/bin none 0"},
	} {
		if got := say(tt.tool, tt.command); !strings.HasSuffix(got, tt.want) {
			t.Errorf("%.40s: %q, want %q", tt.command, got, tt.want)
		}
	}
	_, o := newFarBox(t, plan{}, Options{})
	o.With = func(command string) (string, []string) {
		t.Errorf("asked about %q, which runs on another machine", command)
		return "", nil
	}
	onHost(t, newManager(t, o), newEnv(t), "render", "echo PUSHES")
	first = filepath.Join(dir, "gone")
	if got := say(bash, ask); !strings.Contains(got, "\n/usr/bin:/bin on 0") {
		t.Errorf("a folder that is not there: %q", got)
	}
}
