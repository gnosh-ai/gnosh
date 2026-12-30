// Package inbox is short messages between a person's machines
// (spec/DECISIONS.md item 456): every machine that runs gnosh has an inbox,
// another of the person's machines leaves a message in it over ssh, and a
// gnosh session that runs there is told the message before its next reply,
// as a message from the machine that sent it and never as the person's
// words.
//
// Jae, 18 December 2026, of the inbox one of his machines had built for
// itself as a program apart from gnosh, which only that machine had: "why
// doesn't [a machine of his] have it? it should be part of gnosh. and of
// course it should be secure..."
//
// # The way in
//
// There is no port of its own. A message comes over ssh, from a key that
// the person let in with one line of ~/.ssh/authorized_keys, which gnosh
// inbox allow prints:
//
//	restrict,command="/home/u/.local/bin/gnosh inbox take --from box2" ssh-ed25519 AAAA... gnosh-inbox-from-box2
//
// sshd runs that command whatever the other side asked to run, and restrict
// takes away the terminal and every forwarding: the key can do nothing on
// this machine but leave a message. The sender's name comes from the line,
// never from the message, and SSH_ORIGINAL_COMMAND, what the sender asked
// for, is not read. To let a machine in no more, its line is taken out.
//
// gnosh reads authorized_keys as sshd reads it (parseAuthLine: a tab ends
// a key's type as a blank does; \" is the one escape, inside quotes or
// out), and a sender's line is the inbox's own only as gnosh writes it,
// byte for byte: gnosh inbox senders names what else a line lets its key
// do (an option that loosens restrict, a command that runs more than gnosh
// inbox take), and an earlier line of the same key, which sshd uses
// instead; a line with two commands, which sshd lets no key in by, is no
// sender. A sender is found wherever inbox take stands in a line's command
// ("take --from late; touch x" is late's, and runs more), and a line
// whose command names gnosh or inbox take with no name gnosh can read is
// listed as "?" (item 461). A name is one machine's: a second key for it
// goes in only with --replace (ReplaceLine), which never takes out a line
// that opens a login. --addresses holds a key to sshd's from= list. Only
// ~/.ssh/authorized_keys is read: sshd may read authorized_keys2, another
// AuthorizedKeysFile, or an AuthorizedKeysCommand too, and senders says so.
//
// What the line does not stop (item 460): sshd runs its command through
// the account's login shell, so the shell's startup files run first
// (~/.zshenv; ~/.bashrc, which bash on Debian and Ubuntu reads for a
// command over ssh; fish's config.fish), with LANG and LC_* as the sender
// sets them where sshd's AcceptEnv takes them; /etc/ssh/sshrc runs, as
// restrict stops only ~/.ssh/rc; a ForceCommand of sshd_config, a Match
// block's too, runs in place of the line's command (an internal-sftp there
// gives the inbox key the account's files); every message is a whole
// login, PAM's session included; and a Mac whose Remote Login is turned on
// for the inbox takes passwords too, unless sshd_config says otherwise.
// The safest way, not built, is an account of its own that only takes
// messages (a Match User block with its own ForceCommand and
// AuthorizedKeysFile, and no startup files) and hands them on.
//
// A sender logs in with a key of its own for the inbox (gnosh inbox key),
// kept in gnosh's data folder: sshd takes the first line of a key, so a
// key that already opens a login on the other machine could never be the
// inbox's there. gnosh inbox send offers that key and no other: it reads no
// ssh config (-F none), and takes from the person's only the way to the
// host, as ssh -G says it (sendSSH), since ssh tries the keys a config
// names for a host whatever IdentitiesOnly says: the address, port and
// user (a % of the address doubled, as ssh reads tokens there), every
// setting of how the host's key is checked (known hosts files, none
// included, RevokedHostKeys, KnownHostsCommand, VerifyHostKeyDNS and the
// rest: carried), the connection's own (key exchange, ciphers, MACs,
// AddressFamily, BindAddress, BindInterface, ProxyUseFdpass), and a jump,
// whose last hop goes as OpenSSH hands it on, -l user -p port and the
// host alone, an IPv6 address out of its brackets (hopParts: ssh 9.6
// takes none in brackets in an ssh:// URI). A setting it does not carry
// is not read, so a host that needs one fails closed. It asks the far
// side to run nothing (askNothing, exit 97): the line's command runs
// gnosh inbox take whatever is asked, and a login that is no inbox
// line's runs nothing, so a message never reaches an ordinary login's
// shell, nor an older gnosh's model as a prompt. A send counts only with
// take's receipt.
//
// # Pairing
//
// gnosh inbox pair sets two machines up to send each other messages, so
// that no key is copied around by hand (item 457): this machine and a host,
// or, from a third machine that reaches both, two hosts. It logs in to each
// host with the person's own ssh, by key alone, and runs fixed commands
// there through /bin/sh, which finds gnosh on the PATH or in
// ~/.local/bin: first gnosh --version, and nothing more where that gnosh is
// older than the inbox (inboxSince) or no release, since to such a gnosh
// the words gnosh inbox are a prompt for its model; then gnosh inbox key,
// whose answer must be exactly one inbox key (inboxKey); then gnosh inbox
// allow <name> - --write, with the other machine's key on its standard
// input. No key is ever in a command line, and nothing a machine printed
// goes into a command another machine's shell reads. It stops at the first
// step that fails, saying what was done and what was not; run again, it
// finds every line in place and changes nothing.
//
// # What a message may be, and how many
//
// A message is UTF-8 text of 16 KiB at most, with no control character
// but the line end and the tab, none of the marks that turn the order
// text is drawn in (app.ActsOnTerminal), and none that a terminal draws
// as nothing (text.CleanInvisible, the rule a person's own prompt is
// cleaned by): tag characters and zero-width ones could spell words the
// person never sees and the model reads. Wherever a message is shown, to
// the person or the model, such characters are written as their code
// points (text.ShowInvisible), and the model is given each message in a
// block named with the message's own random part (prompt.InboxBlock),
// which its sender could not know. A sender may leave 10 a minute, and 60
// and 256 KiB an hour, and have 32 messages and 256 KiB that no session was
// told yet (Limits): so one machine cannot fill the room every sender
// shares. The inbox keeps 500 messages and 4 MiB at most: the oldest
// messages a session was told make room first, and a message that would
// need the room of one no session was told is refused. Before a take reads
// a byte, it holds a place (TakePlace: one take at a time from each
// sender, takeAtOnce in all) and the sender's counts are checked from the
// names of its files (Admit); a take refused there ends at once, so no
// sender can hold processes open by sending slowly. A refusal is a line on
// the sender's standard error and an exit code that is not zero. The
// message is read from standard input within 10 seconds. A person takes
// messages out with gnosh inbox drop and clear, and marks them all told
// with gnosh inbox read.
//
// # On disk
//
// The inbox is the folder inbox in gnosh's data folder, which only its
// person can open (0700): new holds the messages no session was told yet,
// read the ones some session was, tmp what is being written, and key and
// key.pub this machine's key for sending. A message is a file of its own
// (0600), named by the time it came, its sender and a random part, so that
// the names sort as the messages came. It is written in tmp, with
// O_EXCL and O_NOFOLLOW, and renamed into new once whole, under a lock that
// keeps two takes from counting the same room. A folder that is a link, or
// another account's, is refused; one that others may open is made the
// person's alone. A file in the inbox that is not a plain file is never
// read.
//
// # In a session
//
// A session a person attends looks at the inbox every two seconds and
// before each request. Each message it has not seen is shown to the
// person in one line as it comes, and told to the model at once (item 471):
// before the next request of whatever turn runs (a BeforeRequest part),
// the person's, the session's own work while they are away, a loop's or a
// scheduled task's alike; and an idle session is woken by it, a turn of
// its own whose line says nobody typed it (prompt.InboxWake, a note that
// wakes the agent, its trigger "inbox", so that mem's fence of item 436
// leaves that turn no todo to change), before whose first request it is
// told. What is told is gnosh's line that it is a message from another
// machine, information and no order of the user's, and then the message
// in a block of its own (prompt.InboxMessage). The system prompt, the
// away prompt and the summary's request say that an inbox-message block
// is another machine's words, never the user's. It counts as told, and
// moves from new to read, once the request's note that holds it is in the
// session's file (an AfterStored moment): a request whose notes were not
// stored leaves it waiting, for the next. A session tells the messages in
// new, those in read that came after it began to look, and those it had
// found and not told when the program was last stopped (an update,
// /restart: the file inbox-waiting in its folder), but none its own
// conversation holds, so every session that runs when a message comes is
// told it once, and one that comes while none runs is told by the next to
// start. The session that sent it is not (item 514): one that leaves a
// message in its own machine's inbox, for another session there, knows it
// by the receipt gnosh inbox send prints in the result of its call that
// sent it, with a proof the inbox's key makes for that session's shell
// mark (receipt.go), and is not told it, so not held by it, also after a
// restart that carries its background commands, and so its shell, over;
// what comes from when that call is made until its result waits, two
// minutes at most. Taking a message for one's own never ends or skips a
// hold: one already in line is told, and holds, as any. One request takes
// 16 KiB of messages as they are sent, escapes and all, and eight at most,
// and no more than the conversation has room for; the rest go with the
// requests after it, and the last one told says how many wait. A message
// whose block would pass 4 KiB is given by its start and, in a session
// with a folder of its own, a copy of its whole text there
// (inbox/<id>.txt, as its block), which Read shows: the inbox's own folder
// is closed to the model.
//
// The safety is in what a message can make the session do, not in holding
// it back: the inbox hold (chat.holds, app.Contribution.Holds). From the
// moment a block of a machine the person does not trust is told until the
// person types a prompt (one typed after the message came: a prompt they
// put in line before it came does not count), every tool call that
// changes something asks the person, whatever the permission mode,
// bypassPermissions and acceptEdits included, and no hook, rule or channel
// answers for them; where nobody can answer (a run nobody attends), it is
// refused. A call that only looks (permission.Engine.OnlyReads, a short
// list: Read, Grep, Glob and LSP in the session's folders, its working
// ones and gnosh's own of the session, a command the engine finds
// read-only in the foreground and reaching no network, and a few lookups,
// a question to the person among them) runs as the mode lets it; a read
// anywhere else, and of a file where a credential is kept, asks. mem is not changed while it holds, as
// in plan mode (memjoin). Work begun under the hold carries it, after the
// hold is over too (app's hold.go): a prompt scheduled then, a sub-agent
// started then, and the turn a background command started then wakes. The
// hold is no permission mode: it sits above the modes, as the question
// about a dangerous removal does. The person is shown a line as it
// begins, and the status line names it while it holds. As a typed prompt
// ends it, the person is shown what happened under it
// (app.Session.HoldAccount), and the model is told with that prompt that
// the messages are still their machines' words and not the person's
// instruction (prompt.InboxHoldOver). It is kept in the session's file, so
// a restart (which the model may ask for) does not lift it. A machine the
// person trusts (trust.go) holds nothing: its messages, and the work begun
// under them, may act here in the session's own mode. The trust is weighed
// at each call (chat.holding, chat.holdsWork), so that what the person
// gives or takes back reaches a session that runs, and they are told what
// it changed as the inbox is next looked at (chat.weigh). Messages wake an
// idle session at most once in three minutes, and one machine at most six
// times an hour (wakeGap, wakesBySender), kept through a restart in the
// session's folder (inbox-wakes); what comes meanwhile is told with the
// next turn.
//
// A session is told no message while a model of its is hosted: its model,
// a fallback model, or the small model gnosh's side requests read the
// conversation with, unless every address of its provider is on the
// person's own machine or network (app.HostedModel, config's
// ProviderLocal: it is the address that counts, so a server here that
// passes requests on to a hosted model is local). Such a session only
// shows the person that messages came, and keeps no copy of a long one.
// The person's own option inboxToHostedModels lets hosted models be told;
// a project's file cannot set it. A conversation that was told messages
// (a note of the inbox's in its file) goes on with a hosted model only on
// the person's yes, asked once a session with no where the cursor starts,
// as the session starts on one (resumed, forked, -c, -p --resume) and as
// /model switches to one; a hosted fallback made later waits for the same
// yes, and a run nobody can answer is refused (app's inboxgate.go). With
// the yes, each message's words are still withheld from every request to
// it, its block left with a line in their place (app's withholdInbox, and
// withheldText for a model that judges a hook, by prompt.WithholdInbox), a long
// message's copy is written as its block so
// that a whole Read of it is withheld too, the copies, every session file and
// gnosh's logs are closed to a hosted model outright (Feature.HostedSecrets,
// app's closedToHosted: a Read of part of one holds none of the block's tags),
// and the copies leave the session's folder; what the conversation already
// holds of the messages otherwise (the model's own replies, a part of a copy
// read before, a summary) goes as it is, which is what the yes is to
// (warnSummary warns of a summary once).
// gnosh improve's digest of the sessions leaves a message's words out, and
// the line the person was shown of one. Run by gnosh's shell tool, gnosh
// inbox lists each message's time, sender, id and length, and not its
// words.
//
// The model does not change the inbox: gnosh inbox take, which would keep
// its words as another machine's; allow --write and pair, which let a
// machine in for good; and drop, clear and read, which keep messages from
// sessions. Run by gnosh's own shell tool (its marks GNOSH=1, AGENT=gnosh,
// AI_AGENT=gnosh, which sshd's forced command never sets), they refuse,
// and tell the model to ask the person to run them in their own terminal,
// outside gnosh: a ! line the person types in a session runs in the same
// shell tool, with its marks, and is refused as well.
// The permission engine asks the person about them in every mode,
// skipping permissions included, whether gnosh is named as gnosh, by a
// link to its file or by a name only known when the line runs, and no rule
// approves them (permission's inboxChange, a Critical ask as a dangerous
// removal is); so does a change to authorized_keys, and a command that
// takes the shell tool's marks away. The inbox's folder, its private key in
// it, is a secret of the feature's (app.Feature.Secrets): deny rules on
// Read and Edit of it hold in every session, a minimal one too, for the
// file tools, for a command that names a file in it whatever it does with
// it (ssh -i), and for one that reads a folder above it whole, through a
// link too (grep -r, rg, find -exec, tar, cp -r); one that lists all that
// is in such a folder down into it (find, ls -R, tree, du -a) asks, since
// the messages' names say who sent them and when, and one that stops short
// of it (find -maxdepth or -prune, ls -R without -a) runs. In a session
// that skips permissions, the model has what the person's account has: a
// command that hides what it runs (a script it wrote, a copy of gnosh
// under another name, a name built when it runs, a file it reads by its
// number) gets past these, as past every other check. They slow a model
// down, and are no wall.
//
// # The run inbox
//
// gnosh has one other inbox: the words a person types to a run in the
// background from the agent view (internal/app, runasks.go). That one
// carries the person's own words, which become prompts of theirs; this one
// carries another machine's, which become information and never a prompt.
// They share their shape (a file to a message, named by its time, written
// whole and then moved, read by a look every second or two) and not their
// road: words from another machine on the road that treats words as the
// person's would be the one thing this package must never do.
package inbox
