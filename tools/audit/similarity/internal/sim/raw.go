package sim

import (
	"regexp"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
)

var pkgRe = regexp.MustCompile(`^package [` + py.WordClass + `]+$`)

// A RawRun is a run of content lines standing consecutively in one corpus
// file, counted or not: its first and last line, its length in content
// lines, and the corpus file.
type RawRun struct {
	First, Last, N int
	Src            string
}

// RawScan is what the line measures without the generic-Go filter found.
type RawScan struct {
	Rawd, RawdMatch     int
	RawShare            float64
	RawRun, RawRunLines int
	Runs                []RawRun
}

// Raw is linescan's raw(): the distinct long lines (25 characters or more
// and 12 letters or digits, not an import line) and how many stand in the
// corpus, and the runs of content lines that stand consecutively in one
// corpus file and hold at least 4 lines that are not imports or a package
// clause.
func Raw(lines []string, c *Corpus, tier string) RawScan {
	lineset, shmap := c.CoreLines, c.CoreSh
	if tier != "core" {
		lineset, shmap = c.ExtLines, c.ExtSh
	}
	nl, nos := NormLines(lines)
	hs := make([]uint64, len(nl))
	for i, n := range nl {
		hs[i] = H(n)
	}
	longd := map[uint64]struct{}{}
	for i, n := range nl {
		if IsLong(n) {
			longd[hs[i]] = struct{}{}
		}
	}
	var r RawScan
	r.Rawd = len(longd)
	for x := range longd {
		if _, ok := lineset[x]; ok {
			r.RawdMatch++
		}
	}
	r.RawShare = pct(r.RawdMatch, r.Rawd)
	var cidx []int
	for i := range nl {
		if py.Len(nl[i]) >= MinContent {
			cidx = append(cidx, i)
		}
	}
	cov := make([]bool, len(cidx))
	hit := make([]int32, len(cidx))
	for i := range hit {
		hit[i] = -1
	}
	for j := 0; j+K <= len(cidx); j++ {
		pid, ok := shmap[ShingleKey(hs[cidx[j]], hs[cidx[j+1]], hs[cidx[j+2]], hs[cidx[j+3]])]
		if !ok {
			continue
		}
		for t := j; t < j+K; t++ {
			cov[t] = true
			if hit[t] < 0 {
				hit[t] = pid
			}
		}
	}
	for _, ab := range RunsOf(cov) {
		a, b := ab[0], ab[1]
		nonimp := 0
		for t := a; t < b; t++ {
			x := nl[cidx[t]]
			if !IsImportLine(x) && !pkgRe.MatchString(x) && x != "import (" {
				nonimp++
			}
		}
		if nonimp >= 4 {
			r.Runs = append(r.Runs, RawRun{nos[cidx[a]], nos[cidx[b-1]], b - a, c.Paths[hit[a]]})
		}
	}
	for _, run := range r.Runs {
		r.RawRun = max(r.RawRun, run.N)
		r.RawRunLines += run.N
	}
	return r
}
