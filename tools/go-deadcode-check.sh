#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
# SPDX-License-Identifier: AGPL-3.0-or-later

# Reports Go functions in the module in the current directory that no
# program of the module can reach. Run it from cli/.
#
# deadcode runs twice: for the default build and for the combined build tags
# "bootstrap,test_endpoints,integration". A function is dead only when
# neither build reaches it, so the script reports the intersection of both
# results. It ignores internal/testutil/, which holds test helpers, and pkg/,
# which holds public packages of the module.
#
# deadcode does not count calls from tests. To resolve a finding, delete the
# function and the tests that only test it. If tests use the function to set
# up or inspect other behavior, change them to use the production code, or
# move the function into a _test.go file of the same package.

set -euo pipefail

# Exact findings to accept, one per line. Give the reason in a comment.
allowed=(
	# The accessor of the NATS resource registry. Tests of other packages,
	# such as TestStorageConfigsArePinned and testutil.ResetChattoJetStream,
	# need it.
	"internal/natsresources/natsresources.go: unreachable func: Current"
)

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT

# run_deadcode writes the sorted findings of one build to a file. It removes
# line and column numbers so that the results of both builds can be compared.
run_deadcode() {
	local out="$1"
	shift
	deadcode "$@" ./... >"$workdir/raw"
	sed -E 's/:[0-9]+:[0-9]+: /: /' "$workdir/raw" | sort -u >"$out"
}

run_deadcode "$workdir/default"
run_deadcode "$workdir/tagged" -tags bootstrap,test_endpoints,integration

comm -12 "$workdir/default" "$workdir/tagged" |
	grep -v -e '^internal/testutil/' -e '^pkg/' >"$workdir/dead" || true
printf '%s\n' "${allowed[@]}" | sort -u >"$workdir/allowed"

found=0
findings="$(comm -23 "$workdir/dead" "$workdir/allowed")"
if [ -n "$findings" ]; then
	printf '%s\n' "$findings" >&2
	printf 'Delete unreachable code, or move a test-only helper into a _test.go file.\n' >&2
	found=1
fi
stale="$(comm -13 "$workdir/dead" "$workdir/allowed")"
if [ -n "$stale" ]; then
	printf 'Remove these entries from the allowed list in %s:\n%s\n' "$0" "$stale" >&2
	found=1
fi

exit "$found"
