package sim

import (
	"bufio"
	"encoding/gob"
	"fmt"
	"os"
	"sort"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
)

// A corpus is kept between the audit's steps in WORK, as corpus.gob (the
// main one) and corpus-NAME.gob (libs, old, deps, since), where the Python
// scripts kept corpus.pkl and corpus-NAME.pkl. The earlier inventory's own
// corpus is a Python pickle and is read as one (ReadPickledCorpus).

type corpusFile struct {
	Paths                        []string
	CoreLines, ExtLines, Generic []uint64
	CoreShK, ExtShK              []int64
	CoreShV, ExtShV              []int32
	CoreBlobs, ExtBlobs          []string
	LPKeys                       []uint64
	LPLens                       []uint8
	LPVals                       []int32
	Stats                        []statEntry
}

type statEntry struct {
	Key  string
	Ints []int
	Sub  []statEntry
	Pair bool
}

func setSlice(m map[uint64]struct{}) []uint64 {
	out := make([]uint64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func strSlice(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func shSlices(m map[int64]int32) ([]int64, []int32) {
	ks := make([]int64, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
	vs := make([]int32, len(ks))
	for i, k := range ks {
		vs[i] = m[k]
	}
	return ks, vs
}

func statsOut(d *py.Dict) []statEntry {
	var out []statEntry
	if d == nil {
		return nil
	}
	for i, k := range d.Keys {
		e := statEntry{Key: fmt.Sprint(k)}
		switch v := d.Vals[i].(type) {
		case py.Tuple:
			e.Pair = true
			for _, x := range v {
				e.Ints = append(e.Ints, toInt(x))
			}
		case *py.Dict:
			e.Sub = statsOut(v)
		default:
			e.Ints = []int{toInt(v)}
		}
		out = append(out, e)
	}
	return out
}

func statsIn(es []statEntry) *py.Dict {
	d := py.NewDict()
	for _, e := range es {
		switch {
		case e.Sub != nil:
			d.Set(e.Key, statsIn(e.Sub))
		case e.Pair:
			t := py.Tuple{}
			for _, x := range e.Ints {
				t = append(t, x)
			}
			d.Set(e.Key, t)
		case len(e.Ints) == 1:
			d.Set(e.Key, e.Ints[0])
		}
	}
	return d
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	}
	return 0
}

// WriteCorpus saves a corpus.
func WriteCorpus(fn string, c *Corpus) error {
	f := corpusFile{
		Paths:     c.Paths,
		CoreLines: setSlice(c.CoreLines), ExtLines: setSlice(c.ExtLines), Generic: setSlice(c.Generic),
		CoreBlobs: strSlice(c.CoreBlobs), ExtBlobs: strSlice(c.ExtBlobs),
		Stats: statsOut(c.Stats),
	}
	f.CoreShK, f.CoreShV = shSlices(c.CoreSh)
	f.ExtShK, f.ExtShV = shSlices(c.ExtSh)
	f.LPKeys = make([]uint64, 0, len(c.LinePaths))
	for k := range c.LinePaths {
		f.LPKeys = append(f.LPKeys, k)
	}
	sort.Slice(f.LPKeys, func(i, j int) bool { return f.LPKeys[i] < f.LPKeys[j] })
	for _, k := range f.LPKeys {
		v := c.LinePaths[k]
		f.LPLens = append(f.LPLens, uint8(len(v)))
		f.LPVals = append(f.LPVals, v...)
	}
	tmp := fn + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(out, 1<<20)
	if err := gob.NewEncoder(w).Encode(&f); err != nil {
		out.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, fn)
}

// ReadCorpus loads a corpus WriteCorpus saved.
func ReadCorpus(fn string) (*Corpus, error) {
	in, err := os.Open(fn)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	var f corpusFile
	if err := gob.NewDecoder(bufio.NewReaderSize(in, 1<<20)).Decode(&f); err != nil {
		return nil, err
	}
	c := &Corpus{Paths: f.Paths, Stats: statsIn(f.Stats)}
	toSet := func(s []uint64) map[uint64]struct{} {
		m := make(map[uint64]struct{}, len(s))
		for _, x := range s {
			m[x] = struct{}{}
		}
		return m
	}
	toStrSet := func(s []string) map[string]struct{} {
		m := make(map[string]struct{}, len(s))
		for _, x := range s {
			m[x] = struct{}{}
		}
		return m
	}
	toSh := func(ks []int64, vs []int32) map[int64]int32 {
		m := make(map[int64]int32, len(ks))
		for i, k := range ks {
			m[k] = vs[i]
		}
		return m
	}
	c.CoreLines, c.ExtLines, c.Generic = toSet(f.CoreLines), toSet(f.ExtLines), toSet(f.Generic)
	c.CoreBlobs, c.ExtBlobs = toStrSet(f.CoreBlobs), toStrSet(f.ExtBlobs)
	c.CoreSh, c.ExtSh = toSh(f.CoreShK, f.CoreShV), toSh(f.ExtShK, f.ExtShV)
	c.LinePaths = make(map[uint64][]int32, len(f.LPKeys))
	at := 0
	for i, k := range f.LPKeys {
		n := int(f.LPLens[i])
		c.LinePaths[k] = f.LPVals[at : at+n : at+n]
		at += n
	}
	return c, nil
}

// ReadPickledCorpus loads a corpus the Python line scan pickled (the
// __dict__ of its Corpus): the earlier inventory's corpus.pkl, which the
// check of the carried files' numbers measures against.
func ReadPickledCorpus(fn string) (*Corpus, error) {
	in, err := os.Open(fn)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	v, err := py.ReadPickle(in)
	if err != nil {
		return nil, err
	}
	top, ok := v.(*py.PDict)
	if !ok {
		return nil, fmt.Errorf("%s: not a pickled dict", fn)
	}
	c := NewCorpus()
	bad := func(what string) error { return fmt.Errorf("%s: %s is not what the line scan pickles", fn, what) }
	for i, k := range top.Keys {
		name, _ := k.(string)
		val := top.Vals[i]
		switch name {
		case "paths":
			l, ok := val.(*py.List)
			if !ok {
				return nil, bad(name)
			}
			for _, x := range l.Items {
				s, _ := x.(string)
				c.Paths = append(c.Paths, s)
			}
		case "core_lines", "ext_lines", "generic":
			s, ok := val.(*py.Set)
			if !ok {
				return nil, bad(name)
			}
			m := map[string]map[uint64]struct{}{"core_lines": c.CoreLines, "ext_lines": c.ExtLines, "generic": c.Generic}[name]
			for _, x := range s.Items {
				u, ok := py.Uint64(x)
				if !ok {
					return nil, bad(name)
				}
				m[u] = struct{}{}
			}
		case "core_sh", "ext_sh":
			d, ok := val.(*py.PDict)
			if !ok {
				return nil, bad(name)
			}
			m := c.CoreSh
			if name == "ext_sh" {
				m = c.ExtSh
			}
			for j, kk := range d.Keys {
				key, ok1 := py.Uint64(kk)
				pid, ok2 := py.Uint64(d.Vals[j])
				if !ok1 || !ok2 {
					return nil, bad(name)
				}
				m[int64(key)] = int32(pid)
			}
		case "core_blobs", "ext_blobs":
			s, ok := val.(*py.Set)
			if !ok {
				return nil, bad(name)
			}
			m := c.CoreBlobs
			if name == "ext_blobs" {
				m = c.ExtBlobs
			}
			for _, x := range s.Items {
				str, _ := x.(string)
				m[str] = struct{}{}
			}
		case "line_paths":
			d, ok := val.(*py.PDict)
			if !ok {
				return nil, bad(name)
			}
			for j, kk := range d.Keys {
				key, ok := py.Uint64(kk)
				s, ok2 := d.Vals[j].(*py.Set)
				if !ok || !ok2 {
					return nil, bad(name)
				}
				pids := make([]int32, 0, len(s.Items))
				for _, x := range s.Items {
					p, _ := py.Uint64(x)
					pids = append(pids, int32(p))
				}
				c.LinePaths[key] = pids
			}
		case "stats":
			if d, ok := val.(*py.PDict); ok {
				c.Stats = pickledStats(d)
			}
		}
	}
	return c, nil
}

func pickledStats(d *py.PDict) *py.Dict {
	out := py.NewDict()
	for i, k := range d.Keys {
		switch v := d.Vals[i].(type) {
		case py.Tuple:
			t := py.Tuple{}
			for _, x := range v {
				t = append(t, toInt(x))
			}
			out.Set(k, t)
		case *py.PDict:
			out.Set(k, pickledStats(v))
		default:
			out.Set(k, toInt(v))
		}
	}
	return out
}

var mainCorpus *Corpus

// MainCorpus is the main corpus, loaded once.
func MainCorpus() *Corpus {
	if mainCorpus == nil {
		mainCorpus = LoadCorpus()
	}
	return mainCorpus
}

// Load is linescan's load(name): a corpus by name and the tier of it that
// is meant. core and ext are the two tiers of the main one; libs, since,
// old and deps are corpora of their own, read with the main one's generic
// reference.
func Load(name string) (*Corpus, string) {
	if name == "core" || name == "ext" {
		return MainCorpus(), name
	}
	fn := Work("corpus-" + name + ".gob")
	c, err := ReadCorpus(fn)
	if err != nil {
		Fail("%s: %v", fn, err)
	}
	c.Generic = MainCorpus().Generic
	return c, "core"
}
