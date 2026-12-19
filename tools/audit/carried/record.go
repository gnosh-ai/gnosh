package main

// The record: which files were carried, what was changed in them, and what
// the staged originals were. CARRIED.md's tables are written from it, and
// the check holds the tree and CARRIED.md to it.

const (
	carriedMD    = "CARRIED.md"
	filesBegin   = "<!-- carried-table:begin (written by tools/audit/carried; do not edit by hand) -->"
	filesEnd     = "<!-- carried-table:end -->"
	summaryBegin = "<!-- carried-summary:begin (written by tools/audit/carried; do not edit by hand) -->"
	summaryEnd   = "<!-- carried-summary:end -->"
	toolsBegin   = "<!-- carried-tools:begin (written by tools/audit/carried; do not edit by hand) -->"
	toolsEnd     = "<!-- carried-tools:end -->"
	benchBegin   = "<!-- carried-bench:begin (written by tools/audit/carried; do not edit by hand) -->"
	benchEnd     = "<!-- carried-bench:end -->"
)

// roots are the directories that hold carried files. Each carried file keeps
// the path it had in the earlier gnosh.
var roots = []string{
	"gno/r/gnosh/mem",
	"internal/gnochain",
	"internal/gnovm",
	"internal/swarm/cmd/swarmdemo",
}

// singleFiles are carried files outside those directories, each at the path
// it had.
var singleFiles = []string{"GNOMEM.md"}

// leftBehind are staged files under those directories that are not rows of
// the table of files: the tools, which were brought with larger changes and
// are checked on their own (tools below).
var leftBehind = []string{"internal/gnovm/tools/"}

// fresh are files in those directories that were not carried but written
// for this repository. CARRIED.md says why each exists.
var fresh = []string{
	"internal/gnovm/racedetector_off_test.go",
	"internal/gnovm/racedetector_on_test.go",
	"internal/gnovm/sqlite.go",
	"internal/gnovm/sqlite_test.go",
}

// groups are the summary table's rows: a path prefix and what is under it.
// A file counts under the first prefix it starts with.
var groups = [][2]string{
	{"GNOMEM.md", "mem's own documentation, at the repository root: a carried test reads it"},
	{"gno/r/gnosh/mem/", "the shared mem realm for gno.land"},
	{"internal/gnochain/", "the gno.land client"},
	{"internal/gnovm/internal/syncstdlibs/", "the tool that copies gno's standard library in"},
	{"internal/gnovm/klashlibs/fmt/", "the VMs' fmt library"},
	{"internal/gnovm/klashlibs/klash/gnomem/v2/", "gnomem v2, mem's realm in the local VM"},
	{"internal/gnovm/klashlibs/klash/bptree/v0/", "gno's B+tree package, with its LICENSE.md and SOURCE"},
	{"internal/gnovm/stdlibs/", "gno's standard library, with its LICENSE.md, LICENSE-GO and VERSION"},
	{"internal/gnovm/testdata/", "mem's scenarios, goldens and upgrade fixtures"},
	{"internal/gnovm/", "the GnoVM machines and mem: the package's own files, DESIGN.md and LICENSE.md"},
	{"internal/swarm/cmd/swarmdemo/", "the swarm demo"},
}

var kinds = []string{"carried", "carried with changes", "third-party"}

// An edit is one change made to a carried file: the original's text, the
// text here, and what the table says of it. The original's text stands
// exactly once in the original and the new text exactly once in the file
// here, so an edit can be undone to get the original back, byte for byte.
type edit struct{ old, new, note string }

var lockEdit = edit{
	"\t\"github.com/charmbracelet/crush/internal/lock\"\n",
	"\tlock \"github.com/gnosh-ai/gnosh/internal/filelock\"\n",
	"import path, 1 line: the earlier harness's `internal/lock` is now `internal/filelock`, imported under the name `lock` so no call changed",
}

// The notes at the end of the GnoVM subsystem's licence file ("Known license
// interactions", which the file itself says are not part of the licence
// terms) described the earlier gnosh: a binary most of which was another
// program's code under a conflicting licence. That stopped being true when
// gnosh was rewritten, and on 13 November 2026 Jae Kwon, the file's
// Licensor, gave the licence of the whole program. The notes were rewritten
// to say what is so now; the licence terms above and below them are
// untouched.
var licenseNotes = edit{
	"# Known license interactions (to be resolved; not part of the license terms)\n\nRecorded plainly so they are not forgotten. Jae Kwon's instruction, 29 October\n2026: prioritize the GNO Network GPL and the strong attribution clause above\nfor this subsystem; the details and conflicts will be worked out later.\n\n- **The gnosh binary is a combined work, and its licenses conflict.** Most of\n  gnosh is derived from Charm's Crush and is under the Functional Source License\n  (FSL-1.1-MIT), whose Competing Use clause restricts use. This subsystem links\n  the GnoVM into the gnosh binary, and embeds the Gno standard library in it;\n  the worker that runs the VMs is the same binary. A binary that includes GNO\n  Network GPL code must be conveyed under that License as a whole (sections 5(c)\n  and 6) with no further restrictions (section 10), which the Competing Use\n  clause is. Before this subsystem, gnosh did not link the GnoVM: its x402\n  client used only tm2 (Apache-2.0) and gno.land's small `ugnot` package. No\n  gnosh binary has been released since; none should be until this is settled.\n  The ways out are:\n  (a) keep one binary, with a linking exception from NewTendermint, LLC for\n  the GnoVM and for the gno code this subsystem embeds (`stdlibs/` and\n  `klashlibs/klash/bptree/v0`), and an additional permission for the rest of\n  this subsystem from the Licensor and, for code others contributed,\n  NewTendermint, LLC or that code's copyright holder; or wait until each Crush\n  version's FSL becomes MIT, two years after Charm released it, since MIT code\n  can be conveyed under this License;\n  (b) build the worker as a separate program (`gnosh-gnovm-worker`) that holds\n  everything that links gno, keep gnosh's own binary free of it, and have the\n  two speak the worker protocol; the Licensor can grant a section 7 additional\n  permission for any glue of his in the FSL binary. This needs nobody's\n  consent but the Licensor's and, for glue others contributed, NewTendermint,\n  LLC's or that glue's copyright holder's.\n  Changing the license of Charm's code is not the Licensor's to do.\n- **Contributions.** CONTRIBUTING.md makes `internal/gnovm/` an exception:\n  contributions to it are under this License, and its separate grants to\n  Charmbracelet, Inc. do not extend to them; the grants to the Maintainer,\n  NewTendermint, LLC, do. So an additional permission for this subsystem, as\n  in (a) or (b) above, reaches code others contributed only if NewTendermint,\n  LLC, which holds their licenses, or that code's copyright holder grants it\n  too. The \"Reservation of rights\" above speaks for each copyright holder in\n  its own code; the contributor licenses it mentions are NewTendermint, LLC's.\n- **Remote users.** Section 13 of the License asks that whoever modifies the\n  Program, and lets people use the modified version remotely (for instance\n  through gnosh's server mode or its channels), offer them its Corresponding\n  Source. That binds gnosh's own remote interfaces too, since gnosh already\n  includes the GnoVM: they should link to gnosh's source.\n- **The GnoVM's own terms.** The GnoVM and the gno code this subsystem embeds\n  (`stdlibs/` and `klashlibs/klash/bptree/v0`) are under the GNO Network GPL\n  v6 with NewTendermint, LLC's Additional Terms (Strong Attribution). Those\n  terms apply independently of this file: since gnosh now includes the GnoVM,\n  its interface must carry NewTendermint's attribution notice too.\n- **Other licenses in the dependency tree.** The tm2 packages used here are\n  Apache-2.0 (github.com/gnolang/gno/tm2/LICENSE). Files in `stdlibs/` that came\n  from Go are under Go's BSD license (`stdlibs/LICENSE-GO`).\n- **Authorship.** Much of this subsystem was written with AI assistance at Jae\n  Kwon's direction. How much copyright that leaves for this clause to rest on\n  is a question for the legal review.\n\n",
	"# Known license interactions (to be resolved; not part of the license terms)\n\nRecorded plainly so they are not forgotten. Jae Kwon's instruction, 29 October\n2026: prioritize the GNO Network GPL and the strong attribution clause above\nfor this subsystem; the details and conflicts will be worked out later.\n\n- **The rest of gnosh.** This subsystem was written for an earlier gnosh that\n  was a fork of another program, most of which was under a license that\n  conflicted with this one in a combined binary. That program's code is no\n  longer part of gnosh: gnosh was rewritten from an empty repository in\n  November 2026 (see PROVENANCE.md at the repository's root), and by Jae\n  Kwon's instruction of 13 November 2026 the whole of it is under the GNO\n  Network General Public License, version 6, with Additional Terms (Strong\n  Attribution), in the root `LICENSE.md`. The conflict that was recorded here\n  before that date went with the code that caused it.\n- **Two Licensors, to be reconciled.** This file names Jae Kwon as the\n  Licensor for this subsystem; the root `LICENSE.md` names NewTendermint, LLC,\n  with Jae Kwon acting for it. Both instruments are otherwise the same. Which\n  one governs is for the legal review to settle; until then each file governs\n  what it says it governs.\n- **Contributions.** The \"Reservation of rights\" above mentions contributions\n  licensed to the Maintainer under CONTRIBUTING.md. The rewritten repository\n  has no CONTRIBUTING.md yet; until one is published there, no contributor\n  agreement is in force for it. Contributions made to the earlier gnosh were\n  made under the agreement it published at the time.\n- **Remote users.** Section 13 of the License asks that whoever modifies the\n  Program, and lets people use the modified version remotely, offer them its\n  Corresponding Source. That binds any remote interface of gnosh's own, since\n  gnosh includes the GnoVM: it should link to gnosh's source.\n- **The GnoVM's own terms.** The GnoVM and the gno code this subsystem embeds\n  (`stdlibs/` and `klashlibs/klash/bptree/v0`) are under the GNO Network GPL\n  v6 with NewTendermint, LLC's Additional Terms (Strong Attribution). Those\n  terms apply independently of this file: since gnosh includes the GnoVM, its\n  interface must carry NewTendermint's attribution notice too.\n- **Other licenses in the dependency tree.** The tm2 packages used here are\n  Apache-2.0 (github.com/gnolang/gno/tm2/LICENSE). Files in `stdlibs/` that came\n  from Go are under Go's BSD license (`stdlibs/LICENSE-GO`).\n- **Authorship.** Much of this subsystem was written with AI assistance at Jae\n  Kwon's direction. How much copyright that leaves for this clause to rest on\n  is a question for the legal review.\n\n",
	"the notes under \"Known license interactions\" (not part of the licence terms) rewritten on 13 November 2026 to say what is true of the rewritten gnosh; the terms are untouched",
}

var gnomemEmbeddings = edit{
	"`/embeddings` endpoint such as `llama-server --embedding`, in your gnoshrc:\n\n```bash\noption mem-embeddings-url \"http://127.0.0.1:8091/v1\"\n```\n",
	"`/embeddings` endpoint such as `llama-server --embedding`, in your\n`gnosh.json`:\n\n```json\n{ \"options\": { \"memEmbeddingsUrl\": \"http://127.0.0.1:8091/v1\" } }\n```\n",
	"the embedding server's setting, 5 lines: the earlier config line (`option mem-embeddings-url`) is now the `gnosh.json` key `options.memEmbeddingsUrl`",
}

// Where GNOMEM.md spoke of the earlier harness's screen and commands (its
// status bar, its sidebar, `gnosh run`, `/export`, its context file), it
// now says what the rewritten gnosh has. The blocks a carried test replays
// are untouched.
var gnomemHarness1 = edit{
	"end of the conversation. Met, you are told, in the TUI's status bar and on stderr from\n`gnosh run`, as in a real run in the TUI: `Goal met: create release notes\n",
	"end of the conversation. Met, you are told, in a line of the session and on stderr from\n`gnosh -p`, as in a real run: `Goal met: create release notes\n",
	"where a met goal is said, 2 lines: the earlier harness's status bar and `gnosh run` are now a line of the session and `gnosh -p`",
}

var gnomemHarness2 = edit{
	"rows stay there and in `/export`; only the model's view loses them), the\nframe the agent is in where the sidebar shows its work, `/mem log` lists\neach push and pop, and `gnosh run` prints what a pop took out of the\n",
	"rows stay there and in the session's file; only the model's view loses them), the\nframe the agent is in in the task list under the prompt box, `/mem log` lists\neach push and pop, and `gnosh -p` prints what a pop took out of the\n",
	"where a pop is seen, 3 lines: the earlier harness's `/export`, sidebar and `gnosh run` are now the session's file, the task list under the prompt box and `gnosh -p`",
}

var gnomemHarness3 = edit{
	"And Gnosh told the user, as a warning in the session (on stderr from\n`gnosh run`):\n",
	"And Gnosh told the user, as a warning in the session (on stderr from\n`gnosh -p`):\n",
	"1 word: `gnosh run` is now `gnosh -p`",
}

var gnomemHarness4 = edit{
	"The notice sits in the TUI's status bar as Gnosh starts, and comes again with\nthe first prompt of each new session you open in it and with the first\nprompt of a new day, so a TUI left open overnight tells you when you are\nback. `gnosh run` prints it on stderr before it starts work. It names only what is due and\n",
	"The notice is a warning line as a session starts, and comes again with the\nfirst prompt of a new day, so a session left open overnight tells you when\nyou are back. `gnosh -p` prints it on stderr before it starts work. It names only what is due and\n",
	"where the start notice is shown, 4 lines: the earlier harness's status bar and `gnosh run` are now a warning line of the session and `gnosh -p`",
}

var gnomemHarness5 = edit{
	"- **Your words come first**, then the context files (CRUSH.md, AGENTS.md,\n  CLAUDE.md) and mem's rules",
	"- **Your words come first**, then the context files (GNOSH.md, AGENTS.md,\n  CLAUDE.md) and mem's rules",
	"1 word: the context file the rewritten gnosh reads is GNOSH.md",
}

// edits are the edits made to carried files, by file, in the order the
// table names them.
var edits = []struct {
	path  string
	edits []edit
}{
	{"GNOMEM.md", []edit{gnomemEmbeddings, gnomemHarness1, gnomemHarness2, gnomemHarness3, gnomemHarness4, gnomemHarness5}},
	{"internal/gnovm/LICENSE.md", []edit{licenseNotes}},
	{"internal/gnovm/DESIGN.md", []edit{{
		"`cmd.Wait`; `GNOSH_PROFILE` dropped;",
		"`cmd.Wait`; `GNOSH_DEBUG_PAGE` dropped;",
		"1 word: the variable dropped from the worker's environment, by its name now",
	}}},
	{"internal/gnovm/client.go", []edit{lockEdit, {
		"// workerEnv is the client's environment without the profiling switch,\n// under any of its names: two processes cannot serve pprof on one port.\n",
		"// workerEnv is the client's environment without the switch for the\n// debugging page: two processes cannot serve it on one port.\n",
		"the worker's environment, a 2-line comment: the profiling switch is now the debugging page's",
	}, {
		"\t\tcase \"GNOSH_PROFILE\", \"KLASH_PROFILE\", \"CRUSH_PROFILE\":\n",
		"\t\tcase \"GNOSH_DEBUG_PAGE\":\n",
		"the worker's environment, 1 line: the switch dropped from it is `GNOSH_DEBUG_PAGE`, the one name the variable has now",
	}}},
	{"internal/gnovm/host.go", []edit{lockEdit}},
	{"internal/gnovm/memhost.go", []edit{lockEdit}},
	{"internal/gnovm/memhost_test.go", []edit{lockEdit}},
	{"internal/gnovm/mempeers_host_test.go", []edit{lockEdit}},
	{"internal/gnovm/turns.go", []edit{lockEdit}},
	{"internal/gnovm/worker.go", []edit{{
		"\t\"github.com/charmbracelet/crush/internal/version\"\n",
		"\tversion \"github.com/gnosh-ai/gnosh/internal/buildinfo\"\n",
		"import path, 1 line: the earlier harness's `internal/version` is now `internal/buildinfo`, imported under the name `version` so no call changed",
	}}},
	{"internal/gnovm/realworker_test.go", []edit{{
		"//\tID=-X=github.com/charmbracelet/crush/internal/version.BuildID=gnovm-it\n",
		"//\tID=-X=github.com/gnosh-ai/gnosh/internal/buildinfo.BuildID=gnovm-it\n",
		"build instruction in a comment, 1 line: the linker flag names `internal/buildinfo.BuildID` under the new module path",
	}}},
	{"internal/gnochain/msg.go", []edit{{
		"\t\"github.com/charmbracelet/crush/internal/gnochain\",\n",
		"\t\"github.com/gnosh-ai/gnosh/internal/gnochain\",\n",
		"import path, 1 line: the package's own path as it is registered with amino, which refuses a type whose package path differs",
	}}},
	{"internal/swarm/cmd/swarmdemo/main.go", []edit{{
		"\t\"github.com/charmbracelet/crush/internal/gnochain\"\n",
		"\t\"github.com/gnosh-ai/gnosh/internal/gnochain\"\n",
		"import path, 1 line",
	}}},
}

// editsOf is the edits listed for a file.
func editsOf(path string) ([]edit, bool) {
	for _, e := range edits {
		if e.path == path {
			return e.edits, true
		}
	}
	return nil, false
}

// The tools: internal/gnovm/tools. For each file made from a staged file,
// the staged file it was made from (the same path), that original's size
// and SHA-256, the scan's verdict for it, how many symbols of the earlier
// harness it used (the scan's n_crush_syms), the scan's two measures
// (ext_sigd_pct and ext_srun_longest), and what the file is now.
const toolsDir = "internal/gnovm/tools"

type toolRec struct {
	size            int
	digest, verdict string
	syms            int
	share, run, now string
}

var tools = map[string]toolRec{
	"internal/gnovm/tools/closecheck_test.go": {5714, "3ac02e4070c3bcb544e598f79d87d37f37487b3f7be7f41d7a41e0a271d7ed2c", "CARRY", 0, "0.0", "0",
		"the same test, on this harness's tool interface"},
	"internal/gnovm/tools/docs_test.go": {32330, "81eef8d1b8885aff0281ff77897b102ae2a0f9da21fca1d7a946bc7e1d0c4635", "ADAPT", 1, "1.2", "0",
		"the same tests for GNOMEM.md; those of the earlier README and of the earlier harness's goal file are left out"},
	"internal/gnovm/tools/memtodos.go": {2618, "fb57a815625b4c138ba695831f1bb82afe5e1dd58d1f0d5916a8ba7b5d2742ed", "ADAPT", 8, "0.0", "0",
		"the same mapping of a goal to a task list, onto a task-list type of its own"},
	"internal/gnovm/tools/memtodos_test.go": {2557, "6005bda8ef20fb1ebdec2f94545bcbb6777a8bb2c7c58a1327df0b20fdada54a", "ADAPT", 11, "0.0", "0",
		"the same test, on that type"},
	"internal/gnovm/tools/namer_test.go": {1724, "1615ddf3667a042b56b172730584f3f5f1611acc3b0b645aa6b437e462581359", "CARRY", 0, "0.0", "0",
		"the same test"},
	"internal/gnovm/tools/tools.go": {28001, "d4383a347d7da6d8db3a30b5ec0ba7b271f2fc141a8a43d3ae80f991bbef73ed", "ADAPT", 11, "1.7", "0",
		"the four tools as core.Tool values; the permission prompt is gone from it"},
	"internal/gnovm/tools/tools_test.go": {4986, "ec451fe095b039bb559fd7fe2e36585f784ad8d85819fd6706754324741749d0", "ADAPT", 2, "3.2", "0",
		"the same tests, on this harness's tool interface"},
}

// toolsFresh are files of that directory written for this repository.
// CARRIED.md says why each exists.
var toolsFresh = []string{
	"internal/gnovm/tools/check_test.go",
	"internal/gnovm/tools/options.go",
	"internal/gnovm/tools/params.go",
	"internal/gnovm/tools/run_test.go",
}

// toolsProgram are the staged program files of the tools, whose strings
// are what a model and a person read of them, and where the kept ones are
// listed.
var toolsProgram = []string{"internal/gnovm/tools/tools.go", "internal/gnovm/tools/memtodos.go"}

const toolsStrings = "tools/audit/gnovm-tools-strings.json"

// toolsDropped are strings of the staged program files that are not in the
// files here, and why. Everything else those files held as a string is
// still here.
var toolsDropped = map[string]string{
	"mem's goal could not be shown as the session's todos": "a log line of memtodos.go, for a task list that could not be written: the list's setter now tells the person itself, and this package logs nowhere",
	"error":                   "the key of that log line's one attribute",
	`json:"frames,omitempty"`: "the tag of the one field of tools.go's metadata struct: the frames are kept under the same key, \"frames\", in the result's Meta (MetaFrames), which needs no struct",

	// Gone earlier, and recorded here only on 18 December 2026.
	"the user did not allow deleting VM ":                                        "what gnovm_drop said when the person refused a delete. Since the tools came over (13 November 2026) the harness asks, and words its own refusal; DeleteRefused kept these words, called by nothing, until it was taken out on 16 November 2026",
	"Built on gno.land (https://gno.land) · built on gnosh (https://gnosh.ai)\n": "the line gnovm_list ends with, as it still does, word for word: since 2 December 2026 the words are gnovm.AttributionNotice, in internal/gnovm/lazy.go, and tools.go adds the line break",

	// The tools' descriptions, and four of their arguments', as the earlier
	// gnosh had them.
	earlierRunDescription:  shortened,
	earlierNewDescription:  shortened,
	earlierListDescription: shortened,
	earlierDropDescription: shortened,
	`json:"name,omitempty" description:"The VM to run it in. Leave it out for your scratch VM, or, for code with a package clause, a fresh VM."`: shortened,
	`json:"gas,omitempty" description:"Gas limit for this call (default the VM's, 1e9 = about 1 s of work)."`:                                    shortened,
	`json:"persist,omitempty" description:"Keep its state on disk across restarts."`:                                                             shortened + "; it took the warning that gnovm_new's description, shortened, no longer gives: once on, it stays on",
	`json:"action" description:"\"evict\" or \"delete\"." enum:"evict,delete"`:                                                                   shortened + ": the argument has no description now; its enum names the two actions",
}

// shortened is why the tools' descriptions, and four of their arguments',
// are not the earlier gnosh's: Jae, 18 December 2026, "make all core prompts
// as short as reasonable".
const shortened = "shortened at Jae's word, 2026-12-18"

// The descriptions of gnovm_run, gnovm_new, gnovm_list and gnovm_drop as the
// earlier gnosh had them, word for word.
const (
	earlierRunDescription = `Run Go-shaped code in a Gno virtual machine (the GnoVM, gno.land's interpreter for its Go dialect) and see its value and output.

- Input can be an expression ("len(s) * 2"), statements ("x := 3; x++"), declarations (func, type, var, const, with methods; in any order), imports, or a mix; a trailing expression's value is shown, and println and fmt.Println output is returned.
- Packages you use (fmt, strings, strconv, sort, ...) are imported for you, and x = v or x := v on a new name declares it.
- State stays between calls in the same VM, like a REPL. With no name you get your session's scratch VM; code with a package clause (package main + func main) runs as a whole program in a fresh VM, like go run.
- Redeclaring a name in a VM is refused: assign with =, use a new name, or pass reset: true (memory-only VMs).
- Gas: 1 gas is about 1 ns of work; a call that runs out of gas, memory or time is stopped and keeps nothing (the VM is as it was before the call).
- Gno is Go without goroutines, reflection, os, net, sync, encoding/json or unsafe; there is the Gno standard library (strings, strconv, sort, math, time, regexp, bytes, unicode, encoding/hex|base64|csv, crypto/sha256, ...) and fmt, which formats as Go's does.`

	earlierNewDescription = `Make a named Gno VM, or change one's settings. Names: a lowercase letter, then up to 31 lowercase letters, digits, - or _. Name your session's scratch VM "scratch" to change its settings.

- memory_mb: memory cap, 1 to 64 (default 16); it can only grow.
- gas: gas limit per call (default 1e9; 1 gas is about 1 ns).
- ns_per_gas: this VM's nanoseconds per gas (default 1), for its time estimates and limits.
- persist: keep the VM's state on disk across restarts of gnosh (default false); once on, it stays on.
- pinned: never evict it from memory to make room for others.
- description: what the VM is for, shown by gnovm_list.`

	earlierListDescription = `List the Gno VMs of this project, with the host's memory, the VMs' memory budget and use, and each VM's settings, memory, gas used, journal size and state; and the packages a VM can import.`

	earlierDropDescription = `Evict a Gno VM from memory (action "evict": it keeps its state and is rebuilt when next used), or delete it and its saved state (action "delete": asks the user first).`
)

// The bench: bench. For each staged file, at the path it had: the staged
// original's size and SHA-256, the scan's verdict and its two measures
// (ext_sigd_pct and ext_srun_longest), how the file came (carried, carried
// with changes or not brought), and what was changed, or why it was left.
const (
	benchDir      = "bench"
	benchKeptFile = "tools/audit/bench-kept.json"
)

const (
	howCarried = "carried"
	howChanged = "carried with changes"
	howLeft    = "not brought"
	// howPorted is for a file that was brought and has since been written
	// again in Go: it is held, as one not brought is, to be absent, and the
	// Go that does its work is listed in benchFresh or benchFreshDirs.
	howPorted = "brought, then rewritten in Go"
)

type benchRec struct {
	size            int
	digest, verdict string
	share, run      string
	how, what       string
}

const sessionFiles = "gnosh's session files are read where the earlier gnosh's session database was"

var bench = map[string]benchRec{
	"bench/.gitignore": {13, "32dae3052f331ee34d628ef535709b301259a45df7c7522c4d35dcf49873f00b", "CARRY", "0.0", "0", howChanged,
		"its one line, which kept Python's cache out of git, is gone; it keeps out what a plain build of benchtool leaves, and keeps in the session files of benchtool's test data"},
	"bench/README.md": {4309, "8b17df23c8a106cf14c0cd83c96134b9e8c6b8c5ec2421eb341d658404f4c5f6", "CARRY", "0.0", "0", howChanged,
		"written again for this repository; the staged file's account of the pieces, of the swarm and of the other harnesses stands where it still holds"},
	"bench/RESULTS.md": {7672, "c8f967bc21632d5511dd0ee749b1c9b4d93f2bcae97a193bddf76b5271f78413", "CARRY", "0.0", "0", howChanged,
		"a label added under the title: whose numbers these are, and when and how each part was measured; and the two places that named the bench's Python scripts (streams.py, cachetest.py) name its Go commands now"},
	"bench/analyze.py": {4909, "f82af2ca999faa93a245ec1bd8e5690b911ce7721e4e2f4e65ebc88c5b8e35eb", "CARRY", "0.0", "0", howPorted,
		"carried with changes (gnosh's session files are read where the earlier gnosh's session database and its log were; the readers of crush's database and of Codex's files stand as they were); since 12 December 2026 the command `benchtool analyze` of bench/benchtool, in Go"},
	"bench/cachetest.py": {2962, "8533768aee01a354c691b2c13b67a2a697ef13dad751f235ee0197a12a396bdd", "CARRY", "0.0", "0", howPorted,
		"carried with changes (1 line: the reminder it appends is this gnosh's, in this gnosh's tag, where it was the earlier one's); since 12 December 2026 the command `benchtool cachetest` of bench/benchtool, in Go"},
	"bench/compare.py": {3282, "cdb47a1d5a5fecc768a7be140bafdfb62f2927a162f92204ccc0f93327bacf22", "CARRY", "2.7", "0", howPorted,
		"carried with changes (runs that a cap stopped are counted apart from runs that failed); since 12 December 2026 the command `benchtool compare` of bench/benchtool, in Go"},
	"bench/matrix.sh": {1129, "5f9bca7dce23aef69ee1b616c7a1a65a4111dff80502bcf4a9488d3f757b47a9", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/memerrors.py": {2680, "271d7b56b88838df33ed24b1f02e6a48e9475f14e62710e926c8e299befa645c", "CARRY", "0.0", "0", howPorted,
		"carried with changes (" + sessionFiles + "); since 12 December 2026 the command `benchtool memerrors` of bench/benchtool, in Go"},
	"bench/prefixdiff.py": {1526, "1e02bd9f1877b865965e9e3440ec7da3920cfb7e7bb5b62f9c7b63835da01a97", "CARRY", "0.0", "0", howPorted,
		"carried byte for byte; since 12 December 2026 the command `benchtool prefixdiff` of bench/benchtool, in Go"},
	"bench/proxy.py": {21803, "f37d66139c6198dd6f5953dde2c5e0e7e92e813000da320f49dc991f054deb37", "CARRY", "0.0", "0", howPorted,
		"carried with changes (how a summary request is told: by the first words of this gnosh's own, or by a pattern given from outside, where the staged file held words of the earlier gnosh's, crush's and Codex's prompts; and the comment that went with it. Nothing else); since 12 December 2026 the command `benchtool proxy` of bench/benchtool, in Go"},
	"bench/reads.py": {1449, "f31fc0ce573be9c96427c10863a173f333d5a531d4164d25ea87dddc0e22dbad", "CARRY", "0.0", "0", howPorted,
		"carried with changes (1 line: a summary request is told by the proxy's own mark alone, and no longer by two words of the earlier prompts as well); since 12 December 2026 the command `benchtool reads` of bench/benchtool, in Go"},
	"bench/rescore.py": {1485, "65732919f8813d229869972bf5ff01e2e0929d826faba76fda3a08ebd93d596c", "CARRY", "0.0", "0", howPorted,
		"carried with changes (the fields it copies are the ones analyze.py now gives, and what gnosh printed of each session is added); since 12 December 2026 the command `benchtool rescore` of bench/benchtool, in Go"},
	"bench/reviewab.py": {6526, "0c69311446d3ed6b281e3ad39de884e0ea3f5f2a04508e8f822934ba70d27ec8", "CARRY", "0.0", "0", howLeft,
		"it replayed the earlier gnosh's close reviews by rebuilding their request by hand from its session database; this gnosh words that request differently, and nothing in the scoring of the four tasks uses it"},
	"bench/rounds.py": {1006, "1c202ccd1bea0ef3afa1c6ed007929ede224e6f72cee285d3b29ff3fb9b33d46", "CARRY", "0.0", "0", howPorted,
		"carried byte for byte; since 12 December 2026 the command `benchtool rounds` of bench/benchtool, in Go"},
	"bench/run.sh": {11927, "766ff2f8eb534b70a838d2e650e706436828db536fdd903c8089848e00c32467", "CARRY", "0.0", "0", howChanged,
		"the gnosh branch drives this gnosh: its command line, its config, its home; the switches a run can be given; what the server says of its window; the row's new fields. crush's and Codex's branches stand but for the cap; and it builds the bench's Go program, benchtool, and runs it where it ran the bench's Python scripts"},
	"bench/streams.py": {1365, "4e2d00502cdacd62981c43d4a84dc80856d8c7c2b1c79002545e678c28587692", "CARRY", "0.0", "0", howPorted,
		"carried byte for byte; since 12 December 2026 the command `benchtool streams` of bench/benchtool, in Go"},
	"bench/table.py": {3060, "2e47280b1681b57d5957f70330234d0745d06933b774974f11bee56b4088aaf2", "CARRY", "2.9", "0", howPorted,
		"carried with changes (every harness in the rows gets a line, gnosh's ways of running first, where three names were listed; runs that a cap stopped are counted and listed apart); since 12 December 2026 the command `benchtool table` of bench/benchtool, in Go"},
	"bench/tasks/README.md":            {1955, "0a45b21385f2b487c501e64e6686b16ac4d15462aec61bd4d462f8527f6b1e8d", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/algos/check.sh":       {1137, "ba46db79b6d30503838ac622a86dd432081c9445b099f6b4cf0e73346162fb15", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/algos/make.sh":        {26646, "b2ae63e5a12b7114b17999f65d0e2d22e9b907577afffb935dc02d36c1702cc0", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/algos/prompt.txt":     {349, "9e94adaaf17442b92c90e93de56c6a2a8a96dafa25507c801c2b22cf62238cee", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/bugs/check.sh":        {1350, "c7427b27e3af5195b781ecfa54f0221f212790c453e757b6808502c1d7d7fc18", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/bugs/make.sh":         {12580, "b9a2d1445517ae695afdbb9566aad32c6cbc127efde623720b4aa3033132e8aa", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/bugs/prompt.txt":      {158, "feb98a09f7a2e2d13cc9e390a6f736214cc6e327bbca0c8f3c395ecedd972ae7", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/continue/check.sh":    {3962, "b0de861a8a913518d60a9706c9759cc592d6a1ef317e56db38943261c3bf560d", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/continue/make.sh":     {5516, "47d65f47c8029b5817085e186584d5854d6d01338cda1dd1359c28a1cfd4f093", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/continue/prompt.txt":  {1298, "2159d6e1ec5fcc5341cb1689e9e6db33053f34958e4f524b76c5db7faa8993d0", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/continue/prompt2.txt": {42, "a033a2186168c7059bb9f2e3ed7f5f650a1e4f38396434429427a1e2dce37942", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/rename/check.sh":      {1968, "505f6710e9f4b3df27ee231c73dd0cd4fb8bdfa2bc17c3a5061da461f3276bc8", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/rename/make.sh":       {9877, "9c7b95202853a4b881af7ecf6f4315fe8d7decf1e5b26ac949ea3f99eb31d354", "CARRY", "1.4", "0", howCarried, "nothing"},
	"bench/tasks/rename/prompt.txt":    {532, "30dc4b6d4e149b6250931905827ceeb2ef3951d4d4677f95638a5e5be60de646", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/tasks/selftest.sh":          {802, "8bb0a17377940391a3cf2dfcb905199f99b3c876d3e193dfe201a3401308dcc5", "CARRY", "0.0", "0", howCarried, "nothing"},
	"bench/waitplan.py": {2100, "18c1b727544b009785ebae7e3a6f72332c3bab207b0e232cfd21a3a8710fdcf7", "CARRY", "0.0", "0", howPorted,
		"carried with changes (" + sessionFiles + "); since 12 December 2026 the command `benchtool waitplan` of bench/benchtool, in Go"},
}

// benchFresh are files of bench written for this repository. CARRIED.md
// says why each exists.
var benchFresh = []string{
	"bench/dryrun.sh",
}

// benchFreshDirs are folders of bench whose every file was written for this
// repository, each ending in /. CARRIED.md names each, as it names a fresh
// file; a file in one is not listed on its own. bench/benchtool/ is the
// bench's own program, in Go: what the bench's three fresh Python files
// did, and the commands the twelve carried scripts became.
var benchFreshDirs = []string{
	"bench/benchtool/",
}
