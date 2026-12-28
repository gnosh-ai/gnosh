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
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Scrub takes an erasure out of a copy of mem's text: the lines naming
// what was forgotten go, a goal renamed for a secret in its name is named
// anew, and each erased text, as typed or Go-quoted, gives way; a text too
// short to be told from others is left.
func TestMemErasureScrub(t *testing.T) {
	t.Parallel()
	e := MemErasure{
		Texts:   map[string]string{"plan the surprise party": "(forgotten)", "sk-live-4f\"9c": "(redacted)", "tea": "(forgotten)"},
		Names:   []string{"plan-surprise-party"},
		Renamed: map[string]string{"call-555-0199": "forgotten-2"},
	}
	block := "<mem>\n- `plan-surprise-party` \"plan the surprise party\" (0/2 done)\n  next: `plan-surprise-party/1` \"book it\"\n- `call-555-0199` \"call (redacted)\"\n- `make-tea` \"make tea\"\n</mem>"
	require.Equal(t, "<mem>\n- `forgotten-2` \"call (redacted)\"\n- `make-tea` \"make tea\"\n</mem>", e.Scrub(block))
	require.Equal(t, "the key is (redacted) and (redacted)", e.Scrub("the key is sk-live-4f\"9c and sk-live-4f\\\"9c"))
	require.Equal(t, "(forgotten), first", e.Scrub("plan the surprise party, first"))
	require.Equal(t, []string{"sk-live-4f\"9c"}, e.Secrets())
}

// What was said in a chat tells of something forgotten when it says it, whatever
// stands between the words, and not when it has some of the same words. A message
// of the user's is found by its words, whatever mem wrote around them.
func TestMemErasureTeller(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	long := "Please " + strings.Repeat("look at the ring for Ana again, ", 40) + "and say so"
	title, note, _ := askTitle(long, at)
	require.NotEmpty(t, note)
	short, _, _ := askTitle("where is\nthe ring", at)
	e := MemErasure{Texts: map[string]string{
		"Buy a ring for Ana": memForgotten, "no longer needed": memForgotten, "postgres": memForgotten, "2027-03-14": memForgotten, "4711": memForgotten,
		title: memForgotten, note: memForgotten, short: memForgotten, askWere + "Shall we elope to Corsica?": memForgotten,
		"The launch is on the 9th of March.": memForgotten, "больше не нужно": memForgotten, "купить кольцо для Анны": memForgotten,
		"もう必要ない": memForgotten, "アナに指輪を買う": memForgotten, "अंगूठी दिन में खरीदनी है": memForgotten,
		"发布日期是3月9日在旧港口": memForgotten, "발사일은 3월 9일 옛 항구에서": memForgotten, "サーバーを止める": memForgotten,
		"kz-live-4f\"9c": memRedacted, "Open sesame, said the king": memRedacted,
	}, Names: []string{"port", "trips/elope-to-corsica-in-may", "harbour/launch/ninth"}}
	tells := e.Teller()
	for text, want := range map[string]bool{
		"please buy a ring\n  for Ana today":                true,
		"I will buy a ring for Anatole":                     true, // (a longer word is no reason to show it)
		"a ring for Ana":                                    false,
		"A second coat is no longer needed on the saucer.":  false,
		"No longer needed":                                  true,
		"docker run postgres:16":                            false,
		"postgres":                                          true,
		"The kiln is booked for 2027-03-14.":                false,
		"The PIN of the door is 4711.":                      false,
		"4711":                                              false, // (mem redacts none that short either)
		long:                                                true,
		"She wrote: " + strings.ToUpper(long):               true,
		"Please look at the ring":                           false,
		"Where is the ring":                                 true,
		"where is the ring now?":                            false,
		"shall we elope to Corsica? she asked":              true,
		"Pushed `trips/elope-to-corsica-in-may`.":           true,
		"on elope-to-corsica-in-may now":                    true,
		"Set `port` in kettle.toml":                         false,
		"the key is kz-live-4f\"9c":                         false, // (SecretIn)
		"OPEN sesame,\nsaid the king":                       true,
		"It is kept as `harbour/launch/ninth`.":             true,
		"It is on the ninth.":                               false,
		"":                                                  false,
		"So the launch is on the **9th of March**, at two.": true,
		"The launch is on the 9th of May.":                  false,
		"Второй слой больше не нужно наносить.":   false,
		"Больше не нужно!":                        true,
		"Надо купить «кольцо» для Анны, сегодня.": true,
		"二度目の釉薬はもう必要ない。":                          false,
		"今日アナに指輪を買うつもりです。":                        true,
		"アナに**指輪**を買う。":                           true,
		"发布日期是 **3 月 9 日**，在旧港口。":                 true,
		"发布日期是3月10日，在旧港口。":                        false,
		"발사일은 3 월 9 일, 「옛 항구」에서.":                 true,
		"今夜サーバーを止める予定です。":                         true,
		"Buy a ring ❤️ for Ana.":                  true,
		"✔️ Postgres":                             true,
		"तो अंगूठी दिन में खरीदनी है।":            true,
		"तो अंगूठी दीन में खरीदनी है।":            false,
	} {
		require.Equal(t, want, tells(text), "%.60q", text)
	}
	require.False(t, MemErasure{Texts: map[string]string{"4711": memForgotten}}.Teller()(""))

	secret := MemErasure{Texts: map[string]string{"Kz live 4f\"9c": memRedacted, "short": memRedacted, "Buy a ring for Ana": memForgotten}}
	for text, want := range map[string]bool{
		"it is Kz live 4f\"9c.":           true,
		`mem.Fact("k", "Kz live 4f\"9c")`: true,
		"pushed `rotate-kz-live-4f-9c`":   true,
		"it is kz live":                   false,
		"short, and Buy a ring for Ana":   false,
	} {
		require.Equal(t, want, secret.SecretIn(text), text)
	}
}

// A forget and a redact say what they erased, for gnosh's own copies.
func TestMemHostSaysWhatItErased(t *testing.T) {
	t.Parallel()
	h := newTestMemHost(t, t.TempDir())
	memOK(t, h, `mem.Todo("plan the surprise party").Todo("book Moonlight Hall")`)
	memOK(t, h, `mem.Note("plan-surprise-party/book-moonlight-hall", "the deposit is 200")`)
	memOK(t, h, `mem.Drop("plan-surprise-party", "called off")`)
	memOK(t, h, `mem.Fact("phone/alice", "555-0142 ext 9")`)
	res := memOK(t, h, `mem.Forget("plan-surprise-party")`)
	require.NotNil(t, res.Erased)
	require.Equal(t, map[string]string{"plan-surprise-party": "forgotten-1", "plan-surprise-party/book-moonlight-hall": "forgotten-1/forgotten-2"}, res.Erased.Renamed)
	require.ElementsMatch(t, []string{"plan-surprise-party", "plan-surprise-party/book-moonlight-hall"}, res.Erased.Names)
	for _, text := range []string{"plan the surprise party", "book Moonlight Hall", "the deposit is 200", "called off"} {
		require.Equal(t, "(forgotten)", res.Erased.Texts[text], text)
	}
	res = memOK(t, h, `mem.Forget("phone/alice")`)
	require.Equal(t, []string{"phone/alice"}, res.Erased.Names)
	require.Equal(t, "(forgotten)", res.Erased.Texts["555-0142 ext 9"])

	memOK(t, h, `mem.Fact("deploy", "use the key kz-live-4f9a2c")`)
	res, err := h.call(context.Background(), memRequest{Code: `mem.Redact("kz-live-4f9a2c")`, User: true})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"kz-live-4f9a2c": "(redacted)"}, res.Erased.Texts)
	require.Nil(t, memOK(t, h, `mem.Show()`).Erased, "a read erases nothing")
}
