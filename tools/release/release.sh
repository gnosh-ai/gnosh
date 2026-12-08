#!/bin/sh
# Make a release of gnosh: the next number, of GitHub's main as it stands.
#
#   tools/release/release.sh [-n] [NUMBER]
#
# A release is made when Jae says so, and by whoever he tells: a Claude
# session, or a gnosh on one of his machines. This is all there is to do.
# It fetches main and the tags from the remote (origin), takes the next
# number after the newest tag v<N>, lists what changed since that tag, and
# pushes the tag v<NUMBER> on main's commit, with the list as its message.
# -n shows the number and the list and tags nothing.
#
# The pushed tag is the release's start, not the release: GitHub then
# builds the programs from the tag and publishes them
# (.github/workflows/release.yml, a few minutes), and from then on every
# gnosh that runs learns of it within twenty minutes, says so, and asks
# its person before it fetches anything.
#
# What is released is what is on GitHub's main, whatever the checkout this
# runs in holds: commit and push first. Run the whole check on that commit
# first too (tools/dev/remote-ci.sh): the release is built, not tested.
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

git fetch -q --tags "$remote" main
commit=$(git rev-parse "refs/remotes/$remote/main^{commit}")

last=0
for t in $(git tag -l 'v[0-9]*'); do
	n=${t#v}
	case "$n" in
	*[!0-9]* | 0*) continue ;;
	esac
	if [ "$n" -gt "$last" ]; then
		last=$n
	fi
done
next=$((last + 1))
if [ -n "${1:-}" ] && [ "$1" != "$next" ]; then
	echo "release: the next release is gnosh $next (the newest is $last), not $1" >&2
	exit 2
fi

if [ "$last" -ge 1 ]; then
	if [ "$(git rev-parse "v$last^{commit}")" = "$commit" ]; then
		echo "release: $remote/main is the commit gnosh $last was made from, so there is nothing to release" >&2
		exit 1
	fi
	if ! git merge-base --is-ancestor "v$last" "$commit"; then
		echo "release: gnosh $last is not in the history of $remote/main, so main is not the line the releases are made from. Nothing was tagged." >&2
		exit 1
	fi
	changes=$(git log --format='- %s' "v$last..$commit")
else
	changes="- The first release of gnosh."
fi

echo "gnosh $next: $remote/main at $(git rev-parse --short=12 "$commit"), of $(git show -s --format=%cs "$commit")"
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
