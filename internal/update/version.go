package update

import (
	"fmt"
	"regexp"
	"strconv"
)

// Version is the number of a release, as semantic versioning writes one:
// major, minor and patch, "1.2.0". A release that only mends is the next
// patch, one that adds is the next minor, and the major number moves when
// Jae says a release is that large. The zero Version is no release.
//
// (Jae, 8 December 2026, of the whole numbers the first release was
// numbered with: "shouldn't it be like... minor version numbers?", and
// "yeah use semver".)
type Version struct {
	Major, Minor, Patch int
}

// versionRe is a version as a release writes it: three whole numbers with
// dots between them, none with a zero in front, nothing before or after.
var versionRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

// ParseVersion reads a version written as "1.2.0".
func ParseVersion(s string) (Version, error) {
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("%q is no version of the form 1.2.0", s)
	}
	var v Version
	v.Major, _ = strconv.Atoi(m[1])
	v.Minor, _ = strconv.Atoi(m[2])
	v.Patch, _ = strconv.Atoi(m[3])
	if v.IsZero() {
		return Version{}, fmt.Errorf("0.0.0 is no release's version")
	}
	return v, nil
}

// String writes the version as "1.2.0".
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// IsZero reports whether v is no release.
func (v Version) IsZero() bool {
	return v == Version{}
}

// Compare is below zero when v is the older version, above zero when it is
// the newer one, and zero when the two are the same.
func (v Version) Compare(w Version) int {
	switch {
	case v.Major != w.Major:
		return v.Major - w.Major
	case v.Minor != w.Minor:
		return v.Minor - w.Minor
	}
	return v.Patch - w.Patch
}

// Next is the version of the release after v: the next patch, minor or
// major one, as kind says ("patch", "minor", "major").
func (v Version) Next(kind string) (Version, error) {
	switch kind {
	case "patch":
		return Version{v.Major, v.Minor, v.Patch + 1}, nil
	case "minor":
		return Version{v.Major, v.Minor + 1, 0}, nil
	case "major":
		return Version{v.Major + 1, 0, 0}, nil
	}
	return Version{}, fmt.Errorf("%q is no kind of release: patch, minor or major", kind)
}
