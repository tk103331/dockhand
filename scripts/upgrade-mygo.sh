#!/usr/bin/env bash
# upgrade-mygo.sh bumps github.com/egoist/mygo and then runs the same checks
# CI runs, so a bump that breaks the build stops here instead of on a branch.
# It never commits; it prints what to do next.
#
# The bump is a module requirement change: MyGo has no upgrade command and
# `go.mod` pins both the library and the CLI (`tool github.com/egoist/mygo/cmd/mygo`),
# so `go get` updates both. MyGo 1.0 and later may also need UI migrations,
# which `go tool mygo migrate-ui .` lists (the script only previews them).
set -euo pipefail

MODULE="github.com/egoist/mygo"

usage() {
	cat <<'EOF'
usage: scripts/upgrade-mygo.sh <version|latest> [options]

Bumps github.com/egoist/mygo to <version> (for example v1.0.0-beta.19, or
"latest" for the newest tagged version) and runs the checks from CI:
go mod tidy, go tool mygo migrate-ui . (preview), go tool mygo vet .,
gofmt, scripts/check-version.sh, go test ./..., and the Linux and Windows
cross-builds. The first failure stops the script.

"latest" comes from `go list -m -versions`, whose version list is in
semantic-version order, prereleases included: if MyGo has no stable 1.0
yet, the newest version is a prerelease such as v1.0.0-beta.19.

Options:
  --allow-dirty   run even with uncommitted changes (auto-rollback off)
  --no-rollback   leave go.mod and go.sum bumped when a check fails
  -h, --help      show this help

On failure the script rolls go.mod and go.sum back (unless --no-rollback
or --allow-dirty) and says which module blocked the bump. A MyGo bump can
fail because a dependency pins an older MyGo: CrychicUI does, for example.
Wait for that module to support the new MyGo, or keep the pinned one.

The script never commits. When it succeeds, review `git diff go.mod go.sum`,
apply any migrate-ui changes by hand (`go tool mygo migrate-ui -write .`),
and commit with a "chore(mygo):" message.
EOF
}

die() {
	printf 'upgrade-mygo: %s\n' "$*" >&2
	exit 1
}

target_arg=""
allow_dirty=0
rollback=1
while [ $# -gt 0 ]; do
	case "$1" in
	-h | --help)
		usage
		exit 0
		;;
	--allow-dirty)
		allow_dirty=1
		;;
	--no-rollback)
		rollback=0
		;;
	-*)
		printf 'upgrade-mygo: unknown option %s\n\n' "$1" >&2
		usage >&2
		exit 2
		;;
	*)
		if [ -n "$target_arg" ]; then
			printf 'upgrade-mygo: only one version may be given\n\n' >&2
			usage >&2
			exit 2
		fi
		target_arg="$1"
		;;
	esac
	shift
done
if [ -z "$target_arg" ]; then
	printf 'upgrade-mygo: a version or "latest" is required\n\n' >&2
	usage >&2
	exit 2
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

git rev-parse --show-toplevel >/dev/null 2>&1 || die "not inside a git repository"

if [ "$allow_dirty" -eq 0 ] && [ -n "$(git status --porcelain)" ]; then
	die "the working tree has uncommitted changes; commit or stash them, or pass --allow-dirty"
fi

start_version="$(go list -m -f '{{.Version}}' "$MODULE")" || die "cannot read the current $MODULE version"
target="$target_arg"
if [ "$target" = "latest" ]; then
	printf '==> Resolving "latest" with go list -m -versions %s\n' "$MODULE"
	# go list lists versions in ascending semantic-version order, prereleases
	# before the release they lead to, so the last field is the newest.
	target="$(go list -m -versions "$MODULE" | awk '{print $NF}' | tail -n 1)"
	[ -n "$target" ] || die "go list -m -versions returned no versions for $MODULE"
else
	case "$target" in
	v*) ;;
	*) target="v$target" ;;
	esac
	printf '%s\n' "$target" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' ||
		die "'$target_arg' is not a version such as v1.0.0 or v1.0.0-beta.19"
fi

changed=0
cleanup() {
	local status=$?
	trap - EXIT
	if [ "$status" -ne 0 ]; then
		printf '\nupgrade-mygo: stopped; %s\n' \
			"the step above failed, so $MODULE was not upgraded." >&2
		printf 'A bump that does not compile is usually a dependency that pins an older MyGo.\n' >&2
		printf 'Check the error for such a module: CrychicUI pins a MyGo version of its own, so a\n' >&2
		printf 'MyGo release newer than that pin fails until CrychicUI supports it.\n' >&2
		if [ "$changed" -eq 1 ]; then
			if [ "$rollback" -eq 1 ] && [ "$allow_dirty" -eq 0 ]; then
				git checkout -- go.mod go.sum
				printf 'Rolled go.mod and go.sum back; the tree is still on %s.\n' "$start_version" >&2
			else
				printf 'go.mod and go.sum are left at %s. Roll back with:\n' "$target" >&2
				printf '  git checkout -- go.mod go.sum\n' >&2
			fi
		fi
	fi
	exit "$status"
}
trap cleanup EXIT

printf '==> mygo tool before: %s\n' "$(go tool mygo version 2>/dev/null || echo 'not installed yet')"
printf '==> %s: %s -> %s\n' "$MODULE" "$start_version" "$target"

if [ "$start_version" = "$target" ]; then
	printf '\nAlready on %s; nothing to do.\n' "$target"
	exit 0
fi

printf '\n==> go get %s@%s\n' "$MODULE" "$target"
go get "$MODULE@$target"
changed=1

printf '\n==> go mod tidy\n'
go mod tidy

# Another module may need a different MyGo version: CrychicUI pins one, and
# the higher of the two wins, so go.mod can settle elsewhere than asked.
resolved="$(go list -m -f '{{.Version}}' "$MODULE")"
if [ "$resolved" != "$target" ]; then
	printf 'go.mod resolved %s instead of %s: a dependency (CrychicUI pins a MyGo version) needs another one.\n' \
		"$resolved" "$target" >&2
	exit 1
fi

printf '\n==> go tool mygo migrate-ui . (preview; nothing is written)\n'
go tool mygo migrate-ui .

printf '\n==> go tool mygo vet .\n'
go tool mygo vet .

printf '\n==> gofmt -l .\n'
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
	printf 'These files need gofmt:\n%s\n' "$unformatted" >&2
	exit 1
fi

printf '\n==> ./scripts/check-version.sh\n'
./scripts/check-version.sh

printf '\n==> go test -count=1 ./...\n'
go test -count=1 ./...

printf '\n==> CGO_ENABLED=0 GOOS=linux go build ./...\n'
CGO_ENABLED=0 GOOS=linux go build ./...

printf '\n==> CGO_ENABLED=0 GOOS=windows go build ./...\n'
CGO_ENABLED=0 GOOS=windows go build ./...

printf '\n==> mygo tool after: %s\n' "$(go tool mygo version)"
printf '\n%s is upgraded from %s to %s and every check passed.\n' "$MODULE" "$start_version" "$target"
cat <<EOF

Next steps (the script does not commit):
  1. Review the diff:            git diff go.mod go.sum
  2. Apply UI migrations, if the preview listed any:
       go tool mygo migrate-ui -write .
     then review the diff; comments tagged TODO(mygo 1.0) mark what to fix by hand.
  3. Commit:
       git add -A && git commit -m "chore(mygo): bump $MODULE to $target"
EOF
