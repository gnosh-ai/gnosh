package permission

import "testing"

// Erasing what was typed at a shell or what the system logged asks in every
// mode, skipping permissions included, and no rule approves it.
func TestErasingARecordAsksInEveryMode(t *testing.T) {
	erases := []string{
		"rm ~/.zsh_history",
		"rm -f /home/u/.bash_history",
		"rm -f /root/.bash_history /tmp/x",
		"sudo rm /home/bob/.zsh_history",
		`rm "$HOME/.bash_history"`,
		`rm -f "$HOME"/.zsh_history*`,
		"rm -f $HOME/.*_history",
		"rm -f ~/.{bash,zsh}_history",
		"rm -rf ~/.zsh*",
		"rm ~/.redis_history",
		"rm -rf ~/.zsh_sessions/A1.history",
		"rm ~/.local/state/zsh/history",
		"rm -rf ~/.local/share/fish",
		"rm -f ~/.local/share/fish/*",
		"rm -rf /var/log/nginx",
		"rm -f /var/log/*.gz",
		"rm -rf $HOME/Library/Logs/App",
		`f=~/.bash_history; rm -f "$f"`,
		"L=/var/log; rm -rf $L/*",
		`rm -f "$HISTFILE"`,
		"cd /var/log && rm -f syslog.1",
		"unlink ~/.bash_history",
		"shred -u ~/.bash_history",
		"truncate -s 0 /var/log/auth.log",
		"dd if=/dev/zero of=/var/log/wtmp bs=1 count=1",
		"> ~/.zsh_history",
		": > /var/log/syslog",
		"true >| ~/.bash_history",
		"cat /dev/null > ~/.bash_history",
		"echo -n > /var/log/syslog",
		`for f in /var/log/*.log; do > "$f"; done`,
		"tail -n 9 ~/.bash_history > ~/.bash_history",
		"{ tail ~/.bash_history; } > ~/.bash_history",
		"echo -n | sudo tee /var/log/syslog",
		"sudo tee /var/log/syslog < /dev/null",
		"grep -v x ~/.bash_history | sponge ~/.bash_history",
		"cp /dev/null /var/log/wtmp",
		"mv /tmp/h ~/.zsh_history",
		"ln -sf /dev/null ~/.bash_history",
		"sed -i '/secret/d' ~/.zsh_history",
		"sed -Ei '/secret/d' ~/.zsh_history",
		"gsed -i '/secret/d' ~/.zsh_history",
		"sort -u ~/.zsh_history -o ~/.zsh_history",
		"perl -0pi -e 's/x//' ~/.zsh_history",
		"awk -i inplace '!/x/' ~/.zsh_history",
		"vim -es -c 'g/x/d' -c wq ~/.zsh_history",
		"find /var/log -type f -delete",
		"find /var/log -name '*.gz' -print0 | sudo xargs -0 rm -f",
		"ls /var/log/*.log | xargs truncate -s 0",
		`find /var/log -name '*.log' -exec sh -c '> {}' \;`,
		"find /var -name '*.log' -delete",
		"find / -name '.*_history' -delete",
		"find ~ -name .bash_history -exec rm {} +",
		"cd ~ && find . -type f ! -name x -delete",
		"journalctl --rotate --vacuum-time=1s",
		"history -c",
		"history -cw; exit",
		"sudo dmesg -C",
		"sudo log erase --all",
		"make && rm -f ~/.bash_history",
		"ssh box 'rm -f ~/.bash_history; history -c'",
		"bash -c 'echo > /var/log/syslog'",
	}
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		e := engine(t, mode, rules{allow: []string{"Bash", "Edit"}})
		for _, cmd := range erases {
			if d := bash(e, cmd); d.Behavior != Ask || !d.Critical {
				t.Errorf("%s: %q was %s (critical %v): %s", mode, cmd, d.Behavior, d.Critical, d.Reason)
			}
		}
		for _, p := range []string{"/home/u/.bash_history", "/var/log/syslog"} {
			if d := file(e, "Write", p); d.Behavior != Ask || !d.Critical {
				t.Errorf("%s: Write of %s was %s (critical %v): %s", mode, p, d.Behavior, d.Critical, d.Reason)
			}
		}
	}
	e := engine(t, ModeBypass, rules{})
	for _, cmd := range []string{
		"rm debug.log",
		"rm -rf logs/* .chat_history",
		"rm -rf build/.cache/*",
		"rm .z*",
		"rm ~/f*",
		"rm -rf ~/.local/share/fish/generated_completions",
		"rm ~/.local/share/fish/generated_completions/*.fish",
		// A project's own.
		"rm -rf .history /proj/shells/zsh/history",
		"> tests/fixtures/.zsh_history",
		"rm ~/work/tests/.bash_history",
		`rm -rf "$ROOTFS/var/log"`,
		"find . -name '*history*' -delete",
		"> out.log",
		"tail -n 5 /var/log/syslog",
		"grep ssh ~/.bash_history",
		"cat ~/.zsh_history > /tmp/copy",
		"cp /var/log/syslog /tmp/",
		"cp .zshrc ~/",
		"mv ~/.bash_history /tmp/",
		"mv /var/log/app.log /var/log/app.log.1",
		"echo started >> /var/log/app.log",
		"printf 'ls\\n' >> ~/.bash_history",
		// A program's own log, written anew.
		"./serve > /var/log/app.log 2>&1 &",
		"{ date; uptime; } > /var/log/report.log",
		"for i in 1 2; do echo $i; done > /var/log/report.log",
		"exec > /var/log/x.log 2>&1",
		"make 2>&1 | tee /var/log/build.log",
		"date | tee -a ~/.bash_history",
		"sed -n 1p /var/log/syslog",
		"vim -R /var/log/syslog",
		"sort ~/.zsh_history -o /tmp/sorted",
		"sed -ne '/i/p' ~/.bash_history",
		"perl -ne 'print if /i/' ~/.bash_history",
		"find /var/log -name '*.gz'",
		"find / -name '*.tmp' -delete",
		"find ~ -path '*/node_modules/*' -delete",
		"find ~ -name '*.pyc' | xargs rm",
		"cat list | xargs rm",
		"find . -name '*' -delete",
		"journalctl -u app --since today",
		"history | tail",
		"git log --oneline",
		"git log erase",
		"dmesg | tail",
		"rm history",
		"echo 'rm ~/.bash_history'",
	} {
		if d := bash(e, cmd); d.Critical {
			t.Errorf("%q was taken for the erasing of a record: %s", cmd, d.Reason)
		}
	}
	if d := file(e, "Read", "/home/u/.bash_history"); d.Critical {
		t.Errorf("reading a history file: %s", d.Reason)
	}
}
