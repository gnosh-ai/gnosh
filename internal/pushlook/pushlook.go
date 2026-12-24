// Package pushlook looks at what a git push sends, as git is about to send
// it, and stops one that would put before everyone what names the person's
// own machines (spec/DECISIONS.md item 496).
//
// A commit made on the person's own machine picks up where it was made: their
// home folder in a path, the name or the address of one of their servers in
// a script. In a repository anyone can read, that is out for good once it is
// pushed. What a push sends is git's to know: the line that pushes may commit
// first, go to another folder, or be a script. git tells it to a pre-push
// hook, so a command that may push has a git of gnosh's first on its PATH
// (Look.For), which hands every command to the real one, and what pushes with
// gnosh's own hooks. The one before a push starts gnosh by Word to look
// (Main), and each then runs the repository's own.
//
// It is a seat belt, not a lock. Not seen is a push by another program than
// git; by a git named by its path, put before gnosh's on the PATH or with its
// hooks turned off by -c; by a line that does not say push, publish, deploy or
// release; by what git runs itself (one of the repository's hooks, rebase -x, an
// alias for a script, or one with --no-verify in it); with a cleaned
// environment (a login shell's); or on another machine. Where any of this is
// missing the real git runs as ever.
package pushlook

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/shellquote"
)

// Word is what gnosh is started with to look.
const Word = "push-look"

// Var is the variable that has a command's pushes looked at: on; only, when
// the repository's own hook is not to run (--no-verify); and off for one that
// goes past the look, which a person is asked about first.
const Var = "GNOSH_PUSH_LOOK"

// Beside the scripts, settingFile holds git's setting for the folder they are
// in, quoted as git hands it to what it starts, and namesFile the Names.
const (
	settingFile = "setting"
	namesFile   = "names.json"
)

// stopped is the exit code that stops a push: one that no other gnosh ends
// with, should an older one be put back where this one was.
const stopped = 97

// gitScript is the git that stands first on the PATH. It runs the first there
// that is no look's, on a PATH without them: that git may be a script of
// somebody's that goes on to the next. (Its variables have names no one
// exports: git would hand them on.)
const gitScript = `#!/bin/sh
# gnosh puts this before git on the PATH of a command that may push. What
# pushes runs with the hooks beside this file; every other command is git's own.
set -f
gnosh_git= gnosh_path= gnosh_sub= gnosh_value= gnosh_does=
gnosh_all=$PATH: # (with one colon more, a last entry that is empty counts)
IFS=:
for gnosh_a in $gnosh_all; do
	case $gnosh_a in */push/???????????????? | */push/????????????????/) continue ;; esac # (a folder like this one)
	gnosh_path=$gnosh_path:$gnosh_a
	if [ -z "$gnosh_git" ] && [ -f "$gnosh_a/git" ] && [ -x "$gnosh_a/git" ]; then gnosh_git=$gnosh_a/git; fi
done
unset IFS
if [ -z "$gnosh_git" ]; then echo "git: command not found" >&2; exit 127; fi
for gnosh_a; do
	if [ "$gnosh_value" ]; then gnosh_value=; continue; fi
	case $gnosh_a in
	-C | -c | --git-dir | --work-tree | --namespace | --config-env | --attr-source) gnosh_value=1 ;;
	-*) ;;
	*) gnosh_sub=$gnosh_a; break ;;
	esac
done
case $GNOSH_PUSH_LOOK-$gnosh_sub in
on-push) gnosh_does=push ;;
on-subtree | on-submodule) gnosh_does=" $*" ;;
on-*push* | on-*publish* | on-*deploy* | on-*release*) # an alias, or a git-NAME of somebody's
	gnosh_does=$("$gnosh_git" config --get "alias.$gnosh_sub" 2>/dev/null) || gnosh_does=" push" ;;
esac
case $gnosh_does in *push*)
	if IFS= read -r gnosh_ours < "${0%/*}/setting"; then
		export GIT_CONFIG_PARAMETERS="${GIT_CONFIG_PARAMETERS:+$GIT_CONFIG_PARAMETERS }$gnosh_ours"
		case $gnosh_does in push*) # (its --no-verify leaves out the repository's own hook, not the look)
			for gnosh_a; do
				shift
				case $gnosh_a in
				--no-verify | --no-verif | --no-veri) export GNOSH_PUSH_LOOK=only ;;
				*) set -- "$@" "$gnosh_a" ;;
				esac
			done
			;;
		esac
	fi 2>/dev/null
	;;
esac
PATH=${gnosh_path#:}
exec "$gnosh_git" "$@"
`

// hookScript is each of the hooks; LOOK stands for the words that start
// gnosh, and STOPPED for the code it stops a push with.
const hookScript = `#!/bin/sh
# gnosh's. Before a push it looks at what is sent. Then the repository's own
# hook of this name runs in its place, found and run without the setting that
# led here.
IFS= read -r gnosh_ours < "${0%/*}/setting"
gnosh_set=${GIT_CONFIG_PARAMETERS%%"$gnosh_ours"*}${GIT_CONFIG_PARAMETERS#*"$gnosh_ours"}
gnosh_set=${gnosh_set# }
export GIT_CONFIG_PARAMETERS="${gnosh_set% }" # (with a blank at its end, git before 2.31 reads none of it)
gnosh_own=$(git rev-parse --git-path hooks)/${0##*/}
if [ "${0##*/}" != pre-push ]; then
	[ ! -x "$gnosh_own" ] || exec "$gnosh_own" "$@"
	exit 0
fi
gnosh_sent=$(cat)
printf '%s\n' "$gnosh_sent" | LOOK "$@"
[ $? != STOPPED ] || exit 1
[ "$GNOSH_PUSH_LOOK" != only ] && [ -x "$gnosh_own" ] || exit 0
[ "$gnosh_sent" ] || exec "$gnosh_own" "$@" </dev/null
exec "$gnosh_own" "$@" <<GNOSH
$gnosh_sent
GNOSH
`

// hooks are those git runs on this side of a push, and of what else an alias
// or a line for each submodule does on the way: it may commit first.
var hooks = strings.Fields(`pre-push reference-transaction pre-commit pre-merge-commit prepare-commit-msg commit-msg post-commit post-checkout post-merge
	post-rewrite post-index-change pre-rebase pre-auto-gc applypatch-msg pre-applypatch post-applypatch sendemail-validate`)

// Look is what a session's commands are looked at with.
type Look struct{ dir string }

// Install makes the folder a look runs from, in the folder push of state, or
// puts one right (what installs hooks from an alias that pushes writes them
// there). It is named after what is in it, so that sessions that look for the
// same share one, and none becomes another under a command that runs, or under a
// program that noted where it found git (CMake does). program is gnosh.
func Install(state, program string, names Names) (*Look, error) {
	know, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{gitScript, hookScript, program, string(know)}, "\x00")))
	dir := filepath.Join(state, "push", hex.EncodeToString(sum[:8])) // (gitScript tells its like by this form)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	files := map[string]string{settingFile: "'core.hooksPath=" + strings.ReplaceAll(dir, "'", `'\''`) + "'\n", namesFile: string(know), "git": gitScript}
	look := strings.NewReplacer("| LOOK", "| "+shellquote.Words([]string{program, Word, dir}), "STOPPED", strconv.Itoa(stopped)).Replace(hookScript)
	for _, name := range hooks {
		files[name] = look
	}
	for name, text := range files {
		if err := put(filepath.Join(dir, name), text); err != nil {
			return nil, err
		}
	}
	if _, err := exec.LookPath(filepath.Join(dir, "git")); err != nil {
		return nil, err // (a disk that no program is started from)
	}
	return &Look{dir}, nil
}

// put writes a file in one step, and leaves one alone that says the same:
// another session may be running it.
func put(path, text string) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == text {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	return errors.Join(err, f.Chmod(0o700), f.Close(), os.Rename(f.Name(), path))
}

// mayPush finds a line that may push: git push, gh repo create --push, and
// a script's, by the name such a script has. (A build's --release is none.)
var mayPush = regexp.MustCompile(`push|publish|deploy|(?:^|[^\w=-]|\w-)release`)

// MayPush reports whether a command says that it may push.
func MayPush(command string) bool { return mayPush.MatchString(command) }

// GoesPast reports whether a command may have a push of its go past the look.
func GoesPast(command string) bool { return MayPush(command) && strings.Contains(command, Var) }

// For returns what a command that may push is run with: the folder that goes
// first on its PATH, and what is laid over its environment.
func (l *Look) For() (first string, env []string) { return l.dir, []string{Var + "=on"} }
