#!/bin/sh
# Build the files of a release of gnosh from a commit.
#
#   tools/release/build.sh VERSION [REF [OUTDIR]]
#
# VERSION is the release's number (1, 2, 3), REF the commit it is built
# from (default HEAD; for a release that is the tag v<VERSION>), and OUTDIR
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
case "$version" in
'' | *[!0-9]* | 0*)
	echo "usage: tools/release/build.sh VERSION [REF [OUTDIR]]   (VERSION is a whole number: 1 for the first release)" >&2
	exit 2
	;;
esac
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
# (internal/buildinfo), and what the release has that the one before it
# had not, for release.json.
git log --format='%h %s' --abbrev=12 -80 "$commit" >"$work/src/internal/buildinfo/changes.txt"
before=$((version - 1))
if [ "$before" -ge 1 ]; then
	if ! git rev-parse -q --verify "refs/tags/v$before^{commit}" >/dev/null; then
		echo "build: there is no tag v$before here, so what gnosh $version changes cannot be listed (git fetch --tags)" >&2
		exit 1
	fi
	git log --format=%s "v$before..$commit" >"$work/changes"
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
(cd "$work/src" && go run ./tools/release/manifest -version "$version" -commit "$commit" -time "$when" \
	-go "$(go env GOVERSION)" -changes "$work/changes" -dir "$out")
# The release holds the programs packed; unpacked they were there to be
# measured.
for p in $platforms; do
	rm -f "$out/gnosh-$p"
done
cat "$out/SHA256SUMS"
