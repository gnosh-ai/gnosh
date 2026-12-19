package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/permission"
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
// fallback that is hosted is not used without that yes either. The
// person's own option inboxToHostedModels lets all of it go (Jae's rule:
// his private material never reaches hosted models; spec/DECISIONS.md item
// 461).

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

// toldInbox reports whether the session's conversation was told messages
// from the person's other machines: whether its file holds a note of the
// inbox's.
func (l *live) toldInbox() bool {
	if l.ts == nil {
		return false
	}
	for _, te := range l.ts.Entries() {
		if f, ok := loopOf(&te); ok && f.Kind == agent.EntryNote && f.Source == inboxSource {
			return true
		}
	}
	return false
}

// inboxHeld reports whether the conversation is to be kept from a hosted
// model: it was told messages, the person has not said yes to it in this
// session, and their option does not let it go.
func (l *live) inboxHeld() bool {
	return l.cfg != nil && !l.cfg.Options.InboxToHostedModels.V && !l.inboxYes.Load() && l.toldInbox()
}

// inboxQuestion asks the person whether the conversation goes to who, a
// hosted model; no, the first answer and the one the cursor starts on,
// says what is kept.
func inboxQuestion(who, no string) agent.Question {
	return agent.Question{
		Kind:  "inbox-hosted",
		Title: "Send this conversation to a hosted model?",
		Text: "This conversation was told messages from your other machines (gnosh inbox), and " + who + " is hosted: not on your own machine or network. " +
			"gnosh holds back each message's block from what it sends there, and the model may not read the messages' copies; but what the conversation already holds of them otherwise goes along: the model's own replies, and any part of a long message it read.",
		Choices: []agent.Choice{
			{Key: "no", Label: no},
			{Key: "yes", Label: "Yes: send it, with what the conversation holds of the messages"},
		},
	}
}

// inboxRefusal is why a conversation that was told messages does not go to
// who, a hosted model, where nobody is asked.
func inboxRefusal(who string) error {
	return fmt.Errorf("this conversation was told messages from your other machines (gnosh inbox), and %s is hosted, not on your own machine or network: the model's own replies about them would go along with the conversation, so nothing was sent to it. Go on with a model of your own machine or network, or set the option inboxToHostedModels in your own settings", who)
}

// inboxGateAtStart holds a session as it starts: when its conversation was
// told messages and a model of its is hosted, the person is asked, and a
// session nobody attends is refused.
func (l *live) inboxGateAtStart(front Frontend) error {
	if !l.inboxHeld() {
		return nil
	}
	var model *agent.Model
	l.modelMu.Lock()
	if l.large != nil {
		m := l.large.model
		model = &m
	}
	l.modelMu.Unlock()
	who := HostedModel(l.cfg, model)
	if who == "" {
		return nil
	}
	asker, ok := front.(Asker)
	if !ok || !l.interactive {
		return inboxRefusal(who)
	}
	ans, err := asker.AskBefore(inboxQuestion(who, "No: do not start it"))
	if err != nil || ans.Choice != "yes" {
		return errors.New("the session was not started: its conversation was told messages from your other machines, and " + who + " is hosted. Start it with a model of your own machine or network")
	}
	l.inboxYes.Store(true)
	return nil
}

// inboxBeforeSwitch holds /model: a switch to a hosted model, of a
// conversation that was told messages, waits for the person's yes.
func (l *live) inboxBeforeSwitch(ctx context.Context, c *SlashContext, from string, to agent.Model) error {
	if to.Local || !l.inboxHeld() {
		return nil
	}
	who := HostedModel(l.cfg, &to)
	ans, err := c.Agent.Ask(ctx, inboxQuestion(who, "No, keep "+from))
	switch {
	case errors.Is(err, agent.ErrNobodyToAsk):
		return fmt.Errorf("the model was not changed: %w", inboxRefusal(who))
	case err != nil || ans.Choice != "yes":
		return fmt.Errorf("the model was not changed: it is still %s", from)
	}
	l.inboxYes.Store(true)
	return nil
}

// allowHostedSecrets lets the model read the features' files that a hosted
// model may not (Feature.HostedSecrets: the long messages' copies the
// model is pointed at, in the session's own folder) without a question,
// as it reads its commands' saved output (allowSpool): a deny rule, in
// force while a model is hosted (holdHostedSecrets), comes before it.
func (l *live) allowHostedSecrets() {
	if len(l.hostedSecrets) == 0 || l.engine == nil {
		return
	}
	var rules []string
	for _, p := range l.hostedSecrets {
		rules = append(rules, "Read(/"+filepath.ToSlash(p)+"/**)")
	}
	if err := l.engine.AddLayer(permission.Layer{Scope: permission.ScopeSession, Name: "the long messages' copies", Allow: rules}); err != nil {
		l.flog.logf("permission", "the rules %v could not be added (%v); reading a long message's copy will ask", rules, err)
	}
}

// hostedSecretsLayer names the layer of deny rules holdHostedSecrets keeps.
const hostedSecretsLayer = "gnosh's own secret files, while a model is hosted"

// holdHostedSecrets puts in force the deny rules on the features' files a
// hosted model may not read (Feature.HostedSecrets: the long messages'
// copies) while a model of the session is hosted, and takes them away when
// every one is the person's own again; the person's option
// inboxToHostedModels lets them be read. It is called as the session
// starts and as /model switches. (A Read of part of a copy holds none of
// its block's tags, so its words could not be withheld: a hosted model
// reads no copy at all.)
func (l *live) holdHostedSecrets() {
	if len(l.hostedSecrets) == 0 || l.engine == nil || l.cfg == nil {
		return
	}
	var model *agent.Model
	l.modelMu.Lock()
	if l.large != nil {
		m := l.large.model
		model = &m
	}
	l.modelMu.Unlock()
	l.engine.RemoveLayer(permission.ScopeCLI, hostedSecretsLayer)
	if l.cfg.Options.InboxToHostedModels.V || HostedModel(l.cfg, model) == "" {
		return
	}
	ly := secretLayer(l.hostedSecrets)
	ly.Name = hostedSecretsLayer
	if err := l.engine.AddLayer(ly); err != nil {
		l.notice(agent.LevelWarning, "inbox", "The long messages' copies could not be closed to the hosted model: "+err.Error())
	}
}

// inboxFallback holds a fallback model as it is made: a hosted one is not
// used for a conversation that was told messages without the person's yes.
func (l *live) inboxFallback(name string, m agent.Model) error {
	if m.Local || !l.inboxHeld() {
		return nil
	}
	return fmt.Errorf("the fallback %s was not used: %w", name, inboxRefusal("the fallback model "+oneLine(name, 80)+","))
}
