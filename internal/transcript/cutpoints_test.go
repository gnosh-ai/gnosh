package transcript

import "testing"

// The view flags every block at which a later cut can begin
// (spec/gnosh/frames.md section 12.11): each is shown here with a ^.
func TestCutPoints(t *testing.T) {
	const atTheRoot = `
		prompt fix the bug
		call t1:Read
		results t1
		call t2:Read
		results t2
		say found it
		@n prompt and the tests?
		call t3:Bash
		results t3
		call t4:Bash
		results t4
	`
	const slidOnce = `
		prompt fix the bug
		@a call t1:Read
		results t1
		call t2:Read
		results t2
		@b call t3:Read
		results t3
		slide - @a @b
	`
	const besideARead = `
		prompt fix the bug
		call t1:Read t2:mem
		results t1 t2
		push A t2
		call t3:Read
		results t3
	`
	const aPrompt = `
		prompt fix the bug
		call t1:Read
		results t1
		@q prompt how far are you
		say half way
		@r prompt and the rest?
		say soon
	`
	tests := []struct {
		name string
		src  string
		opts ViewOptions
		want string
	}{
		{
			name: "with no todo: the first message, the newest turn, and the answers on which a slide puts its note, before the prompt and after it",
			src:  atTheRoot,
			opts: ViewOptions{Prompt: "n", CutFrom: []string{"n"}},
			want: `
				U: ^fix the bug
				A: call(t1)
				U: ^result(t1)
				A: call(t2)
				U: result(t2)
				A: found it
				U: ^and the tests?
				A: call(t3)
				U: ^result(t3)
				A: call(t4)
				U: result(t4)
			`,
		},
		{
			name: "a plain slide puts no note: what follows its anchor's round",
			src:  atTheRoot,
			opts: ViewOptions{Prompt: "n", CutFrom: []string{"n"}, PlainSlides: true},
			want: `
				U: ^fix the bug
				A: call(t1)
				U: result(t1)
				A: ^call(t2)
				U: result(t2)
				A: found it
				U: ^and the tests?
				A: call(t3)
				U: result(t3)
				A: ^call(t4)
				U: result(t4)
			`,
		},
		{
			name: "each todo on the stack: the answer to the call that entered it, and no other of its round",
			src: `
				@p prompt fix the bug
				call t1:Read
				results t1
				call t2:mem t3:Read
				results t2 t3
				push A t2
				call t4:Read
				results t4
				call t5:Read t6:mem
				results t5 t6
				push B t6
				call t7:Read
				results t7
			`,
			opts: ViewOptions{Prompt: "p", CutFrom: []string{"p"}},
			want: `
				U: ^fix the bug
				A: call(t1)
				U: ^result(t1)
				A: call(t2) + call(t3)
				U: ^result(t2) + result(t3)
				A: call(t4)
				U: result(t4)
				A: call(t5) + call(t6)
				U: result(t5) + ^result(t6)
				A: call(t7)
				U: result(t7)
			`,
		},
		{
			name: "a todo entered beside a read in the first round: the read's answer too, on which a slide puts its note once the todo is popped",
			src:  besideARead,
			want: `
				U: ^fix the bug
				A: call(t1) + call(t2)
				U: ^result(t1) + ^result(t2)
				A: call(t3)
				U: result(t3)
			`,
		},
		{
			name: "the same with plain slides: the push's answer serves",
			src:  besideARead,
			opts: ViewOptions{PlainSlides: true},
			want: `
				U: ^fix the bug
				A: call(t1) + call(t2)
				U: result(t1) + ^result(t2)
				A: call(t3)
				U: result(t3)
			`,
		},
		{
			name: "a todo popped is off the stack: its push's round stays as the first, which a slide begins after",
			src: `
				prompt fix the bug
				call t1:mem
				results t1
				push A t1
				call t2:Read
				results t2
				call t3:mem
				results t3
				pop A t3 done
			`,
			want: `
				U: ^fix the bug
				A: call(t1)
				U: ^result(t1)*
				A: call(t3)
				U: result(t3)
			`,
		},
		{
			name: "the push's answer lost: what follows its round",
			src: `
				prompt fix the bug
				call t2:mem t3:Read
				results t3
				push A t2
				call t4:Read
				results t4
			`,
			want: `
				U: ^fix the bug
				A: call(t2) + call(t3)
				U: result(t3) + interrupted(t2)
				A: ^call(t4)
				U: result(t4)
			`,
		},
		{
			name: "a push that names no call: the first reply after it, and the first round, for a slide",
			src: `
				prompt fix the bug
				call t1:Read
				results t1
				push A -
				call t2:Read
				results t2
			`,
			want: `
				U: ^fix the bug
				A: call(t1)
				U: ^result(t1)
				A: ^call(t2)
				U: result(t2)
			`,
		},
		{
			name: "a todo entered before the summary: the first reply after the summary, and its round, for a slide",
			src: `
				prompt fix the bug
				call t1:mem
				results t1
				push A t1
				call t2:Read
				results t2
				summary so far
				notice go on
				call t3:Read
				results t3
				call t4:mem
				results t4
				push B t4
				call t5:Read
				results t5
			`,
			want: `
				U: ^summary(so far) + go on
				A: ^call(t3)
				U: ^result(t3)
				A: call(t4)
				U: ^result(t4)
				A: call(t5)
				U: result(t5)
			`,
		},
		{
			name: "a todo entered before the summary, and a prompt in front of the first reply left: the reply too, since a pop leaves the prompts of its own turn",
			src: `
				prompt fix the bug
				call t1:mem
				results t1
				push A t1
				call t2:mem
				results t2
				push B t2
				summary so far
				notice go on
				call t3:Read
				results t3
				prompt and the tests?
				call t4:mem
				results t4
				pop B t4 done
			`,
			want: `
				U: ^summary(so far) + go on + ^and the tests?
				A: ^call(t4)
				U: ^result(t4)
			`,
		},
		{
			name: "no todo open since before the summary: only a slide begins after it",
			src: `
				prompt fix the bug
				call t1:Read
				results t1
				summary so far
				say on it
				call t3:Read
				results t3
				call t4:Read
				results t4
			`,
			want: `
				U: ^summary(so far)
				A: on it + call(t3)
				U: ^result(t3)
				A: call(t4)
				U: result(t4)
			`,
		},
		{
			name: "after a slide, the next begins at the same place",
			src:  slidOnce,
			want: `
				U: ^fix the bug
				A: call(t1)
				U: ^result(t1)*
				A: call(t3)
				U: result(t3)
			`,
		},
		{
			name: "after a plain slide too: what now follows the anchor's round",
			src:  slidOnce,
			opts: ViewOptions{PlainSlides: true},
			want: `
				U: ^fix the bug
				A: call(t1)
				U: result(t1)
				A: ^call(t3)
				U: result(t3)
			`,
		},
		{
			name: "a question open and a turn that goes on with it: both, the first after a turn stopped in a tool",
			src:  aPrompt,
			opts: ViewOptions{CutFrom: []string{"r", "q"}},
			want: `
				U: ^fix the bug
				A: call(t1)
				U: ^result(t1) + ^how far are you
				A: half way
				U: ^and the rest?
				A: soon
			`,
		},
		{
			name: "a name the conversation no longer has, or that stands behind the summary, flags nothing",
			src: `
				@p prompt fix the bug
				say done
				summary so far
				notice go on
				@s say on it
				@q prompt how far are you
				say half way
				rewind @s
			`,
			opts: ViewOptions{CutFrom: []string{"p", "q", ""}},
			want: `
				U: ^summary(so far) + go on
				A: on it
			`,
		},
		{
			name: "an entry of which nothing is sent: the next block that is",
			src: `
				prompt fix the bug
				say done
				@q prompt
				notice the files changed
				say i see
			`,
			opts: ViewOptions{CutFrom: []string{"q"}},
			want: `
				U: ^fix the bug
				A: done
				U: ^the files changed
				A: i see
			`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, _ := mustView(t, script(t, tt.src), tt.opts)
			if got := renderPoints(msgs); got != tidy(tt.want) {
				t.Errorf("the cut points:\n%s\n--- want ---\n%s", got, tidy(tt.want))
			}
		})
	}
}

// An asked frame on the stack (section 4.1 step 6, spec/DECISIONS.md item
// 486): its pop begins at the first reply after the person's message, so a
// cut point stands there, at the message, which what the pop spares joins,
// and at its push's answer, where a slide inside it begins. Once it is
// popped, nothing before that reply has changed.
func TestCutPointsOfAnAskedFrame(t *testing.T) {
	const asked = `
		prompt fix the bug
		call t1:mem
		results t1
		push fix t1
		say Fixing it.
		@m prompt just print the date
		call t2:Read
		results t2
		call t3:mem
		results t3
		push asked-print t3 @m
		call t4:Bash
		results t4
	`
	msgs, _ := mustView(t, script(t, asked), ViewOptions{})
	want := tidy(`
		U: ^fix the bug
		A: call(t1)
		U: ^result(t1)
		A: Fixing it.
		U: ^just print the date
		A: ^call(t2)
		U: result(t2)
		A: call(t3)
		U: ^result(t3)
		A: call(t4)
		U: result(t4)
	`)
	if got := renderPoints(msgs); got != want {
		t.Errorf("the cut points:\n%s\n--- want ---\n%s", got, want)
	}
	popped, _ := mustView(t, script(t, asked+`
		call t5:mem
		results t5
		pop asked-print t5 printed
	`), ViewOptions{})
	if got, want := render(popped[:5]), render(msgs[:5]); got != want {
		t.Errorf("the pop changed what came before the first reply after the message:\n%s\n--- before ---\n%s", got, want)
	}
}
