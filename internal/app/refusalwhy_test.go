package app

import (
	"testing"

	"github.com/gnosh-ai/gnosh/internal/permission"
)

// A refusal as a person reads it under the call: why, without the words
// that say the call did not run and without what the model is told to do
// about it (item 502 of the decisions).
func TestRefusalWhy(t *testing.T) {
	const deny = "The deny rule Read(//home/u/keys) from the user's settings refuses this."
	for _, c := range []struct{ text, want string }{
		{"This call did not run. " + deny + doWithout, deny},
		// As sessions' files of before item 496 hold it.
		{"This call did not run. " + deny + anotherWay, deny},
		{"This call did not run: it needs a person's approval, and nobody is here to give it (no rule allows it)." + doWithout + nobodyAnswers,
			"it needs a person's approval, and nobody is here to give it (no rule allows it)."},
		{"This call did not run: it needs approval, and the user's settings refuse what would ask instead of asking (permissions.denyInsteadOfPrompting) (no rule allows it)." + doWithout + notAgain,
			"it needs approval, and the user's settings refuse what would ask instead of asking (permissions.denyInsteadOfPrompting) (no rule allows it)."},
		{criticalTimeout("rm removes files."), "gnosh asks a person about it even with permissions skipped, and nobody answered within two minutes. Why it asks: rm removes files."},
		{criticalTimeout("the program it runs is put together in the line."), "gnosh asks a person about it even with permissions skipped, and nobody answered within two minutes. Why it asks: the program it runs is put together in the line."},
		{"This call did not run. Plan mode is on: nothing is changed until the plan is approved. " + permission.PresentPlan + doWithout,
			"Plan mode is on: nothing is changed until the plan is approved."},
		{"This call did not run. Plan mode is on: nothing is changed until the plan is approved. " + planInAnswer + doWithout,
			"Plan mode is on: nothing is changed until the plan is approved."},
		{"This call did not run: the user refused it.", "the user refused it."},
		// A person's own words stay, whatever they are.
		{"This call did not run: the user refused it, and said: Do not send this call again.", "the user refused it, and said: Do not send this call again."},
		{"This call did not run: a PreToolUse hook the user set up blocked it. It gave no reason.", "a PreToolUse hook the user set up blocked it. It gave no reason."},
		// What is no refusal of the gate's is left as it is.
		{"The MCP server files is not connected now, so read did not run.", "The MCP server files is not connected now, so read did not run."},
		{"This call did not run", "This call did not run"},
		{"", ""},
	} {
		if got := RefusalWhy(c.text); got != c.want {
			t.Errorf("RefusalWhy(%q)\n got %q\nwant %q", c.text, got, c.want)
		}
	}
}
