#!/bin/sh
# Vercel's ignoreCommand for the app, docs-site and site projects: exit 0 skips the build, any other exit builds or
# fails it, so this exits 1 (build) whenever it cannot tell. Vercel clones shallowly, so the last deployed commit
# ($VERCEL_GIT_PREVIOUS_SHA) is often missing; fetch it, and build when that fails.
#
#   scripts/vercel-ignore.sh <pathspec>...   paths relative to the project's root directory
prev="$VERCEL_GIT_PREVIOUS_SHA"
[ -n "$prev" ] || exit 1
git cat-file -e "$prev^{commit}" 2>/dev/null || git fetch -q --depth=1 origin "$prev" 2>/dev/null || exit 1
git diff --quiet "$prev" HEAD -- "$@" && exit 0
exit 1
