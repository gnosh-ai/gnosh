package app

import (
	"context"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// This file is a question about gnosh itself (spec/DECISIONS.md item 449).
// Jae, 15 December 2026: "i asked a simple question, how do rules work in
// terms of gnosh architecture, and it takes a while, too long to think. it
// should be able to tell me how it works faster."
//
// The pages of gnosh's guide that answer such a question go out with it
// (prompt.AboutGnosh, prompt.About), after everything else a prompt carries:
// mem's line, which asks the model to look in mem before it answers, is taken
// back for this one. The reply is then thought about for aboutThink tokens at
// most, where the model's server lets a request say so.

// aboutThink is how many tokens the model may think before it answers a
// question about gnosh whose answer came with it: enough to put a page in
// order, and some 13 seconds at the 40 tokens a second the model on Jae's
// machine writes, where its own budget of 4,096 was a minute and a half and
// more.
const aboutThink = 512

// aboutSource names the line in the session's file.
const aboutSource = "about"

// aboutLines is the last of the PromptLines: the guide's pages for a prompt
// the person typed that asks how gnosh works. A page the conversation still
// holds is named and not given again.
func (l *live) aboutLines(ctx context.Context, info agent.LineInfo) ([]agent.Part, error) {
	if verbatim, _ := info.Prompt.Meta[metaVerbatim].(bool); verbatim || !info.Prompt.Typed() {
		return nil, nil
	}
	text, only := l.about(ctx, info.Prompt.Text)
	if text == "" {
		return nil, nil
	}
	part := agent.Part{Source: aboutSource, Text: text}
	if only {
		part.ThinkAtMost = aboutThink
	}
	return []agent.Part{part}, nil
}

// about is the line that goes with question, or "" when it does not ask how
// gnosh works, and whether it asks nothing else.
func (l *live) about(ctx context.Context, question string) (text string, only bool) {
	pages, only := prompt.AboutGnosh(question)
	if len(pages) == 0 {
		return "", false
	}
	var told []string
	if held, any := l.conversationText(ctx); any {
		for _, p := range pages {
			if strings.Contains(held, l.texts.GuidePage(p)) {
				told = append(told, p)
			}
		}
	}
	l.flog.logf("about", "a question about gnosh itself: %s go with it, %d of them given before", strings.Join(pages, ", "), len(told))
	return l.texts.About(pages, told, l.p.runningBuild()), only
}

// runningBuild says which gnosh it is that runs, as the guide's line has it.
func (p *program) runningBuild() string {
	switch b := p.o.Build; {
	case b.Release != "":
		return "version " + b.Release
	case b.Commit != "":
		return "a build of commit " + b.Commit + ", which is no release"
	}
	return "a build that has no version"
}
