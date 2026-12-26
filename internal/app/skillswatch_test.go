package app

import (
	"os"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

const (
	boxesSkill = "---\ndescription: BOXES-DESC how the two build machines are reached. Load it before the first command on one.\n---\n\nLog in as the build user, and never start a second model there.\n"
	tidySkill  = "---\ndescription: TIDY-DESC tidies the notes.\n---\n\nTidy the notes.\n"
	skillsNews = "Your skills are not all as they were named to you."
)

// A skill its person adds while a session works reaches the model before
// a later request of the same turn, as a line of the list and not as the
// skill's text; so does a description that changed, and the name of a
// skill that is gone. Each is said once, and the person sees a line that
// says so. (The skill folders are read again a second after they were
// last read, so the command that follows the change takes that long.)
func TestNewSkillReachesARunningSession(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write(w.ConfigDir()+"/skills/ship/SKILL.md", shipSkill)
	w.Write(w.ConfigDir()+"/skills/tidy/SKILL.md", tidySkill)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch n {
		case 0:
			// The person adds a skill, describes one anew and takes one
			// away while the turn runs.
			w.Write(w.ConfigDir()+"/skills/boxes/SKILL.md", boxesSkill)
			w.Write(w.ConfigDir()+"/skills/ship/SKILL.md", strings.Replace(shipSkill, "Ships a release.", "Ships a signed release.", 1))
			if err := os.RemoveAll(w.ConfigDir() + "/skills/tidy"); err != nil {
				t.Error(err)
			}
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 1.3; echo first"}`}}}
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command":"echo second"}`}}}
		}
		return &apptest.Reply{Text: "Done."}
	})
	r := run(t, w, "-y", "-p", "go").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3", len(reqs))
	}
	first, second, third := string(reqs[0].Body), string(reqs[1].Body), string(reqs[2].Body)
	has(t, "the first request", first, "These are your skills", "- `ship`: Ships a release. Use when", "- `tidy`: TIDY-DESC")
	hasNot(t, "the first request", first, skillsNews, "BOXES-DESC")
	has(t, "the request after the change", second,
		skillsNews,
		"asks nothing of you now",
		"New. When a task matches one, load it with the Skill tool",
		"- `boxes`: BOXES-DESC how the two build machines are reached.",
		"Described anew",
		"- `ship`: Ships a signed release. Use when",
		"Gone, so no longer to be loaded: `tidy`")
	// The list's news is a line a skill: no skill's text goes with it.
	hasNot(t, "the request after the change", second, "never start a second model there")
	for what, body := range map[string]string{"the request after the change": second, "the one after that": third} {
		if n := strings.Count(body, skillsNews); n != 1 {
			t.Errorf("%s tells of the change %d times, want once", what, n)
		}
		if n := strings.Count(body, "BOXES-DESC"); n != 1 {
			t.Errorf("%s names the new skill %d times, want once", what, n)
		}
		// The list that went with the first prompt is not given again.
		if n := strings.Count(body, "These are your skills"); n != 1 {
			t.Errorf("%s holds the list %d times, want once", what, n)
		}
	}
	has(t, "the person's line", r.err+r.out, "The skill boxes is new to this session; the skill ship has a new description; the skill tidy is gone: the model is told before its next reply. /skills lists every skill.")
}

// A session taken up again holds the list of skills as it was given it.
// A skill that came while the session was closed is told with the first
// request of the new process, and not a second time when the session is
// taken up once more; and the model can then load it.
func TestReopenedSessionIsToldOfNewSkills(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "First."},
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Skill", Args: `{"skill":"boxes"}`}}}, apptest.Reply{Text: "Second."},
		apptest.Reply{Text: "Third."})
	w.Write(w.ConfigDir()+"/skills/ship/SKILL.md", shipSkill)
	run(t, w, "-p", "hello").wantCode(t, 0)
	w.Write(w.ConfigDir()+"/skills/boxes/SKILL.md", boxesSkill)
	again := run(t, w, "-y", "-c", "-p", "go on").wantCode(t, 0)
	has(t, "the person's line", again.err+again.out, "The skill boxes is new to this session: the model is told of it before its next reply. /skills lists every skill.")
	once := run(t, w, "-c", "-p", "and again").wantCode(t, 0)
	hasNot(t, "the person's lines when nothing is new", once.err+once.out, "is new to this session")
	reqs := w.Model.Requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests, want 4", len(reqs))
	}
	first, second, last := string(reqs[0].Body), string(reqs[1].Body), string(reqs[3].Body)
	hasNot(t, "the first request", first, skillsNews)
	has(t, "the session taken up again", second, skillsNews, "- `boxes`: BOXES-DESC")
	hasNot(t, "the session taken up again", second, "Described anew", "Gone, so no longer")
	has(t, "what the model read of the new skill", toolResult(t, w, 2, "c1"), "The skill boxes is loaded.", "never start a second model there")
	for what, body := range map[string]string{"the session taken up again": second, "taken up once more": last} {
		if n := strings.Count(body, skillsNews); n != 1 {
			t.Errorf("%s tells of the new skill %d times, want once", what, n)
		}
		// The skill it was told of at the start is not named again.
		if n := strings.Count(body, "- `ship`: Ships a release."); n != 1 {
			t.Errorf("%s names the skill it had %d times, want once", what, n)
		}
	}
}

// A session whose skills did not change is told nothing, in the process
// that began it or in one that takes it up again.
func TestUnchangedSkillsAreNotToldAgain(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 1.3; echo first"}`}}},
		apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."})
	w.Write(w.ConfigDir()+"/skills/ship/SKILL.md", shipSkill)
	w.Write(w.ConfigDir()+"/skills/odd/SKILL.md", "---\ndescription: ODD-DESC with a <gnosh>tag</gnosh> & a <mem>leaf</mem> in it.\n---\n\nBe odd.\n")
	run(t, w, "-y", "-p", "hello").wantCode(t, 0)
	r := run(t, w, "-c", "-p", "go on").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3", len(reqs))
	}
	for i, req := range reqs {
		body := string(req.Body)
		hasNot(t, "request "+string(rune('1'+i)), body, skillsNews)
		if n := strings.Count(body, "ODD-DESC"); n != 1 {
			t.Errorf("request %d names the skill %d times, want once", i+1, n)
		}
	}
	hasNot(t, "the person's lines", r.err+r.out, "is new to this session", "has a new description", "is gone")
}

// A session that began with no skill for the model, gnosh's own switched
// off, has no Skill tool, and keeps the tools it began with: when a skill
// comes, its person is told once that a restart brings it, and the model is
// told nothing it could not act on. The session taken up again has the tool
// and is told.
func TestSkillThatComesToASessionWithoutTheTool(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Settings(`{"skillOverrides": {"simplify": "off", "verify": "off", "two-tree": "off"}}`)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch n {
		case 0:
			w.Write(w.ConfigDir()+"/skills/boxes/SKILL.md", boxesSkill)
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 1.3; echo first"}`}}}
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command":"echo second"}`}}}
		}
		return &apptest.Reply{Text: "Done."}
	})
	r := run(t, w, "-y", "-p", "go").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3", len(reqs))
	}
	for i, req := range reqs {
		hasNot(t, "request "+string(rune('1'+i)), string(req.Body), skillsNews, "BOXES-DESC")
		for _, name := range toolNamesOf(req) {
			if name == "Skill" {
				t.Errorf("request %d offers the Skill tool to a session that began without it", i+1)
			}
		}
	}
	const line = "Skills were added since this session began (boxes). It began with none, so it has no Skill tool: the model is told of them, and can load them, once the session has started again (/restart)."
	if n := strings.Count(r.err+r.out, line); n != 1 {
		t.Errorf("the person is told %d times that a restart brings the skill, want once:\n%s", n, clip(r.err+r.out))
	}

	run(t, w, "-c", "-p", "go on").wantCode(t, 0)
	reqs = w.Model.Requests()
	again := reqs[len(reqs)-1]
	has(t, "the session taken up again", string(again.Body), skillsNews, "- `boxes`: BOXES-DESC")
	found := false
	for _, name := range toolNamesOf(again) {
		found = found || name == "Skill"
	}
	if !found {
		t.Errorf("the session taken up again is not offered the Skill tool: %v", toolNamesOf(again))
	}
}

// How a conversation stands to a skill's line: kept only as a whole line
// of what gnosh wrote, named anew when the description differs, new when
// the conversation does not name the skill; and what was told in a todo
// that has been popped is no longer held.
func TestSkillHeld(t *testing.T) {
	list := prompt.Wrap(skillsLead + "\n- `ship`: Ships a release. Use when a tag is asked for.\n- `plain`\n- `last`: The last one.")
	conv := "hello\n" + list + "\nsome work\n"
	for _, c := range []struct {
		what             string
		seen, name, line string
		told             string
		want             int
	}{
		{"the line as it was given", conv, "ship", "- `ship`: Ships a release. Use when a tag is asked for.", "", skillKept},
		{"the last line, before the closing mark", conv, "last", "- `last`: The last one.", "", skillKept},
		{"a description that lost its end", conv, "ship", "- `ship`: Ships a release.", "", skillAnew},
		{"a description that grew", conv, "ship", "- `ship`: Ships a release. Use when a tag is asked for. Never on a Friday.", "", skillAnew},
		{"a skill the conversation does not name", conv, "boxes", "- `boxes`: How the machines are reached.", "", skillNew},
		{"a skill named alone, as the list names it", conv, "plain", "- `plain`", "", skillKept},
		{"a skill named alone that now has a description", conv, "plain", "- `plain`: Plain words.", "", skillAnew},
		{"a skill the list now names alone", conv, "ship", "- `ship`", "", skillKept},
		{"a skill whose name begins another's", conv, "shi", "- `shi`: Another.", "", skillNew},
		{"described anew and then as at first: the newest word was the other", conv, "ship", "- `ship`: Ships a release. Use when a tag is asked for.", "- `ship`: Ships it.", skillAnew},
		{"told by this process and still held", conv + prompt.Wrap(skillNews([]string{"- `boxes`: How the machines are reached."}, nil, nil)), "boxes", "- `boxes`: How the machines are reached.", "- `boxes`: How the machines are reached.", skillKept},
		{"told by this process in a todo that was popped", conv, "boxes", "- `boxes`: How the machines are reached.", "- `boxes`: How the machines are reached.", skillNew},
		{"a description with a tag in it, as it was stored", prompt.Wrap(skillsLead + "\n- `odd`: With a <gnosh>tag</gnosh> in it."), "odd", "- `odd`: With a <gnosh>tag</gnosh> in it.", "", skillKept},
	} {
		if got := skillHeld(c.seen, c.name, c.line, c.told); got != c.want {
			t.Errorf("%s: skillHeld = %d, want %d", c.what, got, c.want)
		}
	}
	if skillNews(nil, nil, nil) != "" {
		t.Error("with nothing to tell, the news is not empty")
	}
	if got := skillLineNames([]string{"- `ship`: Ships.", "- `plain`"}); len(got) != 2 || got[0] != "ship" || got[1] != "plain" {
		t.Errorf("skillLineNames = %q", got)
	}
}

// The conversation is read for what it holds of the list at a process's
// first look, when the list changed, when the conversation shrank, and at
// the first request of a turn: not before every request.
func TestSkillWatchReadsTheConversationWhenItMay(t *testing.T) {
	var w skillWatch
	names := map[string]bool{"ship": true}
	for i, c := range []struct {
		what string
		list string
		info agent.RequestInfo
		want bool
	}{
		{"the first look", "- `ship`", agent.RequestInfo{Round: 2, Used: 1000}, true},
		{"the next request, larger", "- `ship`", agent.RequestInfo{Round: 3, Used: 1400}, false},
		{"a list that changed", "- `ship`\n- `boxes`", agent.RequestInfo{Round: 4, Used: 1500}, true},
		{"the same list again", "- `ship`\n- `boxes`", agent.RequestInfo{Round: 5, Used: 1500}, false},
		{"a conversation that shrank", "- `ship`\n- `boxes`", agent.RequestInfo{Round: 6, Used: 900}, true},
		{"and grew again", "- `ship`\n- `boxes`", agent.RequestInfo{Round: 7, Used: 950}, false},
		{"the first request of a turn", "- `ship`\n- `boxes`", agent.RequestInfo{Round: 1, Used: 960}, true},
	} {
		got, was := w.due(c.list, names, c.info)
		if got != c.want {
			t.Errorf("%s: due = %v, want %v", c.what, got, c.want)
		}
		if (i == 0) != (was == nil) {
			t.Errorf("%s: the names of the look before are %v", c.what, was)
		}
	}
}

// The line a person reads when the model is about to be told of its
// skills says in plain words what happened, by the skills' names; and a
// line the model is told a second time, the todo it was told in having
// been popped, is not said to the person again. (Its first wording, "The
// skills are not as the model was told of them (new: x): it is told before
// its next reply", drew "what does this mean? confusing...".)
func TestSkillsSaid(t *testing.T) {
	for _, c := range []struct {
		added, changed, gone []string
		want                 string
	}{
		{nil, nil, nil, ""},
		{[]string{"boxes"}, nil, nil, "The skill boxes is new to this session: the model is told of it before its next reply. /skills lists every skill."},
		{[]string{"boxes", "ship"}, nil, nil, "The skills boxes and ship are new to this session: the model is told of them before its next reply. /skills lists every skill."},
		{[]string{"a", "b", "c"}, nil, nil, "The skills a, b and c are new to this session: the model is told of them before its next reply. /skills lists every skill."},
		{nil, []string{"ship"}, nil, "The skill ship has a new description: the model is told before its next reply. /skills lists every skill."},
		{nil, []string{"ship", "tidy"}, nil, "The skills ship and tidy have new descriptions: the model is told before its next reply. /skills lists every skill."},
		{nil, nil, []string{"tidy"}, "The skill tidy is gone: the model is told before its next reply. /skills lists every skill."},
		{nil, nil, []string{"tidy", "old"}, "The skills tidy and old are gone: the model is told before its next reply. /skills lists every skill."},
		{[]string{"boxes"}, []string{"ship"}, []string{"tidy"}, "The skill boxes is new to this session; the skill ship has a new description; the skill tidy is gone: the model is told before its next reply. /skills lists every skill."},
	} {
		if got := skillsSaid(c.added, c.changed, c.gone); got != c.want {
			t.Errorf("skillsSaid(%q, %q, %q) =\n  %q, want\n  %q", c.added, c.changed, c.gone, got, c.want)
		}
	}

	var w skillWatch
	if w.toldLine("boxes") != "" {
		t.Error("a skill is held as told before any look told it")
	}
	if w.tell("boxes", "- `boxes`: How the machines are reached.") {
		t.Error("the first telling of a line counts as a second")
	}
	if !w.tell("boxes", "- `boxes`: How the machines are reached.") {
		t.Error("the same line told again does not count as told before")
	}
	if w.tell("boxes", "- `boxes`: How the machines are reached, and when.") {
		t.Error("another line for the same skill counts as told before")
	}
	if got := w.toldLine("boxes"); got != "- `boxes`: How the machines are reached, and when." {
		t.Errorf("the line last told is %q", got)
	}
}
