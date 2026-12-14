package improve

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// git runs git in dir with args and returns what it printed, trimmed; an
// error carries what it said on stderr.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// Every commit is gnosh's own: the machine's name, which git takes
	// from its user, its host or the environment when none is given, says
	// where it ran.
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME="+authorName, "GIT_AUTHOR_EMAIL="+authorEmail,
		"GIT_COMMITTER_NAME="+authorName, "GIT_COMMITTER_EMAIL="+authorEmail)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(lastLines(errb.String(), 4)))
	}
	return strings.TrimSpace(out.String()), nil
}

// workTree is a work tree of the source checkout, made for one fix or one
// review, on a branch of its own or at a commit.
type workTree struct {
	source, dir, branch string
}

// newWorkTree makes a work tree of source at ref, under parent, named name;
// with branch, on a new branch of that name. A tree left by an earlier run
// of the same name is taken away first.
func newWorkTree(ctx context.Context, source, parent, name, branch, ref string) (*workTree, error) {
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}
	dir := filepath.Join(parent, name)
	_, _ = git(ctx, source, "worktree", "remove", "--force", dir)
	_ = os.RemoveAll(dir)
	_, _ = git(ctx, source, "worktree", "prune")
	args := []string{"worktree", "add", "--detach", dir, ref}
	if branch != "" {
		args = []string{"worktree", "add", "-B", branch, dir, ref}
	}
	if _, err := git(ctx, source, args...); err != nil {
		return nil, err
	}
	return &workTree{source: source, dir: dir, branch: branch}, nil
}

// remove takes the work tree away; its branch, and its commits, stay.
func (w *workTree) remove(ctx context.Context) {
	_, _ = git(ctx, w.source, "worktree", "remove", "--force", w.dir)
	_ = os.RemoveAll(w.dir)
}

// changedPaths are the paths the work tree changed from base, committed or
// not, new files included: everything is staged first.
func (w *workTree) changedPaths(ctx context.Context, base string) ([]string, error) {
	if _, err := git(ctx, w.dir, "add", "-A"); err != nil {
		return nil, err
	}
	out, err := git(ctx, w.dir, "diff", "--cached", "--name-only", base)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// addedText is the lines the diff from base to HEAD adds, as one text.
func (w *workTree) addedText(ctx context.Context, base string) (string, error) {
	out, err := git(ctx, w.dir, "diff", "--unified=0", "--no-color", base, "HEAD")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			b.WriteString(line[1:])
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

// diff is the diff from base to HEAD, for a reviewer.
func (w *workTree) diff(ctx context.Context, base string) (string, error) {
	return git(ctx, w.dir, "diff", "--no-color", base, "HEAD")
}

// publicText is every text file of the source at ref, joined: what is
// public already, which a fix may repeat. Files over 2 MB and those that
// are not text are left out.
func publicText(ctx context.Context, source, ref string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "archive", "--format=tar", ref)
	cmd.Dir = source
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	var b strings.Builder
	tr := tar.NewReader(out)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.Typeflag != tar.TypeReg || h.Size > 2<<20 {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			continue
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("git archive %s: %v", ref, err)
	}
	return b.String(), nil
}
