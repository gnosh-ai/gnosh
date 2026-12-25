package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestArchitectureNamesEveryPackage fails when a package is added and the
// table of packages in ARCHITECTURE.md does not name it, or when one goes
// and the table still does.
func TestArchitectureNamesEveryPackage(t *testing.T) {
	doc, err := os.ReadFile("ARCHITECTURE.md")
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	name := regexp.MustCompile("`(internal/[^`]+)`")
	for _, line := range strings.Split(string(doc), "\n") {
		if strings.HasPrefix(line, "| `") {
			for _, m := range name.FindAllStringSubmatch(line, -1) {
				named[m[1]] = true
			}
		}
	}
	there := map[string]bool{}
	err = filepath.WalkDir("internal", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			there[filepath.ToSlash(filepath.Dir(path))] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range slices.Sorted(maps.Keys(there)) {
		if !named[p] {
			t.Errorf("ARCHITECTURE.md's table does not name the package %s", p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(named)) {
		if !there[p] {
			t.Errorf("ARCHITECTURE.md's table names %s, which is no package", p)
		}
	}
}
