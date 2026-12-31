// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The user's asks (spec/DECISIONS.md item 435). Every message the user types
// in a session that has mem is filed in mem by gnosh itself, as one input of
// the user's: a top-level todo titled with their words, as /goal's binding
// is made (Mem.Bind). gnosh keeps which todos are a session's asks with the
// session, and as a turn ends a check closes the ones that are answered or
// done, as gnosh's own input. Nothing of mem's layout changes for it.

// maxAskNote is the most of a message's words the thought that keeps them in
// full holds, its label aside: within mem's cap on a thought.
const maxAskNote = 960

// AskFiled is a message of the user's as gnosh filed it in mem.
type AskFiled struct {
	// Name is its todo, and Title the todo's title.
	Name  string `json:"name"`
	Title string `json:"title"`
	// Added says the filing made the todo; it is false when an open
	// top-level todo had that title already, which then stands for it.
	Added bool `json:"added,omitempty"`
	// Secret says the words looked as if they held a secret: mem keeps a
	// stand-in title and not the words.
	Secret bool `json:"secret,omitempty"`
}

// AskState is where one of the user's asks stands in mem.
type AskState struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	// Status is "" while it is open, else "done", "dropped", "forgotten",
	// or "missing" for a name mem does not have.
	Status string `json:"status"`
	Result string `json:"result,omitempty"`
	// Show is mem.Show(name), when it was asked for: its todos, their
	// results and thoughts, which are the agent's own claims.
	Show string `json:"show,omitempty"`
}

// askPrefix begins the title of every todo that files a message of the
// user's: the todo then never has the title, or the name, of the plan the
// agent makes for the same words. mem refuses a second open top-level todo
// of the same title, and a model that planned "fix the typo" for the
// message "fix the typo" was refused, and its plan's names moved over.
const askPrefix = "asked: "

// askInFull begins the thought that keeps a message's words in full, and
// askWere the one that keeps them once their todo has a label (Mem.Label).
const (
	askInFull = "the user's words in full: "
	askWere   = "the user's words: "
)

// askWords is what the user said in a text that mem keeps a message of theirs
// in; any other is given back as it is.
func askWords(text string) string {
	for _, lead := range []string{askPrefix, askInFull, askWere} {
		if words, ok := strings.CutPrefix(text, lead); ok {
			return words
		}
	}
	return text
}

// askTitle is the title of the todo that files words, a message the user
// typed at the time at, and the thought that keeps the words in full when
// the title had to cut them ("" when it did not). The title is askPrefix
// and the words on one line, cut at a word within mem's cap. Words that
// look as if they hold a secret are not kept at all, since mem keeps no
// secrets (memsecret.go): the user typed them to the agent, not to mem,
// and never saw them filed. The title then says when the message was typed
// and why its words are not there.
func askTitle(words string, at time.Time) (title, note string, secret bool) {
	words = strings.ToValidUTF8(words, "?")
	flat := strings.Join(strings.Fields(words), " ")
	if flat == "" {
		return "", "", false
	}
	if what, _ := looksSecret(words); what != "" {
		return askPrefix + "(a message of " + at.Format("2006-01-02 15:04") + ", not kept here: it held what looks like " + what + ")", "", true
	}
	title = askPrefix + flat
	if len(title) > maxGoalTitle {
		// Room for the mark of the cut, within mem's cap.
		most := maxGoalTitle - len(" …")
		cut := strings.LastIndexByte(title[:most+1], ' ')
		if cut <= len(askPrefix) {
			cut = most
			for cut > 0 && !utf8RuneStart(title[cut]) {
				cut--
			}
		}
		title = strings.TrimSpace(title[:cut]) + " …"
		note = askInFull + memLine(flat, maxAskNote)
	}
	return title, note, false
}

// fileAsk files words, a message the user typed in session at the time at,
// as one input of the user's: the open top-level todo titled as the words,
// or else a new one made by the user, with the words in full as a thought
// when the title cuts them. It returns the todo, and where each of others,
// the session's other open asks, stands after it.
func (h *memHost) fileAsk(ctx context.Context, session, words string, at time.Time, others []string) (AskFiled, []AskState, error) {
	title, note, secret := askTitle(words, at)
	if title == "" {
		return AskFiled{}, nil, &refusal{"a message with no words is not filed"}
	}
	code := "f := mem.Bind(" + strconv.Quote(title) + ")\n"
	if note != "" {
		code += "f.Note(" + strconv.Quote(note) + ")\n"
	}
	args := []string{"f.Id"}
	for _, n := range others {
		args = append(args, strconv.Quote(n))
	}
	code += "print(mem.JSON(" + strings.Join(args, ", ") + "))"
	res, err := h.call(ctx, memRequest{Code: code, Session: session, User: true})
	if err != nil {
		return AskFiled{}, nil, err
	}
	goals, err := lastGoalsJSON(res.Output, 1+len(others))
	if err != nil {
		return AskFiled{}, nil, err
	}
	filed := AskFiled{Name: goals[0].Name, Title: goals[0].Title, Secret: secret}
	for _, op := range res.Ops {
		filed.Added = filed.Added || op.Kind == "add" && op.Name == filed.Name
	}
	return filed, askStatesOf(goals[1:]), nil
}

// labelAsk gives ask name a label in place of the first words of the
// message, by one input of the user's (Mem.Label): it is titled askPrefix
// and the label, and named from the label, and the name it had still reaches
// it. mem refuses once the todo was taken up, and it then keeps its name. A
// label that looks as if it holds a secret is refused.
func (h *memHost) labelAsk(ctx context.Context, session, name, label string) (AskFiled, error) {
	label = strings.Join(strings.Fields(strings.ToValidUTF8(label, "?")), " ")
	if what, _ := looksSecret(label); what != "" {
		return AskFiled{}, &refusal{"the label holds what looks like " + what}
	}
	code := "f := mem.Label(" + strconv.Quote(name) + ", " + strconv.Quote(label) + ")\nprint(mem.JSON(f.Id))"
	res, err := h.call(ctx, memRequest{Code: code, Session: session, User: true})
	if err != nil {
		return AskFiled{}, err
	}
	goals, err := lastGoalsJSON(res.Output, 1)
	if err != nil {
		return AskFiled{}, err
	}
	return AskFiled{Name: goals[0].Name, Title: goals[0].Title}, nil
}

// askStates reads where each of names, asks of the session's, stands in
// mem; with show, with what mem shows of each that it has.
func (h *memHost) askStates(ctx context.Context, session string, names []string, show bool) ([]AskState, error) {
	if len(names) == 0 {
		return nil, nil
	}
	args := make([]string, len(names))
	for i, n := range names {
		args[i] = strconv.Quote(n)
	}
	res, err := h.call(ctx, memRequest{Code: "print(mem.JSON(" + strings.Join(args, ", ") + "))", Session: session})
	if err != nil {
		return nil, err
	}
	goals, err := lastGoalsJSON(res.Output, len(names))
	if err != nil {
		return nil, err
	}
	states := askStatesOf(goals)
	if !show {
		return states, nil
	}
	for i := range states {
		if s := &states[i]; s.Status != "missing" && s.Status != "forgotten" {
			res, err := h.call(ctx, memRequest{Code: "print(mem.Show(" + strconv.Quote(s.Name) + "))", Session: session})
			if err != nil {
				return nil, err
			}
			s.Show = res.Output
		}
	}
	return states, nil
}

// askClose closes ask name as done with result, as gnosh's own input: the
// check found it answered or done. mem refuses while a session holds it or
// a todo under it is open, and the ask then stays open.
func (h *memHost) askClose(ctx context.Context, name, result string) error {
	_, err := h.call(ctx, memRequest{Code: "mem.Done(" + strconv.Quote(name) + ", " + strconv.Quote(memLine(result, 300)) + ")"})
	return err
}

// askDrop gives ask name up, with why, as an input of session's: the message
// it files was taken back, the conversation gone back to before it. Being the
// session's, it may give up a todo the session entered in the turn that was
// taken back, which a stack derived again no longer holds. mem refuses
// while another session holds it, and the ask then stays open.
func (h *memHost) askDrop(ctx context.Context, session, name, why string) error {
	_, err := h.call(ctx, memRequest{Code: "mem.Drop(" + strconv.Quote(name) + ", " + strconv.Quote(memLine(why, 300)) + ")", Session: session})
	return err
}

// lastGoalsJSON reads the n goals that mem.JSON(names...), printed last,
// gives.
func lastGoalsJSON(out string, n int) ([]memGoalJSON, error) {
	out = strings.TrimRight(out, "\n")
	if i := strings.LastIndexByte(out, '\n'); i >= 0 {
		out = out[i+1:]
	}
	var j struct {
		Goals []memGoalJSON `json:"goals"`
	}
	if err := json.Unmarshal([]byte(out), &j); err != nil || len(j.Goals) != n {
		return nil, fmt.Errorf("mem's answer about the user's asks could not be read: %q", memLine(out, 200))
	}
	return j.Goals, nil
}

// askStatesOf is where goals, as mem.JSON gives them, stand.
func askStatesOf(goals []memGoalJSON) []AskState {
	out := make([]AskState, len(goals))
	for i, g := range goals {
		out[i] = AskState{Name: g.Name, Title: g.Title, Status: g.Status, Result: g.Result}
	}
	return out
}

// The Host's side of the asks: each runs under the host's lock, against
// the project's mem.

// FileAsk files a message the user typed in session at the time at; see
// fileAsk. others are the session's other open asks, whose states come back
// with it.
func (h *Host) FileAsk(ctx context.Context, project, session, words string, at time.Time, others []string) (AskFiled, []AskState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureBase()
	return h.mem(project).fileAsk(ctx, session, words, at, others)
}

// LabelAsk gives an ask nothing was done with yet a label for a title, and a
// name made from it; see labelAsk.
func (h *Host) LabelAsk(ctx context.Context, project, session, name, label string) (AskFiled, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureBase()
	return h.mem(project).labelAsk(ctx, session, name, label)
}

// AskStates reads where a session's asks stand; see askStates.
func (h *Host) AskStates(ctx context.Context, project, session string, names []string, show bool) ([]AskState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureBase()
	return h.mem(project).askStates(ctx, session, names, show)
}

// AskClose closes an ask the check found answered or done; see askClose.
func (h *Host) AskClose(ctx context.Context, project, name, result string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureBase()
	return h.mem(project).askClose(ctx, name, result)
}

// AskDrop gives up an ask of session's whose message was taken back; see
// askDrop.
func (h *Host) AskDrop(ctx context.Context, project, session, name, why string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureBase()
	return h.mem(project).askDrop(ctx, session, name, why)
}
