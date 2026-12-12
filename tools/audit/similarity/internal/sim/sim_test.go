package sim

import "testing"

func TestNormAndBrand(t *testing.T) {
	for in, want := range map[string]string{
		"  return   crush.New()\t ": "return @.New()",
		"GNOSH_X CrAsH klashy":      "@_X @ @y",
		"\U0000212alash \U0000017f": "@ \U0000017f",
		"   ":                       "",
		"cru\U0000017fh":            "@",
	} {
		if got := Norm(in); got != want {
			t.Errorf("Norm(%q) = %q, want %q", in, got, want)
		}
	}
	if !HasBrand("x Crush") || HasBrand("crus h") {
		t.Errorf("HasBrand")
	}
}

func TestImportLine(t *testing.T) {
	for in, want := range map[string]bool{
		`"fmt"`: true, `f "fmt"`: true, `. "fmt"`: true, `_ "embed"`: true, `x.y "a/b"`: true, "\U000000e9 \"a\"": false, "x\U000000e9 \"a\"": true,
		`"a b"`: false, `fmt`: false, `"fmt" // c`: false, `""`: false, `x  "a"`: false,
	} {
		if got := IsImportLine(in); got != want {
			t.Errorf("IsImportLine(%q) = %v", in, got)
		}
	}
}

func TestSplitExt(t *testing.T) {
	for in, want := range map[string]string{
		"a/b.go": ".go", "a/.gitignore": "", "a/..b": "", "a.b/c": "", "x.tar.gz": ".gz", "a/x.": ".",
	} {
		if got := SplitExt(in); got != want {
			t.Errorf("SplitExt(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScanLines(t *testing.T) {
	c := NewCorpus()
	src := []string{
		"package demo",
		"func Alpha(beta int) int { return beta * 2 + gamma }",
		"func Delta(epsilon string) string { return epsilon + zeta }",
		"func Theta(iota []byte) []byte { return append(iota, kappa...) }",
		"func Lambda(mu map[string]int) int { return len(mu) + nu }",
		"func Omicron(pi float64) float64 { return pi * rho * sigma }",
	}
	c.Paths = append(c.Paths, "base:demo.go")
	c.Add(src, 0, true)
	r := ScanLines(append([]string{"// a comment that is long enough to be counted here"}, src...), c, true)
	// The package clause is a content line of 12 characters, so the counted
	// run is it and the five functions after it, lines 2 to 7.
	if r.Sigd != 6 || r.Tier["core"].SigdMatch != 5 || r.Tier["core"].SrunLongest != 6 || r.BestSrc != "base:demo.go" {
		t.Errorf("scan = %+v %+v", r, r.Tier["core"])
	}
	if got := r.Col("core_sigd_pct"); got != "83.3" {
		t.Errorf("core_sigd_pct = %s", got)
	}
	if got := r.Tier["core"].SR; len(got) != 1 || got[0].First != 2 || got[0].Last != 7 || got[0].W != 5 {
		t.Errorf("runs = %+v", got)
	}
}
