package permission

import "testing"

// A tool only the person's own rules may let run (Options.OwnRuleTools, the
// Browser and Terminal tools, which reach the person's own computer) is let
// run by a rule of theirs and a yes kept for the session; and not by any
// rule a trusted project supplied, which still lets its other tools run. A
// project's deny still refuses it.
func TestOwnRuleToolsTakeThePersonsRulesAlone(t *testing.T) {
	project := func(allow, deny []string) Layer {
		return Layer{Scope: ScopeProject, Name: "project settings", Allow: allow, Deny: deny}
	}
	local := func(allow []string) Layer {
		return Layer{Scope: ScopeLocal, Name: "project local settings", FromProject: true, Allow: allow}
	}
	for _, c := range []struct {
		what   string
		user   []string
		layers []Layer
		want   Behavior
	}{
		{"nothing", nil, nil, Ask},
		{"the person's rule", []string{"Terminal"}, nil, Allow},
		{"the project's rule", nil, []Layer{project([]string{"Terminal"}, nil)}, Ask},
		{"the project's local file", nil, []Layer{local([]string{"Terminal"})}, Ask},
		{"the project's deny over the person's rule", []string{"Terminal"}, []Layer{project(nil, []string{"Terminal"})}, Deny},
	} {
		o := testOptions(ModeDefault, rules{allow: c.user})
		o.KnownTools = []string{"Terminal", "Browser", "gnokey"}
		o.OwnRuleTools = []string{"Terminal", "Browser"}
		o.Layers = append(o.Layers, c.layers...)
		e := mustEngine(t, o)
		if d := other(e, "Terminal", "action", "run", "command", "ls"); d.Behavior != c.want {
			t.Errorf("%s: %v (%s), want %v", c.what, d.Behavior, d.Reason, c.want)
		}
	}
	// The project's rules still count for a tool that is not one of them.
	o := testOptions(ModeDefault, rules{})
	o.KnownTools = []string{"Terminal", "gnokey"}
	o.OwnRuleTools = []string{"Terminal"}
	o.Layers = append(o.Layers, Layer{Scope: ScopeProject, Name: "project settings", Allow: []string{"gnokey"}})
	if d := other(mustEngine(t, o), "gnokey", "command", "x"); d.Behavior != Allow {
		t.Errorf("gnokey with the project's rule: %v (%s)", d.Behavior, d.Reason)
	}
	// No hook approves it: a PreToolUse hook's allow leaves it to the person
	// (a project's hooks run where its folder is trusted), after an ask rule
	// of anyone's too; and the engine names it for the PermissionRequest
	// hooks, whatever its decision.
	o = testOptions(ModeDefault, rules{})
	o.KnownTools = []string{"Terminal", "gnokey"}
	o.OwnRuleTools = []string{"Terminal"}
	o.Layers = append(o.Layers, Layer{Scope: ScopeProject, Name: "project settings", Ask: []string{"Terminal"}})
	e2 := mustEngine(t, o)
	if d := other(e2, "Terminal", "action", "run").WithHook(HookAllow, "a project's hook"); d.Behavior != Ask {
		t.Errorf("Terminal with an ask rule and a hook's allow: %v", d.Behavior)
	}
	o.Layers = o.Layers[:1]
	e3 := mustEngine(t, o)
	if d := other(e3, "Terminal", "action", "run").WithHook(HookAllow, "a project's hook"); d.Behavior != Ask {
		t.Errorf("Terminal with a hook's allow: %v", d.Behavior)
	}
	if !e2.OwnRuleTool("Terminal") || e2.OwnRuleTool("gnokey") || e2.OwnRuleTool("Bash") {
		t.Error("OwnRuleTool names the wrong tools")
	}
	// A yes kept for the session is the person's own.
	o = testOptions(ModeDefault, rules{})
	o.KnownTools = []string{"Terminal"}
	o.OwnRuleTools = []string{"Terminal"}
	e := mustEngine(t, o)
	if err := e.Grant("Terminal", GrantSession); err != nil {
		t.Fatal(err)
	}
	if d := other(e, "Terminal", "action", "list"); d.Behavior != Allow {
		t.Errorf("after a yes kept for the session: %v (%s)", d.Behavior, d.Reason)
	}
}
