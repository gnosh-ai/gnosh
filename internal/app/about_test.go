package app

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/fstools"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
)

// shortBudget is what a request says that lets the model think no longer than
// a question about gnosh takes, and ownBudget what every other one says.
var (
	shortBudget = `"reasoning_budget_tokens":` + strconv.Itoa(aboutThink)
	ownBudget   = `"reasoning_budget_tokens":` + strconv.Itoa(defaultThinkingBudget)
)

// The question this was made for (Jae, 15 December 2026) goes out with the
// two pages that answer it, after everything else the prompt carries, and its
// reply is thought about only briefly. A page the conversation still holds is
// named, and not given a second time.
func TestQuestionAboutGnosh(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "There are three kinds."}, apptest.Reply{Text: "A hook is a program."})
	texts := prompt.Builtin()
	rules, whole, hooks := texts.GuidePage("about-rules"), texts.GuidePage("about-gnosh"), texts.GuidePage("about-hooks")

	run(t, w, "-p", "how do rules work in terms of gnosh architecture").wantCode(t, 0)
	users := userTexts(w.Model.Requests()[0])
	if len(users) != 1 {
		t.Fatalf("%d user messages, want 1", len(users))
	}
	has(t, "the question", users[0], "how do rules work in terms of gnosh architecture", "The user's message reads as a question about how gnosh itself works.", rules, whole)
	hasNot(t, "the question", users[0], hooks)
	if !strings.HasSuffix(strings.TrimSpace(users[0]), prompt.Close) || strings.LastIndex(users[0], rules) < strings.LastIndex(users[0], "how do rules work") {
		t.Errorf("the guide does not stand last:\n%s", users[0])
	}
	has(t, "the request", string(w.Model.Requests()[0].Body), `"enable_thinking":true`, shortBudget, `"reasoning_budget_message":"\n\n<gnosh>Thinking time is up.`)

	run(t, w, "-c", "-p", "and how do gnosh's hooks differ from rules?").wantCode(t, 0)
	body := strings.Join(userTexts(w.Model.Requests()[1]), "\n")
	has(t, "the second question", body, hooks, "earlier in this conversation: about-rules.")
	for what, page := range map[string]string{"rules": rules, "the whole": whole, "hooks": hooks} {
		if n := strings.Count(body, page); n != 1 {
			t.Errorf("the conversation holds the page on %s %d times, want once", what, n)
		}
	}
	checkSession(t, w, w.Sessions()[0])
}

// One reply is thought about briefly, and no more: when the model goes on to
// look something up, it has its own budget again. A question with an order
// beside it has its page and its own budget from the start, and what is no
// question about gnosh has neither.
func TestShortThoughtIsForTheAnswerAlone(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"echo looked"}`}}},
		apptest.Reply{Text: "It slides."},
		apptest.Reply{Text: "Renamed."},
		apptest.Reply{Text: "Restarted."})
	run(t, w, "-y", "-p", "what does gnosh do when the context is full?").wantCode(t, 0)
	run(t, w, "-y", "-p", "how do gnosh rules work? also rename the port flag in the docs").wantCode(t, 0)
	run(t, w, "-y", "-p", "fix the gnosh rules panel").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests, want 4", len(reqs))
	}
	has(t, "the question", string(reqs[0].Body), shortBudget, "Frames and the context.")
	has(t, "the request after its tool call", string(reqs[1].Body), ownBudget, "looked")
	has(t, "the question with an order beside it", string(reqs[2].Body), ownBudget, "Rules. gnosh has three kinds.")
	has(t, "the order", string(reqs[3].Body), ownBudget)
	hasNot(t, "the order", string(reqs[3].Body), "how gnosh itself works")
}

// What the person set holds: with thinking off nothing is sent about a budget,
// a budget of their own that is lower stays, and one they took away (0, no
// cap) is short for this one reply all the same. A server whose budget is
// part of what it caches is never asked for another.
func TestShortThoughtKeepsThePersonsSettings(t *testing.T) {
	ask := func(env []string, settings string) string {
		w := apptest.NewWorld(t, apptest.Reply{Text: "ok"})
		if settings != "" {
			w.Settings(strings.ReplaceAll(settings, "URL", w.Model.URL))
		}
		o := testOptions(w, "-p", "how do gnosh frames work")
		o.Environ = append(o.Environ, env...)
		runWith(t, t.Context(), o).wantCode(t, 0)
		return string(w.Model.Requests()[0].Body)
	}
	off := ask([]string{"MAX_THINKING_TOKENS=0"}, "")
	has(t, "thinking off", off, `"enable_thinking":false`, "Frames and the context.")
	hasNot(t, "thinking off", off, "reasoning_budget_tokens")
	has(t, "a lower budget", ask([]string{"MAX_THINKING_TOKENS=200"}, ""), `"reasoning_budget_tokens":200`)
	has(t, "no cap", ask(nil, `{"providers": {"local": {"type": "llamacpp", "baseUrl": "URL"}}, "models": {"local/test-model": {"thinkingBudget": 0}}, "model": "local/test-model"}`), shortBudget, "Thinking time is up.")
	other := ask(nil, `{"providers": {"other": {"type": "openai-compatible", "baseUrl": "URL"}}, "models": {"other/test-model": {"contextWindow": 32768}}, "model": "other/test-model"}`)
	has(t, "another server", other, "Frames and the context.")
	hasNot(t, "another server", other, "reasoning_budget")
}

// /btw takes the page along too, and keeps nothing of it.
func TestBtwAboutGnosh(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hello."})
	run(t, w, "-p", "hello").wantCode(t, 0)
	w.Model.Add(apptest.Reply{Text: "Finished todos leave the context."})
	run(t, w, "-c", "-p", "/btw how do gnosh frames work").wantCode(t, 0)
	reqs := w.Model.Requests()
	has(t, "the side question", string(reqs[len(reqs)-1].Body), "side question", "how do gnosh frames work", "Frames and the context.")
	data, _ := os.ReadFile(w.Sessions()[0])
	hasNot(t, "the session's file", string(data), "Frames and the context.")
}

// The person reads a page themselves with gnosh prompt show, and their own
// words stand in for it, as for every text of gnosh's.
func TestGuidePageIsAText(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "ok"})
	r := run(t, w, "prompt", "show", "about-rules").wantCode(t, 0)
	has(t, "gnosh prompt show about-rules", r.out, "Rules. gnosh has three kinds.")
	w.Write(w.ConfigDir()+"/prompts/about-rules.md", "Rules. Here the house rules are on the wall.\n")
	run(t, w, "-p", "how do gnosh rules work").wantCode(t, 0)
	body := string(w.Model.Requests()[0].Body)
	has(t, "the request", body, "the house rules are on the wall")
	hasNot(t, "the request", body, "gnosh has three kinds")
}

// Everything the guide names is there: the commands a person types, the
// options and settings, the command line, the tools, the calls on mem. And the
// numbers it gives are the program's. A page that is wrong is worse than
// none, since the model is told to answer from it at once.
func TestGuideNamesWhatThereIs(t *testing.T) {
	texts := prompt.Builtin()
	pages := map[string]string{}
	for _, info := range texts.Texts() {
		if strings.HasPrefix(info.Name, "about-") {
			pages[info.Name] = info.Body
		}
	}
	if len(pages) < 10 {
		t.Fatalf("%d pages were found", len(pages))
	}

	commands := map[string]bool{}
	for _, c := range (&slashSet{l: &live{}}).own() {
		commands[c.Name] = true
		for _, a := range c.Aliases {
			commands[a] = true
		}
	}
	for _, c := range []string{"mem", "goal", "deliverables", "improve", "inbox"} {
		commands[c] = true // the features' own, whose tests run them
	}
	settings := map[string]bool{}
	for _, e := range config.Table() {
		settings[e.Name[strings.LastIndex(e.Name, ".")+1:]] = true
	}
	mem, err := os.ReadFile("../../GNOMEM.md")
	if err != nil {
		t.Fatal(err)
	}

	span := regexp.MustCompile("`([^`]+)`")
	slash := regexp.MustCompile(`^/([a-z][a-z-]*)( |$)`)
	setting := regexp.MustCompile(`^[a-z]+(?:[A-Z][a-z]*)+$`)
	call := regexp.MustCompile(`mem\.([A-Z][A-Za-z]*)|\)\.([A-Z][a-z]+)\(`)
	for name, body := range pages {
		for _, m := range span.FindAllStringSubmatch(body, -1) {
			code := m[1]
			if c := slash.FindStringSubmatch(code); c != nil && c[1] != "name" && !commands[c[1]] {
				t.Errorf("%s names the command /%s, which gnosh does not have", name, c[1])
			}
			if setting.MatchString(code) && !settings[code] {
				t.Errorf("%s names the setting %s, which gnosh does not have", name, code)
			}
			for _, c := range call.FindAllStringSubmatch(code, -1) {
				want := ") " + c[1] + "("
				if c[2] != "" {
					want = "(f *Frame) " + c[2] + "("
				}
				if !strings.Contains(string(mem), "func (m *Mem"+want) && !strings.Contains(string(mem), "func "+want) {
					t.Errorf("%s names the call %s, which mem does not have", name, c[0])
				}
			}
			if line, ok := strings.CutPrefix(code, "gnosh "); ok {
				args := strings.Fields(strings.NewReplacer(`"…"`, "x", "<name>", "x", "<host>", "x", "<key>", "x").Replace(line))
				table, err := (&program{}).buildTable()
				if err != nil {
					t.Fatal(err)
				}
				for _, n := range []string{"mem", "improve", "inbox", "inbox --from", "inbox --write", "inbox --as", "inbox --name", "inbox --replace", "inbox --addresses"} {
					if err := table.SetStatus(n, cli.Built); err != nil { // the features' own
						t.Fatal(err)
					}
				}
				if line == "mcp add" {
					args = append(args, "--help") // it wants a server's name and more
				}
				if _, err := table.Parse(args, cli.Env{StdinIsTerminal: true, StdoutIsTerminal: true}); err != nil {
					t.Errorf("%s names `%s`, and the command line does not take it: %v", name, code, err)
				}
			}
		}
	}

	fs := fstools.Defaults()
	for _, n := range []string{fs.ReadName, fs.WriteName, fs.EditName, fs.GlobName, fs.GrepName, shelltool.BashName, shelltool.MonitorName, shelltool.StopName,
		webFetchName, webSearchName, DeliverToolName, askToolName, pushName, agentToolName, skillToolName, cronCreateName, restartToolName} {
		if !regexp.MustCompile(`\b` + n + `\b`).MatchString(pages["about-tools"]) {
			t.Errorf("about-tools does not name the tool %s", n)
		}
	}

	minutes := func(d time.Duration) string {
		return []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight"}[int(d.Minutes())]
	}
	for _, c := range []struct{ page, says string }{
		{"about-speed", fmt.Sprintf("%d,%03d tokens on a llama.cpp server", defaultThinkingBudget/1000, defaultThinkingBudget%1000)},
		{"about-own-work", "never sooner than " + minutes(awayHere) + " minutes after a turn of the user's"},
		{"about-own-work", minutes(orderHere) + " minutes after one of the user's"},
		{"about-own-work", fmt.Sprintf("%d times the option's wait, then %d, then %d", awayRest, 3*awayRest, 5*awayRest)},
		{"about-own-work", "over " + minutes(planAfter) + " minutes is planned for time"},
	} {
		if !strings.Contains(pages[c.page], c.says) {
			t.Errorf("%s does not say %q, which is how the program has it", c.page, c.says)
		}
	}
	var names []string
	for n := range pages {
		names = append(names, n)
	}
	slices.Sort(names)
	t.Logf("%d pages: %s", len(names), strings.Join(names, ", "))
}
