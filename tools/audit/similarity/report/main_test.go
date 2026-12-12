package main

import (
	"reflect"
	"testing"

	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

func TestQuantileText(t *testing.T) {
	// q() of no values is the integer 0, which fmt() writes as "0".
	if got := qf(nil, 50); got != "0" {
		t.Errorf("qf(nil) = %q", got)
	}
	if got := qf([]float64{0.25, 12.35, 3}, 50); got != "3.0" {
		t.Errorf("qf = %q", got)
	}
	if got := qf([]float64{0.25}, 95); got != "0.2" {
		t.Errorf("qf(0.25) = %q, want %%.1f's half-even 0.2", got)
	}
}

func TestSetnameAndOrder(t *testing.T) {
	for want, r := range map[string]sim.Row{
		"new code":                           {"set": "new-tree", "group": "new", "kind": "code"},
		"new: go.mod, go.sum and the like":   {"set": "new-tree", "group": "new", "kind": "other"},
		"carried with larger changes: doc":   {"set": "new-tree", "group": "carried-bench", "kind": "doc"},
		"ctl:gh":                             {"set": "ctl:gh", "group": "control", "kind": "code"},
		"third-party":                        {"set": "new-tree", "group": "third-party", "kind": "code"},
		"carried: testdata":                  {"set": "new-tree", "group": "carried", "kind": "testdata"},
		"new: documents":                     {"set": "new-tree", "group": "new", "kind": "doc"},
		"cal:crush-modified":                 {"set": "cal:crush-modified", "group": "calibration", "kind": "code"},
		"carried with larger changes":        {"set": "new-tree", "group": "carried-tools", "kind": "code"},
		"new: prompt texts":                  {"set": "new-tree", "group": "new", "kind": "prompt"},
		"carried":                            {"set": "new-tree", "group": "carried", "kind": "code"},
		"new: test data":                     {"set": "new-tree", "group": "new", "kind": "testdata"},
		"third-party: other":                 {"set": "new-tree", "group": "third-party", "kind": "other"},
		"carried with larger changes: code2": {"set": "new-tree", "group": "carried-tools", "kind": "code2"},
	} {
		if got := setname(r); got != want {
			t.Errorf("setname(%v) = %q, want %q", r, got, want)
		}
	}
	names := map[string][]sim.Row{"ctl:b": nil, "cal:a": nil, "carried": nil, "new code": nil, "zeta": nil, "ctl:a": nil, "alpha": nil}
	if got := order(names); !reflect.DeepEqual(got, []string{"new code", "carried", "alpha", "zeta", "ctl:a", "ctl:b", "cal:a"}) {
		t.Errorf("order = %q", got)
	}
}
