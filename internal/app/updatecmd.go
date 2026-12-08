package app

import (
	"bufio"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/update"
)

// updateCommand is `gnosh update`: what /update does in a session, from a
// shell. It asks the releases' address for the newest release, says what
// it is, and installs it after a yes: typed at the terminal, or given
// ahead with --yes, which is what a script says. With --check it only
// says. It exits 0 when this gnosh is the newest, when the newer one was
// installed, and after --check; 1 when a newer release was not installed
// or the address could not be asked.
func (p *program) updateCommand(ctx context.Context, inv cli.Invocation) int {
	if p.o.Releases == "" {
		p.errf("this gnosh was not told where its releases are published, so it looks for none. This is %s.", thisIs(p.o.Build))
		return cli.ExitFailure
	}
	// Where what the machine heard of the releases is kept, when the
	// folder's config can be read; a config with mistakes does not stand
	// in the way of a newer gnosh.
	var file, lock string
	if st, _ := p.prepare(ctx, inv, false); st != nil && st.cfg != nil {
		file = filepath.Join(st.cfg.Paths.StateDir, "releases.json")
		lock = filepath.Join(st.cfg.Paths.StateDir, "update.lock")
	}
	r, err := p.latestRelease(ctx)
	if err != nil {
		p.errf("gnosh's releases could not be looked at: %v. This is %s.", err, thisIs(p.o.Build))
		return cli.ExitFailure
	}
	if file != "" {
		if err := (update.State{Checked: p.now(), Latest: r, Skipped: update.ReadState(file).Skipped}).Write(file); err != nil {
			p.warnf("%v", err)
		}
	}
	switch {
	case r == nil:
		fmt.Fprintf(p.stdout, "No release of gnosh has been published yet at %s. This is %s.\n", p.releases().Address(), thisIs(p.o.Build))
		return cli.ExitOK
	case !r.Newer(p.thisBuild()):
		fmt.Fprintf(p.stdout, "This is %s, and no release is newer (the newest is gnosh %s).\n", thisIs(p.o.Build), r.Number)
		return cli.ExitOK
	}
	fmt.Fprintln(p.stdout, p.releaseFacts(r))
	if inv.Check {
		return cli.ExitOK
	}
	if _, ok := r.Files[update.Platform()]; !ok {
		return cli.ExitFailure
	}
	if !inv.Yes {
		if !p.o.StdinIsTerminal {
			p.errf("gnosh %s was not installed: nobody is at a terminal to say yes. gnosh update --yes installs it without asking.", r.Number)
			return cli.ExitFailure
		}
		fmt.Fprintf(p.stdout, "\nInstall gnosh %s? Type yes and Enter; anything else leaves this gnosh as it is: ", r.Number)
		line, _ := bufio.NewReader(p.o.Stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
		default:
			fmt.Fprintf(p.stdout, "gnosh %s was not installed.\n", r.Number)
			return cli.ExitFailure
		}
	}
	fmt.Fprintf(p.stdout, "Fetching gnosh %s …\n", r.Number)
	kept, already, err := p.installRelease(ctx, r, lock, nil)
	switch {
	case err != nil:
		p.errf("gnosh %s was not installed: %v. The gnosh at %s is as it was.", r.Number, err, p.o.Executable)
		return cli.ExitFailure
	case already:
		fmt.Fprintf(p.stdout, "gnosh %s is installed at %s already.\n", r.Number, p.o.Executable)
		return cli.ExitOK
	}
	fmt.Fprintf(p.stdout, "gnosh %s is installed at %s. The gnosh it replaced is kept as %s.\nA session that runs goes over to it by itself, once nothing runs in it and nothing is typed.\n", r.Number, p.o.Executable, kept)
	return cli.ExitOK
}
