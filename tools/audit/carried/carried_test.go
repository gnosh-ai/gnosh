package main

import (
	"strings"
	"testing"
)

func TestGoStrings(t *testing.T) {
	src := "package x\n\nimport (\n\t\"fmt\"\n\tlock \"example.com/lock\" // a comment\n)\n\nimport \"os\"\n\n" +
		"// \"not a string\" in a comment\n/* nor \"this\" */\n" +
		"var a = \"tab\\there\\n\" + `raw\r\nline` // r\n" +
		"var b = '\"'\nvar c = '\\''\n" +
		"type T struct { F int `json:\"f,omitempty\"` }\n" +
		"var d = \"\\x41\\101\\u00e9\\U0001F600\"\n" +
		"func importer() { _ = \"after\" }\n"
	got := goStrings(src, "x.go")
	want := []string{"tab\there\n", "raw\nline", `json:"f,omitempty"`, "AA\u00e9\U0001F600", "after"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("goStrings = %q\nwant        %q", got, want)
	}
}

func TestComma(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1499963: "1,499,963", -1234: "-1,234"} {
		if got := comma(n); got != want {
			t.Errorf("comma(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestBenchKept(t *testing.T) {
	orig := []byte("a\nb\n\nc\nd\n")
	here := []byte("a\nb\nnew\n\nc\nd\n")
	r := benchKept(orig, here)
	// The original's six lines (the last is empty) stand in two runs: a, b
	// and then the blank line, c, d and the empty end.
	if len(r.Blocks) != 2 || r.Blocks[0][0] != 1 || r.Blocks[0][1] != 2 || r.Blocks[1][0] != 3 || r.Blocks[1][1] != 4 {
		t.Fatalf("blocks = %v", r.Blocks)
	}
	if r.Lines != 4 || r.Kept != 4 {
		t.Errorf("lines %d, kept %d", r.Lines, r.Kept)
	}
	js := keptJSON(map[string]keptRecord{"f": r})
	if !strings.HasPrefix(js, "{\n\"f\": {\n\"blocks\": [\n[\n1,\n2,\n\"") || !strings.HasSuffix(js, "\"kept\": 4,\n\"lines\": 4\n}\n}") {
		t.Errorf("keptJSON = %s", js)
	}
}

func TestSummaryAndTables(t *testing.T) {
	rows := []summaryRow{{"GNOMEM.md", "carried with changes", 56358}, {"internal/gnovm/stdlibs/VERSION", "third-party", 1000}}
	s := summary(rows)
	if s[2] != "| `GNOMEM.md`: mem's own documentation, at the repository root: a carried test reads it | 1 | 56,358 | 1 carried with changes |" {
		t.Errorf("summary row = %s", s[2])
	}
	if last := s[len(s)-1]; last != "| **all** | **2** | **57,358** | 1 carried with changes (56,358 bytes), 1 third-party (1,000 bytes) |" {
		t.Errorf("summary total = %s", last)
	}
	if got := toolsTable(); len(got) != 2+len(tools) || !strings.HasPrefix(got[2], "| `internal/gnovm/tools/closecheck_test.go` |") {
		t.Errorf("tools table = %q", got)
	}
}
