package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ListItem is one value of a list option, with where it came from.
type ListItem struct {
	V      string
	Origin Origin
}

// Options are the settings of the "options" object, each with its typed
// value and where that value came from. A field whose Set is false holds
// the default. Every option here is one gnosh acts on.
type Options struct {
	// RequestTimeout is how many seconds a model request may go without
	// sending anything before it is given up. Zero waits for ever. When
	// nothing set it, each provider address has the limits that suit it
	// (see Endpoint.Timeouts), and V is meaningless.
	RequestTimeout Value[int]
	// MemEmbeddingsURL is the embedding server for mem. Unset, nothing is
	// sent anywhere.
	MemEmbeddingsURL Value[string]
	// MemReads is what mem's search reads besides the project's mem: "projects",
	// the mem of the person's other projects on this machine and what was said
	// in past chats, which no hosted model is shown; "hosted", the same, and one
	// may be; or "none", and then the other projects' searches leave this one's
	// mem and chats out too.
	MemReads Value[string]
	// WebSearchURL is the SearXNG server the WebSearch tool asks. Unset,
	// there is no WebSearch tool.
	WebSearchURL Value[string]

	// AutoCompactEnabled switches making room by itself.
	AutoCompactEnabled Value[bool]
	// AutoCompactWindow is how full the context may get, in tokens, before
	// room is made. Unset means automatic.
	AutoCompactWindow Value[int]
	// LoopMaxTurns is an optional cap on /loop. Unset, zero or negative
	// means none.
	LoopMaxTurns Value[int]
	// AwayAfter is how many seconds an interactive session waits, idle
	// and with no key pressed, before it works on its own while the person
	// is away; five minutes at the least after a turn of the person's
	// (three once they told it to keep working), and five times as long
	// after a turn of its own that found nothing worth doing. Zero, the
	// default, is off.
	AwayAfter Value[int]
	// AutoUpdates says an interactive session looks for a newer release
	// of gnosh and asks the person whether to install it. Nothing is
	// fetched before their yes either way.
	AutoUpdates Value[bool]
	// RereadWhenIdle says a session that sits idle reads its conversation
	// to its own model server again, by itself, when the server has
	// nothing of it left.
	RereadWhenIdle Value[bool]
	// SaveWhenIdle says a session that rests has its model server write
	// what it has read of the conversation to the server's own disk, and
	// load it from there when the server has lost it.
	SaveWhenIdle Value[bool]
	// PaceCheck is how many seconds a turn runs before the first pace
	// check: a look beside the work, by a short side request, at whether
	// it goes about its task the time-efficient way. The looks come on a
	// clock: the n-th at n² times this, while they find the work on pace.
	// Zero is off.
	PaceCheck Value[int]
	// HourValue is what an hour of the person's waiting is worth to them,
	// in dollars: work planned for time may spend up to that to finish an
	// hour sooner, within what their standing instructions allow.
	HourValue Value[int]

	// Improve switches gnosh's work on itself (spec/DECISIONS.md item 443):
	// every ImproveEvery minutes while the person is away, the machine's own
	// model (ImprovePropose, which must be on ImproveModels) reads the
	// machine's gnosh sessions for gnosh's own faults, writes a fix with a
	// test, and opens a pull request on ImproveRepo; the sessions never
	// leave the machine. With ImproveMerge, this machine has each such pull
	// request audited by ImproveReview, a hosted model that is shown the
	// change alone, and merges those that pass. The audits spend at most
	// ImproveBudget dollars a day. Every improve option is taken from the
	// person's own files alone.
	Improve          Value[bool]
	ImproveEvery     Value[int]
	ImproveBudget    Value[int]
	ImproveModels    []ListItem
	ImprovePropose   Value[string]
	ImproveSlot      Value[int]
	ImproveReview    Value[string]
	ImproveReviewKey Value[string]
	ImproveMerge     Value[bool]
	ImproveRepo      Value[string]
	ImproveSource    Value[string]
	ImproveCI        Value[string]
	ImproveToken     Value[string]
	ImprovePrivate   []ListItem
	// MaxBackgroundTasks is how many background commands may run at once.
	MaxBackgroundTasks Value[int]
	// BashOutputMaxChars is how many characters of a command's output the
	// model reads (Claude Code's bashOutputMaxChars). BASH_MAX_OUTPUT_LENGTH
	// outranks it, as the environment outranks the files.
	BashOutputMaxChars Value[int]
	// MemReviewCloses switches the review of a closed todo.
	MemReviewCloses Value[bool]
	// NoLocalBuilds says a session on this machine refuses a command of
	// the model's that builds, tests or runs a project's code here: that
	// work has a machine of its own. False, the default, refuses none.
	NoLocalBuilds Value[bool]
	// InboxToHostedModels says a message from the person's other machines
	// (gnosh inbox) may be told to a session whose model, or a fallback
	// model, is hosted: not on the person's own machine or network. False,
	// the default, keeps such messages from such a session, which only
	// shows the person that they came.
	InboxToHostedModels Value[bool]
	// RespondToBashCommands says the model answers what a command the
	// person ran behind "!" printed, as soon as it has ended. Off, the
	// command and its output wait for the person's next prompt.
	RespondToBashCommands Value[bool]
	// AskUserQuestionTimeout is how long the model's questions
	// (AskUserQuestion) may go without a key before they close by
	// themselves: "60s", "5m" or "10m", or "" for never.
	AskUserQuestionTimeout Value[string]

	// UserInstructionFiles are more instruction files of the person's own,
	// read in every project: files, or folders of Markdown files, as
	// absolute paths.
	UserInstructionFiles []ListItem
	// ProjectInstructionFiles are more instruction files of the project,
	// as absolute paths.
	ProjectInstructionFiles []ListItem
	// ClaudeMdExcludes are instruction files never to read, as patterns
	// matched against their absolute paths.
	ClaudeMdExcludes []ListItem
	// HiddenSkills are skills hidden from the model.
	HiddenSkills []ListItem
	// MemoryText chooses which of gnosh's two texts about mem a model is
	// given in its instructions: "lean", the default, or "full".
	MemoryText Value[string]

	// DeliverablesServer is where the files the agent delivers are served
	// on this machine: an address of this machine alone with a port, as
	// "127.0.0.1:7777", or ServerOff to serve none.
	DeliverablesServer Value[string]
	// ShowPictures sends the pictures the agent delivered in a turn of the
	// person's to the machine their terminal is on as the turn ends, over
	// ssh, where gnosh ssh opens them (spec/DECISIONS.md item 448). /show
	// sends them either way.
	ShowPictures Value[bool]
	// ShowText sends the files of text the agent delivered in a turn of the
	// person's so, where gnosh ssh on a Mac opens them in TextEdit
	// (spec/DECISIONS.md item 485). /show sends them either way.
	ShowText Value[bool]
	// DriveFrom are the far machines, as the person names them to ssh,
	// whose gnosh may drive a browser of its own and Terminal windows on
	// this machine through gnosh ssh, once the person's key logs in for it
	// (spec/DECISIONS.md item 512); the word "hosted" lets what comes from
	// them go to a hosted model too.
	DriveFrom []ListItem

	// Debug writes more to the log.
	Debug Value[bool]
	// SidePanel starts an interactive session with the side panel on.
	SidePanel Value[bool]
	// AutoSidePanel opens gnosh's bar by itself, in tmux, as the session
	// starts (or at its first deliverable, where gnosh's pane was too small
	// then).
	AutoSidePanel Value[bool]
	// Verbose shows the model's reasoning and the calls' whole output in
	// the conversation as they come (Claude Code's verbose).
	Verbose Value[bool]
	// ViewMode is how an interactive session shows the conversation as it
	// starts: "default", "verbose" (as Verbose, over which it wins when
	// both are set) or "focus" (each run of tool calls folded into one
	// line that sums it up). Claude Code's viewMode; /focus sets it.
	ViewMode Value[string]
	// ShowTurnDuration shows the line under a turn that ended as it should:
	// how long it took, its replies and its tokens (Claude Code's
	// showTurnDuration).
	ShowTurnDuration Value[bool]
	// RespectGitignore leaves what git ignores out of the @ file picker
	// (Claude Code's respectGitignore).
	RespectGitignore Value[bool]
	// ProjectDataDir is the name of the project's data folder.
	ProjectDataDir Value[string]

	// OutputStyle is the output style's name (Claude Code's outputStyle):
	// "default", one of gnosh's own, or one of the person's or the
	// project's files.
	OutputStyle Value[string]
	// Language is the language the model replies to the person in, as
	// they name it ("japanese"), or empty (Claude Code's language).
	Language Value[string]
	// IncludeGitInstructions puts how git stands in the block ahead of a
	// session's first prompt (Claude Code's includeGitInstructions).
	IncludeGitInstructions Value[bool]
	// IncludeMachineNames names the user gnosh runs as and the machine in
	// that block; false leaves them out, for a model that should not learn
	// them (the audits of gnosh's work on itself, spec/DECISIONS.md item
	// 443).
	IncludeMachineNames Value[bool]

	// EditorMode is how the box takes keys: "normal", readline's keys, or
	// "vim". VimInsertModeRemaps are the pairs of characters that, typed
	// one after the other in vim's INSERT mode, stand for Esc ("jj").
	EditorMode Value[string]
	// Theme is the interface's colours: "auto" (as the terminal says its
	// background is), "dark", "light", or "ansi" (the terminal's own
	// sixteen colours).
	Theme Value[string]
	// PreferredNotifChannel is how the interface tells a person who seems
	// to be away that the session waits for them: "auto" (a desktop note
	// through a terminal that is known to take one), "terminal_bell",
	// "iterm2", "iterm2_with_bell", "kitty", "ghostty" or
	// "notifications_disabled".
	PreferredNotifChannel Value[string]
	VimInsertModeRemaps   []ListItem
	// PromptSuggestionEnabled says that, after a turn of an interactive
	// session, the session's model is asked for the person's likely next
	// prompt, which the box shows until they type (Tab takes it).
	PromptSuggestionEnabled Value[bool]
	// FileCheckpointingEnabled says what Write and Edit change is kept, so
	// that /rewind can put it back.
	FileCheckpointingEnabled Value[bool]
}

// ServerOff is the value of an option that names where a server of gnosh's
// own listens, when the server is switched off.
const ServerOff = "off"

// DefaultDeliverablesServer is where the files the agent delivers are
// served when nothing says otherwise.
const DefaultDeliverablesServer = "127.0.0.1:7777"

// defaultOptions returns the options as they are when nothing sets them.
func defaultOptions() Options {
	var o Options
	o.AutoCompactEnabled.V = true
	o.AutoUpdates.V = true
	o.RereadWhenIdle.V = true
	o.SaveWhenIdle.V = true
	o.MaxBackgroundTasks.V = 50
	o.PaceCheck.V = 60
	o.HourValue.V = 50
	o.ImproveEvery.V = 240
	o.ImproveBudget.V = 100
	o.ImproveSlot.V = -1
	o.ImproveReview.V = "claude-opus-5-5"
	o.ImproveReviewKey.V = "~/.config/gnosh/anthropic-review-key"
	o.ImproveRepo.V = "gnosh-ai/gnosh"
	o.ImproveToken.V = "~/.config/gnosh/github-token"
	o.BashOutputMaxChars.V = 30000
	o.MemReviewCloses.V = true
	o.RespondToBashCommands.V = true
	o.FileCheckpointingEnabled.V = true
	o.ShowTurnDuration.V = true
	o.RespectGitignore.V = true
	o.IncludeGitInstructions.V = true
	o.IncludeMachineNames.V = true
	o.MemoryText.V = "lean"
	o.MemReads.V = "projects"
	o.DeliverablesServer.V = DefaultDeliverablesServer
	o.ShowPictures.V = true
	o.ShowText.V = true
	o.AutoSidePanel.V = true
	o.ProjectDataDir.V = ".gnosh"
	return o
}

// optKind is the shape of an option's value.
type optKind int

const (
	oBool     optKind = iota // true or false
	oInt                     // a whole number
	oEnum                    // one of a few words, as a string
	oURL                     // an http or https address, as a string
	oPath                    // a file or directory; a leading ~ is the home directory
	oListen                  // where a server of gnosh's own listens: an address of this machine alone with a port, or "off"
	oPathList                // a list of paths
	oNameList                // a list of names
	oName                    // a name, as a string that is not empty
)

// optionDef describes one key of the "options" object: what its value
// looks like, where its name comes from, and which field it sets.
type optionDef struct {
	key  string
	kind optKind
	def  string // the default, as a person reads it
	what string
	from string // where the name comes from

	enum     []string // for oEnum: the words it takes
	min, max int      // for oInt, when bounded is set: the least and the most
	bounded  bool     // the number must lie between min and max
	trust    string   // what an untrusted folder's setting counts as; "" is KindOption
	fromCwd  bool     // a relative path is under the working directory, not beside the file
	// ownOnly takes the option from the person's own files alone (their
	// gnosh.json, /config, --settings): a project's file is warned about
	// and left out, so that a repository cannot change how the box takes
	// the person's keys.
	ownOnly bool
	// projectMay is the one word of an ownOnly option's that is taken from a
	// project's file: it only takes something away.
	projectMay string
	// each, for a list, says what is wrong with an entry, or "".
	each func(string) string

	truth func(*Options) *Value[bool]
	num   func(*Options) *Value[int]
	text  func(*Options) *Value[string]
	list  func(*Options) *[]ListItem
}

// optionDefs is every key the "options" object takes. A key that is not
// here is a startup error.
var optionDefs = []optionDef{
	// The model's requests.
	{key: "requestTimeout", kind: oInt, def: "900 on your own machine, 60 elsewhere",
		what: "seconds a model request may go without sending anything; 0 waits for ever", from: fromAPIs + ": the request timeout of the OpenAI and Anthropic SDKs",
		bounded: true, min: 0, max: 1 << 30,
		num: func(o *Options) *Value[int] { return &o.RequestTimeout }},

	// The turn.
	{key: "autoCompactEnabled", kind: oBool, def: "true",
		what: "make room in the model's window when it fills up", from: fromClaudeCode + ": the settings key",
		truth: func(o *Options) *Value[bool] { return &o.AutoCompactEnabled }},
	{key: "autoCompactWindow", kind: oInt, def: "unset (automatic)",
		what: "tokens of context before room is made, from 100000 to 1000000", from: fromClaudeCode + ": the settings key",
		bounded: true, min: 100000, max: 1000000,
		num: func(o *Options) *Value[int] { return &o.AutoCompactWindow }},
	{key: "loopMaxTurns", kind: oInt, def: "unset (no cap)",
		what: "an optional cap on /loop; zero or less means none", from: fromPlain + ", with the words of Claude Code's --max-turns",
		num: func(o *Options) *Value[int] { return &o.LoopMaxTurns }},
	{key: "awayAfter", kind: oInt, def: "0 (off)",
		what: "seconds an interactive session waits, idle and with no key pressed, before it works on its own while you are away: a turn at a time on the next step of the recent work or the most pressing todo in mem, in the same conversation, until your next prompt stops it; after a turn of yours, and after you open the session, it waits five minutes at the least (three once you told it to keep working), since you are there and the next word is yours; while you stay away it goes from one turn of its own to the next, and a turn that finds nothing worth doing rests it for five times the option's time, and for longer each time in a row; told to keep working and not stop, it waits for nothing else until you tell it to stop: each turn of its own starts as the last one ends, and only one that moved nothing rests it, for 1, 3, 5 … minutes and never more than 15; 0 is off (each such turn is requests to the model); /away turns it on and off, and the first interactive start asks; not from a project's file",
		from: fromPlain, ownOnly: true,
		bounded: true, min: 0, max: 86400,
		num: func(o *Options) *Value[int] { return &o.AwayAfter }},
	{key: "autoUpdates", kind: oBool, def: "true",
		what: "an interactive session looks for a newer release of gnosh at github.com/gnosh-ai/gnosh, once in a quarter of an hour for all your sessions on the machine, says in a line when there is one, and asks you whether to install it the next time you are at the session; nothing is fetched before your yes, and gnosh update and /update look whenever you ask, whatever this says; not from a project's file",
		from: fromClaudeCode + ": the settings key", ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.AutoUpdates }},
	{key: "rereadWhenIdle", kind: oBool, def: "true",
		what:  "a session that sits idle reads its conversation to its model server again, by itself, when the server has nothing of it left (it was started again, say), so that your next prompt does not wait minutes while the whole conversation is read anew; only for a model server on your own machine that shows its slots (llama.cpp), only while nothing else is read or answered there and a slot stands empty, and a prompt you send, or another request on the server, stops it at once",
		from:  fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.RereadWhenIdle }},
	{key: "saveWhenIdle", kind: oBool, def: "true",
		what:  "a session that has rested for five minutes has its model server write what it has read of the conversation to the server's own disk, and a session that finds the server without the conversation (it was started again, say) has it load that file, in seconds, in place of reading the conversation anew; only for a llama.cpp server on your own machine that was started with a folder for it (--slot-save-path), and it writes about as many gigabytes as the model takes to hold the conversation in memory",
		from:  fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.SaveWhenIdle }},
	{key: "paceCheck", kind: oInt, def: "60",
		what: "seconds a turn runs before the first pace check: a short side request, beside the work, asks whether it goes about its task the time-efficient way and guesses the time left; the looks come on a clock, the n-th at n² times this (1, 4, 9, 16 minutes at 60) while they find the work on pace, and a look that finds something wrong holds the clock; a Bash command that prints nothing for as long, counted in 3-second steps (3, 9, 15 seconds), is looked at at once; a faster way, or work found stuck, is shown and told to the model, and the silent command such a look was taken for goes to the background; work that looks to take more than 7 minutes in all is planned for time first (see hourValue), and planned again when it looks to take half again that long; 0 is off; it runs only where side requests have a place of their own (sideExtraBody, a small model on another server, or a model server that is not local), so that it never pushes the conversation out of the server's cache",
		from: fromPlain, bounded: true, min: 0, max: 3600,
		num: func(o *Options) *Value[int] { return &o.PaceCheck }},
	{key: "hourValue", kind: oInt, def: "50",
		what: "dollars an hour of your waiting is worth: work the pace check finds will take more than 7 minutes is planned for time first, your time before your money, and may spend up to this to finish an hour sooner (more machines at once, say), within what your standing instructions allow",
		from: fromPlain, bounded: true, min: 1, max: 1000000,
		num: func(o *Options) *Value[int] { return &o.HourValue }},

	// gnosh's work on itself (spec/DECISIONS.md item 443). Every one is
	// the person's own: a repository's file never turns it on, points it
	// at another repository or spends their money.
	{key: "improve", kind: oBool, def: "false",
		what: "gnosh works on itself while you are away: this machine's own model reads its gnosh sessions for gnosh's own faults and opens a pull request with a fix and its test; the sessions never leave the machine",
		from: fromPlain, ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.Improve }},
	{key: "improveEvery", kind: oInt, def: "240",
		what: "minutes between two runs of gnosh's work on itself; a run starts only while you are away",
		from: fromPlain, ownOnly: true, bounded: true, min: 30, max: 10080,
		num: func(o *Options) *Value[int] { return &o.ImproveEvery }},
	{key: "improveBudget", kind: oInt, def: "100",
		what: "dollars a day the audits of gnosh's work on itself may spend, at the provider's list prices; they stop for the day when they are spent",
		from: fromPlain, ownOnly: true, bounded: true, min: 1, max: 100000,
		num: func(o *Options) *Value[int] { return &o.ImproveBudget }},
	{key: "improveModels", kind: oNameList, def: "none",
		what: "the models, by id, that may propose gnosh's changes to itself; with any other, nothing is proposed, so a machine whose model cannot do it right is left out",
		from: fromPlain, ownOnly: true,
		list: func(o *Options) *[]ListItem { return &o.ImproveModels }},
	{key: "improvePropose", kind: oName, def: "none",
		what: "this machine's own model, which reads its sessions and writes the fixes, as -m takes it (\"glm/…\"); one on improveModels",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImprovePropose }},
	{key: "improveSlot", kind: oInt, def: "-1",
		what: "the lane of this machine's model server (a llama.cpp slot, id_slot) the proposing model runs on, so that it pushes no chat out of the server's cache; -1 leaves it to the server",
		from: fromPlain, ownOnly: true, bounded: true, min: -1, max: 1024,
		num: func(o *Options) *Value[int] { return &o.ImproveSlot }},
	{key: "improveReview", kind: oName, def: "claude-opus-5-5",
		what: "the Anthropic model, by id, that audits each pull request at its highest effort before it is merged; it is shown the change alone, never a session",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImproveReview }},
	{key: "improveReviewKey", kind: oPath, def: "~/.config/gnosh/anthropic-review-key",
		what: "a file holding the Anthropic API key of the audits alone",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImproveReviewKey }},
	{key: "improveMerge", kind: oBool, def: "false",
		what: "this machine merges the pull requests of gnosh's work on itself that pass the review, the tests and the privacy check",
		from: fromPlain, ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.ImproveMerge }},
	{key: "improveRepo", kind: oName, def: "gnosh-ai/gnosh",
		what: "the GitHub repository of gnosh's work on itself, as owner/name",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImproveRepo }},
	{key: "improveSource", kind: oPath, def: "none",
		what: "a git checkout of gnosh whose remote origin is improveRepo, from which the fixes' work trees are made",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImproveSource }},
	{key: "improveCI", kind: oName, def: "none",
		what: "the declared host (\"hosts\") that runs gnosh's tests on a fix with tools/dev/remote-ci.sh; without one, no fix is merged",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImproveCI }},
	{key: "improveToken", kind: oPath, def: "~/.config/gnosh/github-token",
		what: "a file holding a GitHub token that may open and merge pull requests on improveRepo; GH_TOKEN or GITHUB_TOKEN outrank it",
		from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ImproveToken }},
	{key: "improvePrivate", kind: oNameList, def: "none",
		what: "words and names never to publish: a fix whose change or pull request holds one is not pushed",
		from: fromPlain, ownOnly: true,
		list: func(o *Options) *[]ListItem { return &o.ImprovePrivate }},
	{key: "maxBackgroundTasks", kind: oInt, def: "50",
		what: "background commands that may run at once", from: fromPlain + ", with Claude Code's word for them (background tasks)",
		bounded: true, min: 1, max: 100000,
		num: func(o *Options) *Value[int] { return &o.MaxBackgroundTasks }},
	{key: "bashOutputMaxChars", kind: oInt, def: "30000",
		what:    "characters of a command's output the model reads (a longer output is shown as its start and its end around a line that says what was left out, and is kept whole in a file); BASH_MAX_OUTPUT_LENGTH, when set, wins",
		from:    fromClaudeCode + ": the settings key",
		bounded: true, min: 1, max: 128000,
		num: func(o *Options) *Value[int] { return &o.BashOutputMaxChars }},
	{key: "askUserQuestionTimeout", kind: oEnum, def: "unset (a question waits for its answer)",
		what: "how long a question the model asks (AskUserQuestion) may go without a key before it closes by itself, with what was picked by then, and the model goes on on its own judgment: 60s, 5m or 10m; permission questions never close so; not from a project's file",
		from: fromClaudeCode + ": the settings key", enum: []string{"60s", "5m", "10m"}, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.AskUserQuestionTimeout }},
	{key: "noLocalBuilds", kind: oBool, def: "false",
		what:  "nothing is built, tested or run from source on this machine: a command of the model's that would (go build, test, run, vet, install or generate; cargo build, test, run, bench, check or install; make, ninja, cmake; npm, pnpm, yarn or bun run, test, build, start, install or ci; pytest; python -m pytest or unittest) is refused here and sent to the machine your instructions name for such work, while the same command on another machine, through ssh or a declared host, runs as ever; a command you type behind ! is yours",
		from:  fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.NoLocalBuilds }},
	{key: "inboxToHostedModels", kind: oBool, def: "false",
		what: "messages from your other machines (gnosh inbox) are told to a session whose model, or a fallback model, is hosted rather than on your own machine or network; false keeps them from such a session, which only shows you that they came; not from a project's file",
		from: fromPlain, ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.InboxToHostedModels }},
	{key: "respondToBashCommands", kind: oBool, def: "true",
		what:  "the model answers what a command you ran behind ! printed, as soon as it ends; false puts the command and its output in front of the model with your next prompt instead",
		from:  fromClaudeCode + ": the settings key",
		truth: func(o *Options) *Value[bool] { return &o.RespondToBashCommands }},
	{key: "fileCheckpointingEnabled", kind: oBool, def: "true",
		what:  "what Write and Edit change is kept beside the session, for /rewind to put back (the copies of your 100 most recent prompts); false keeps nothing, and a rewind takes the conversation alone",
		from:  fromClaudeCode + ": the settings key",
		truth: func(o *Options) *Value[bool] { return &o.FileCheckpointingEnabled }},

	// What the model reads.
	{key: "userInstructionFiles", kind: oPathList, def: "none beyond your GNOSH.md and AGENTS.md",
		what: "more instruction files of your own, read in every project: files, or folders of Markdown files", from: fromPlain,
		trust: KindExtraPath,
		list:  func(o *Options) *[]ListItem { return &o.UserInstructionFiles }},
	{key: "projectInstructionFiles", kind: oPathList, def: "none beyond the usual names",
		what: "more instruction files of the project", from: fromPlain,
		trust: KindExtraPath, fromCwd: true,
		list: func(o *Options) *[]ListItem { return &o.ProjectInstructionFiles }},
	{key: "claudeMdExcludes", kind: oNameList, def: "none",
		what:  "instruction files never to read, by any route, as patterns matched against their absolute paths: \"**/vendor/**/CLAUDE.md\", a folder (\"/work/vendor\") for all under it, or a bare name for every file of that name; a project's file holds them until the folder is trusted, as they can leave out your own",
		from:  fromClaudeCode + ": the settings key",
		trust: KindRemoval,
		list:  func(o *Options) *[]ListItem { return &o.ClaudeMdExcludes }},
	{key: "hiddenSkills", kind: oNameList, def: "none",
		what: "skills to hide from the model", from: fromPlain,
		trust: KindHiddenSkill,
		list:  func(o *Options) *[]ListItem { return &o.HiddenSkills }},

	// mem.
	{key: "memoryText", kind: oEnum, def: "lean",
		what: "which of gnosh's two texts about mem the model is given: the short one, or the one that says everything", from: fromPlain,
		enum: []string{"lean", "full"},
		text: func(o *Options) *Value[string] { return &o.MemoryText }},
	{key: "memReviewCloses", kind: oBool, def: "true",
		what: "review a todo when it is closed", from: fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.MemReviewCloses }},
	{key: "memEmbeddingsUrl", kind: oURL, def: "unset",
		what: "the embedding server for mem; unset sends nothing anywhere", from: fromPlain + ", with the APIs' word (embeddings)",
		trust: KindAddress,
		text:  func(o *Options) *Value[string] { return &o.MemEmbeddingsURL }},
	{key: "memReads", kind: oEnum, def: "projects",
		what: "what mem's search reads besides this project's mem, and never changes: \"projects\" (the mem of your other projects on this machine, and past chats, word for word; what it finds there is shown to models on your own machine or network alone), \"hosted\" (the same, and hosted models are shown it too) or \"none\" (nothing, and your other projects' searches leave this one's mem and chats out); a project's file may say \"none\" alone",
		from: fromPlain, enum: []string{"projects", "hosted", "none"}, ownOnly: true, projectMay: "none",
		text: func(o *Options) *Value[string] { return &o.MemReads }},

	// The web.
	{key: "webSearchUrl", kind: oURL, def: "unset (no WebSearch tool)",
		what: "the SearXNG server the WebSearch tool asks, with its JSON format on; unset, there is no WebSearch tool", from: fromPlain + ", with Claude Code's name for the tool",
		trust: KindAddress,
		text:  func(o *Options) *Value[string] { return &o.WebSearchURL }},

	// What the agent hands over.
	{key: "deliverablesServer", kind: oListen, def: DefaultDeliverablesServer,
		what: "where the files the agent delivers are served, to this machine only: an address of this machine with a port, or \"off\" to serve none",
		from: fromPlain + ", with the word the Deliver tool's text uses (deliverables)",
		text: func(o *Options) *Value[string] { return &o.DeliverablesServer }},

	{key: "showPictures", kind: oBool, def: "true",
		what: "over ssh, send the pictures a turn of yours delivered to the machine your terminal is on as it ends, where gnosh ssh opens them; false leaves that to /show; not from a project's file",
		from: fromPlain, ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.ShowPictures }},
	{key: "showText", kind: oBool, def: "true",
		what: "over ssh, send the files of text a turn of yours delivered to the machine your terminal is on as it ends, where gnosh ssh on a Mac opens them in TextEdit; false leaves that to /show; not from a project's file",
		from: fromPlain, ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.ShowText }},
	{key: "driveFrom", kind: oNameList, def: "none",
		what: "the machines, as you name them to ssh (\"ai2\"), whose gnosh may drive a browser of its own and Terminal windows on this machine through gnosh ssh, each time your key logs in for it; the word \"hosted\" lets what it sees here go to a model that is not on your own machines too; not from a project's file",
		from: fromPlain, ownOnly: true,
		list: func(o *Options) *[]ListItem { return &o.DriveFrom }},

	// gnosh itself.
	{key: "debug", kind: oBool, def: "false",
		what: "write more to the log", from: fromClaudeCode + ": the --debug flag",
		truth: func(o *Options) *Value[bool] { return &o.Debug }},
	{key: "sidePanel", kind: oBool, def: "false",
		what: "start the interactive session with the side panel on: its deliverables and the files it changed beside the conversation, in a pane of its own in tmux and on the whole screen elsewhere (/panel opens and closes it)", from: fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.SidePanel }},
	{key: "autoSidePanel", kind: oBool, def: "true",
		what: "in tmux, open gnosh's bar by itself as the session starts: a strip above gnosh's pane with the wordmark, the deliverables and the time, which drops down into the day, the Hebrew date, the last login and the deliverables; closed by the person, it stays closed in that pane until /panel", from: fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.AutoSidePanel }},
	{key: "verbose", kind: oBool, def: "false",
		what: "show the model's reasoning and every call's whole output in the conversation as they come, not folded or cut short (the transcript view, Ctrl+O, shows them whole either way)", from: fromClaudeCode + ": the settings key",
		truth: func(o *Options) *Value[bool] { return &o.Verbose }},
	{key: "viewMode", kind: oEnum, def: "default",
		what: "how the conversation is shown as an interactive session starts: \"default\", \"verbose\" (as the verbose option, over which this one wins when both are set) or \"focus\" (each run of tool calls folded into one line that sums it up, with the lines each edit added and took out; /focus turns it on and off); not from a project's file",
		from: fromClaudeCode + ": the settings key and /focus", enum: []string{"default", "verbose", "focus"}, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ViewMode }},
	{key: "showTurnDuration", kind: oBool, def: "true",
		what: "the line under a turn that ended as it should, with how long it took, its replies and its tokens; false leaves it out (a turn that was stopped or failed still says so); not from a project's file",
		from: fromClaudeCode + ": the settings key", ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.ShowTurnDuration }},
	{key: "respectGitignore", kind: oBool, def: "true",
		what:  "leave the files git ignores (and, outside a repository, those the ignore files name) out of the @ file picker; false lists them too, which in a big build folder can crowd out the rest",
		from:  fromClaudeCode + ": the settings key",
		truth: func(o *Options) *Value[bool] { return &o.RespectGitignore }},
	// (A project's own file cannot move it: the folder is where gnosh
	// reads the project's local settings from, and the trust question was
	// asked of the one a repository had not moved (the config review of
	// 2026-11-19).)
	{key: "projectDataDir", kind: oPath, def: ".gnosh",
		what: "the name of the project's data folder", from: fromPlain, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.ProjectDataDir }},

	// How the model replies.
	{key: "outputStyle", kind: oName, def: "default",
		what: "how the model replies: Proactive, Concise, Explanatory, Learning, or a style of your own (/output-style switches it)",
		from: fromClaudeCode + ": the settings key",
		text: func(o *Options) *Value[string] { return &o.OutputStyle }},
	{key: "language", kind: oName, def: "none",
		what: "the language the model replies to you in, as you name it (\"japanese\", \"français\"): the system prompt asks for it; code, commands and quoted text stay as they are",
		from: fromClaudeCode + ": the settings key",
		text: func(o *Options) *Value[string] { return &o.Language }},
	{key: "includeGitInstructions", kind: oBool, def: "true",
		what:  "say how git stands (a repository, its branch) in the block ahead of a session's first prompt; false leaves git out of it (gnosh has no commit or pull request workflow text to leave out besides)",
		from:  fromClaudeCode + ": the settings key",
		truth: func(o *Options) *Value[bool] { return &o.IncludeGitInstructions }},
	{key: "includeMachineNames", kind: oBool, def: "true",
		what:  "name the user gnosh runs as and the machine in the block ahead of a session's first prompt; false leaves them out, for a model on another's servers that should not learn them",
		from:  fromPlain,
		truth: func(o *Options) *Value[bool] { return &o.IncludeMachineNames }},

	// The box.
	{key: "editorMode", kind: oEnum, def: "normal",
		what: "how the box takes keys: \"normal\" (readline's keys) or \"vim\" (vim's NORMAL, INSERT and VISUAL modes); not from a project's file",
		from: fromClaudeCode + ": the settings key", enum: []string{"normal", "vim"}, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.EditorMode }},
	{key: "theme", kind: oEnum, def: "auto",
		what: "the interface's colours: \"auto\" (for the background the terminal says it has), \"dark\", \"light\", or \"ansi\" (the terminal's own sixteen colours, which its owner chose); also /theme; not from a project's file",
		from: fromClaudeCode + ": the theme setting and /theme, with gnosh's own colours", enum: []string{"auto", "dark", "light", "ansi"}, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.Theme }},
	{key: "preferredNotifChannel", kind: oEnum, def: "auto",
		what: "how a person who seems to be away is told the session waits: \"auto\" (a desktop note where the terminal is known to take one), \"terminal_bell\" (the bell, which reaches a terminal over ssh and through tmux too), \"iterm2\", \"iterm2_with_bell\", \"kitty\" or \"ghostty\" (that terminal's desktop note, for one gnosh cannot see, over ssh), or \"notifications_disabled\"; not from a project's file",
		from: fromClaudeCode + ": the settings key", enum: []string{"auto", "terminal_bell", "iterm2", "iterm2_with_bell", "kitty", "ghostty", "notifications_disabled"}, ownOnly: true,
		text: func(o *Options) *Value[string] { return &o.PreferredNotifChannel }},
	{key: "promptSuggestionEnabled", kind: oBool, def: "false",
		what: "after a turn, ask the session's model for your likely next prompt and show it in the box, where Tab or the right arrow takes it and typing drops it (off by default: each one is a short request to the model; not from a project's file)",
		from: fromClaudeCode + ": the settings key, off as Claude Code has it off for models of other providers", ownOnly: true,
		truth: func(o *Options) *Value[bool] { return &o.PromptSuggestionEnabled }},
	{key: "vimInsertModeRemaps", kind: oNameList, def: "none",
		what: "pairs of characters that, typed within a second of each other in vim's INSERT mode, stand for Esc, as [\"jj\"]; not from a project's file",
		from: fromClaudeCode + ": the settings key, as a list, since Esc is the one thing a pair can stand for", ownOnly: true,
		each: func(v string) string {
			if utf8.RuneCountInString(v) != 2 || strings.TrimSpace(v) != v {
				return "is two characters that are not blanks"
			}
			return ""
		},
		list: func(o *Options) *[]ListItem { return &o.VimInsertModeRemaps }},
}

// findOption returns the description of an option key, or nil.
func findOption(key string) *optionDef {
	for i := range optionDefs {
		if optionDefs[i].key == key {
			return &optionDefs[i]
		}
	}
	return nil
}

// optionKeys lists the option keys for a message.
func optionKeys() []string {
	keys := make([]string, len(optionDefs))
	for i, o := range optionDefs {
		keys[i] = o.key
	}
	return keys
}

// ParseOption reads what a person typed as an option's value ("/config
// memoryText=full") into the JSON value a config file's "options" would
// hold, checked as gnosh.json's reader checks it. Quotes around the text
// are taken off.
func ParseOption(key, text string) (json.RawMessage, error) {
	def := findOption(key)
	if def == nil {
		return nil, unknownOption(key)
	}
	t := strings.TrimSpace(text)
	if len(t) >= 2 && (t[0] == '"' && t[len(t)-1] == '"' || t[0] == '\'' && t[len(t)-1] == '\'') {
		t = t[1 : len(t)-1]
	}
	var v any = t
	switch def.kind {
	case oPathList, oNameList:
		return nil, fmt.Errorf("%s holds a list, and a list is set in gnosh.json: \"options\": {%q: [...]}", key, key)
	case oBool:
		switch t {
		case "true":
			v = true
		case "false":
			v = false
		default:
			return nil, fmt.Errorf("%s is true or false, and %s is neither", key, showName(t))
		}
	case oInt:
		n, err := strconv.Atoi(t)
		if err != nil {
			return nil, fmt.Errorf("%s is a whole number, written with digits alone, and %s is not one", key, showName(t))
		}
		v = n
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if err := CheckOption(key, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// CheckOption says what is wrong with raw as the value of an option, in
// the words gnosh.json's reader would use, or nil.
func CheckOption(key string, raw json.RawMessage) error {
	if findOption(key) == nil {
		return unknownOption(key)
	}
	_, err := optionOps(key, raw, &source{probs: &problems{}, secrets: &secrets{}})
	return err
}

// unknownOption is the mistake of naming an option gnosh does not have.
func unknownOption(key string) error {
	return fmt.Errorf("%s is not an option gnosh knows. The options are: %s", showName(key), list(optionKeys()))
}

// optionOps reads one option's value with s, as a config file's "options"
// would hold it, and gives the ops it makes or the first mistake.
func optionOps(key string, raw json.RawMessage, s *source) ([]op, error) {
	if !json.Valid(raw) {
		return nil, fmt.Errorf("the value given for %s is not one JSON value", showName(key))
	}
	name, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	mark := len(s.probs.list)
	readFile(s, []byte(`{"options": {`+string(name)+`: `+string(raw)+`}}`))
	if len(s.probs.list) > mark {
		return nil, errors.New(s.probs.list[mark].Message)
	}
	return s.ops, nil
}

// choices are the values an option takes, where they are few: true and
// false, or the words of an option that takes one of a few.
func (o *optionDef) choices() []string {
	switch o.kind {
	case oBool:
		return []string{"true", "false"}
	case oEnum:
		return slices.Clone(o.enum)
	}
	return nil
}

// takes says in a few words what values the option takes.
func (o *optionDef) takes() string {
	switch o.kind {
	case oBool:
		return "true or false"
	case oInt:
		switch {
		case o.bounded && o.max < 1<<30:
			return fmt.Sprintf("a whole number from %d to %d", o.min, o.max)
		case o.bounded:
			return fmt.Sprintf("a whole number of at least %d", o.min)
		}
		return "a whole number"
	case oEnum:
		return "one of " + strings.Join(o.enum, ", ")
	case oURL:
		return "an http or https address"
	case oListen:
		return "an address of this machine with a port, or " + ServerOff
	case oPath:
		return "a path"
	case oPathList:
		return "a list of paths, set in gnosh.json"
	case oName:
		return "a name"
	}
	return "a list of names, set in gnosh.json"
}

// trustKind is what a setting of this option counts as when the folder it
// is in is not trusted.
func (o *optionDef) trustKind() string {
	if o.trust != "" {
		return o.trust
	}
	return KindOption
}

// reset puts an option back as it is when nothing sets it.
func (o *optionDef) reset(opts *Options) {
	def := defaultOptions()
	switch {
	case o.truth != nil:
		*o.truth(opts) = *o.truth(&def)
	case o.num != nil:
		*o.num(opts) = *o.num(&def)
	case o.text != nil:
		*o.text(opts) = *o.text(&def)
	case o.list != nil:
		*o.list(opts) = nil
	}
}

// checkURL says what is wrong with an address, or "".
func checkURL(s string) string {
	if s == "" {
		return "it is empty"
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return "it must start with http:// or https://"
	}
	u, err := url.Parse(s)
	switch {
	case err != nil:
		return "it cannot be read as an address"
	case u.Hostname() == "":
		return "it names no host"
	case strings.Contains(s, "…"):
		return "it is as gnosh shows an address, with … for what may be a secret in it; write it whole"
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "its port is not a number from 1 to 65535"
		}
	}
	return ""
}

// checkListen reads where a server of gnosh's own is to listen: the word
// off, or an address of this machine alone with a port. It returns the
// value as it is kept, or what is wrong with it. Port 0 means any port
// that is free.
func checkListen(s string) (value, wrong string) {
	if strings.EqualFold(strings.TrimSpace(s), ServerOff) {
		return ServerOff, ""
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" {
		return "", "it must be an address of this machine with a port, such as " + DefaultDeliverablesServer + ", or \"" + ServerOff + "\""
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 || strconv.Itoa(n) != port {
		return "", "its port is not a number from 0 to 65535"
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", "it must be an address of this machine alone (127.0.0.1, ::1 or localhost): gnosh serves what it serves to this machine only, and from another machine it is reached through an ssh port forward"
	}
	return net.JoinHostPort(host, port), ""
}

// expandHome replaces a leading ~ or ~/ with the home directory.
func expandHome(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}

// absPath makes path absolute: a leading ~ is the home directory, and a
// relative path is under base.
func absPath(path, home, base string) string {
	path = expandHome(path, home)
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return filepath.Clean(path)
}

// ReadsHosted reports whether MemReads lets a hosted model be shown what
// mem's search finds outside the project.
func (o *Options) ReadsHosted() bool { return o.MemReads.V == "hosted" }
