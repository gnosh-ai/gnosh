package main

import (
	"reflect"
	"testing"
)

func TestHumpsAndWords(t *testing.T) {
	for in, want := range map[string][]string{
		"HTTPServer": {"HTTP", "Server"}, "baseURL": {"base", "URL"}, "v2Model": {"v", "2", "Model"},
		"@x": {"@", "x"}, "ABc": {"A", "Bc"}, "": nil, "--": nil,
	} {
		if got := humps(in); !reflect.DeepEqual(got, want) {
			t.Errorf("humps(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string][]string{
		"--base-url": {"base", "url"}, "GNOSH_DATA_DIR": {"@", "data", "dir"}, "maxOutputTokens": {"max", "output", "tokens"},
		"$HTTP_PROXY": {"http", "proxy"},
	} {
		if got := wordsOf(in); !reflect.DeepEqual(got, want) {
			t.Errorf("wordsOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFold(t *testing.T) {
	if fold("--base-url") != "baseurl" || fold("baseUrl") != "baseurl" || fold("base_url") != "baseurl" {
		t.Errorf("fold does not set spelling aside")
	}
	if fold("GNOSH_X") != fold("CRUSH_X") || fold(".gnosh") != ".@" || fold("gnosh") != "@" {
		t.Errorf("fold of the brand: %q %q %q", fold("GNOSH_X"), fold(".gnosh"), fold("gnosh"))
	}
}

func TestFromWords(t *testing.T) {
	for in, want := range map[string]string{
		`fromPlain + ", after the --data-dir flag"`: "plain words, after the --data-dir flag",
		`fromClaudeCode`:  "Claude Code",
		`""`:              "",
		`fromOther`:       "fromOther",
		`something else`:  "something else",
		`fromAPIs + "\""`: `provider APIs"`,
	} {
		if got := fromWords(in); got != want {
			t.Errorf("fromWords(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestBoundedSearches(t *testing.T) {
	got := findAllBounded(tagRe, `xjson:"a" json:"b,omitempty" env:"C"`)
	if len(got) != 2 || got[0][2] != "b,omitempty" || got[1][1] != "env" {
		t.Errorf("tags = %q", got)
	}
	if m := searchBounded(idRe, `grid: "x", id: "y"`); m == nil || m[1] != "y" {
		t.Errorf("id = %q", m)
	}
	if m := findAllBounded(useRe, `xUse: "a" Use: "b-c"`); len(m) != 1 || m[0][1] != "b-c" {
		t.Errorf("use = %q", m)
	}
}

func TestInCC(t *testing.T) {
	cc := []ccFile{{"a.md", "use --session-id here"}, {"b.md", "use --session."}, {"c.md", "model_x and model"}}
	if got := inCC("--session", cc); !reflect.DeepEqual(got, []string{"b.md"}) {
		t.Errorf("inCC(--session) = %q", got)
	}
	if got := inCC("model", cc); !reflect.DeepEqual(got, []string{"c.md"}) {
		t.Errorf("inCC(model) = %q", got)
	}
}

func TestJSONString(t *testing.T) {
	esc := "\"a\\" + "u00e9\\" + "ud83d\\" + "ude00\""
	for in, want := range map[string]string{`"plain"`: "plain", `"a\"b\\c\/"`: `a"b\c/`, esc: "a\U000000e9\U0001f600", ` "x" `: "x"} {
		if got, ok := jsonString(in); !ok || got != want {
			t.Errorf("jsonString(%s) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{`"\x41"`, `"a"b`, `"\a"`, "\"tab\there\"", `"open`, `123`} {
		if _, ok := jsonString(in); ok {
			t.Errorf("jsonString(%s) read what Python's json refuses", in)
		}
	}
}

func TestSchemaNamesKeepsOrder(t *testing.T) {
	var found []string
	v, err := parseJSON(`{"enum": ["b", ""], "properties": {"z": {"type": "string"}, "a": {"enum": ["x"]}, "z": {"properties": {"k": {}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	schemaNames(v, &found)
	if want := []string{"z", "k", "a", "x", "b"}; !reflect.DeepEqual(found, want) {
		t.Errorf("schema names = %q, want %q", found, want)
	}
}
