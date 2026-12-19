package inbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/shellquote"
)

// sshOptions are the options every ssh of the inbox's is run with, before
// the host and the command, whatever the person's ssh config says:
//
//	-T, RequestTTY=no                     no terminal on the other machine
//	StrictHostKeyChecking=yes             a machine whose host key this account's ssh
//	                                      does not know already, or whose key changed,
//	                                      is not logged in to: ssh to it by hand first,
//	                                      to see and take its key. The config's
//	                                      accept-new or no would let a machine that
//	                                      stands in for it answer
//	ClearAllForwardings=yes               no port is forwarded either way, and no agent,
//	ForwardAgent=no, ForwardX11=no,       X display or tunnel is lent to the other
//	Tunnel=no                             machine; a forward the config gives the host
//	                                      would also clash with a session of the
//	                                      person's that holds it already
//	ControlMaster=no, ControlPath=none    no connection the person shares is used, and
//	                                      none is made: with the config's ControlMaster
//	                                      auto, the inbox's login would become the
//	                                      master the person's next ssh rides, and that
//	                                      one would run the line's command too
//	RemoteCommand=none                    the command is the inbox's, whatever the
//	                                      config runs there
//	PermitLocalCommand=no                 nothing runs here after the login
//	PreferredAuthentications=publickey,   keys alone: no password is asked for, nor
//	PasswordAuthentication=no,            any other answer typed at a prompt of the
//	KbdInteractiveAuthentication=no,      other machine's
//	NumberOfPasswordPrompts=0
//	ConnectTimeout=15,                    a machine that does not answer, or a
//	ServerAliveInterval=10                connection that died, is given up on
var sshOptions = []string{
	"-T",
	"-o", "RequestTTY=no",
	"-o", "StrictHostKeyChecking=yes",
	"-o", "ClearAllForwardings=yes",
	"-o", "ForwardAgent=no",
	"-o", "ForwardX11=no",
	"-o", "Tunnel=no",
	"-o", "ControlMaster=no",
	"-o", "ControlPath=none",
	"-o", "RemoteCommand=none",
	"-o", "PermitLocalCommand=no",
	"-o", "PreferredAuthentications=publickey",
	"-o", "PasswordAuthentication=no",
	"-o", "KbdInteractiveAuthentication=no",
	"-o", "NumberOfPasswordPrompts=0",
	"-o", "ConnectTimeout=15",
	"-o", "ServerAliveInterval=10",
}

// askNothing is the command gnosh inbox send asks the other machine to run:
// none at all. A key let in by the inbox's line runs the line's command,
// gnosh inbox take, whatever was asked; a key let in some other way, for an
// ordinary login, runs this, which does nothing in any shell and on any
// version of gnosh, and ends with notInbox. So a message is never handed to
// an ordinary login's shell, nor, on a gnosh older than the inbox, to its
// model as a prompt.
const askNothing = "exit 97"

// notInbox is the exit code of askNothing.
const notInbox = 97

// sendDeadline is the most a send may take, all told: the login, the far
// side's 30 seconds to read the message, and room.
const sendDeadline = 90 * time.Second

// sendSSH is what ssh is run with for gnosh inbox send to host, with the
// inbox key at key, before the command: no config at all (-F none), so
// that no key of the person's, no agent, no shared connection and no
// command of their config is used; sshOptions; BatchMode, since nobody may
// be there to answer; the inbox key alone; and what the person's config
// says of the way to the host, as ssh -G reads it (sshWay). The host comes
// after "--", as checkHost took it, and is only a name ssh shows.
func sendSSH(ctx context.Context, ssh, host, key string) ([]string, error) {
	way, err := sshWay(ctx, ssh, host)
	if err != nil {
		return nil, err
	}
	args := append([]string{"-F", "none"}, sshOptions...)
	args = append(args, "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "UpdateHostKeys=no", "-i", key)
	args = append(args, way...)
	return append(args, "--", host), nil
}

// carried are the settings of the person's config that ssh -G says for a
// host and that send carries to its ssh, which reads no config, each as
// -o and its value: everything about how the host's key is checked, so
// that a check the person set (a revoked key, a command that gives known
// keys, DNS, no file of known keys at all: none) is not dropped and their
// own ssh would refuse a host that send reaches; and how the connection
// is made (its algorithms, the address family, the address it leaves
// from, a ProxyCommand). keepNone marks those whose none is a setting
// (no such file) and not their being unset.
var carried = []struct {
	name, option string
	keepNone     bool
}{
	{"userknownhostsfile", "UserKnownHostsFile", true},
	{"globalknownhostsfile", "GlobalKnownHostsFile", true},
	{"hostkeyalias", "HostKeyAlias", false},
	{"revokedhostkeys", "RevokedHostKeys", false},
	{"knownhostscommand", "KnownHostsCommand", false},
	{"verifyhostkeydns", "VerifyHostKeyDNS", false},
	{"checkhostip", "CheckHostIP", false},
	{"hostkeyalgorithms", "HostKeyAlgorithms", false},
	{"casignaturealgorithms", "CASignatureAlgorithms", false},
	{"kexalgorithms", "KexAlgorithms", false},
	{"ciphers", "Ciphers", false},
	{"macs", "MACs", false},
	{"addressfamily", "AddressFamily", false},
	{"bindaddress", "BindAddress", false},
	{"bindinterface", "BindInterface", false},
	{"proxyusefdpass", "ProxyUseFdpass", false},
	{"proxycommand", "ProxyCommand", false},
}

// sshWay asks ssh how the person's config reaches host (ssh -G), and
// returns that as options for an ssh that reads no config: the address,
// the port and the user, with each % doubled, as ssh -G wrote out what
// the config's tokens stood for (an IPv6 zone, fe80::1%lo, would read as
// one); the settings carried; and the way through other machines, a
// ProxyCommand, or a ProxyJump made into one (jumpCommand). Nothing else of
// the config is taken: no key, no agent, no shared connection, no command.
// IdentitiesOnly would not do instead: ssh still tries the keys the config
// names for the host.
func sshWay(ctx context.Context, ssh, host string) ([]string, error) {
	cmd := exec.CommandContext(ctx, ssh, "-G", "--", host)
	out, said := &capped{max: 64 << 10}, &capped{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = out, said
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ssh -G could not say how your ssh config reaches %s: %v%s", host, err, theirWords("ssh", said.b.String()))
	}
	got := map[string]string{}
	for _, line := range strings.Split(out.b.String(), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), " ")
		if key = strings.ToLower(key); ok && got[key] == "" {
			got[key] = strings.TrimSpace(value)
		}
	}
	for _, need := range []string{"hostname", "port", "user"} {
		if got[need] == "" {
			return nil, fmt.Errorf("ssh -G did not say the %s it reaches %s with", need, host)
		}
	}
	doubled := strings.NewReplacer("%", "%%")
	way := []string{"-o", "HostName=" + doubled.Replace(got["hostname"]), "-o", "Port=" + got["port"], "-o", "User=" + doubled.Replace(got["user"])}
	for _, o := range carried {
		if v := got[o.name]; v != "" && (v != "none" || o.keepNone) {
			way = append(way, "-o", o.option+"="+v)
		}
	}
	if jump := got["proxyjump"]; jump != "" && jump != "none" && (got["proxycommand"] == "" || got["proxycommand"] == "none") {
		way = append(way, "-o", "ProxyCommand="+jumpCommand(ssh, jump))
	}
	return way, nil
}

// jumpCommand is a ProxyJump as the ProxyCommand that does the same: the
// person's own ssh, with their config, to the last machine of the jump
// (through the ones before it), there to pass the connection on (-W). The
// jump is the person's login as any ssh of theirs would make it, held to
// sshOptions and asking nothing; so it uses their keys and agent, and a
// key of theirs that asks for a touch asks at every send.
func jumpCommand(ssh, jump string) string {
	hops := strings.Split(jump, ",")
	words := append([]string{ssh}, sshOptions...)
	words = append(words, "-o", "BatchMode=yes")
	if len(hops) > 1 {
		words = append(words, "-J", strings.Join(hops[:len(hops)-1], ","))
	}
	user, host, port := hopParts(hops[len(hops)-1])
	if user != "" {
		words = append(words, "-l", user)
	}
	if port != "" {
		words = append(words, "-p", port)
	}
	words = append(words, "-W", "[%h]:%p", "--", host)
	for i, w := range words {
		if w != "[%h]:%p" {
			w = strings.ReplaceAll(w, "%", "%%")
		}
		words[i] = shellquote.Word(w)
	}
	return strings.Join(words, " ")
}

// hopParts cuts a hop of a ProxyJump, [ssh://][user@]host[:port] as ssh -G
// writes it, into its user, its host and its port, so that ssh is given
// them as OpenSSH hands a jump's last hop on itself: the user to -l, the
// port to -p, and the host alone after --, an IPv6 address out of its
// brackets. A host with its port written onto it is no host ssh resolves,
// and ssh (9.6) takes no IPv6 address in brackets in an ssh:// URI. The
// user is what comes before the last @.
func hopParts(hop string) (user, host, port string) {
	rest := strings.TrimPrefix(hop, "ssh://")
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		user, rest = rest[:i], rest[i+1:]
	}
	host = rest
	switch {
	case strings.HasPrefix(rest, "["):
		if i := strings.IndexByte(rest, ']'); i >= 0 {
			host, port = rest[1:i], strings.TrimPrefix(rest[i+1:], ":")
		}
	case strings.Count(rest, ":") == 1:
		host, port, _ = strings.Cut(rest, ":")
	}
	return user, host, port
}

// theirWords is what another program or machine said on its standard
// error, as the end of a sentence of gnosh's: in one line that does
// nothing to a terminal, and named as whose it is.
func theirWords(whose, said string) string {
	words := strings.TrimSuffix(oneLine(said, 300), ".")
	if words == "" {
		return ""
	}
	return "; " + whose + " said: " + words
}

// exitCode is the exit code of a command that ran, and false for one that
// could not run or was stopped by a signal.
func exitCode(err error) (int, bool) {
	if err == nil {
		return 0, true
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), true
	}
	return 0, false
}

// capped keeps what is written to it, up to max bytes, and notes that more
// came.
type capped struct {
	b    bytes.Buffer
	max  int
	over bool
}

func (w *capped) Write(p []byte) (int, error) {
	n := len(p)
	if room := w.max - w.b.Len(); n > room {
		w.over = true
		p = p[:max(room, 0)]
	}
	w.b.Write(p)
	return n, nil
}
