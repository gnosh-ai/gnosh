#!/bin/sh
# Build the files of a release of gnosh from a commit.
#
#   tools/release/build.sh VERSION [REF [OUTDIR]]
#
# VERSION is the release's version (1.1.0), REF the commit it is built from
# (default HEAD; for a release that is the tag v<VERSION>), and OUTDIR
# where the files go (default dist/release-v<VERSION>). It writes there
#
#   gnosh-<os>-<arch>.gz   the program for each kind of machine, packed
#   release.json           what the release is, which every gnosh reads
#   SHA256SUMS, notes.md   for people: the checksums, and the release's page
#
# and prints the checksums. The source is the commit's own tree, taken with
# git archive: what lies in the working tree is no part of it.
#
# A build is the same bytes wherever it is made: the commit, the Go
# toolchain named in tools/release/GOVERSION, -trimpath, no cgo, and
# nothing of the machine or the hour. So the release GitHub builds when a
# tag is pushed (.github/workflows/release.yml) can be held against a
# build of one's own: the SHA-256 that release.json gives for a program is
# the one this script prints for it. (Held so on 8 December 2026: GitHub's
# build and one on another machine, of one commit, byte for byte.)
#
# One thing of the machine does get into a program unless it is kept out.
# A module gnosh is built with (gnark-crypto, by way of gno) includes an
# assembly file from another folder of itself, and Go writes that file's
# whole path into the program, -trimpath or not: the path of the module
# cache, which is under the home folder of whoever builds. So this script
# keeps the modules at one path on every machine (/tmp/gnosh-release-mod,
# fetched there once and checked against go.sum as ever), and compiles
# into a build cache of its own, new each time: a cache that was used
# before may hold that file compiled under another path, and Go would
# take it as the same.
#
# It compiles gnosh once for each kind of machine. Where Go builds are not
# to run (ARCHITECTURE.md), run it on the machine that builds.
#
# GNOSH_RELEASE_PLATFORMS, when set, names other kinds of machine to build
# for than the four below.
set -eu
cd "$(dirname "$0")/../.."

version=${1:-}
if ! printf '%s\n' "$version" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'; then
	echo "usage: tools/release/build.sh VERSION [REF [OUTDIR]]   (VERSION is three numbers, as 1.1.0)" >&2
	exit 2
fi
ref=${2:-HEAD}
out=${3:-dist/release-v$version}
platforms=${GNOSH_RELEASE_PLATFORMS:-linux-amd64 linux-arm64 darwin-arm64 darwin-amd64}

commit=$(git rev-parse "$ref^{commit}")
short=$(git rev-parse --short=12 "$commit")
when=$(TZ=UTC0 git show -s --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd "$commit")

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/src" "$out"
out=$(cd "$out" && pwd)
git archive "$commit" | tar -x -C "$work/src"

# The list of its own changes that a build for installing carries
# (internal/buildinfo).
git log --format='%h %s' --abbrev=12 -80 "$commit" >"$work/src/internal/buildinfo/changes.txt"

# The releases before this one, the oldest first, each as its version and
# its tag. The first was tagged v1 and is 1.0.0; every later one is tagged
# with its three numbers. (A tag on this very commit is this release's.)
git tag --merged "$commit" |
	sed -n -e 's/^v1$/1.0.0 v1/p' -e 's/^v\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)$/\1 v\1/p' |
	sort -t. -k1,1n -k2,2n -k3,3n |
	while read -r number tag; do
		if [ "$(git rev-parse "$tag^{commit}")" != "$commit" ]; then
			echo "$number $tag"
		fi
	done >"$work/before"
# The release's place in the row of releases: the one number the gnosh of
# the first release knows a release by, which release.json still gives.
count=$(($(wc -l <"$work/before") + 1))
last=$(tail -n 1 "$work/before" | cut -d' ' -f2)

# What the release has that the one before it had not, for release.json.
if [ -n "$last" ]; then
	if [ "$count" = 2 ]; then
		echo "This is gnosh $version. The gnosh of the first release knows a release by a whole number only, and shows this one as \"gnosh 2\"." >"$work/changes"
	fi
	git log --format=%s "$last..$commit" >>"$work/changes"
else
	echo "The first release of gnosh." >"$work/changes"
fi

GOTOOLCHAIN=${GNOSH_RELEASE_GO:-$(cat "$work/src/tools/release/GOVERSION")}
export GOTOOLCHAIN
export CGO_ENABLED=0
export GOMODCACHE=/tmp/gnosh-release-mod
export GOCACHE="$work/cache"
# What goes into the build, said first: of two builds that came out as
# other bytes, one of these lines differs.
sum() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum | cut -c1-16
	else
		shasum -a 256 | cut -c1-16
	fi
}
{
	echo "build: source $(git archive "$commit" | sum), its list of changes $(sum <"$work/src/internal/buildinfo/changes.txt"), commit time $when"
	echo "build: $(go version), modules at $(go env GOMODCACHE): $(cd "$work/src" && go list -m all | sum)"
} >&2
stamp=github.com/gnosh-ai/gnosh/internal/buildinfo
for p in $platforms; do
	echo "build: gnosh $version for $p, from $short, with $GOTOOLCHAIN" >&2
	(cd "$work/src" && GOOS=${p%-*} GOARCH=${p#*-} go build -trimpath -buildvcs=false \
		-ldflags "-X $stamp.BuildID=$short -X $stamp.BuildTime=$when -X $stamp.Release=$version" \
		-o "$out/gnosh-$p" .)
	gzip -9 -n -c "$out/gnosh-$p" >"$out/gnosh-$p.gz"
done
(cd "$work/src" && go run ./tools/release/manifest -version "$version" -count "$count" -commit "$commit" \
	-time "$when" -go "$(go env GOVERSION)" -changes "$work/changes" -dir "$out")
# The release holds the programs packed; unpacked they were there to be
# measured.
for p in $platforms; do
	rm -f "$out/gnosh-$p"
done
cat "$out/SHA256SUMS"
