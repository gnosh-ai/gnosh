package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// A conversation that was told messages from the person's other machines
// (gnosh inbox: a note of the inbox's in the session's file) does not go on
// with a model that is not on the person's own machine or network unless
// the person says so. gnosh withholds the messages' words from every
// request to such a model (withholdInbox), but not what the model wrote of
// them in its own replies, which nothing can find reliably; so the person
// decides, once a session: asked, with no where the cursor starts, as the
// session starts on such a model (a session resumed or forked with another
// model, a fallback or small model that is hosted, -p --resume) and as
// /model switches to one; and a session nobody attends is refused. A
// fallback that is hosted is not used without that yes either, and a
// sub-agent with a hosted model of its own is given no task. The person's
// own option inboxToHostedModels lets all of it go (Jae's rule: his private
// material never reaches hosted models; spec/DECISIONS.md item 461).
// So it is with what mem's search found in their other projects and in past
// chats (private.go).

// inboxSource is the source of the inbox's notes as the session's file
// keeps them: the inbox feature's part source.
const inboxSource = "inbox"

// HostedModel names a model of a session that is not on the person's own
// machine or network, or returns "" when every one is: model, the session's
// own (nil while it is not known, which counts as hosted); a fallback
// model; or the small model that gnosh's side requests read the
// conversation with. A provider counts as local when every address of its
// is (config's ProviderLocal).
func HostedModel(cfg *config.Config, model *agent.Model) string {
	if model == nil {
		return "the session's model, not known yet,"
	}
	if !model.Local {
		return "the session's model, " + oneLine(model.Info.ID, 80) + ","
	}
	if cfg == nil {
		return "the session's configuration, not known,"
	}
	for _, ref := range cfg.Fallback.V {
		if !cfg.ProviderLocal(ref.Provider) {
			return "the fallback model " + oneLine(ref.String(), 80) + ","
		}
	}
	if ref := cfg.Small.Model.V; ref.ID != "" && !cfg.ProviderLocal(ref.Provider) {
		return "the small model, " + oneLine(ref.String(), 80) + ","
	}
	return ""
}

// toldInbox reports whether the conversation was told messages from the
// person's other machines.
func (l *sessionLog) toldInbox() bool { return l != nil && l.told.Load() }

// metaTold is the key of the meta entry that says so of the session this one
// was made from (marksOf).
const metaTold = "toldInbox"

// tellsInbox reports whether an entry of the file is a note of the inbox's, or
// says that the session this one was made from had one.
func tellsInbox(te *transcript.Entry) bool {
	if te.Type == transcript.TypeMeta {
		return te.Key == metaTold
	}
	f, ok := loopOf(te)
	return ok && f.Kind == agent.EntryNote && f.Source == inboxSource
}

// The words for what is held (live.held); forTasks stands before them where
// the person's yes was to the tasks of sub-agents alone (live.letGo).
const (
	heldInbox  = "messages from your other machines (gnosh inbox)"
	heldFound  = "what gnosh found in your other projects' memory or in past chats (the option memReads)"
	heldDriven = "what your own computer showed through Browser and Terminal (driveFrom on it)"
	forTasks   = "tasks: "
)

// held is what the conversation was told that a hosted model is not sent
// without the person's yes, to each once a session: the messages from their
// other machines, and what mem's search found outside the project
// (private.go), unless their options let them go. With tasks, it is what a
// sub-agent on a hosted model is given no task without. nil for nothing.
func (l *live) held(tasks bool) []string {
	if l.cfg == nil {
		return nil
	}
	gone := func(what string) bool {
		_, all := l.letGone.Load(what)
		_, some := l.letGone.Load(forTasks + what)
		return all || tasks && some
	}
	var held []string
	if !l.cfg.Options.InboxToHostedModels.V && !gone(heldInbox) && l.log.toldInbox() {
		held = append(held, heldInbox)
	}
	if !l.cfg.Options.ReadsHosted() && !gone(heldFound) && l.log.shownPrivate() {
		held = append(held, heldFound)
	}
	if !gone(heldDriven) && l.log.shownDriven() {
		held = append(held, heldDriven)
	}
	return held
}

// letGo keeps the person's yes to what they were asked about.
func (l *live) letGo(tasks bool, held []string) {
	for _, what := range held {
		if tasks {
			what = forTasks + what
		}
		l.letGone.Store(what, true)
	}
}

// inboxQuestion asks the person whether the conversation, which was told
// held, goes to who, a hosted model; no, the first answer and the one the
// cursor starts on, says what is kept.
func inboxQuestion(who, no string, held []string) agent.Question {
	text := "This conversation was told " + strings.Join(held, " and ") + ", and " + who + " is hosted: not on your own machine or network."
	of := "of it"
	if slices.Contains(held, heldInbox) {
		of = "of the messages"
		text += " gnosh holds back each message's block from what it sends there, and the model may read neither the messages' copies nor a session file; but what the conversation already holds of them otherwise goes along: the model's own replies, and any part of one it read."
	}
	if slices.Contains(held, heldFound) {
		text += " gnosh holds back what it found there; what the model or a hook wrote about it, or was read again in a session file, goes along."
	}
	if slices.Contains(held, heldDriven) {
		text += " gnosh holds back what your computer showed; what the model or a hook wrote about it, or was read again in a session file, goes along."
	}
	if len(held) > 1 {
		of = "of them"
	}
	return agent.Question{
		Kind:  "inbox-hosted",
		Title: "Send this conversation to a hosted model?",
		Text:  text,
		Choices: []agent.Choice{
			{Key: "no", Label: no},
			{Key: "yes", Label: "Yes: send it, with what the conversation holds " + of},
		},
	}
}

// inboxRefusal is why a conversation that was told held does not go to who,
// a hosted model, where nobody is asked.
func inboxRefusal(who string, held []string) error {
	return fmt.Errorf("this conversation was told %s, and %s is hosted, not on your own machine or network: the model's own replies about them would go along with the conversation, so nothing was sent to it. Go on with a model of your own machine or network, or %s in your own settings",
		strings.Join(held, " and "), who, letsGo(held))
}

// letsGo is what the person would set to let held go without a question.
func letsGo(held []string) string {
	var set []string
	if slices.Contains(held, heldInbox) {
		set = append(set, "set the option inboxToHostedModels")
	}
	if slices.Contains(held, heldFound) {
		set = append(set, `set the option memReads to "hosted"`)
	}
	if slices.Contains(held, heldDriven) {
		set = append(set, `add "hosted" to driveFrom on your computer, for what it shows from then on,`)
	}
	return strings.Join(set, " and ")
}

// hosted is HostedModel for the session as it stands.
func (l *live) hosted() string {
	var model *agent.Model
	l.modelMu.Lock()
	if l.large != nil {
		m := l.large.model
		model = &m
	}
	l.modelMu.Unlock()
	return HostedModel(l.cfg, model)
}

// inboxGateAtStart holds a session as it starts: when its conversation was
// told what is held and a model of its is hosted, the person is asked, and a
// session nobody attends is refused.
func (l *live) inboxGateAtStart(front Frontend) error {
	held := l.held(false)
	if len(held) == 0 {
		return nil
	}
	who := l.hosted()
	if who == "" {
		return nil
	}
	asker, ok := front.(Asker)
	if !ok || !l.interactive {
		return inboxRefusal(who, held)
	}
	ans, err := asker.AskBefore(inboxQuestion(who, "No: do not start it", held))
	if err != nil || ans.Choice != "yes" {
		return errors.New("the session was not started: its conversation was told " + strings.Join(held, " and ") + ", and " + who + " is hosted. Start it with a model of your own machine or network")
	}
	l.letGo(false, held)
	return nil
}

// inboxBeforeSwitch holds /model: a switch to a hosted model, of a
// conversation that was told what is held, waits for the person's yes; and for
// another, to what a turn at work was told while the question stood.
func (l *live) inboxBeforeSwitch(ctx context.Context, c *SlashContext, from string, to agent.Model) error {
	for !to.Local {
		held := l.held(false)
		if len(held) == 0 {
			break
		}
		who := HostedModel(l.cfg, &to)
		ans, err := c.Agent.Ask(ctx, inboxQuestion(who, "No, keep "+from, held))
		switch {
		case errors.Is(err, agent.ErrNobodyToAsk):
			return fmt.Errorf("the model was not changed: %w", inboxRefusal(who, held))
		case err != nil || ans.Choice != "yes":
			return fmt.Errorf("the model was not changed: it is still %s", from)
		}
		l.letGo(false, held)
	}
	return nil
}

// allowHostedSecrets lets the model read the features' files that a hosted
// model may not (Feature.HostedSecrets: the long messages' copies the
// model is pointed at, in the session's own folder) without a question,
// as it reads its commands' saved output (allowSpool): a deny rule, in
// force while a model is hosted (holdHostedSecrets), comes before it.
func (l *live) allowHostedSecrets() {
	files := l.hostedSecrets(l.facts.Dirs)
	if len(files) == 0 || l.engine == nil {
		return
	}
	var rules []string
	for _, p := range files {
		rules = append(rules, "Read(/"+permission.EscapePath(filepath.ToSlash(p))+"/**)")
	}
	if err := l.engine.AddLayer(permission.Layer{Scope: permission.ScopeSession, Name: "the long messages' copies", Allow: rules}); err != nil {
		l.flog.logf("permission", "the rules %v could not be added (%v); reading a long message's copy will ask", rules, err)
	}
}

// hostedSecretsLayer names the layer of deny rules holdHostedSecrets keeps.
const hostedSecretsLayer = "gnosh's own secret files, while a model is hosted"

// hostedSecrets is the features' files in the directories d that a hosted
// model may not read (Feature.HostedSecrets: the long messages' copies).
func (l *live) hostedSecrets(d Dirs) []string {
	var files []string
	for _, f := range l.p.o.Features {
		if f.HostedSecrets != nil {
			files = append(files, f.HostedSecrets(d)...)
		}
	}
	return files
}

// closedToHosted is what of gnosh's own files a hosted model may not read, as
// rules write it, unless the person's options let it go: the long messages'
// copies in the session's folder (Feature.HostedSecrets); and, once the
// conversation was told messages or shown something of their other projects'
// mem or of past chats (private.go), or shown what their own computer showed
// (drivetool.go), which no option lets go, all that gnosh writes of any
// (sessionFiles). It may be in the session's own file, which a summary names,
// in a sub-agent's, which the news of its end names, or in one the conversation
// was copied from, and a Read of part of one holds nothing to know the words by.
// To a sub-agent, agentID, they are closed whatever the conversation was told so
// far: the session's models are the person's own, and it may be told and shown
// some while the sub-agent works.
func (l *live) closedToHosted(agentID string) []string {
	inbox, reads := !l.cfg.Options.InboxToHostedModels.V, !l.cfg.Options.ReadsHosted()
	var files []string
	if inbox {
		files = ruleNames(l.hostedSecrets(l.facts.Dirs)...)
	}
	later := agentID != ""
	// (What the person's own computer showed is kept so whatever the options
	// say: a session that may be shown some, as one that offers Browser and
	// Terminal may while a sub-agent works.)
	driven := l.log.shownDriven() || later && l.drive != nil
	if inbox && (later || l.log.toldInbox()) || reads && (later || l.log.shownPrivate()) || driven {
		// (Its own by their names too: a command on a folder above them is
		// held to these, and not to a pattern.)
		files = append(files, ruleNames(l.ts.Path(), filepath.Join(l.subagentsDir(), "projects"))...)
		files = append(files, l.sessionFiles(inbox)...)
	}
	return files
}

// sessionFiles are, as patterns of rules, what gnosh writes of the
// conversations of every project: their session files, their sub-agents'
// among them, and its logs, which quote them and hold what their runs in the
// background printed; with copies, also what the features keep beside them that
// a hosted model may not read (Feature.HostedSecrets). Not what the model
// itself is pointed to, such as its commands' output.
func (l *live) sessionFiles(copies bool) []string {
	within := []string{"*/*.jsonl", "*/*.log", "*/*/subagents/projects"}
	if copies {
		within = append(within, l.hostedSecrets(Dirs{Session: "*/*"})...)
	}
	var files []string
	for _, dir := range ruleNames(l.projectsDir()) {
		for _, f := range within {
			files = append(files, dir+"/"+f)
		}
	}
	return files
}

// holdHostedSecrets puts in force the deny rules on the files a hosted model
// may not read (closedToHosted) while a model of the session is hosted, and
// takes them away when every one is the person's own again. It is called as
// the session starts, as /model switches, and by closeHeld. Back on the
// person's own, it may be shown some again: a sub-agent still at work for a
// hosted model is held to that from here on.
func (l *live) holdHostedSecrets() {
	if l.engine == nil || l.cfg == nil {
		return
	}
	l.holdMu.Lock()
	defer l.holdMu.Unlock()
	l.engine.RemoveLayer(permission.ScopeCLI, hostedSecretsLayer)
	if l.hosted() != "" {
		l.closeToHosted(hostedSecretsLayer, "")
		return
	}
	l.subMu.Lock()
	subs := slices.Collect(maps.Keys(l.subs))
	l.subMu.Unlock()
	for _, s := range subs {
		l.holdSecretsFrom(s)
	}
}

// closeHeld is called as something held comes into the conversation. On a
// hosted model it is told and shown none, but some may have been on its way as
// /model went to one, or be in what a /subtask answers: the files it goes to are
// closed before it is in them.
func (l *live) closeHeld() {
	if l.hosted() != "" {
		l.holdHostedSecrets()
	}
}

// holdSecretsFrom is holdHostedSecrets for a sub-agent of a session on the
// person's own models, where its own is a hosted one or it reports to one, for
// as long as it runs.
func (l *live) holdSecretsFrom(s *subSession) {
	if l.engine != nil && l.hosted() == "" && s.hosted() != "" {
		// (The copies' folder is there from now on: a sandbox hides what is there
		// as a command starts, and a script at work would see the first one come.)
		for _, dir := range l.hostedSecrets(l.facts.Dirs) {
			_ = os.MkdirAll(dir, 0o700)
		}
		l.closeToHosted(hostedSecretsLayer+" of a sub-agent's", s.id)
	}
}

// closeToHosted puts the deny rules on closedToHosted in force as the layer
// called name: for every agent of the session, or for the one agentID names.
func (l *live) closeToHosted(name, agentID string) {
	files := l.closedToHosted(agentID)
	if len(files) == 0 {
		return
	}
	ly := secretLayer(files)
	ly.Name, ly.Agent = name, agentID
	if err := l.engine.AddLayer(ly); err != nil {
		l.notice(agent.LevelWarning, "inbox", "What a hosted model may not read could not be closed to it ("+strings.Join(files, ", ")+"): "+err.Error())
	}
}

// inboxBeforeSub holds a sub-agent with a hosted model of its own, called
// name: the task it is given is the words of a model that was told what is
// held, so it waits for the person's yes. What it returns is told to the
// model that would start it.
func (l *live) inboxBeforeSub(ctx context.Context, parent *agent.Agent, name string, to agent.Model) error {
	if to.Local {
		return nil
	}
	held := l.held(true)
	if len(held) == 0 {
		return nil
	}
	name = oneLine(name, 80)
	ans, err := parent.Ask(ctx, agent.Question{
		Kind:  "inbox-hosted",
		Title: "Give a sub-agent on a hosted model its task?",
		Text:  "This conversation was told " + strings.Join(held, " and ") + ", and the sub-agent's model, " + name + ", is hosted: not on your own machine or network. Its task may speak of that, or quote it.",
		Choices: []agent.Choice{
			{Key: "no", Label: "No: do not start it"},
			{Key: "yes", Label: "Yes: start it, and others like it in this session"},
		},
	})
	switch {
	case err != nil && !errors.Is(err, agent.ErrNobodyToAsk):
		return err
	case err != nil || ans.Choice != "yes":
		why := "the user said no"
		if err != nil {
			why = "nobody is here to ask (in their own settings the user may " + letsGo(held) + ")"
		}
		return fmt.Errorf("its model, %s, is hosted, and this conversation was told what stays on the user's own machines, so it is given a task only with their yes: %s. Do the work here, or give it to a sub-agent on a model of the user's own", name, why)
	}
	l.letGo(true, held)
	return nil
}

// inboxFallback holds a fallback model as it is made: a hosted one is not
// used for a conversation that was told what is held without the person's
// yes.
func (l *live) inboxFallback(name string, m agent.Model) error {
	if m.Local {
		return nil
	}
	held := l.held(false)
	if len(held) == 0 {
		return nil
	}
	return fmt.Errorf("the fallback %s was not used: %w", name, inboxRefusal("the fallback model "+oneLine(name, 80)+",", held))
}
