# Authorship

gnosh is Jae Kwon's. The idea (an agent whose context is a call stack, with
its plan kept in Gno), the name, the direction and the rulings are his. The
code and the documents in this repository were typed by Claude (Anthropic's
model, working as a set of agents) at his direction, from the prompts below.
This file keeps his words so that it stays clear what came from him and what
Claude chose on its own.

## Jae's prompts, in order

Night of 12 to 13 November 2026 (Pacific time):

> ok so how about we just implement a Go harness from scratch and remove crush entirely? one liner

Set: gnosh is rewritten from an empty repository, with no Crush code.

> i don't know about weeks. use subagents and do it now. remember that the main thing besides gnovm integration (and mem.* etc) is that i tried to make crush more claude code like. so, what's the plan? where do we start? I want it in Go.

Set: the build runs as parallel agents, starting at once; the language is Go;
the three things that matter are the GnoVM integration, `mem`, and being like
Claude Code.

13 November 2026, on the three things Claude had left for him:

> "own syntax". i don't know anything there, yaml? license: GNO Network GPL latest with strong attribution; -y yolo lol, sure, not sure what you mean by eyes on the screen.

Set: gnosh's config is its own (Claude chose JSON with comments and said
why); the licence; `-y` works as root.

Evening of 13 November 2026, when Claude put two more choices to him:

> use best judgement. use best judgement for the other thing too.

> try not to prompt me for anything, keep going and pushing, use best judgemenet.

Set: Claude decides what it would otherwise have asked, and says what it
chose. What it chose in this repository on that footing: the three rulings
on hosts and the three on the config build (`spec/DECISIONS.md` items 20 to
25), and starting the first measured bench pass on the home AI box that
night (`bench/README.md` had left when to measure to him).

14 November 2026, after he had tried the new interface:

> i dont like how the thinking just disappears after two lines... what about ctrl-o or whatever to expand at least? or whatever claude does. and i don't like the red '>'. make it one of the blue/green from gnosh.ai site. and i don't like that there's no spinner now... bring back the previous spinner with colors. and what about artifacts side tab? also pressing 'exit' doesn't exit anymore. and does '/' bring up all the commands?

Set: the prompt mark is the site's blue-green; there is a spinner with
colours again; the word `exit` leaves; how to see the thinking is said every
time; deliverables are to be shown. Claude's part: the spinner is a comet of
sparkle marks of gnosh's own and not the earlier program's animation, and in
an interface that has no side panel the deliverables become lines and a
command (`spec/gnosh/harness-ui.md`, UI-33).

The same evening, about a line the new gnosh printed at every start on the
home AI box:

> warning: mem due: "rotate the staging API key" (rotate-staging-api-key) (since 2026-11-06) what is this about

It was a todo left by a demonstration, and it was forgotten with `/mem
forget`. Claude's part, from what that showed: after an erasure gnosh no
longer tells the person to "run the same /mem redact again", which cannot be
done after a forget; the lines gnosh says for itself about mem, which are
kept in a session's file, lose an erased text like its other copies; and a
session is named to the person without the text that was erased.

Later that evening, in the new interface on the home AI box:

> remove the newline after prompt and before done etc, in general don't print empty lines

Set: the interface prints no empty line of its own, between the blocks of
the scrollback or around what is still being written and the prompt box.
Claude's part: the empty lines between the paragraphs of the model's own
answer stay, because they are the answer's.

15 November 2026, setting the work that went on while he was away:

> set a 1m loop and keep improving UX and featureset, make it claude code like. and everything else i said.

Set: gnosh is made more like Claude Code a pass at a time, each pass built
and tested on a server, pushed, and installed on the home AI boxes once the
clean-copy CI passes. Claude's part: which thing comes next, each time.

Later that day:

> i want a real side panel as an option i guess.

Set: `/panel` and the `sidePanel` option (`spec/DECISIONS.md` item 44).
Claude's part: the panel is a second way of drawing the session, on the
whole screen, and it never comes on by itself.

> make it public.

Set: this repository is public.

16 November 2026, on the home AI box (passed on by the session running
scenarios there):

> the modal doesn't seem to pop up when i type ssh ai and /model

Set: `/model` with nothing after it opens a picker, as Claude Code's and the
earlier gnosh's did (`spec/DECISIONS.md` item 50). Claude's part: the
thinking level is asked next, the cursor on the level the switch would take
anyway; and, by the same rule, `/config` and `/export` with nothing after them
open pickers too (item 51), and Ctrl+O became Claude Code's transcript view
(item 49), which his 14 November words had asked for.

16 November 2026, with a screenshot of the task list under the prompt, the
line in hand three times over:

> see clipboard, why is there repetition

Set: a line of the task list reads the frame the session stands in only
where it is that todo, and the others read their own words. Claude's part:
the cause was a session holding three todos of its plan at once, each pushed
from inside the one before; mem's receipts now say when a push stands on an
open todo and where a pop comes back to, and the session's settings files are
taken in while it runs (item 55), found in the same session's log.

16 November 2026, about gnosh.ai's speed claims, which were the earlier
gnosh's:

> do it all but 4. and then prompt me, and then work on making the speed claims true.

He then chose to rent an H200 for the measurement, as no H100 was to be had
that night.

Set: the claims measured again on this gnosh (`bench/README.md`, "Several
sessions on one plan"). Claude's part: three sessions on one plan were
slower than one, because nothing told a session that others worked it;
`mem.Show()` and `mem.Next()` now say how many other sessions work the plan,
and a person's session joins the plan's peers when its turn begins
(`8aca3c4`, `2f6e839`). With that, three sessions were 1.8× faster than
one; six sessions with a planner lost to one on llama.cpp and were 1.6×
faster than one on vLLM.

16 November 2026, on the home AI box (passed on by the session running
scenarios there):

> let gnosh my prompt be mmm... white, sure, and the reponse (not thinking) be sorta green, neo

Set: what he types is white and the model's answers are green, its thinking
as it was (`30d07c7`). Claude's part: the green is #4ADE80 on a terminal of
true colour and the bright green of the sixteen otherwise, and on a terminal
that says its background is light both take darker colours that read there.

16 November 2026, after a Claude Code session of his had gone past a "then
prompt me" in his order once its conversation was summarized:

> make a report on why you missed my command, the bug report on gnosh.ai, and also how gnosh is better; make a scenario and test that gnosh does better, or fix it until it is to match the website. i mean, use the ai box etc, but after what you're currently working on

Set: the scenario `stop-where-told` (a long order with "then prompt me"
before its last step), run on the AI box with mem and without, and the
summary's wording, which now keeps every stop the person set
(`cb3234a`). Claude's part: the same runs showed a summary calling 32 fixes
done of which 6 were made, so a summary now keeps what was done apart from
what was only found (`13d2c49`); and a todo whose start kept sliding out
while the model read its files again, so a slide now names the files its
rounds edited (`70a55ce`).

Asked of the earlier gnosh on 19 October 2026 (`spec/gnosh/harness-cli.md`,
CLI-12), and built in this one on 18 November 2026:

> how do i inspect or edit the context window for each prompt using crush?

Set: `gnosh prompt show`, `path` and `export` (`spec/DECISIONS.md` item 109).
Claude's part: what fills the window, tool by tool, stays `/context all`
rather than the spec's `gnosh prompt tools` and `context`, and a text printed
alone goes to standard output, with what it is on standard error, so that it
can be kept in a file.

18 November 2026, to another of Claude's sessions, days after he had
noticed that Claude Code's working line turns yellow and says "deep in
thought" when its model thinks for long:

> do something like the yellow -> deep in thought thing except keep it multi colored sparkly as crush/gnosh was, except this means start with more boring bland even colors first. in terms of direction of movement i think we do movement like dropping rightward, as if accelerating to the right, like gravity goes sideways, and when "deep in thought", more things drop faster with higher acceleration.

Set: the working mark says how long the model has been in one thought; it
starts in bland, even colours and becomes many-coloured and sparkling; its
marks drop to the right as if gravity ran sideways; in a deep thought more
of them drop, faster, under a stronger pull; and the words "deep in
thought" (`spec/DECISIONS.md` item 116). Claude's part: the figures (a
thought deepens from five seconds on and is deep at forty; one drop at a
time under a pull of 5 cells a second each second while calm, three at a
time under a pull of 30 when deep; colour comes before the rest), the tail
that stretches with a drop's speed, the glints, the grey the colours start
near, and that the fall is drawn and timed from his words and not from how
the other program's line or the earlier program's animation is made.

The same day, of the strip of marks that came of it:

> make it two part (it already is) where the first part is like claude, i think a single letter, and then the second part is the text that starts non-white and the whole text is animated. the thing that moves rightward is a different color of the text, but the text is always the same... and the transition to fasater/more rightward should be faster

Set: one changing mark before the words; the words themselves in a colour
that is not white; what moves to the right is colour passing over the
letters, which stay as they are; and the deep state comes sooner
(`spec/DECISIONS.md` item 138). Claude's part: reading "the transition
should be faster" as the build-up (three to fifteen seconds of a thought,
where it was five to forty), the grey the words stand in, the tail that
fades into the letters, the limit on a drop's speed, and that the mark's
shapes are gnosh's own.

18 November 2026, of the licence he had asked for on 13 November ("GNO
Network GPL latest with strong attribution"):

> make sure the new gnosh license is good, strong attribution too, given what i said i wanted when i asked you for it, aand that there are no conflicts with other licensses, and is independent of crush

Set: the licence was checked against his words and found as he asked
(version 6 is still the latest; its text is gno.land's word for word; the
Strong Attribution clause stands with his Designation), with nothing of the
other program's licence in it; the notes in both licence files now say why
none of the libraries gnosh is built with conflicts with it, and no longer
tell the other program's story. The interface now shows the credits both
licences ask for, and `/license` the legal notices (`spec/DECISIONS.md`
item 139). Claude's part: where the credits stand (the last line of the
session's header), the words of `/license`, and making it the licence's
"Appropriate Legal Notices" so that a work made from gnosh must show them
too.

19 November 2026, of the empty lines he had asked on 14 November to take
out ("in general don't print empty lines"):

> put the blank lines back into gnosh...

Set: the interface puts its empty lines back where they stood before 14
November: a blank line between the blocks of the scrollback (one-line tool
calls, notices and questions still stand under each other), a blank row
above and below what is still being written, and one before the change a
question shows.

21 November 2026, using gnosh over ssh on the Mac Studio, with a screenshot
of the working line, the prompt, five tasks under it and the status line:

> gnosh as i'm using it ssh studio... the txt field (and attached lines see clipboard do not stay on the bottom of the screen... and the todos should be above the prompt not below it... things like that. vs claude code

Set: the task list stands above the prompt box, under the line that says
what gnosh is doing, and the box with its status line is the last thing on
the screen, as in Claude Code. Once the live region has come down to the
bottom of the screen it stays there, and lines that move from it to the
scrollback are drawn once (`spec/DECISIONS.md` item 387). Claude's part:
finding the two causes, keeping the box down with blank rows above the
region rather than below it, following the cursor's row through the
renderer's own writes, and leaving the region where it is until it first
reaches the bottom, as Claude Code's classic screen does.

The same evening, with a screenshot of a mem.Ask call whose receipt
quoted the question again under the code that held it:

> see clipboard... there's redundancy

Set: the receipt under a Gno call no longer quotes what the call's code
already says; what mem decided stays (`spec/DECISIONS.md` item 388).
Claude's part: doing it on the screen only, matching the code's strings
as mem cuts and flattens them, and leaving the model's wording to him.

Later that evening, of an answer quoting jarvis behind the purple bar:

> see clipboard... the stuff to the right of the purple bar shouldn't be green.

Set: a quote's words are in the terminal's own colour, behind the purple bar
(`spec/DECISIONS.md` item 389). Claude's part: the terminal's own colour
rather than a grey, so that a long quote stays easy to read.

22 November 2026, after the box fix shipped and he logged in to the Mac
Studio again, inside tmux:

> it's still doing that thing here the text field is not fixed on bottom of screen.

Set: the box stands on the bottom rows from the first frame, whatever is
above it (`spec/DECISIONS.md` item 390).

26 November 2026, over ssh to the Mac Studio, of an answer he copied from the
screen with a blank row between "...flatter a bad" and "lemma, though, ...":

> ssh studio green text has newlines where it shouldn't

and "yes" to taking the blank row out.

Set: a paragraph's open row stands right under its rows already in the
scrollback, with no blank row between them, while the model finishes it or
writes a call after it (`spec/DECISIONS.md` item 391). Claude's part: the
blank rows that keep the box on the bottom rows go below the open row too, so
that a paragraph on a screen not yet full stays in one piece as well.

The same day, over ssh on the Mac Studio, after a long conversation there
had kept him waiting minutes for each answer:

> but /clear doesn't work when it's thinking on a previous prompt... i have to wait. i don't want to

Set: /clear typed while a turn runs stops the turn and opens the new
session as soon as the turn has stopped (`spec/DECISIONS.md` item 392).
Claude's part: stopping the turn first rather than clearing under it,
putting what he had queued back in the box, and letting a side question
that waits go, as /exit does.

Later that day, of the line saying "running cat > /tmp/bucket/main.go
<<'EOF' · 2m 05s · Esc stops":

> why is it stuck seemingly

It was not: the `cat` had ended at once, and the time went to the `go run
main.go | tail -15` after it, which the line did not name. Asked whether
the line should name what runs:

> do it

Set: while a command runs, the line names the programs its shell runs just
now, as in "running go run main.go, tail -15" (`spec/DECISIONS.md` item
394). Claude's part: finding them among the processes of the command's
session by the shell's own arguments, naming them with commas rather than
guessing at pipes, and waiting two seconds, then naming a program once it
has been seen twice.

Later still:

> allow gnosh to restart itself, like when i say 'restart yourself', or when it thinks it needs to, but keep a root PID so gnosh can still be killed externally

Set: a Restart tool the model calls, which starts gnosh again in the
session by exec, in place of itself, so that the process id stays
(`spec/DECISIONS.md` item 396). Claude's part: going on with the task by
itself afterwards, as a moved session does; refusing a second restart
until he has said something; never asking first, as EnterWorktree does
not; and the test at a real terminal that the id stays and that a SIGTERM
to it still ends gnosh.

Meanwhile, of the colours of the working line in a thought:

> when gnosh is thinking i see the multi colored spinner (whereas awhen running bash and waiting it is white), but the color scheme isn't what i want when multi colored... remember the old gnosh color scheme? I think it was green, yellow but mostly purple and something...

Set: a deep thought's drops are mostly purple, with the mint, a pink and
the gold between, the earlier gnosh's colours (`spec/DECISIONS.md` item
397). Claude's part: finding the earlier palette in its notes (Crush's
purple and hot pink, with green and gold hints), four purples in seven,
and a second purple that stays purple in 256 colours.

That evening, of the line naming a script sent over ssh, which had pushed
the time off the screen:

> is it stuck now?

Set: a command's words are cut to leave the time room, and a script given
as one argument is named by its first line (`spec/DECISIONS.md` item
398). Claude's part: seeing that the line had lost its time, and cutting
only the tool calls' own words, which can be any length, not gnosh's own.

Later that night, of the work itself:

> when a task/prompt/todo takes too long, every minute there should be a little frame that pops up, "is this time efficient?" (better wording needed); and this system should extrapolate to emergencies too, so by default 1 minute, but some things will require every 10 seconds... can it handle even every second? etc. the idea is, should look briefly to see if it's the time efficient way to do something. of course you can't dwell on that either so i guess it should be its own lane? and when running bash scripts or whatever i guess, if it doesn't complete in 3 seconds is it worth thinking "is this working?" kinda thing.

Set: the pace check (`spec/DECISIONS.md` item 400): a look beside the
work, a minute into a turn and then whenever the last look says, from a
second to ten minutes; a command silent for three seconds is looked at at
once; "on pace" shows for a moment, a faster way or work found stuck is
shown and told to the model, and a stuck command goes to the background.
Claude's part: the wording ("pace", "on pace", "faster", "stuck"); each
look setting the time of the next, which is how the check rises to an
emergency; the side requests' own slot on the model server
(sideExtraBody), without which no look is taken, so that the conversation
keeps its place in the server's cache.

On 7 December 2026, of the Mac Studio's gnosh, which had worked for five
days on a site of his that kept coming up empty:

> ssh studio keeps failing to fix the problem where [the site] doesn't show anything. what is wrong with gnosh? fix it and studio

(The site's address is left out of this record; the rest is as he typed
it.) And, an hour later, when Claude had mended the site's code and written
rules for it into the Studio's GNOSH.md, and the session there, which had
never been given them, broke the first of them twenty minutes on:

> focus on fixing gnosh

Set: a session is told when its instruction files change, while it runs
and when it is taken up again (`spec/DECISIONS.md` item 406), and a loop
that waits on its own name is refused (item 407). Claude's part: finding
both in what the session left on the server it worked on, since no Claude
session reads the Studio (the rules it had not been given, and a wait
that had looped for an hour and a half on `pgrep -f` finding itself);
that a file which only grew is told by what was added; that the files
given along the way stay given; and the wording.

The same day, of work he asks for while the Studio's session is at other
work:

> when i ask studio to do something while it is already doing something, even though it is unrelated it becomes filed as a todo of the last thing. instead it should make a new top level (or appropriate) todo, and keep a linked list marker on where to resume after the new todo is done.

Set: other work asked for inside a todo is a todo at the top, entered from
where the session stands, and mem keeps the todo it was asked in as where
the session goes on (`spec/DECISIONS.md` item 408). Claude's part: finding
that the frame line itself asked for the filing he saw; keeping the frame
(pushed inside the todo, popped back into it) and changing only where the
todo is filed; `Resume` as the marker, with its words in the outline and
the receipts; the "you are back in" line for a todo at the top, which had
none; fitting the line into its 110 tokens; and leaving to the model the
judgment of what is other work.

The same day, with the task list of the Studio's session pasted in the
middle of it (two open lines, the line in hand five todos deep in the
first thing that session had been asked, "and 21 tasks done"; the list
names work of his that is not public, and is left out here):

> i asked ssh studio to improve itself while it was doing something else and yet i don't see it in the list: […] //////// coordinate with it but override it if necessary, fix gnosh

Set: the task list shows every todo the session has open, wherever it
filed it, and the way back (`spec/DECISIONS.md` item 409). Claude's part:
finding that the list was the last task a call changed and nothing else,
so that a todo filed anywhere else was in none of its lines, and that
item 408's own filing at the top replaced the list with one line; what
the list holds now and in what order; the words "under it:" and "then
back to"; reading the list from mem again when a session is opened, so
that the change shows at the restart; and what is left out. Coordinating
with the Studio's session went through what both can reach, since no
Claude session reads the Studio: GitHub's main, fetched before the change
(nothing of that session's was there), and a note for it in its own
instruction file, which Jae installs with the build.

The same day, with that build installed and a session's /restart refused
because a command of its own ran in the background (he pasted the error):

> it should be easier to restart. i'd rather not have to do it manually on every one, nor to kill tasks

Set: a restart that cannot happen yet waits and happens by itself, and a
session goes over to a newer gnosh by itself (`spec/DECISIONS.md` item
410). Claude's part: keeping the restart instead of refusing it; the
session's own wish when its program file is replaced, looked for at each
turn's end and every five seconds; leaving the moment to the interface
(nothing typed, no question open, no key for three seconds) with the
session's last word; trying the newer program before going over to it;
holding back for a /loop; the words; and saying what is left: a command
in the background does not yet outlive a restart, so a restart waits for
it.

The same words, their second half ("nor to kill tasks"), the same day.
Claude had offered to make a command in the background outlive a restart
and asked him for a "go"; he said nothing to that, and ran the scripts he
had been given. Claude went on without the word: the half of his sentence
that a waiting restart does not meet is the command that runs for hours.

Set: a command in the background runs on through a restart
(`spec/DECISIONS.md` item 411). Claude's part, all of it: handing the
output pipe and the shell to the gnosh that starts in place of the
process, rather than waiting for the command or running it under a keeper
of its own; what goes with it (what ended, the news not yet told, what
finished commands left running) and what does not (a Monitor, the
sandbox, a sub-agent); the file that is the handover; asking the program
file first, by having it do a handover there and then
(`gnosh --handover-check=1`), so that an older gnosh, or a system on which
it does not work, is restarted into as before; staying with the commands,
and keeping their output, when a restart fails; leaving the Restart
tool's description alone, so that the model's cache stays; and the words.

The same day, with that build installed, of the frame the Studio's session
stood in, as the list above its prompt named it (he pasted the name: five
todos one under another, the first three of them three things he had asked
for one after the other; they name work of his that is not public, and are
left out here):

> "[…]"... the frames are nested unnecessarily it should be flatter, not all stringed together. fix studio and gnosh

Set: a todo filed under one it is no part of is moved to the top, with the
todos under it, and the names it had still reach it (`spec/DECISIONS.md`
item 412). Claude's part: finding that item 408 mended the filing from
then on and left what was filed before, with no way in mem to take a todo
out from under another; a move as an Op of its own rather than a journal
written again, with the undo that follows from that; keeping the names the
todos had, since the model's context holds them; having the session's
stack follow through a frame entry of its own, and through mem's answer
when somebody else moved the todo; the way back kept as after item 408;
`Top` as the call's name and `/mem top` as the person's; forgetting a moved
todo under every name it had; and leaving to the model and to him the
judgment of which todo is no part of the one above it. For the Studio
itself, which no Claude session reads, the two lines to type there, and the
note its session is told of.

The same day, with that build installed (the work he names is not public,
and its name is left out here):

> Why don't i see todo frame stack/tree for the […] work on ssh studio

Set: the list above the prompt draws the session's stack as a tree, and
mem's outline starts with the work the session is in (`spec/DECISIONS.md`
item 413). He asked why, and named no cure. Claude could not see his
screen, and found two things in the code that hide a session's work, either
of which fits his words: the list had one level, so a session three todos
deep showed one row for all of it; and the outline, cut at about 3,000
bytes in the order made, left out the newest todo at the top, which a todo
just moved there is. Claude's part, all of it: mending both rather than
asking him which he meant; a line for every frame of the stack, each two
columns right of the one it was entered from, with the todos of each beside
it; the task's own line at the head of its list, which every list now has;
lines in the todos' own words, with the frame's name left to the status
line; which rows stay when the list is longer than its eight; the outline's
order and the count in its cut; and leaving the model's reminder and every
prompt text as they were.

The next day, 8 December 2026, of the same session on the Studio:

> See recent prompts. first, it was just waiting on something and not using time wisely. i thought gnosh had a thing where after some time it reassessed whether it was using resources efficiently. it was one of the design changes many weeks ago. do it. also, it was doing development locally. it should never do that. figure out why it failed, and fix it so it doesn't do that. also, i asked it a question or something and instead of waiting for me to prompt again it started doing work. it shouldn't do that as much. fix all of these things and whatever you think should be fixed.

Set: a session that waits is asked again what else is worth doing, the
person's prompt leaves the next word to them, and the hidden prompt of a
session's own work no longer keeps the work on the machine
(`spec/DECISIONS.md` item 414). Claude could not see the prompts he points
at: no Claude session reads the Studio, and the look he was handed a
script for had not come back when this was built. So all of it is from
gnosh's code and its history, and Claude's part is the finding and the cure
of each. The finding he could not have made from his chair: what he had
asked that session for on 3 and 6 December ("there should be a timeout (it
should be like 5 minutes btw not 1), but once you are in auto mode, you
should keep going", "should wait at least 3 minutes ... before doing
anything") the session had written into gnosh and pushed, and no build
with it was ever installed where the session runs, since the builds Claude
installed there on 7 December came from the line that machine had run
before. Those two commits are his words in that session's hands; Claude
took them into that line and built on them. Claude's own: that the look he
remembers is taken inside a turn only, and that what asks an idle session,
its own work while he is away, was told of a time away once and never
again after a rest; asking again, and at once after a turn of its own; the
rest that doubles, and the news that ends it; "waiting is not work" in the
hidden prompt, and the pace check sending a silent command to the
background for a faster way as it did for a stuck one; that the hidden
prompt's "Do only what stays on this machine" is a reason, found in the
code and not proven on the Studio, for a session to build where it runs,
and its new words; five minutes after a turn of his own prompt, counted
from the turn's end and not from his last key, by the clock and not by
what he asked; the sentence for a prompt that only asks something, on a
prompt that starts a turn and not on one that joins a turn at work;
leaving that session's rule that outgoing sends always ask out of the line
its machine runs until he says; and saying what is not done: gnosh still
refuses no build on the machine it runs on.

The same hour, to another session, of gnosh on another machine of his:

> ssh ai seems stuck

Set: the slot that reads a request's prompt is still that request's between
two chunks (`spec/DECISIONS.md` item 415). He asked for no change: he said
what he saw. That session found that nothing was stuck, that the line under
the working mark had named another request in one look of five while the
server read his own prompt, and why, from the server's slots and its log;
it sent the finding here as a report. Claude's part: taking it as one of
the things to fix under his words of that hour ("and whatever you think
should be fixed"), and the cure, a watcher that keeps the slot it took for
the request's own from look to look.

Under the same words of 8 December, once he had run the read-only look
Claude had written for him and handed over what it saved (he typed no new
prompt; he ran two scripts):

Set: a foreground command that sleeps is refused in a session, and a
machine can be set to build nothing (`spec/DECISIONS.md` item 417). His
part: the three complaints, "figure out why it failed", and fetching the
session's record himself, since no Claude session reads the Studio.
Claude's part: the reading of the record and its counts (18.1 of 22 hours
in foreground sleeps, 81 commands that built or ran Go code there, a pace
check that looked over five hundred times and for thirteen hours found
nothing to say); the finding that the sleep refusal existed and was never
switched on; switching it on, at one minute, and making it count a
command's sleeps wherever they stand; the noLocalBuilds option, its list of
programs, that it reads inside sh -c and lets ssh pass, and that it is an
option and not a deny rule; the away prompt's "spending their standing
instructions do not provide for"; and what is left as it is, a loop that
waits in the foreground. The words in his instruction file on that machine
that told the session to wait in the foreground and listed Go as a tool are
his machine's and not this repository's; Claude wrote their correction into
the installer he runs.

Half an hour after "ssh ai seems stuck", to the session he had said it to:

> can you make gnosh auto update with confirmation, showing some details? whenever there is a new release. and i want to tell ssh studio/ai/ai2 or claude when new releases happen. whatever we have now, is the first release, version 1. i want all my ssh ai/ai2/studio to be the latest, and going forward, it should look for releases on github and prompt when new releases happen. for non-release changes, should still go to github.

Set: gnosh has releases, numbered from 1; a gnosh looks for the next one on
GitHub, shows what it is and asks before it installs it; he says when a
release is made, to any of his agents; and a change that is no release is
pushed as before (`spec/DECISIONS.md` item 416). His: that there are
releases at all, their numbering from 1 with the gnosh of that day as the
first, the confirmation and the details, GitHub as the place, that he names
the moment, and that the machines he named run the newest. Claude's own:
that the question waits until he is at the session (a turn of his own
prompt has just ended) and closes by itself, so that a session working
while he is away is never held up; the one line when a release is found;
asking the address once in a quarter of an hour for all the sessions of a
machine; "skip";
`gnosh update` with `--check` and `--yes`, and `/update` keeping what it
meant before; the `autoUpdates` switch; that pushing a tag is what makes a
release and that GitHub builds it, with no action of anybody else's, so that
any agent he tells can make one with what it already has; that a build is
the same bytes wherever it is made, and the toolchain named for it; that
nothing is signed, and saying so; that the fetched program is tried before
it takes the place of one that works, and the old one kept; the release's
number in `--version` behind the name, with the time and the commit left
where the install scripts read them; and that release 1 is the gnosh of
that day with this change in it, since a release that cannot find the next
one would be the last a machine got by itself.
An hour later, to a third session on his laptop, of his machines at home:

> give ssh studio access to ssh ai and ai2. but we need a general way of
> sending it messages or giving it info without polluting the prompts...

Set: a session is told when the list of its skills is not as its
conversation holds it (`spec/DECISIONS.md` item 418). The first sentence
was work on his machines, and none of it is in this repository. The second
named a need and no design. Claude's part: reading "the prompts" as the
instruction file every session on that machine is given whole, which had
grown fourfold in seventeen days by notes written into it for one kind of
work each; taking gnosh's skills for the way, and no new kind of note or
mailbox beside them (a line in the list, the text when the work calls for
it, and a bound on the list that gnosh already keeps), since his rule is to
cut parallel mechanisms and not to add them; finding what was missing for
it, that a session which never summarizes was never told of a skill added
after its first prompt; and the cure: the conversation as the model holds
it for the measure and not a note of what was told, the four moments at
which it is read, the tool's description left alone, and the line for the
person of a session that began without the tool. As before, Claude could
not see the session his words are about: no Claude session reads that
machine.

Three hours later, of the same session on the Studio, in two prompts:

> i asked ssh studio are you working, and it seems to take forever to respond. why is that?

> see my last prompt. how can we prvent that kind of idle in the future

Set: a message the person sends is not left waiting behind a command, and
a long reading says how long it has left (`spec/DECISIONS.md` item 419).
His part: what he saw, and that it must not happen again; and the wish of
26 November that the session's own work not cost him its answers. Claude
could not see what held that message up, and said so. Its part: the two
causes found in the code (a message goes in between two rounds, behind
whatever command runs; a model server reads a long conversation anew for
minutes), and a cure for each: the command sent to the background after
three seconds, with what is left where it is, and the time left on the
line under the working mark. It also told him the one thing that would
shorten the reading itself, a smaller conversation, and left that setting
to him.

The same night, when the session that built the releases put three things
to him before it cut the first one. That a rule written into main on 2
December by the session on his Studio, which no machine of his had ever run,
would be switched on everywhere by a release built from main: "should a -y
chat stop and ask you "OK?" each time before it runs ssh, rsync, git push or
a POST to a server?" (To the same thing in longer words he had answered
"what?".) Who builds the programs of a release. And whether his two boxes
at home get a key to push to gnosh's repository with. He chose, of the
answers offered:

> No, like today

> GitHub, from the tag

> No: Studio and Claude only

Set: the rule that outgoing sends always ask is taken out of main before
release 1 (`spec/DECISIONS.md` item 420); GitHub builds a release from its
tag, as item 416 had it; and a release is made by telling the session on
his Studio or a Claude session, while the two boxes only receive one. His:
the three choices. Claude's own: seeing that a release built from main
would have switched on a rule his machines never ran, and asking before
cutting it; asking again in plainer words when the first question was not
one he could answer; undoing the two commits whole rather than adding a
switch for them; and leaving the rule's code in the history rather than on
a branch.

Within the hour of the first release, of its numbering, in two prompts:

> shouldn't it be like... minor version numbers?

> yeah use semver

Set: releases are numbered as semantic versioning numbers them, 1.1.0 after
1.0.0 (`spec/DECISIONS.md` item 423). His: that whole numbers were the wrong
numbers, and semver. Claude's own: that the first release stays as it was
tagged and is 1.0.0; that a release with nothing said is the next minor one,
and "patch" and "major" are said; the count kept in `release.json` and the
second name for the second release, so that the gnosh of the first release,
which runs on his three machines, finds its way over by its own asking; and
the file of another name for what a machine heard of the releases.

That evening, to the session that had built item 418, of a line a session
on one of his machines had shown him (the skill's name, which is his own
work's, is left out here):

> what does this mean? confusing... note: The skills are not as the model
> was told of them (new: [a skill's name]): it is told before its next
> reply.

and a minute later:

> also why is it a skill

Set: the line a person reads when a session is told of its skills says
what happened, in plain words (`spec/DECISIONS.md` item 422). His: that
the line could not be read, which nobody who wrote it could have seen. The
second message asked for a reason and got one in words (a skill is the one
thing gnosh has that stays out of the prompt until the work calls for it,
and a second thing of that kind under another name would be a parallel
mechanism); what it set in the code is the line's last sentence, which
names `/skills`. Claude's part: the new words, "new to this session" for a
line that has to be true of an old skill too, and no longer telling the
person a line the model is only told again.

The next day, 9 December 2026, with the screen of a session on one of his
machines, which had waited four minutes to begin its answer to four words:

> it takes a long while to answer a simple question. what is wrong with gnosh

Set: a session that sits idle reads its conversation to its model server
when the server has lost it, and the waiting line says when a server reads
a whole conversation (`spec/DECISIONS.md` item 424). His: the complaint,
and that it is gnosh that is to be looked at. Claude's own: the finding
that nothing was wrong with the question (the machine's nightly update had
restarted the model server thirteen hours before, and the first prompt
after it paid for the whole conversation to be read anew), from the
server's log beside his screen; that gnosh's own faults in it were sitting
idle those hours and a line that did not say why; the line's new words;
the reading by itself, as the session's next request with one word asked
for; that it gives way to his prompt and to anybody else's request, and
waits for the server to let go before his prompt goes out; that it takes
only a free slot, and asks nothing of a server that would have to load the
model; how a session knows its own slot from another conversation's of the
same length; that the server's own count of what it read decides what is
said; the hour's rest, and the rule for a server whose counts cannot be
gone by; that a session opened again reads too; the one line it says; and
the switch.

The next day, 10 December 2026, after a list of his running sessions had
shown both under his machine's name:

> the gnosh session name should be nameable with rename, and should appear in the title for the terminal tab like claude code does.

Set: a session that is taken up again says its name at once, so its
terminal's title comes back (`spec/DECISIONS.md` item 425). His part: what
it should do, and Claude Code as the measure. Both things he asked for
existed; Claude's part was finding why he did not see them, by running the
release inside tmux on another machine: the title is lost at every start
of a session that already has its name. And the cure, one place at the
start. The other half, that tmux passes a pane's title on to the tab only
when set to, is a setting of his machines and went to him as a script.

On 10 December 2026, asked whether the keeping of a conversation on a
model server's disk should be built into gnosh, and whether a small
llama.cpp server might be run on a test machine to try it, he said:

> yes

Set first, from what that server showed of item 424: a reading that was
stopped is waited for quietly, and for as long as the server is at it
(`spec/DECISIONS.md` item 426). His: the leave to run the server. Claude's
own: trying on it what item 424 had taken for granted, what the trials
showed (a server that is asked for its slots several times a second does
not come to see that an asker has gone; a prompt sent before the slot is
idle is read from its first token), and the wait as it now is.

The day before, 9 December 2026, told that a session now reads its
conversation to a model server that was started again:

> can't restarts not require rereading everything? and by reread you mean, with todo answer/results if relevant, distilled, functional ai style right?

Set, on the "yes" above: a session keeps its conversation on its model
server's disk, and a server that was started again loads it
(`spec/DECISIONS.md` item 427). His: that a restart should not cost a
reading of everything, and the word to build it. Claude's own: that
llama.cpp can write a slot to its disk and load it, and how; that gnosh
does it and not the machine's own starting and stopping, so that a server
stopped unawares is covered too; when the file is written and when it is
loaded; the five minutes and the 2,000 tokens; that a server with several
models is never made to load one; the lines said; and the switch.

Set the same day without a new word of his, from those trials and from
another session's pointing at the turn that is stopped when he types while
the session works on its own: the request that follows a stopped one names
the slot the stopped one was in (`spec/DECISIONS.md` item 428). Claude's
own: all of it.

On 11 December 2026, of his chat on a machine at home:

> ssh ai2... when i type 'up' it doesn't show my last prompt, it shows something else.

and, of Claude Code's Up, on 29 November 2026:

> when i press up on a session, it shows me lines from other sessions. can you fix it?

> why would claude do that tho? can you patch it?

Set: Up walks the session's own prompts only, and a search of the history
(Ctrl+R) finds them first and the folder's other sessions' after them
(`spec/DECISIONS.md` item 429). His: that Up stays in its session. Claude's
own: the cause first given for his chat (a session taken up again, as a
/restart takes it, while another session of its folder had been written to
since), which a check of the machine that he ran ruled out: the chat was
alone in its folder; keeping the other sessions within reach of the search
rather than dropping them; that the search finds the session's own first,
those sent since included; and the tests.

Then the cause the code shows for a chat alone in its folder: a prompt a
scheduled task or a /loop sends is shown as a prompt, and went into Up's
history, so a timer's run after his last prompt came first on Up. Set: Up
and the search offer only what the person typed (`spec/DECISIONS.md` item
430). Asked whether to make release 1.1.0, so that his machines offer the
update, he had answered:

> yes

Claude's own: the rule (a prompt with a source is not the person's line);
keeping a /loop's line in the history as it was typed; holding the
release until this fix was in it, since the one he said yes to would not
have mended his Up; and the tests.

On 12 December 2026, of the same chat, after a /restart there had answered
"gnosh starts again in this session by itself once this has ended: bg42
(Inbox messages from other boxes (new only)). Nothing is stopped for it;
/tasks stop <id> ends a command sooner." (he pasted it):

> can't it restart immediately? ssh ai2

Set: a Monitor's command runs on through a restart, as a command in the
background does since item 411 (`spec/DECISIONS.md` item 431). His: that
the restart does not wait. Claude's own: carrying the Monitor over rather
than stopping it, after his "nor to kill tasks" of 7 December; keeping its
lines with its watcher from the moment a restart is set and handing them
to the gnosh that starts, so that none is lost or passed on twice; the
last lines of one that ends meanwhile going before the news of its end;
form 2 of the handover, with form 1 still taken over so that his machines'
releases hand over to it; the message for a command on another machine;
and the tests.

Asked whether to make release 1.2.0 with it, so that his machines offer it:

> sure.

Set: the release, and before it a fix of how releases are published
(`spec/DECISIONS.md` item 432). Claude's own: seeing that his machines,
still on the first release, would look for 1.2.0 under the name `v3`,
which only the second release had a name like; publishing every release
after the first under its place in the row; and the first line of the
changes that says which version "gnosh 3" is.

On 12 December 2026, on seeing a Python script that Claude had written to
read a chat's file on one of his machines:

> why are you using python. remove python from gnosh completely. i never want to use python remember that.

and, while it was being done:

> when ur done porting everything away from python (i don't want to see python again unless it's absolutely necessary), print out what happened. […]

Set: gnosh holds no Python (`spec/DECISIONS.md` item 433). Claude's own:
porting each tool to Go rather than dropping it; one program for the bench
with a command for each script; holding every port to the scripts' output
byte for byte, against the outputs the repository recorded and, where none
was, against one run of the old scripts on the development machine; the
HTML 4.01 entity sets as the entity table's source; the test binary as the
program the sandbox tests run; the dry run's shorter sleeps; keeping the
code that recognizes Python a model runs, and the attribution of what came
from Python projects; and the tests.

On 12 December 2026, of his chat on a machine at home:

> i told it to speed something up, it's not doing it.

Set: a question gnosh puts by itself gives way to his typing, and his
prompt goes out whole (`spec/DECISIONS.md` item 434). Claude's own:
reading the release question in the code as a way his words could have
come about, without knowing that it did; that only a question nobody
asked for gives way, while /update's and the model's keep the keys; that
a paste and a prompt brought back with Up give way as typing does; that
one that comes while his box holds words is put again at his next turn's
end rather than dropped; the release question without numbers, since a
digit there is typing; that its cursor keys stop at the ends, so an Up
meant for the history stays on "Not now"; the words "closed unanswered:
you were typing"; and the tests.

On 12 December 2026, of his chat on a machine at home:

> why did [his chat] not do what i asked it to do, until i just recently nudged it, and what is your fix?

Offered the fix that follows (every message he types filed in mem as an
ask of his and checked as each turn ends; an order answered with words
alone sends the agent back; the session's own work while he is away takes
his open asks first), he answered:

> yes

Set: every message the person types is an ask of theirs in mem, open until
a check finds it answered or done, and the session's own work takes the
open ones first (`spec/DECISIONS.md` item 435). His: that gnosh files every
message he types, with no model asked, and a scheduled task's or a /loop's
prompt is not his; the four outcomes of the check, one request for all the
asks a turn touched; at most two send-backs in a row for one ask, then a
line for him; his open asks first in the session's own work, with its rest
not doubling while one is open; the frame line's sentence about questions
going, its wish kept by the check; and his asks riding on every prompt he
types. Claude's own: filing through `Mem.Bind`, so that mem's layout stays
as it is, with the session's file keeping which todos are asks; the title
"asked: " and the words, so that the agent's own plan for the same words is
not refused; `mem.Next()` from the root passing over a message of his that
nothing is planned under, a change to mem's library and not its layout;
the words in full as a thought when a title cuts them, and a stand-in for a
message that looks as if it holds a secret; what "touched" takes in (filed
in the turn, changed by a call on mem in it, every open ask in the
session's own work, and an ask in progress when something run beside the
work has ended); that a prompt he typed which waits comes first, before the
check and any send-back; that a turn he stops leaves its asks to his next
word; the open asks on the mem line in a text of their own beside its
words; his open asks in the task list once the check has looked at them;
the lines he is told; the overnight guard, from the review of the first
cut (an ask that waits on him, or that the check found not done three
times since he last typed, is not pressed by the session's own work and
does not hold it to the base wait, and his next prompt presses it again);
the bench's dry run answering the check in its scripts; and the tests.

On 12 December 2026, of his chat on a machine at home, which he had asked
again and again to fix a page of a site of his:

> i've asked [it] multiple times to fix [the page] but it's still not fixed. debug. […]

and, once Claude had found what the chat did:

> how can we improve something about gnosh so this kind of stuff doesn't happen again? use subagents, find the best most elegant solution. i want "right" way.

Offered two rules as a first layer (every message he types filed in mem as
his ask, and a turn he did not start kept to the work that set it off),
and checks gnosh runs on the world itself as a second, he asked:

> wht do you mean build layer one? are you going to fix it

He was told that the first rule had come out that evening (item 435), and
that Claude would build the rest.

Set: a turn the person did not start is kept to the work whose turn set it
off (`spec/DECISIONS.md` item 436). Claude's own: the rule, from three
designs written apart by sub-agents and read against the chat's screen;
holding it in mem, where every move from one piece of work to another is
a call, rather than in what the model is told alone; what a turn's work
is (the todo the session stood in, and the messages the turn serves, not
those only due to be checked, with the plans begun for them); keeping it
by the trigger's id in the session's file, and the trigger's id on the
note or prompt that wakes the session; that the first prompt of a turn
decides, a typed one lifts the fence and another trigger's widens it; that
filing todos and thoughts stays allowed; that closing the last of the work
ends the turn, and a hint that points outside it becomes a stop; that a
trigger with no work kept leaves no todo to change; that a /loop's task and
the session's own work while he is away are not fenced; the wake line's
words; and the tests, his case among them.

Set by the same words: a todo may carry a probe of the world, which gnosh
runs itself (`spec/DECISIONS.md` item 437). Claude's own: the name, Probe,
since mem has a Check already, its self-test; keeping a probe as a thought
of its todo's, marked by "$ " before the command, so that mem's layout
stays as it is and every session sees it; running a probe as a skill's
command is run, only when the session's own Bash call would run without
asking, and never one that names a file to write; running it as it is
kept, after every kept call that may have closed its todo, as item 435's
check finds a message done, and after, as a guard, at turn ends, as the
session opens and every half hour, twice before a todo opens again;
telling him in a line when a done todo breaks, and pressing a message of
his again; the line in the system prompt and the 70 tokens it costs; and
the tests.

On 13 December 2026, of his chat at home, which he had seen idle while a
job it waited on ran:

> and [it]... it was idling again. why was it still just waiting on a job instead of doing useful thinking?

> well check the logs of [it], don't interpret its contents too much, but try to figure out what the best solution is, against all alternatives. and also, i just asked it a question, "do you remember what the original objective is" and it seems like it went about re-deriving it. the mem system should have been used so that it's the top most item in the frame tree... right? why can't it answer a simple question immediately? […]

Told from its log, by times and counts alone, that the pace check looked
every 30 to 60 seconds at 12 to 25 seconds a look, on the card the main
work uses too:

> that's ridiculous, there should be exponential backoff... but also, if it's going to take a long time like over 7 minutes, then there should first be a planning stage to optimize time given resources available. i don't think [it] is parallizing enough, it probably should have thought about cost/time analysis to minimize time spent. everything in general should be optimized for time, and money secondarily (e.g. if it costs too much to paralellize then at some point it isn't worth it, so consider that), and the expoonential (maybe should be sub-exponential though!) backoff watcher thing is the clock that optimizes the clock. make it elegant.

Set: the pace check's looks, and the session's rests while he is away,
come on one clock (`spec/DECISIONS.md` item 438); work that looks to take
more than seven minutes is planned for time first, his time before his
money (item 439); the todos under the one in hand are named with their
titles on every prompt (item 440). His: the backoff, slower than
exponential; seven minutes; a plan before long work; time first and money
second, with parallel work worth it only up to a point. Claude's own: the
clock's one rule, 2n+1 steps after n looks on pace, so the k-th look comes
k² steps in, and the same rule for a command's silence and for the rests
while he is away; that a look which finds trouble holds the clock, and one
that cannot be read moves it on; that the look guesses the time left and
no longer says when to look again; when a plan is due (the time so far and
the guess reach seven minutes) and when again (half again the time it was
planned in); the price of an hour as the option hourValue, 50 dollars when
nothing sets it, and the measure of a plan as hours of waiting plus dollars
over that price; the plan kept in mem as a todo that says when it will be
done, with the work meanwhile as todos under it; moving the command the
work waits on to the background with the note, so that the plan comes
first; what a wait leaves time for in the prompt of the session's own
turns; the frame line's words; and the tests.

On 13 December 2026, of his chat on a machine at home, and then with a
picture of it: twenty-one blank rows between the line "? Install gnosh
1.3.0? taken back unanswered: nobody answered in time" and the task list
above the prompt box:

> [it] ux is broken right now

Set: a question or the prompt box's menu taller than the rows below the
conversation lifts the conversation and puts it back when it goes, and
leaves no blank rows (`spec/DECISIONS.md` item 441). His: that it is
broken; the box on the bottom rows (22 November). Claude's own: the lift,
over floating the box up, the alternate screen, drawing the conversation
back after a scroll and capping the question; that the renderer keeps a
screen's worth of the rows it committed and lifts only when it knows every
row above the region; that what is committed during a lift is held and
shown above the region; that a resize ends a lift where it stands; that
the prompt box's menu counts as a question; and the tests.

On 13 December 2026, of his chat on a machine at home and of chats in
general:

> on [it] but generally, there's no way for me to figure out what the answer was for my last prompt when there's a lot of noise. claude code does this thing where you can see the last prompt on top, it's sticky as you scroll... that's good but i wish it was easier than that because you still need to scroll right to find it...

Set: Ctrl+Q opens the answers view at his last prompt, and the empty
prompt box names the key once something else has written under the answer
(`spec/DECISIONS.md` item 442). His: that the answer is lost in the noise;
that a prompt kept at the top as he scrolls is good but not enough; that
it should take less than scrolling. Claude's own: one key over a pinned
answer, a copy written again, a sticky prompt or a command; Ctrl+Q as the
key; the view as the transcript view's screen with less in it; what stays
out (the words between calls, thoughts, calls, output, what gnosh sent
with a prompt); each turn until his next prompt under it, with when and
why it began; a turn's last words as its answer, with one line for its
calls and its time; Ctrl+E for all the words, Ctrl+O for the whole
transcript at the same prompt and Ctrl+Q back; the turn ids the session
file already keeps as the way to tell turns apart, and what woke the model
where a file has none; the empty box's words; and the tests.

On 13 December 2026, after asking whether his machines improve
themselves and push to GitHub, and learning that a self-fixer offered
for one of them had been designed and never built:

> capped at 100 a day. is there space in [that machine] for it? on the third lane or something? and it should be configurable for gnosh but ai/ai2 uses models that can't do it right so... i dunno maybe you put a whitelist of models that can propose improvements as PRs, and you grant [that machine] ability to merge those PRs for improvement. make a sytem. and how often will it run? like once every four hours or so right?

Set: gnosh works on itself (`spec/DECISIONS.md` item 443). His: the cap of
100 dollars a day; every four hours; configurable in gnosh; an allowlist
of the models that may propose improvements, as pull requests; and his
machine's right to merge them. Claude's own: that it needs no lane of the
local model server, since it runs on the provider's API; a feature and a
subcommand of their own, `gnosh improve`, with /improve; a run as a
program of its own, started by a session he is in when one is due and he
has typed nothing for half an hour, one at a time on a machine; the
default allowlist of Claude Opus 5.5 and Fable 5.2, and that the model
that reviews is another than the one that wrote; the digest of the
sessions, which leaves out the output of tools that did not fail; the
model's file tools in a work tree and no shell, so that the machine's
keys stay with gnosh's own code; gnosh running the tests itself on a
declared host; the privacy check before anything is pushed, since the
repository is public; the paths a fix of this work may never touch, which
include this work itself; the review, the tests again on today's main and
the merge by squash at the reviewed head; the money counted from the
usage as it goes, at list prices, with a quarter of the day's for one
model's run; the line for him on his return, and `gnosh improve set` for
the options of a machine; and the tests. The GitHub client
(internal/improve/ghapi) was written by a sub-agent of Claude's from
Claude's specification.

Shown that first cut, the same day:

> wait, i want self improvement using the model, not anthropic. [that machine] using itself to improve itself. and it should use anthropic opus 5.5 max for review/audit. anthropic should NOT be seeing [that machine's] transcripts, only the PR changes to gnosh, and, the PR should NOT leak conversation topics/prompts. nice try, spy.

Set: item 443 as it stands. His: the machine's own model proposes; Claude
Opus 5.5 at max effort audits; the hosted model sees the pull request's
changes and never the machine's transcripts; and a pull request leaks no
conversation's topics or prompts. Claude's own: that a model with a list
price may not propose, whatever the allowlist says, and that the
allowlist is empty unless set; the proposer's side jobs and fallback
pinned to the same model, and minimal mode, so that no request of the run
goes elsewhere and no mem or hook of the machine's takes part; a lane of
its own of the model server (improveSlot); two hours for a run; the audit
in a gnosh sealed from the machine's (its own home, config and data
folders, its own key file, one provider and the model registered with its
effort levels, so that max is what is sent, and the work tree in the
system's temporary folder); the new option includeMachineNames, off for
the audit, after a request caught on its way showed the user and the
machine's name in it; the topic check (a word of four letters or more
that the sessions use and the repository never does), and the audit's
privacy criterion; that the proposer leaves this repository's records of
people's words alone; commits under gnosh's own name; the money counted
for the audits alone; and the tests.

On 14 December 2026, from his MacBook, of his chats on the machines at
home that he reaches with ssh from Apple's Terminal, after asking for a
picture on his clipboard to be sent to one of them:

> send image from clipboard to [that machine] via inbox. and then make a way for me to copy paste images to gnosh... or can it already do that via tmux?

Set: over ssh, Ctrl+V asks the machine his terminal is on for the picture
on its clipboard, and `gnosh ssh` there sends it back (`spec/DECISIONS.md`
item 444). His: that pictures should paste into gnosh from his own
machine. Claude's own: that it could not before, a paste through the
terminal, ssh and tmux carrying text only; the request as an OSC of
gnosh's own (46674) with a name from crypto/rand, wrapped for tmux's
passthrough, which gnosh turns on for its own pane and leaves on; the
answer as a second login with the session's own arguments, rather than a
socket forwarded back, a shared connection, typing the picture back or
kitty's clipboard protocol, so that his key, and its touch, is asked for
each picture and the far side can never take one unseen; the options that
login puts first, the flags it leaves out and the arguments with which no
picture goes; the fixed receiving command into ~/.gnosh/incoming, whole
or not at all; the login in a session of its own with nothing of it on
the screen, and desktop notices for what went wrong; one picture at a
time; the minute's wait away from the screen, its notice, Esc to stop it
as a side question is let go, and the checks of what came; the sweep of
what nobody waits for; and the tests, among them one through a real sshd
and one with the real program in tmux and gnosh ssh as its client.

On 13 December 2026, of the answers view (Ctrl+Q) in his chat on a
machine at home, an hour after it was released:

> i can't select.. and i should be able to scroll to that part of the thread... and i should also be able to copy paste from ctrl-q

> also ctrl-q should be in the helper text below... also look at clipboard... sometimes i get this massive newline whitespace...

Set: in tmux, Ctrl+Q scrolls the conversation itself back to the answer
in tmux's copy mode; the answers view leaves the mouse to the terminal
and copies an answer whole with c; the status line names Ctrl+Q
(`spec/DECISIONS.md` item 445). His: selecting, scrolling to that part of
the thread, copying from it, and Ctrl+Q in the line below. Claude's own:
that his machines run gnosh in tmux, whose history holds the thread as
drawn, so tmux's copy mode is the way to it; finding the prompt and the
answer by the rows as drawn, the first 24 characters of each; the prompt
at the top unless the answer would start below the top third; tmux's
status line note; the fall back to the answers view; the mouse left to
the terminal there, with the wheel as arrow keys (mode 1007); c for an
answer longer than the screen; "Ctrl+Q last answer" on the status line,
the first of its parts to go where the line is short of room; and the
tests, one of them on a real tmux server. The whitespace he saw waits on
a picture of it.

On 15 December 2026, of Ctrl+Q as released the day before (item 445),
in his chat on a machine at home:

> i dunno, ctrl-q in gnosh doesn't do what i intended it to do.

Asked what it had shown him and what he wanted of it, he answered the
first with "figure it out yourself" and the second with:

> search my sessions it's about replies to my prompts

Set: Ctrl+Q opens the answers view in tmux too, as it does everywhere
else; in tmux the view takes the mouse, so that the wheel scrolls it, and
a drag marks text in a selection of gnosh's own, which is on his
clipboard when he lets the button go; what gnosh copies goes to tmux
itself there; and the view's t leaves it for the thread, tmux's own
history scrolled back to that prompt (`spec/DECISIONS.md` item 446). His:
that Ctrl+Q is about the replies to his prompts, and, from 13 December,
selecting in it, copying from it and scrolling to that part of the
thread. Claude's own: what he had seen, found by running the release in
a tmux set up as his machines are (the thread scrolled back in tmux's
copy mode, his prompt off the screen, the noise right under the answer,
and the keys tmux's until q); that item 445 had read "scroll to that
part of the thread" as a thing to do in place of the view, where he had
asked it of the view; why the view could not have both the wheel and a
selection in tmux (tmux gives a program both or neither, and shows its
own history of a whole screen for a wheel the program does not take);
the selection of gnosh's own, as Claude Code's whole screen has one,
with a word for two presses and a line for three, and the view scrolled
on by a drag at its edge; copying through tmux's own buffer, after
finding that the view's c had copied nothing in a tmux as it ships; t
as the key; leaving the terminal its own selection outside tmux; and the
tests, one of them in a real tmux inside a second tmux that stands for
his terminal.

On 15 December 2026, with a picture of his chat on a machine at home:

> see clipboard. ssh studio said it was continuing work but i saw nothing in the UX.

and, while the cause was looked for:

> i had to make it continue

Set: a reply that tells him that work goes on, with nothing doing it, does
not end the turn: the model is sent back to that work, or to say that it
has stopped; and a session that sits idle says above the prompt box at
what time it goes on by itself (`spec/DECISIONS.md` item 447). His: that
what it says it is doing, it does, and that he sees it; and, from 26
November, that such a machine not sit idle for long and that it show in the
prompt. Claude's own: the two causes, read from the code; asking it of the
check each of his turns already ends with, in the same request; the list of
what runs beside the conversation, and the code's own look for the words in
the reply and for the job on the list; going on in the same turn rather
than by the session's own work; twice in a row with nothing done, and then
a line to him; that a question which is only answered still starts no
work, and that an order which is long work is not set aside while it goes
on; the idle line's words and its place, the time of day in it and not a
count, and the work begun at the time it names; the invented replies on
which the question to the check was tried, on two small hosted models; and
the tests.

On 15 December 2026, from his MacBook, with a chat on a machine at home on
his screen that asked to copy pictures to a public machine:

> ssh ai2... here is an example where i want to see images from the harness. but it needs to push to a url for me to see it. is there a better way? also, i don't think copy/paste images work, another session tried to make it work, i don't think it works.

Set: the pictures of a session open on the machine he sits at, as a turn of
his ends that delivered some and when he types `/show`; over ssh they go
through the terminal, and `gnosh ssh` on his side opens them
(`spec/DECISIONS.md` item 448). His: that he sees pictures from the harness,
and that no address is needed for it. Claude's own: the way (gnosh's own
sequence through the ssh he is in, with no login and no touch, since nothing
of his leaves his machine); Deliver as what hands a picture over, and the
line that tells a model so with the first picture it reads, in place of a
sentence in the system prompt; all of a turn's pictures together and in one
window, in front when he has just pressed a key and is not in the middle of
typing, and behind with a notice otherwise; that a turn he did not cause
sends nothing by itself;
`/show` and what it picks, also what the model only looked at; the limits,
the day they are kept, that a file is named and given its ending on his side,
and that it is told by its bytes; making large ones smaller; asking tmux
whether anybody has the pane on their screen; the option; and the tests, one
with the real program in a real tmux whose terminal is `gnosh ssh`, and one
through a real sshd. (Pasting pictures, item 444, had not worked for him
because `gnosh ssh` on his MacBook was from before it.)

On 15 December 2026, from his MacBook, of a chat on a machine at home:

> [...] i asked a simple question, how do rules work in terms of gnosh architecture, and it takes a while, too long to think. it should be able to tell me how it works faster.

Set: gnosh has a guide to itself, and a question about gnosh takes the page
that answers it along (`spec/DECISIONS.md` item 449). His: that gnosh can
tell him how it works, and soon. Claude's own: that the page goes with the
question and is not looked up; the thirteen pages, their words and their
length; which prompts count as such a question, told by their words alone;
that the page stands after his mem line, which it takes back for that one
question; the 512 tokens such a reply is thought about, only where that
costs the server nothing, and never when an order goes with it; `/btw`; and
the tests, one of which holds what the pages name against the program.

On 16 December 2026, from his MacBook, of a chat on a machine at home:

> I have repeatedly asked [...] to make the animations more realistic, but none of them are. don't look at the content of the prompts but I want you to figure out what is wrong with gnosh or is it the model?

Set: a message about how something looks or moves is not done until the
agent has looked at the result, and what moves is shown to it as moments
(`spec/DECISIONS.md` item 450). His: the question, gnosh or the model, and
that it be answered without reading his chat. Claude's own: the finding,
read from the code (the check of his messages took an edit as showing such a
message done, and Read showed a model the first frame of a GIF and nothing of
a video); that gnosh counts the pictures the agent was shown and does not ask
a model whether it looked; the check's rule and its words; what becomes of a
model that takes no pictures; the picture of moments, its nine frames, their
order and the times under them; that a video is refused with a command and
not decoded inside Read; and the tests, with the trial of the wording on
invented conversations.

The same day, with no order of his for it: an animation opens so that it
moves, and a still of one says that it is one (`spec/DECISIONS.md` item 451).
It follows from the two before it, that he sees the pictures of a session
(item 448) and that his chats make animations (item 450). Claude's own, all
of it: the finding, that the Mac's Preview shows a GIF's frames and plays
none; the page in the browser, what is on it and what it may load; that
`/show` sends an animation itself where the model was shown moments; the
words for one that is too large to go whole; and the tests.

On 17 December 2026, of Ctrl+Q as released the day before (item 446), in his
chats on a machine at home:

> i still can't copy paste or jump to location from ctrl-q in gnosh

Set: the answers view holds still while it is read and marked, also with the
session at work; shows what the model answered in passing; and goes, with
Enter or a click on the line over a prompt, to the very line in the thread
(`spec/DECISIONS.md` item 452). His: copying from it and going from it to the
place in the thread, asked for the third time. Claude's own: the finding, by
running the release as he uses it, on a session at work and at the speed of a
hand, which item 446 had not been (most drags copied nothing, the jump went to
the end of the thread, and an answer given in passing was not on the page);
that what the page shows stays on it and is added to at its end; the line the
page is at, underlined, and that a click sets it; Enter, and the click that
goes at once, with its words on the line; how a place is found among the rows
tmux keeps; and the tests, one of them with the real program in a real tmux
at a hand's speed.

On 17 December 2026, from his MacBook, after two looks of his own at a
machine at home (counts only, no word of a chat) had shown that the check of
his messages could not run in 185 of 192 turns there, and when told that the
machine was still on an older release:

> uh but [...] /update says 1.8.0

Set: gnosh's short checks fit a model that thinks whatever it is asked
(`spec/DECISIONS.md` item 453). His: the two looks, which he ran himself; the
question behind them, of 16 December, whether gnosh or the model was at
fault; and that the new release did not mend it, which was so. Claude's own:
the finding (his model has no switch that turns thinking off, gnosh asked it
for no other, and the checks' answers were cut off mid-thought); that gnosh
asks the model's server how its thinking is steered and does not go by the
model's name alone; the low effort and the budget for the thought of a short
check, the room for it, and the one wider try; that a question about the
conversation keeps the session's own level, so that nothing is read again;
and the tests.

On 17 December 2026, from his MacBook:

> I thought gnosh had a yolo mode in /permissions.

and, told that skipping permissions is reached with Shift+Tab, and only in a
session started with it within reach (`gnosh -y`):

> uh, i run '[...]'. make it possible from /permissions

Set: /permissions changes the permission mode, and BYPASS PERMISSIONS is in
its list in every session (`spec/DECISIONS.md` item 454). His: that the mode
be reached from /permissions, in the sessions his login starts without -y.
Claude's own: the row at the top of the picker and the list of modes; the
question before the mode where it is out of reach, with no where the cursor
starts; that the yes puts the mode within reach for the rest of the run, a
/clear and a restart included, and not for a gnosh started anew; that a
setting that forbids the mode still does; that there is no typed form of the
switch; and the tests, one of them with the real program in a real tmux, at
work on a turn and switched at a hand's pace.

On 17 December 2026, from his MacBook, of a chat on a machine at home:

> release it. and then check [a machine at home].... it was doing something but it didn't finish its task. what's wrong with gnosh? fix it. also, don't look too deep into what it's doing.

Set: a message the check finds in progress names what it waits on, a thing
that runs beside the conversation or the person's answer, and one that waits
on neither is not done, so the agent is sent back to it and told how to wait
(`spec/DECISIONS.md` item 455). His: that the task be finished, and that the
cause be found without reading what the chat was doing. Claude's own: reading
only the session's record of kinds, times, stop reasons and verdicts, and
the reply's words only for whether they promise more work; the finding (an
hour of work, a slide, a reply that said what it would do, his message left
"in progress" with nothing running, and on that machine nothing that comes
back to it); the field the check gives and gnosh holds against the list; the
send-back's new last sentences; and the tests, with the trial on invented
cases.

On 18 December 2026, from his MacBook, of the inbox one machine of his had
built for itself apart from gnosh, which only that machine had:

> why doesn't [a machine of his] have it? it should be part of gnosh. and of course it should be secure...

Set: every machine that runs gnosh has an inbox; another of his machines
leaves a short message there over ssh, and the sessions that run there are
told it before their next reply, as that machine's words, never his
(`spec/DECISIONS.md` item 456). His: that it be part of gnosh, on every
machine, and secure (and, of that machine's program six days before, that it
go in the gnosh repository and use no Python). Claude's own: ssh and a forced
command in the sender's key line instead of a port, with restrict; the name
taken from the line and never from the message; a key of its own for sending;
the limits (16 KiB, no control characters, 10 a minute and 60 an hour, 500
messages and 4 MiB); the folder's layout and the writes through no link; the
line gnosh says with each message and the block the message stands in; that a
message never starts a turn; that it counts as told once its note is stored,
and that every session that runs is told it once; keeping it apart from the
run inbox; one command whose words the feature reads; and the tests, one of
them through a real sshd.

On 18 December 2026, from his MacBook, of a line a Claude session had
written of him:

> "Jae wants the answer first and then the digging" how do you know this?

and, told that it is his standing rule for those sessions, kept since 19
September 2026:

> add that as a rule in gnosh or something

Set: a question that takes looking into is answered first, from what the
model already knows, and looked into after (`spec/DECISIONS.md` item 458).
His: the rule, and that gnosh have it. Claude's own: a line in the core,
rather than mem or a file of his, and its words and place; the guess marked
as one, with the calls that check it in the same reply; the guide's page on
speed left as it was; the budget of the whole system prompt raised by 76
tokens; and the tests.

On 18 December 2026, from his MacBook, the same evening:

> make all core prompts as short as reasonable; make sure it captures what it needs to say, examples when necessary, but nothing more. review with subagents playing devil's advocate, find the most elegant way; this is to reduce token reads without sacrificing effectiveness. explitives when reasonable. and this itself also as a rule.

Set: every text a model reads, and every tool's description, as short as it
can be and still do its job; the rule in doc.go and the budgets
(`spec/DECISIONS.md` item 459). His: the rule, its reason (fewer tokens read,
no loss of what the model does), the review by devil's advocates, the
expletives, and that the rule be one. Claude's own: the tools' descriptions
and the built-in sub-agents' prompts counted among the "core prompts", since
they are most of what every request carries; five drafters and three
reviewers, one for brevity and two for what was lost, and what was taken from
each; the wording; where each rule now lives (the background rule in the
results and the refusal, the rule for prompts the model writes in Agent's
prompt argument rather than in the core); the five expletives and where none
go; every budget lowered to its text and a new one for a run's first request;
the trial on a small hosted model, nineteen invented situations, the old
words against the new; and the tests.

Later on 18 December 2026, after the inbox had been set up by hand between
two machines of his, wrongly twice (one machine's output put inside the other
machine's command, and an older gnosh's model answering `gnosh inbox key`):

> yes and make sure it's secure and a solution for everybody. audit it. is ssh the safest way?

Set: `gnosh inbox pair`, one command that sets two machines up to message each
other, both ways, this machine and a host or two hosts from a third
(`spec/DECISIONS.md` item 457). His: that it be secure, and a solution for
everybody. Claude's own, from the brief of the session that coordinated the
work: keys on standard input alone, every key checked to be one inbox key,
the gate on the far gnosh's version (1.11.0), the fixed sh that finds gnosh
there, the person's own ssh with forwarding and shared connections off and
keys alone, stopping at the first failure and saying what was done. Claude's
own beyond the brief: the names made of the machine's own name and of the
host, with --as and --name; a known host key required; this machine's line
checked against its file before any machine is changed; one key for two
machines refused; the wording; and the tests, one of them through a real
sshd and the system's ssh.

Of the same words, "audit it": two audits of the inbox as merged ran in
sessions of their own, one of its transport and one of what it stores and
tells, and the fixes of what they found came to the same branch
(`spec/DECISIONS.md` item 460). His: that it be audited and secure, and,
standing, that his private material never reach a hosted model. The
auditors' (Claude, in those sessions, from the code and experiments on the
devbox): each finding, and the fix each proposed: exit 97 and the receipt,
ssh -G with -F none and the option set, the far side's words through
PlainText, take's checks before it reads and the per-sender share, drop,
clear and read, authorized_keys read as sshd reads it with --replace and a
bounded read, text.CleanInvisible, telling only with a typed prompt, the
size and room, ids that wait, seen only once read, names out of time, a
block name the sender cannot guess, local models alone, the Critical ask,
the key denied to Read, and the plain statement of what the key line
allows. Claude's own in building them: the forms (askNothing, sendSSH and
sshWay, Box.TakePlace and Admit, ReplaceLine, KeyLineFrom and --addresses,
prompt.InboxBlock, the waiting file in the session's folder, hostedIn with
the small model counted, the option inboxToHostedModels taken from the
person's own files alone, Feature.Secrets for every session, the start of
a long message shortened while its escapes are too long), the wording, and
the tests, with each guard taken out to see its test fail.

Of the same words again: the branch, fixed, was audited a second time by two
sessions of its own, and what they found was fixed on it too
(`spec/DECISIONS.md` item 461). His: that it be secure and a solution for
everybody, and that his private material never reach a hosted model. The
auditors' (Claude, in those sessions, from experiments on the devbox): each
finding and the fix each proposed: the host-key settings carried from ssh -G
and a refusal of what is not, the last hop as an ssh:// URI (and, on the
transport's final check, as -l, -p and the host, as OpenSSH does), the %
doubled, senders listing every line that is not plainly a login's or
gnosh's, pair reading the whole answer, the tree guards for recursive reads,
gnosh known by its file, the refusal under GNOSH=1 and AGENT=gnosh, the
marks' removal and authorized_keys as Critical, the whole inbox folder
denied and a named key refused, drop, clear and read asking, the found and
queued times, read's wording and the ids in the listing, the words withheld
in outgoing with a warning about summaries, the digest's notices and the
inbox's own notes on a restart, and saying plainly that skipping
permissions gives the model the account's rights. Claude's own in building
them: carrying the settings rather than refusing them; any word that names
a secret, after an = or a one-letter flag too; the tree guards compared by
key, which also mended them for folders with capitals; a read meeting a
rule only where its file is; the marks' removal asking on its own, and env
-i only on a line that names the inbox; the long message's copy in the
session's folder, dropped while the model is hosted; the forms, the
wording, and the tests, with each guard taken out to see its test fail.

Before the release, a final check of each side found what was still open,
and it was fixed on the branch too (`spec/DECISIONS.md` item 461). His:
the same rule, that his private material never reach a hosted model. The
auditors' (Claude, in those sessions): the IPv6 jump and its fix as OpenSSH
hands a last hop on; the listing without words for the shell tool; the
question, no first, before a conversation that was told messages goes on
with a hosted model, and the refusal of a run; the copies written as
blocks; links followed in a recursive read; and, on the last look, the
copies closed to a hosted model outright, or else the question's words
made exact. Claude's own: the simpler of the two listings, the yes kept
once a session, the fallback held to it as it is made, both the closing
and the exact words, a deny layer a feature names and the session holds
while its model is hosted, and the tests.

On 19 December 2026, of the inbox released in 1.11.0, which told a message
only with the person's next typed prompt:

> why next typed prompt? why not live, go-style concurrency within sme session?

Offered a separate lane that would only read:

> wait separte? the point of inbox is for the current session to get the message

and to the design that followed, "yes". Set: messages told live, before the
next request of the turn at work and in a turn of their own in an idle
session, and the inbox hold, which puts every change to the person until
they type, whatever the mode (`spec/DECISIONS.md` item 471). His: live
delivery into the current session. The design (the coordinating session's,
on his yes): safety from limiting what a message's words can make the
session do, not from holding them back; the hold from the message's
telling to the person's next typed prompt, one typed after it came; every
change asking in every mode, reads running; refusal where nobody can
answer; the lines and the status line; trusted machines, off by default;
and the tests asked for. Claude's own: the hold's name; telling every
message the way a turn at work is told it, the waking note carrying a line
only, so that the told-marking, the restart and the yes-gate read them as
before; item 436's fence by an inbox trigger mem keeps no work for; plan
mode with no allow rule counted and every folder a working one as what
"only reads" means (OnlyReads); the questions the person's alone, no hook
answering; the hold read again from the session's file at a start; the
trusted list in the inbox's own folder rather than a mark on the key line,
and read as each message is told; the words, and the tests, with each
guard taken out to see its test fail.

Of the same design: the branch was audited by two sessions of its own,
which said "not yet", and what they found was fixed on it
(`spec/DECISIONS.md` item 471, its *Audited* part). His: live delivery into
the current session, and that it be secure. The auditors' and the
coordinating session's (Claude, from the code and experiments on the
devbox): each finding (the quiet tools passing as reads under the hold and
what they scheduled outliving it, bash's /dev/tcp and the automounter's
/net taken for reads, any typed prompt ending the hold, wakes with no
limit, a secret folder's names listed) and the fixes asked for: an
explicit list for OnlyReads, mem as in plan mode while held, work begun
under the hold carrying it, network paths never a read in any mode, an
account for the person and a line for the model as the hold ends, a wake
limit and a budget for each machine, recursive listings refused as
recursive reads are, and, offered, a question before a credential's file is
read under the hold. Claude's own in building them: the forms (netpath and
its roots, the engine's Resolve and Glob never handed a network path, the
file tools refusing to follow one, Looks, Session.Held and HoldAccount, the
hold kept by call id and carried by task id, trigger and a scheduled
prompt's Meta, ToolName.Lookup), the numbers (three minutes, six an hour),
the lists, the wording, and the tests, with each guard taken out to see its
test fail.

Of the same design again: two more audits of the branch said to ship it,
with things to mend first, and they were mended on it (`spec/DECISIONS.md`
item 471, its *Re-audited* part). His: that it be secure, and the sessions
his machines run in his home folder. The auditors' (Claude, from the code
and experiments on the devbox): the places the list of credentials missed
(doctl's token among them) and names in another letter case, the marks of
held work and the wake budget lost at a restart, the listings refused in
every mode, gnosh's line wrapped twice, the hold's own line, and the
stronger way of holding a read to the session's folders. Claude's own:
weighing that way and taking it, with gnosh's own folders of the session
counted; reading a listing's depth, -prune and hidden folders; the marks in
the session's file and the wakes in its folder; the wording; and the tests,
with each guard taken out to see its test fail.

On 19 December 2026, from his MacBook, asked whether NotebookEdit should be
offered only where there are notebooks and ScheduleWakeup only inside a
/loop:

> i don't get it. what do i need to do, can you figure it out on your own

Set: NotebookEdit is offered only in a project that holds a notebook
(`spec/DECISIONS.md` item 462). His: that gnosh settle it without him.
Claude's own: the look once as a session starts and its limits (folders
passed over, 20,000 entries, yes when it runs out or a --tools list names
the tools); ScheduleWakeup left in every interactive session, since a list
that changed as each loop began and ended would have the person's own model
server read the whole conversation again; and the tests.

On 19 December 2026, from his MacBook, of gnosh on his machines:

> ok now, when i ask gnosh to do something, i want to see the artifacts i asked for on a side panel. it used to be there before charm crush was removed. also, ctrl-q shows spam.

Set: in tmux the side panel is a pane of tmux's own beside gnosh's that
lists the session's artifacts and opens by itself at the first one
(`spec/DECISIONS.md` item 464); Ctrl+Q folds the turns gnosh began on its
own into one line under each prompt (item 463). His: the artifacts he asked
for, on a side panel, when he asks gnosh to do something; less in Ctrl+Q.
Claude's own: reading "spam" as the turns gnosh began itself (an inbox or a
command it watches, pace checks, work while he is away), since he was not
asked and his machine's chats could not be looked at; keeping the newest of
those turns on the page, as where the work stands now; a pane of tmux's
rather than the whole-screen panel, so that the conversation, its copying
and Ctrl+Q's way to the thread stay as they are; the pane's look, its
width, a click that copies an address and gives the keys back, q, the
option that turns the opening by itself off, closed staying closed in that
pane until /panel; and the tests.

Later on 19 December 2026, of that pane, after gnosh 1.12.0:

> it looks ugly. make it more like a top right dropdown that can be minimized and make it look much better, using ghostty features, gnosh color theme, graceful degredation

Set: in tmux the artifacts are a strip of one row above gnosh's pane, the
newest and the count at its right, that opens into a card at the top right
(`spec/DECISIONS.md` item 466). His: a dropdown at the top right that folds
up, a much better look, Ghostty's features, gnosh's colours, and a look
that degrades gracefully. Claude's own: a pane of tmux's above gnosh's as
the way to put a dropdown beside a conversation in the scrollback; what the
closed row and the card show and in which colours of gnosh's theme; the
twinkle of an artifact being made; links (OSC 8) as the Ghostty feature,
and not its progress bar; the card's width and rows; dropping the files
changed from it; and the tests, with pictures of it taken through a
terminal joined to the session to look at before it was called done.

On 19 December 2026, from his MacBook, of a picture of gnosh's screen on a
machine at home:

> see clipboard, fix the whitespace issue, too many blank lines etc.

Set: the renderer keeps what it knows of the screen through a resize and
across /restart, and the rows a resize kept from coming back return in place
of blank rows (`spec/DECISIONS.md` item 468). His: no blank rows like those.
Claude's own: the cause, found by replaying his window's size and his
session's two windows of different sizes in tmux (a list of commands opened
just after a restart or a resize); keeping the box at the bottom (item 390)
rather than letting it float; a question or a menu waiting for the
terminal's answer before it grows; the screen handed to the next gnosh in a
file that GNOSH_SCREEN names; the few rows a resize pushed into the
scrollback while a lift was up drawn again so that the screen reads on, at
the cost of their standing twice there; and the tests.

On 19 December 2026, from his MacBook, of gnosh on a machine at home (the
name of the work he had paused there is left out):

> two things... on ssh studio, see latest prompts... i paused '[the work]' work but it's still spamming the prompt. but also, when i ask irrelevant questions, shouldn't that be in a new frame context that gets popped (with no result) at least when i continue with the previous task? or is there a better way to clear that from context?

Set, by the second of the two things: a side question typed in the middle
of other work leaves the model's view when the work goes on
(`spec/DECISIONS.md` item 465). His: the design itself, a frame of its own
for an irrelevant question, popped with no result, at the latest when he
goes on with the task before it. Claude's own: that gnosh decides which
exchange is such a question, with a side check, and never the model at
work; what may be one at all (words alone, begun by his own message, every
message of it answered, work in hand, nothing in it that gnosh tells the
model only once); that it leaves before gnosh's own next prompt always, and
before his next message when a second check says the message leaves it;
that a doubt of either check changes nothing; the cut as an entry of a kind
of its own in the session's file, at the end of the conversation, with no
note and nothing told to the model; the line he is told; the wording of the
two checks and their trial on invented exchanges; and the tests.

Set, by the first of the two things: a message he put on hold waits for his
word (`spec/DECISIONS.md` item 467). His: that work he paused must not go
on, or keep being brought before him. Claude's own: the finding, read from
the code and then tried on an invented order with a pause after it, that
gnosh had no word for a pause, so that its own check found the paused
message "not done" and sent the model back to it; reading "spamming" as
that and as the session's own turns taking the work up again, since his
machine's chat could not be looked at before the change was made; a pause
as one more thing a message in progress waits on, the user, and kept with
the session so that it holds when the pause is long out of sight; the check
hearing his word for a message the turn did not touch, and taking nothing
else from what it says of such a message; the away prompt and the wake
line told of what waits on him; the line he is told and the mark in the
task list; the wording, tried against the old on invented cases; and the
tests.

The same day, asked whether the two should go to GitHub and be released as
the next version:

> might be 0.15. but review and then do it

Set: a review before the push, and the version left to the release script.
Claude's own: what the review was (a code review; a reviewer playing
devil's advocate on each text a model reads, and on how gnosh applies the
answers; the tests against a real tmux and a real sshd, which the usual run
skips) and what it changed: the two side checks worded shorter; a message
that goes on with a side question judged as the first was, so that an
instruction typed after one stays in the view; a hold that no turn of words
alone can break, that the end of something that ran does not have judged,
and that keeps his own words beside what the check found; a "done" said of
a message the turn did not touch taken as a hold, and closing nothing; the
person told when a hold ends in a turn that worked on something; and
two clauses in the check, so that "the notes can wait" and "hold the merge
until CI is green" are not read as a pause; and, from the code review, that
only a prompt gnosh wrote itself takes a side question out unasked (not the
output of his own `!command`, nor a skill), that nothing written after a
side question leaves with it, that `/rewind` to before the cut brings it
back, and that a loosely written answer of the check is read no more
loosely than it was.

On 20 December 2026, of item 466's strip, after gnosh 1.13.1:

> Last login: Wed Dec  9 22:16:11 on ttys019 should be avail only when expanding the header bar. the header bar should have the gnosh logo, in color theme, animated occasionally... and also show datetime in local timezone, and also once expanded show the hebrew calendar too. and see the 'gno' repl, comment about that

Set: gnosh's bar (`spec/DECISIONS.md` item 470). His: the strip as a header
bar with gnosh's logo in its colours, animated now and then; the day and the
time in the local zone; the Hebrew calendar and the last login when it is
opened, and only then; and his comment in gno's REPL as the guide to the
Hebrew date. Claude's own: opening the bar as the session starts; a glint
over the wordmark as the animation, and when it runs; the machine's own zone,
named; the order in which a narrow row gives up its parts; the day's own
Hebrew day and month with the year counted with the missing years, rather
than the REPL's day 165 years on; the REPL's own calendar package, judged by
his rule on dependencies (unchanged since August 2021, read whole, pinned)
and checked against the exact arithmetic; the last login from last(1) in
login(1)'s words, tmux's panes passed over; the same day at the head of the
whole screen's panel outside tmux; and the tests, with pictures of the bar
taken through a terminal joined to the session.

The same day, of his chat on a machine at home:

> yes. and then look at ssh studio my session is still idle, i thought someone fixed it already. i told it to keep working and yet it idles.

and, to a reading that the chat waited on him:

> no, i told it to keep working and not stop

Set: a standing order (`spec/DECISIONS.md` item 469). His: that a chat told
to keep working and not stop does so. Claude's own: the reading, from a
look at the machine that he ran and that held no words of the chat, that
the check of his messages had no verdict for an order with no end and let
his go; a fifth verdict, standing, its wording, and its trial on invented
messages; holding such an order open and pressed, and sending nobody back
as his own turns end; naming it in the prompt of the session's own work,
with the agent's own questions to him its own to answer; sending an idle
turn of the session's own back once; ending it at his word alone, and
closing it rather than holding it when he pauses it; the sentence in
gnosh's guide to itself; and the tests.

Later that night, told that the chat would idle on after the update until
he typed that order once more, since the gnosh before had closed it:

> yes. and fix ssh studio so it keeps working or are you saying i should just redo the prompt? why can't it figure it out on its own to keep going after an upgrade or?

Set: a session looks again, once, at what an older gnosh closed
(`spec/DECISIONS.md` item 472). His: that an update must not leave him to
say again what he had already said. Claude's own: that the session does the
looking itself as a newer gnosh opens it, and once, by a generation its
book of open messages names; that only what mem holds closed as done is
looked at, and never an order his own word ended; a check of its own for
the look, after the check of a turn, shown a bare "keep going" with none of
the work around it, took it for a standing order, with its wording and its
trial on invented messages; that a doubt is none, so that no session works
on by itself that nobody told to; showing the check each of his later
messages after the reply it answered; the line he is told; and the tests.

On 20 December 2026, of a question he had typed to that chat:

> i asked studio ssh why it's idling, and i don't think it's doing it in a new frame context. figure out what is wrong with gnosh, how to improve it so it does. it should, right? i don't think you need studio access for this, but if you do lmk

Set: a side question may look things up, and a question about how the work
stands is one (`spec/DECISIONS.md` item 473). His: that such a question
belongs in a frame of its own, as he had asked of side questions the day
before, and that he could not see it happen. Claude's own: the finding,
from the code alone, that the rule of the day before let only an exchange
of words be a side question, while gnosh tells the model to look into mem
before it answers, so that nearly no question of his qualified; that a call
which only looked leaves an exchange a side question, by the gate's own
judgement of the call and by what mem kept of it, and never a question the
agent put to him or a command that moved the shell; that the cut forgets
the files such calls read, as a pop does, and is made only while nothing
stands after the exchange; the wording by which a question about how the
work or the agent stands is beside the work and an error, a cause, a
decision or a promise is not, and its trial on invented exchanges; the two
lines that tell him when an exchange is found to be a side question and
when it stays after all; what a reviewer playing devil's advocate found and
had closed; and the tests.

On 20 December 2026, of his chat on a machine at home:

> separate issue. on ssh studio while it was working on something i said, "in a new frame, unrelated task: find the answer i am looking for here: <some paste>...". but instead of doing that unrelated task, it filed it as a todo and went back to what it was doing. it should do what i ask first, since i just asked it. fix gnosh. figure out the best solution, and where to put the todo... maybe it should be a new top level todo in that case, right? review until convergence and implement

Set: other work asked for inside a todo is done first, in the todo gnosh
filed the message as (`spec/DECISIONS.md` item 474). His: that what he just
asked comes first, in a new frame, a todo at the top, and that the solution
is reviewed until the reviews agree. Claude's own: the cause, that the line
told the model to make a second todo with mem.Later of a message gnosh had
filed already, and never named it; naming that todo in the frame line, last,
with "unless they said when" and "tell them what came of it"; leaving the
judgement of what is other work to the model, with questions, go-aheads and
pauses named as none; leaving the system prompt as it was; the two
reviewers, one on the mechanics and one playing devil's advocate on the
wording, and the trial on invented messages that settled the wording
between three; and the tests.

On 21 December 2026, while that was being finished:

> i should be able to click on a thought to read it. but when i do ctrl-o it didn't show me the thought that i most recently interrupted.

and, stopping the session that took it up:

> continue. but also, i don't think if i interrupt a thought, that it continues from the thought, it seems to not know what i'm talking about when i refer to its previous interrupted thought. double check

Set: a thought the person stops is not lost (`spec/DECISIONS.md` item 476).
His: that Ctrl+O shows the thought he stopped, and that the model knows what
it had thought when he refers to it; and that a thought can be read with a
click, which waits on his choice. Claude's own: the cause, one for both (a
reply of nothing but a thought kept out of every view), and that the line
gnosh had for a stopped turn was never sent; telling the model with the next
prompt, the thought after gnosh's marker, its start and end; going by his
next words where he typed them, and keeping the old caution where gnosh
sends a prompt itself; a stop of the session closing told as gnosh's; the
answers view's mid-turn prompt mended; the click built as a link to a page
the deliverables' server keeps, and set aside once its review found it
opens a port the safety rules open only for a delivery; and the tests.

On 20 December 2026, of the two cases that Claude's report of the change to
side questions (item 473) named, in which one "still stays in the context" (an
answer that ran something not read-only or read outside the session's
folders; nothing open in the chat), which he quoted back:

> are you sure this is right/enough? sometimes writes (not read-only) can still be safe, or reads outside the session's folders too. think it through, and come up with a complete solution. and still can't it be in its own frame and popped with an answer? keep reviewing until convergence.

Set: what a person types is a frame of its own, popped with its answer, and
a side errand may change things (`spec/DECISIONS.md` item 475). His: that a
write can be safe and a read outside the session's folders is a read; that
an exchange can be in its own frame and popped with an answer, where the
day's rule knew only gone whole or there whole; and that the review goes on
until it finds nothing more. Claude's own: the rule that follows. An errand
beside the work goes whole and leaves one line that names what it did; an
exchange the work needs the words of is popped with its answer, its tool
calls gone and every word of the person's and the agent's kept, which is
only for calls that looked, so that a judge's mistake costs a read; with no
work in hand the words always stay and the looking-up still goes, above a
size that makes it worth a check. Which calls only looked is the permission
gate's finding, asked anew with every folder one that may be read; which
calls rule an exchange out (a todo entered or left, a question to him, a
call refused, something started that goes on); that an errand may not edit
a file the session already knew. The check's second question, and that an
aside needs both answers plain; that both checks read all of an exchange
before it is cut whole, so that one of more words than a check reads is no
aside; the second check's knowledge of the work in hand, so that "go on"
leaves a side question; giving a side question back, whole, when the work
went on by itself and his next message goes on with it. In
the session's file, the new entry `op: "answered"`, a cut's result shown as
a row, and of a reply that called a tool its words kept. The lines he is
told, the lines the model reads, their wording and its trials on invented
exchanges; what the reviewers of each round found and had closed; and the
tests.

On 21 December 2026, asked whether a click on a thought (item 476) should
open the deliverables' port, go through gnosh ssh, or be skipped:

> what? why would you need to open a port? why would it only go through ssh? it's just screen UX

Set: in tmux a click on a folded thought opens it in a tmux popup
(`spec/DECISIONS.md` item 477). His: screen work, no port, no ssh. Claude's
own: tmux catches the click, so gnosh still never takes the mouse; the line
as a link to the thought's file, with a tmux binding on it; a popup running
gnosh again rather than Ctrl+O driven by typed keys; the folder kept across
/restart; the scrolled-back click only on tmux 3.6+; the popup's keys; the
tests.

On 21 December 2026, after a chat on his AI box stood frozen for twelve
hours behind a job it had left running, which held more than the soft
memory limit on its user, and Claude had proposed changing the box's limits:

> huh? sounds like the solution is a fix in gnosh to be more aware of limitations and to not do things that can cause swap thrashing or whatever. figure out the most elegant solution, and test it (not locally), but review until convergence

Set: gnosh's memory guard (`spec/DECISIONS.md` item 478). His: that the fix
is gnosh's, aware of the limits, keeping its commands from thrashing;
tested off his machines; reviewed until convergence. Claude's own: a watcher
in the shell tool over the sessions it keeps books of, and those its
commands' children start with setsid, found by their mark, rather than a
slice for all commands; the bounds read (control groups' limits less file
cache, the machine's available memory), the reserve, the quarter that
gnosh's sessions hold together, the weight by proportional set size,
SIGKILL at once and a wait for it; how the model is told, in a result, a
background command's news, a note for a job left running, and one line of
room with the first prompt; the trials in tmux under a soft limit as
nobody; and the tests.

On 21 December 2026:

> also, gnosh has this auto mode that i love, it keeps working after i'm away from computer. that should be an option you can toggle, and upon first run it should let you choose and have you understand... namely that if you're paying for a third party server then you'll be incurring costs, whereas if you own the hardware then you want it on so you don't lose time.

Set: /away, and the first run asks (`spec/DECISIONS.md` item 479). His: the
toggle, the first-run choice, and the trade it explains. Claude's own: /away
as the awayAfter option made live, on at a minute or the person's own value;
asking only where nothing chose it, Esc asking again; the cursor on On where
the model's server is local; the words; the tests.

On 21 December 2026, saying yes to releasing the memory guard (item 478):

> yes. also disk guard?

Set: gnosh's disk guard (`spec/DECISIONS.md` item 480). His: a guard for
the disk beside the one for memory. Claude's own: the same watcher and
looks over every local filesystem; the reserve and the fill rate; the
filler found by how much the files it holds open for writing grew between
two looks, against what the filesystem lost; SIGKILL rather than a pause;
the words, with the files; the trials on a small filesystem; and the
tests.

On 20 December 2026, of a chat on his AI box whose model server read the
whole conversation again after a slide:

> ssh ai... it slid but then it takes minutes to continue. shouldn't sliding be fast?

Then, of the ways offered:

> patch the server is the answer

And on 21 December 2026, of the plan for gnosh's half:

> ok do what you suggested

Set: slides a llama.cpp server can move, behind the provider setting
`cacheReuse` (`spec/DECISIONS.md` item 481). His: that a slide be fast,
by the server moving what it keeps; the plan. Claude's own: one setting,
the session's requests only; no note at a slide's cut, one cut per slide
with the roles on its sides apart, and the request sent after one slide;
the slot found by one look at the server's slots, among the provider's
own slot when it names one; the day of the session's first entry as the
template's date, a provider's own date standing; the log's lines; the
tests.

On 21 December 2026, of his AI box's chat after each gnosh update:

> it seems that every time i do a gnosh update ineed to wait for the model to warm up again

Then, as the cause was laid out to him:

> why does the cht chnge

> why does the header keep changing? is the version number in there? if that's the problem, then it should just be appended as a new message not change what was before

> why the model only call tools in the header?

> why not just allow new tools without use_tool(...)? can't gnosh keep track of tools and new tools too?

And of the ways offered:

> patch the server. audit for security. and i think there's more to do too from previous convo right?

Set: a conversation keeps its header (`spec/DECISIONS.md` item 482). His:
that what changes be appended as a new message, not change what was
before; new tools called by their own names; the server patched for it,
and audited. Claude's own: the llama.cpp field `prompt_tools` (the
prompt shows one list, the grammar and parser follow `tools`) and its
`/props` flag, with the fixes the audit asked for; the header kept in a
file beside the session file, not in the session file; the note's words,
paragraph by paragraph and tool by tool, told once; the header made new
after a summary, another model or another output style, and where a
server cannot show the kept tools beside the new; the thinking levels kept
in the same file, and Muse Glimmer named; the template's date pinned only
where the template reads one, with a note when the day turns; the tests.

On 21 December 2026, of Claude's warning that a side question of several
replies makes the next message read the whole chat again:

> why? how do we fix this?

Then, offered three ideas of the NeuralSplice project (a client that names
the server's save points; one command that sets up the fastest server;
drafting from the chat's own text), and told of a last case left open, a todo
popped after a slide:

> steal the good parts as you mentioned, and make the general elegant solution "the right way" for everything including the last thing you mentioned, not just for ai2 or whatever. review plan until convergence, and let me know when you have the plan completed and reviewed, will switch to opus for impl. or you switch to opus if you can to impl

On 22 December, asked whether to rent a server to build the model server's
half on, and to push gnosh's half to its public repository once it passes its
checks:

> yes

and a little later:

> and make sure gnosh.ai website i poperly updated too, documentation etc.

Set: a llama.cpp server is told where the conversation may later be cut
(`spec/DECISIONS.md` item 483). His: that it be mended, in general and not
for one machine, a todo popped after a slide included; a plan reviewed until
nothing more was found, before anything was built; gnosh's half public; the
documents brought up to date. NeuralSplice's: that the client names the save
points; its other two ideas are not in this change. Claude's own: the cut
point, its rule and its places, the join naming where a turn began; the field
`cache_marks`, the whole list in every request and no setting; the line of
`/status` and the flags for a stock server; the cuts read again from further
back, named and tested; the tests. Claude Fable 5.2 wrote the plan, three
Claude Opus reviewers read it, and Claude Opus 5.6 built it.

On 21 December 2026, of the chat on a machine at home, which he had told to
keep working:

> i told [it] to not idle and yet it keeps idling, waiting for "idle · goes on by itself at 19:23"... this is inefficient. what can be done? what is the right solution for this in gnosh

Set: under a standing order the session does not idle (`spec/DECISIONS.md`
item 484). His: that it not idle once told so. Claude's own: the next turn
as the last one ends, three seconds after his last key; the rest of 1 to 15
minutes after a turn that moved nothing, and what counts as moving; Esc and
a refused call resting it; a running command sent to the background for his
prompt; scheduled prompts and restarts first; the reasons in the idle line;
nothing changed where no order stands; the tests.

On 22 December 2026, of the chat on a machine at home:

> when asking for a python script, it gives me a 127.0.0.1 url which i cannot access. how about it open a window with the file on my mac so i can copy paste it?

Set: a file of text the agent delivered opens on the person's own machine
(`spec/DECISIONS.md` item 485). His: a window on his Mac with the file, to
copy from, in place of an address he cannot reach. Claude's own: the file
sent whole through the ssh he is in, as pictures are, under a sequence of
its own; what counts as text (UTF-8 of at most 1 MiB, nothing that hides
itself or turns the order it is shown in); TextEdit alone (`open -e`), on
macOS alone, and the `.txt` ending that keeps a script from running; the
`showText` option and the line in the Deliver result; `/show` by label and
path; the limits; the tests.

On 22 December 2026, of the same chat:

> also, when i say just print something, it does this... read, and then gnovm_run mem.Frame("asked-just-print-resolve").Push() println("in").... and then pop. doesn't that defeat the point of the frame if it reads before frame?

Set: a frame entered for something the person asked begins at their message
(`spec/DECISIONS.md` item 486). His: that what the model does for an ask be
inside the ask's frame, whatever it does first. Claude's own: the push
naming the message, in the frame entry's `anchor`; only for a message that
began its own turn, with nothing but looks before the push, no shell moved,
no line told once, and no other frame, summary or prompt between; the cut
from the first reply after the message, with no note; no text the model
reads changed; the tests.

On 22 December 2026, with the rows of a thought as his chat showed them (left
out here):

> gnosh.... while it's thinking, like "[...]" it does a weird thing where words disappear from the front, as new words are added in after, so it's hard to read while it's sliding and word-wrapping.

Set: a folded thought's words stay where they are while it is written
(`spec/DECISIONS.md` item 487). His: that it can be read as it comes.
Claude's own: whole rows moving up, one at a time; the new row every 16 KB of
a line that does not end; the tests.

On 22 December 2026, of a note mem refused (a model's name left out here):

> " and this input would keep what looks like a random-looking key or toke"... "[a model's name]" is what looked like a key. maybe there should be escaping but only for things that are not passwords?

Set: the agent may say that a text which only looks random is no secret, and
never of a password (`spec/DECISIONS.md` item 488). His: the escape, and what
it is not for. Claude's own: the guess mended first, so that a name is no
longer taken for a key, and measured on model names and on keys made at
random; the escape as a comment that names the whole text,
`// not a secret: …`, told by the refusal and not by the prompt; no escape in
words that speak of a key, a password or a token; a secret found behind its
name in an environment, JSON, code, a URL and a fact named for one, by a lower
bar than alone; the agent let to erase a secret; the tests.

On 22 December 2026, asked whether to move gnosh to Go 1.27.5 and release that
as 1.23.1, a scan having found 18 known flaws in the Go it was built with:

> yes

Set: the Go a release is built with, and the release (`spec/DECISIONS.md` item
489). Claude's own: the scan; the full check run with the Go that ships.

On 22 December 2026, of the chat on a machine at home:

> when gnosh [...] edits a file it seems to print the diff and then i think it writes the whole file... that's redundant, is this what' going on

and, asked whether its log might be read to tell:

> no i want you to figure it out without looking at it

Set: a whole file written to change a few of its lines says so, to the model
and under the diff (`spec/DECISIONS.md` item 490). His: the question, and that
it be worked out without his chat. Claude's own: the reading of the code that
nothing is sent twice and the waste is Write in place of Edit; the words in
the result and the note; a quarter and twenty lines as the bar; nothing
refused; the tests.

On 22 December 2026, asked whether to fix that a command stopped in the
sandbox was killed at once, with no time to clean up:

> yes

Set: it has that time (`spec/DECISIONS.md` item 491). Claude's own: the
finding, from a test that failed now and then; the stop told to the
sandbox's first process; commands run under the credential scrub no longer
dying with their parent; the tests.

On 22 December 2026 (the start, of something else, left out):

> i want gnosh feature where i can ctrl-f (if not that, something similar) that shows a bottom bar, left aligned, with the standard search features, next, previous, case match, regex, thoughts, some of these as checkmarks for options, etc to search the log.

Set: Ctrl+F finds words anywhere in the conversation (`spec/DECISIONS.md` item
492). His: the key, the bar and where it stands, next and previous, match case,
regex and thoughts, and that options be ticks. Claude's own: the bar in the
transcript view, since the scrollback can be neither marked nor moved; whole
word and tools as ticks too; the newest match first, and Enter to the older;
words found over a row's end; the count, the marks' looks, the mouse and `/`;
what was found staying put while the session writes; the answer being written
in the transcript view, and searched; keys typed as a question closes a view
going nowhere; the last words and ticks kept for the next time; the tests, and
a review by a second Claude that found ten faults before this was pushed.

On 23 December 2026, with three lines of a chat on a machine at home (left out
here but for the first):

> gnosh.... the todos names/labels whatever... isn't right. like "  [>] asked: the first frame is good but everything else is junk. just" that's not really a succinct descriptive label.

> this is really too long and verbose and the path parts don't even make sense, i guess that's part of the prior issue?

> the done response lines are like way too verbose, most of that is already printed before

Set: a message's todo is labelled before it is seen, and mem's lines say only
what is new (`spec/DECISIONS.md` item 493). His: that a todo's label be short
and say what it is, that refusals be short and their names make sense, and that
a close not repeat the call. Claude's own: the label made by a side request, and
only for a message about to be seen; the old name still reaching the todo; the
short names; which words each line keeps, on the screen and for the model; the
fault that lost an item of a large mem, found while measuring, and its fix; the
tests; and a review by a second Claude that found twelve faults before this was
pushed.

The same day (a line of his list, which began with "and", left out):

> [>] asked: continue .... when i say 'continue'... this isn't helpful it should be succinct but more descriptive. also, asked... does it matter that i asked?

> […] shouldn't start with "and". i thought a session already fixed this so it doesn't just copy my prompt.

Set: "continue" is labelled by the work it goes on with (`spec/DECISIONS.md`
item 494). His: that such a label be short and say what the work is, and that
no line copy his prompt. Claude's own: that the label is made from the open
lines of his list, or else his message before; the wording, tried on the model
his machines run; its room; that a message is not listed by its words while its
label is on the way; the tests.

The same day, to "A helper can bump your chat. A sub-agent's request can land
in your chat's lane on the server and push your chat out, so your next prompt
re-reads everything. The fix is a small gnosh change that gives helpers their
own lane, and it needs a release.":

> […] yes, fix

Set: a sub-agent's requests name a slot of their own on a llama.cpp server of
one's own (`spec/DECISIONS.md` item 495). His: that it be fixed in gnosh, and
released. Claude's own: finding it, in llama.cpp's placement and gnosh's
requests; a look at the slots before each request; which slot is taken
(neither the conversation's nor the side requests', at rest, the same while
it holds the sub-agent's work, one each side by side, never one at work but
another sub-agent's); how the conversation's slot is told; no setting; the
scripted server that places requests as llama.cpp does; the tests; and the
mending of what a second Claude's reviews found in the first two versions.

The same day, of mem and of the search over the notes that another agent of his
keeps (what named his machines and his other work, left out):

> what is the right and elegant thing to do? worth merging or something to get the best of both worlds? review your answer until convergence

> […] by merge i mean, shouldn't they be combined, unioned, in gnosh?

Then, of the habits those notes hold:

> […] which of those should be default baked into gnosh for everyone?

> […] add another rule... phrased more elegantly/improved, when you have time, or when important, always review and audit your work. or when important,review and audit before considering something done. so when making a todo for example, it should mmake a subtodo to review/audit for spec .

Set: mem's search also reads the notes and the other projects the person names,
and eight lessons are gnosh's for everyone (`spec/DECISIONS.md` item 496). His:
that the two be one, in gnosh; that lessons be baked in for everyone; the rule
to review, and that a plan end with it. Claude's own: that the rest be read and
never written, named in one option, and kept from hosted models unless he says
so; how much closer a row from elsewhere must be, and the reading of real
prompts behind it; the other seven lessons, and that gnosh does three of them
itself; the wording, argued over by two more Claudes and tried on a small model;
the tests; and the mending of what the reviews by four Claudes found.

The same day, of two caveats on what his interview says of gnosh:

> - The score: it comes from the early build, still based on Crush, and Codex ran without its patch tool. In the later small-task test (https://github.com/gnosh-ai/gnosh/blob/main/bench/README.md), Gnosh passed 15 of 17 with its memory on and 12 of 12 with it off.
> - "Removes the need": Gnosh still writes a summary when there's nothing left to pop or slide out. ---> can these be fixed

Set: gnosh writes no summary by itself; the slide covers every conversation
(`spec/DECISIONS.md` item 497). The benchmark is run again on the gnosh of the
day, with Codex given its patch tool, and what its runs found wrong with gnosh
is mended (items 498 to 501). His: that both be fixed, and the rule the
first follows, that gnosh does not compact. Claude's own: finding the four
conversations that still ended in a summary; whole exchanges sliding where
rounds are not enough; the last resort and its order; that the instruction files
never leave; one round's results kept to what the window has room for;
`/compact` staying as it is; which thinking goes back to the model, and to which
servers; what a missed edit, a wrong argument and a call of mem as a tool are
told; the mark after Read's line numbers; which loose answers of a check are
read; which names a search passes over; the benchmark's models, windows and
rounds, which of its runs are void, and that those are published too; the tests.

The next evening, asked whether they should go out in a release:

> if you're sure it's the right elegant solution, check again

Set: items 497 to 501 looked at again before anyone was given them, and mended.
His: that the look be taken. Claude's own: the faults found, nearly all by
seven more Claudes that were shown the code and not what was claimed of it, and
the mending of them; three things made anew: which of the model's thinking a
request takes, the mark after Read's line numbers (an edit used to be made
without the tab that stood there), and item 501, which first only told of the
names a search had passed over; the texts that still told the model its room had
run out.

On 24 December 2026, of the chat on a machine at home (the words of a search,
its rows, a screen of calls and two pictures of a question, left out):

> gnosh... "gnovm_run mem.Find("[...]")" and then it prints out all these lines like "[...]", it is spamming the terminal. it should be default folded up.

> and look at this... in general there's too much noise in the gnosh terminal

> also see clipboard... confusing.

> also see clipboard... bypasspermissions and yet it keeps asking me?

Set: the screen holds what a person wants of a call, and a question the mode
would not have put says why first (`spec/DECISIONS.md` item 502). His: that
what a search of mem returns be folded by default; that the screen is too
noisy; that the question confused him, in a session that skips permissions and
kept asking. Claude's own: that a read is code that is nothing but reads of mem,
and kept nothing; the count on the call's line, and "nothing found"; a Gno call
headed by its code; the status line and a refusal's advice left to the
transcript view; the limits counted in rows; the reason first, its words, and
the line on trusting a machine of one's own; the tests; and the mending of the
twelve things a second Claude's review found before this was pushed.

The same day, of a chat on a machine at home:

> […] I /rename something and yet the top bar doesn't show the new name

> wait, are you sure there was a bug? i just realized that i mistook the artifact entry in the header bar for the title. so you've been making changes for a bug that doesn't exist?

> review. make sure you're improving the codebase. is that always the case or should i be doing dry/review cycles?

Set: `/rename` acts while a turn runs, and gnosh's bar gives the keys back
after any click (`spec/DECISIONS.md` item 503). His: the report, which was of
something else (the bar shows the newest artifact, never the session's name);
catching that himself; and that what stays must improve the code. Claude's own:
taking "top bar" for the terminal's title without asking him; the two faults
met on the way, each seen in a tmux set up as his; what was dropped at his word
(a title on the bar's own pane, for a flicker nobody saw); what a second
Claude's review found and the mending of it (a `/rename` behind a waiting
`/clear`, a rewind's look back, the card's foot, tests that could not fail);
the tests.

Then, of what that session had shown:

> put a rule in gnosh or something so that gnosh keeps codebases clean and tidy and doesn't turn a project into spagetti. use subagents to get the best most elegant solution.

Set: code is kept clean by what the model decides before it writes, and by the
review its plan already ends with (`spec/DECISIONS.md` item 504). His: that
gnosh keep a project clean by itself, as a rule of its own; and that several
agents find the way. Claude's own: the three designs and the two attacks on
the pick; the measuring of this tree; that the rule is words in places gnosh
already had, and two lines of them; every word of it, as two reviewers cut and
mended it; what was weighed and left out, the note on copied code among it;
that `/review` and `/simplify` see new files; the trial, and saying what it
cannot show.

Then, of two of those wordings:

> […] "cut extras you added, not tests", reword to "changes must be complete, surgical, consistent w/ codebase (unless are refactor improvement w/ complete dependent migrations)". […] And "check and test, mend what fails, file the rest as asks" reword to "alternate btw/ (1) goal completion, (2) test (maybe new kind of) (3) simplify/dry/polish/make-intuitive codebase/docs/tests"

Set: the plan's review holds changes to his standard, and a session told to
keep working takes three kinds of work in turn (`spec/DECISIONS.md` item 505).
His: both wordings, and with the second the answer to what an idle session
under a standing order is to do. Claude's own: fitting the first into the 80
bytes a todo's title has, with "your" and "retest" kept; the sentence around
the second.

Then, asked whether the faults the designers had met should be mended:

> 1. sure but after release in this case. 2. review and do so, according to my new commandments you just improved (also remember that for claude here, my boxes, everywhere, but also for everyone installing gnosh). 3. use best judgement

Set: the faults are mended, each made to happen first, by his standard for a
change (`spec/DECISIONS.md` item 506). His: that they be mended, and the
standard. Claude's own: which faults were real and how each is mended; five
helpers worked a batch each and Claude read every line; that the same fault
was looked for everywhere; that one mend was held back after an independent
look at it; what was left for him, named in the item.

The same day, of a chat on a machine at home:

> on ssh studio gnosh 1.26.0 i get a TaskStop modal even though bypasspermissions is on

Set: trusting a machine ends the hold its messages began, in a session that
runs too, and work begun under a hold says for itself why it is held
(`spec/DECISIONS.md` item 508). His: the report. Claude's own: that it was the
inbox hold, made to happen on the released program; that the hold still asks
about a TaskStop; both mends, for what would have kept the cure he was given
from working, and that trust taken away reaches a running session, and the
work begun meanwhile, as well. An independent look found a way round the hold
in each of two versions before this one.

Then, of a hole met beside those faults, which he was told of:

> whats the hole?

> make fix and review first

> help me understand what the problem is with ascii, short succinct plain language

> how does claude code deal with this

> think of the best complete elegant solution and review until convergence and implement

> and then ship in the next one

Set: what a person saves in gnosh for a folder is kept apart from the folder,
and for that very folder (`spec/DECISIONS.md` item 507). His: that the hole be
mended and reviewed before anything else; that the first mend, which failed its
review, give way to the best whole design; when it ships. Claude's own: the
hole, and the three faults met on the way; the design, written four times over
and read by two other Claudes, and the build by six; its two rules; that what
an earlier gnosh saved is asked about, once, and only where it matters; that
what was forbidden in a folder holds for another put in its place, whatever is
answered; the questions' words; that a session which started again by itself is
told and not asked.

And of the third turn his standing order gives an idle session:

> and import the claude /simplify skill into gnosh, and test that it understands that that's how to simplify (of the notes). and also likewise if there are testing or other drying etc skills.

Set: gnosh has two skills of its own, `/simplify` and `/verify`, which the
model loads by itself (`spec/DECISIONS.md` item 509). His: that the model has
such a skill and knows it for the way to simplify, and one for testing.
Claude's own: that both are in gnosh's words, none of Claude Code's; that what
is written twice is `/simplify`'s to find, and no third skill's; what they say,
once another Claude had taken a first version apart; that loading one asks
nobody, and that safe mode keeps them; the mend of a skill answered with "as
above" after a pop had taken it out.

On 25 December 2026, of the chat on his machine at home that he had just
updated to 1.27.0:

> also updating made it slow to respond to prompt again. why is that? i thought we fixed it

Set: a conversation keeps its tools with any model server, as long as they are
the same to call (`spec/DECISIONS.md` item 510). His: the report, and the rule
it holds gnosh to, that what changes be appended as a new message. Claude's
own: that the fix before it had needed a patched server, seen by opening one
chat in both releases; that a tool described in other words is told of in the
note, and that one more or less still makes the header new on a stock server;
that the note is told again once it has left the conversation. The reviews of
two other Claudes narrowed the rule, found most of the faults mended beside it,
and had the bookkeeping of the notes built anew.

The same day, told what had been made of "unioned" two days before (the name
of his other search left out):

> wait, what? gnosh by default reads from claude notes where? i didn't want a gnosh feature where it depends on claude's persistent system. what did i ask for?

> i don't get what you built in terms of […] combination/union. i meant a functional union. what did you build? in plain terms simple succinct language

> other projects, yes, and past chats, think about whether this is really needed, how claude does it, how it works here […], and figure out whether it's needed and best solution

Set: mem's search reads his other projects by default, and no folder of notes
(`spec/DECISIONS.md` item 511). His: that gnosh lean on no other agent's files;
that the other projects be searched. Claude's own: the folders of notes, a
wrong reading of his "unioned", and their removal; one word in place of a list;
that a project can be kept apart, both ways and whichever of its folders a
session starts in; that a search shows enough of a line to do without a shell
command. The reviews of another Claude found the ways by which a hosted model
could still read what the search had shown, and had one rule on every session
file take the place of a list of them.

On 25 December 2026:

> let gnosh be able to control my browser from ssh studio/ai/ai2 (when bypasspermissions etc) and read from terminal output, be able to run programs in my terminal, etc, taking into account permissions, such that it could say open a browser on my a laptop, run a program, and debug the program etc.

and, asked whether gnosh should drive his own Brave or a separate one:

> separate brave but also the ability to run that brave with debug port enabled etc

Set: gnosh on a far machine drives a browser of its own and Terminal windows
on the person's own, through gnosh ssh, where they let it (`spec/DECISIONS.md`
item 512). His: the browser, the terminal and its output, programs run there,
the permissions; a separate Brave, with its debug port when asked. Claude's
own: the link as a login of the person's key, as a picture's, so that a key
that asks for Touch ID asks for each link; driveFrom, in the person's own file
alone; the far machine's installed gnosh run by the login, never a program the
terminal names; each link asked of the person in a dialog on their own
machine, with a code gnosh shows too; the link taken by the asking process
alone and sealed end to end; each script of the browser's pinned to the page
it checked, of an origin of the web's; the DevTools port opened only on the
person's Allow; only the person's own rules, and no hook, letting the tools
run; the two
tools and their actions; Apple's Terminal windows, reached only where a link
opened them; the browser's profile per far machine, spoken to on its pipe,
with no file addresses, clipboard keys or switches that run programs; what is
kept from hosted models, unless the word "hosted"; the tests, and the runs by
hand from his MacBook. Seven reviews by other Claudes found the holes these
close.

On 27 December 2026, saying yes to the release of the two before this:

> do it. but also, gnosh /away always on working kicks in too early

Set: under a standing order too, a turn of his leaves him the next word
(`spec/DECISIONS.md` item 513). His: the report, and the three minutes, from
what he had said on the 6th. Claude's own: that a turn whose last typed word is
the order goes on at once; the same minutes for whoever opens a session, but
not where gnosh started again in the middle of its own work; that a turn a
command of his began is his as one he typed is, and one that goes on with his
task after a restart; that a turn he stopped, or that was cut short, leaves him
the next word too, and news takes nothing of it; that Browser and Terminal
wait for /compact in a conversation under way, so that the update does not
have it read again, which he had complained of; the tests. Two reviews by
another Claude found where the work still began over an answer of his, went on
after his Esc, or rested for hours.

On 27 December 2026, to what was left for him to decide after item 502, among
it whether a chat should skip the inbox messages it sent itself (his question
of 24 December, of a chat held by its own message: "bypasspermissions and yet
it keeps asking me?"):

> use best judgement

Set: a session is not told a message it sent itself (`spec/DECISIONS.md` item
514). His: the question, and the decision left to Claude. Claude's own: that it
be built; that only the sender skips it, every other session told and held as
before; the send's receipt, with a proof made with the inbox's key for the
session's shell mark, read only from the result of the session's own send, and
again after a restart that keeps the mark; that taking a message for one's own
never ends or skips a hold; what comes while a send runs waiting for its
result, two minutes at most, and found when it is shown; the tests; and the
mending of what two reviews by other Claudes found in the first two versions.

On 27 December 2026, told that past chats need not come up by themselves, and
asked whether a small search of them by exact words, used only when gnosh goes
looking, should be built:

> yes

Set: `mem.Find` looks through past chats too (`spec/DECISIONS.md` item 515).
His: the question whether it was needed at all, two days before, and the yes.
Claude's own: the answer, from what a month of another agent's sessions had
looked up; no new call, option or index; what is shown of a chat, and that
what was erased from mem is not, whoever erased it; that such a chat's marks go
to the session it is shown to; the tests. Three reviews by other Claudes found
where something erased, or a stranger's words, still came up.

On 28 December 2026, of the five expletives in gnosh's prompts:

> why are "fucking" in there? one liner

> show me where "fucking" is in gnosh

> i never typed those so why are they tehre? one liner

> how about using allcaps instead of fucking? would that help?

and, told that it likely would, that neither had been measured, and which five
lines it changes:

> yes

Set: a word in capitals where each expletive stood, and in the rule for writing
a text (`spec/DECISIONS.md` item 516). His: the capitals, and the yes. Claude's
own: the five expletives in the first place, under his "explitives when
reasonable" of 18 December; the word in capitals in each line; that such a word
stays in what only a model reads.

On 29 December 2026, of a session that skipped permissions and asked him
whether to run a look at what a process on another machine had open
(`ls -l /proc/3110/fd`, over ssh):

> it's still asking permission despite bypass permissions

Set: skipping permissions, a read of a file named by a number asks for a
person's rule alone (`spec/DECISIONS.md` item 517). His: the report. Claude's
own: the cause, the secret files' rules of item 460 in every session; that a
person's Read or Edit rule still makes such a read ask, and every other mode;
that a write by number still asks; the mark on gnosh's own layers, the one
for a hosted model's included; the tests; the mending of what two
independent reviews by another Claude found.

On 29 December 2026, of a screen of the Mac Studio's session that waited for
its model's reply:

> even though there's another session, why is this one hung on " reading the prompt: 143.9k of 144.9k token" for minutes?

> also how come there's no correspnding "done `documents-draft-publish" line for the second pop? oh, it's there but inline, so inconsistent.

and, asked whether a todo's result should always stand under its call:

> yes, and i think the first pop result had different color, in any case it should be visually distinguishable from the pop body

Set: what came back from a Gno call stands under its code, led by `⎿`, and
what mem says of a change always stands there (`spec/DECISIONS.md` item
518); while a model server writes a reply none of which has come, the
waiting line says so (item 519). His: the two questions, the inconsistency,
the yes and that it be told from the code. Claude's own: the question put
to him; `⎿` as the mark, from the transcript view, and where it goes; that a
read's count and a program's few words stay on the call's line; that the
waiting line was gnosh's to mend, under his rule that a tool's own faults
come first; the reading of the server's counts and the line's words; the
tests; the mending of what an independent review by another Claude found.
Claude's first answer to the first question, that the server had stalled,
was wrong; his look at the server showed it writing.

On 31 December 2026, after the release:

> did you review/simplify/dry? one liner

Claude's own: the answer, that one review had run and no pass to simplify
or to see the reviews converge; the pass (a failed call's result drawn by
one call, a Gno result under its code by one return, the waiting line's
tests in their table); the mending of what a second independent review by
another Claude found; keeping the waiting line's words, which it questioned.

On 30 December 2026, in a Claude Code session on the MacBook:

> there's no way for me to see the whole TODO list in gnosh, like expand it, when there's more than 7 things. 7 limit is fine but i should be able to expand it. claude has ctrl-o or something, should that be used, or should that be reserved for claude-like things?

Set: a task list that leaves tasks out says on the row that counts them
that Ctrl+T shows all, or more, and Ctrl+T unfolds it before it puts it out
of sight (`spec/DECISIONS.md` item 520). His: the ask, the seven rows kept
as they are, and the question of Ctrl+O. Claude's own: Ctrl+T over Ctrl+O,
from Claude Code's expanded task list; the order of the presses; that the
list unfolded lists the turns of a loop, and gives the rows left to the done
tasks nearest the one in hand, the turns last; that the queue keeps its
rows; that an empty list or another session folds it; the words of the row;
the tests; the try in tmux; the mending of what an independent review by
another Claude found.

On 30 December 2026, in a Claude Code session on the MacBook:

> when i type up to modify the last prompt being worked on, it doesn't edit the prompt in place, a new prompt gets queued. also shouldn't it like do some optimization where if it hadn't yet read my whole prompt, and i only edit the last bit of my prompt, it doesn't need to lose any time?

On 31 December, asked whether to push it to gnosh's public repository:

> yes.

Set: Up changes the prompt at work in place (`spec/DECISIONS.md` item 521).
His: the report (his second: on 11 December Claude had told him Up only
copies a prompt, and asked whether it should edit in place), that the change
be made in place, that no reading be lost to it, and that it be public.
Claude's own: that the turn goes on while he edits; that Enter takes the
conversation back as the rewind does, and that an unchanged prompt or an
emptied box changes nothing; that a turn that ended meanwhile is taken back
too; the slot carried through the rewind; that a rewind takes back the asks
filed for the prompts it cuts, a fault of Esc Esc's too, which the test in
tmux found; what happens when the conversation cannot be taken back; the
tests; and the mending of what an independent review by another Claude found.

On 30 December 2026, in a Claude Code session on the MacBook, of a line of a
gnosh session:

> "✦ waiting for deepseek-v4.1-flash-1214 to start its reply · 4m 01s · on its own, as you told it to" .... in gnosh. what is this about?

On 31 December, to the fix offered:

> make a patch release after reviewing it

Set: what a wait is about goes before the words that the session works on
its own, in fewer words where the line is short (`spec/DECISIONS.md` item
522). His: the question, and the patch release after a review. Claude's own:
that the line's own order had crowded out the model server's word, read from
the code; the order, a question's count down included; that the brief words
make room for the wait only; that the server's word gives up its last
clauses first; that a part too long for the line leaves the parts after it
their places; the tests; the mending of what an independent review by
another Claude found.

On 31 December 2026, in a Claude Code session on the MacBook:

> why is ssh ai2 stuck for 45+ minutes after a simple prompt

Told that a slide right after a turn he stopped had the server read the
conversation again, and asked whether to mend that race:

> yes

> it's working now just fix the race

On 31 December, asked whether to push it to gnosh's public repository:

> yes

Set: a slide right after a stop keeps the stopped request's slot
(`spec/DECISIONS.md` item 523). His: the report, that the race be mended,
and that it be public. Claude's own: the finding, from the box's server
record and gnosh's log, that the slide's look came two seconds before the
server let go of the stopped request, and that the message count kept the
request after the stop from naming its slot; that the look takes the slot
of the stopped request, or of the session's reading, whatever it finds
there, rather than waiting for it, checking its count or taking any slot at
work; that a cut lets go of the count, as a rewind does, whether it comes
before the note of the stop or after it; that the request after the slide
is the one request after the stop; the tests; the mending of what an
independent review by another Claude found.

On 1 January 2027, in a Claude Code session on the MacBook:

> gnosh, while i was working on a deep todo frame tree, i asked it to do
> something else entirely, and well i don't see that previous todo tree
> anymore. and when i asked it to drop the new thing and work on the old
> thing again, it seems to take forever thinking about how to get there.
> figure out what's going on, and make a plan to fix this the right way,
> review until convergence and then implement

Set: the way back from other work is one call, and the tree it goes back to
stays in sight (`spec/DECISIONS.md` item 525). His: the report, and that
the fix be planned, reviewed until it converged, and built. Claude's own:
the finding, reproduced with gnosh's own bench, that the list drew only the
innermost task's tree, that the frame line told the model to push the
message that asked to go back, that mem refused the drop and the push that
would have gone back, and that a leave given the todo's name left only the
todo on top; the way back as the todo taken up last and the frame below
it; Drop of it from under it, and Frame.Leave, new, each one call; the
refusals and receipts that name that call in the frame line's words; the
guard on a name given to mem.Leave, and its receipt listing thoughts; the
frame line's sentence, checked by a trial on Claude Haiku with invented
messages; the way back drawn in its own task's tree, kept in sight in the
folded list; the tests; the mending of what two independent reviews by
other Claudes found, in two rounds before it was built and one after.

Later that day, in the same session, after asking why the old tree had
been so hard to pick back up:

> the model should be able to see what the list for what it's working on
> (active node), its ancestors (so it knows why it's working on it), and
> also not necessarily all cousins of the active tree (esp future todos not
> yet visited, which may become invalidated anyways later) but at least the
> things that have been worked on or completed (for context of the current
> task, so it can refer to them when needed). but this tree shouldn't be
> there with every prompt... and if there's a slide, this tree view might
> get lost so it might have to be reintroduced after a slide depending...
> also another session worked on expanding the tree view with
> ctrl-something. is it released?

> also if another session in the same machine were to pick up a todo inside
> a tree, it needs the same context unless it already has it, etc.

Set: the model holds the plan of the todo it is in, given once where it
lacks it (`spec/DECISIONS.md` item 526). His: what the model sees (the todo,
its ancestors, what was worked on or done, not the todos to come), not with
every prompt, again after a slide, and the same for another session taking
up a todo inside a tree. Claude's own: the finding of where a model lacked
it (a push from outside its parent, the todo's own earlier work, a slide, a
summary); the plan's lines, with who did another's work, the counts and
the room; the push giving it in mem; the rule that a frame of the active
tree needs its level once part of its work is out of view and has it while
the row that gave it is in view, with told-once marks in the session's
file; the note after a slide's line, asked once the loop has let go of its
log; the pop's answer and the summary's rows giving it; the slide before a
typed prompt found told nowhere, and now told; the thoughts' words in the
lines and the slide's line pointing at no mem.Show where the plan follows,
both from a trial on Claude Haiku with invented conversations; the tests;
and the mending of what two independent reviews by other Claudes found, in
four rounds before it was built and one after.

Later that evening, reading that plan's output:

> dropped is its own status, so it should show as dropped, but if a branch
> is dropped i guess we only need to show the user the topmost dropped node
> unless expanded. and i think "its plan so far:..." there's no key, what
> does X vs - mean, and `cause` and `env` are floating outside [.] items
> it's not intuitive

Set: a dropped todo shows as dropped on the task list (`spec/DECISIONS.md`
item 527), and the plan of item 526 gets a key and a mark on every line.
His: dropped as its own status, a dropped branch as its top todo, the key,
and no line without a mark. Claude's own: `[-]` for dropped; dropped as no
work in every count; `[>]` for the session's todo and each open one above
it, as the screen marks the todos in hand; the key as the block's first
line, naming only the marks it uses; asking whether Ctrl+T should open
closed branches rather than building it; the tests; and the mending of
what two independent reviews by other Claudes found.

Then, his answer to that question:

> ctrl+T should let me use arrows and space to close, dive in, collapse,
> etc. do that and then push and make a release

Set: Ctrl+T walks the task list as a tree (`spec/DECISIONS.md` item 528).
His: Ctrl+T, the arrows and Space, opening, diving in and collapsing, and
the push and the release. Claude's own: Ctrl+T's cycle as walked, hidden,
shown; → and ← opening and closing before they step, Home and End, Enter
as Space, Esc leaving; "▸" and "▾", the pointer, the row that names the
keys, and the window around the cursor; any other key leaving the tree and
doing what it does; a question taking the keys; mem giving each tree down
every level, forgotten todos out, with a cap of 500 spent level by level
and a word where it leaves todos out; the todos under a todo off the way
down as folded lines, kept out of the counts, the model's reminder, the
label request, the session's file, plain mode and `/status`; the branches
kept by name for each walk, the way to the line in hand opened by each, and
the list folded to its rows drawn as it came; the way back never put among
folded lines; the person's key for the list going on working in the tree;
the cost measured; the tests; and the mending of what two independent
reviews by other Claudes found, before it was built and after, and of
what two fresh reviews of items 525 to 528 found, the code they found
written twice made one.

## Standing rules of his that shaped the build

- "in terms of naming conventions and such i want it to be more like claude
  code whereever reasonable, because i'm familiar with claude code the most."
  (22 October 2026)
- "keep in mind that any software/library dependencies must be assessed in
  their security by measure of how stable/finalized/annealed they are; e.g.
  active projects can't be good candidates because they may be compromised in
  commits." (1 November 2026)
- "no, if it's not done, it's not done. after 10 not dones, say, the harness
  should have ai think and see if there is a good reason to stop, before
  stopping, but otherwise it should generally keep going." (22 October 2026)
- "stop doing work on this laptop you're killing cpu ... use digital ocean
  figure it out" (20 October 2026): builds and tests run on a server.
- "just remove this kind of stuff. nobody has downloaded except me. this is
  bloatware." (23 October 2026): no code for users who do not exist.
- Three times he asked why he could not select and copy text in the earlier
  gnosh (20 and 21 October, 9 November 2026).
- The earlier gnosh's design rulings on `mem`, frames, peers and the swarm,
  recorded with their dates in `spec/gnosh/`.

## What Claude decided on its own

Each of these is Claude's choice, made because it follows from the rules
above. Jae can overrule any of them.

- No Charm libraries at all, and no third-party libraries beyond the Go
  team's `x/term` and `x/sys`: the terminal layer, the provider clients, the
  Markdown renderer and the search tools are gnosh's own code. The one
  exception since, the Hebrew calendar of gnosh's bar (`spec/DECISIONS.md`
  item 470), is the package gno's own REPL takes its date from, small,
  unchanged since 2021 and read whole.
- An inline interface in the terminal's own scrollback instead of a
  full-screen one, so that selection and copy are the terminal's.
- The split into a spec side and a build side (PROVENANCE.md), and the cut
  of the packages (ARCHITECTURE.md).
- Sessions as append-only JSONL files rather than a database.
- The shapes in `internal/core`.
- A non-interactive run does not approve its own tool calls unless told to
  (`spec/DECISIONS.md` item 11), where the earlier gnosh did.
- An independent audit of the frame rule against its spec, and an attack on
  the permission engine with a real shell as the judge, before either was
  relied on.
- The rest of `spec/DECISIONS.md`: each item there says which of his rules
  it follows from.
