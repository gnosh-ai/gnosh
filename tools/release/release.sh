#!/bin/sh
# Make a release of gnosh: the next version, of GitHub's main as it stands.
#
#   tools/release/release.sh [-n] [minor|patch|major|X.Y.Z]
#
# A release is made when Jae says so, and by whoever he tells: a Claude
# session, or a gnosh on one of his machines. This is all there is to do.
# It fetches main and the tags from the remote (origin), takes the version
# after the newest release's, lists what changed since that release, and
# pushes the tag v<VERSION> on main's commit, with the list as its message.
# -n shows the version and the list and tags nothing.
#
# Versions are semantic versions, X.Y.Z. With nothing said the release is
# the next minor one (1.1.0 after 1.0.3): gnosh gained something. "patch"
# is for a release that only mends (1.0.4), and "major" for the day Jae
# calls a release that (2.0.0). A version written out is taken as it is,
# when it is newer than the newest. The first release was tagged v1, and is
# 1.0.0.
#
# The pushed tag is the release's start, not the release: GitHub then
# builds the programs from the tag and publishes them
# (.github/workflows/release.yml, about three minutes), and from then on
# every gnosh that runs learns of it within twenty minutes, says so, and
# asks its person before it fetches anything.
#
# What is released is what is on GitHub's main, whatever the checkout this
# runs in holds: commit and push first. Run the whole check on that commit
# first too (tools/dev/remote-ci.sh): the release is built, not tested.
# And see whether a newer Go of the same line is out (https://go.dev/dl): it
# mends known flaws, and tools/release/GOVERSION is raised by hand.
# A change that is no release needs none of this: it is pushed to main as
# ever, and no gnosh is told.
#
# GNOSH_RELEASE_REMOTE, when set, names another remote than origin.
set -eu
cd "$(dirname "$0")/../.."

remote=${GNOSH_RELEASE_REMOTE:-origin}
dry=0
if [ "${1:-}" = "-n" ]; then
	dry=1
	shift
fi
kind=${1:-minor}

git fetch -q --tags "$remote" main
commit=$(git rev-parse "refs/remotes/$remote/main^{commit}")

# The newest release, as its version and its tag (v1 is 1.0.0).
newest=$(git tag |
	sed -n -e 's/^v1$/1.0.0 v1/p' -e 's/^v\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)$/\1 v\1/p' |
	sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
last=${newest#* }
number=${newest% *}
major=0
minor=0
patch=0
if [ -n "$newest" ]; then
	major=${number%%.*}
	rest=${number#*.}
	minor=${rest%%.*}
	patch=${rest#*.}
fi

case "$kind" in
minor) next=$major.$((minor + 1)).0 ;;
patch) next=$major.$minor.$((patch + 1)) ;;
major) next=$((major + 1)).0.0 ;;
*)
	if ! printf '%s\n' "$kind" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'; then
		echo "usage: tools/release/release.sh [-n] [minor|patch|major|X.Y.Z]   ($kind is none of them)" >&2
		exit 2
	fi
	next=$kind
	if [ -n "$newest" ] && [ "$(printf '%s\n%s\n' "$number" "$next" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)" != "$next" ] || [ "$next" = "$number" ]; then
		echo "release: $next is not after $number, the newest release" >&2
		exit 2
	fi
	;;
esac
if [ -z "$newest" ] && [ "$kind" = minor ]; then
	next=1.0.0
fi

if [ -n "$newest" ]; then
	if [ "$(git rev-parse "$last^{commit}")" = "$commit" ]; then
		echo "release: $remote/main is the commit gnosh $number was made from, so there is nothing to release" >&2
		exit 1
	fi
	if ! git merge-base --is-ancestor "$last" "$commit"; then
		echo "release: gnosh $number is not in the history of $remote/main, so main is not the line the releases are made from. Nothing was tagged." >&2
		exit 1
	fi
	changes=$(git log --format='- %s' "$last..$commit")
else
	changes="- The first release of gnosh."
fi

echo "gnosh $next (after ${number:-none}): $remote/main at $(git rev-parse --short=12 "$commit"), of $(git show -s --format=%cs "$commit")"
echo "$changes"
if [ "$dry" = 1 ]; then
	echo "(-n: nothing was tagged)"
	exit 0
fi
git tag -a "v$next" -m "gnosh $next" -m "$changes" "$commit"
git push "$remote" "v$next"
url=$(git remote get-url "$remote" | sed -e 's#^git@github.com:#https://github.com/#' -e 's#\.git$##')
echo "The tag v$next is pushed. GitHub builds the programs now: $url/actions"
echo "When that is done the release is at $url/releases/tag/v$next, and every gnosh that runs tells its person of it within twenty minutes."
