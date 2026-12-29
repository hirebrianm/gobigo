#!/usr/bin/env bash
#
# Measure two revisions of GoBigO over one frozen corpus and reconcile the
# evidence.
#
# Usage: bash tools/measure/measure.sh BASE CANDIDATE
#
# BASE must be a strict ancestor of CANDIDATE. Both binaries analyze the very
# same sources: the corpus is exported once from the pinned baseline revision
# and both sides run against it, so a difference in the report is a difference
# in the analyzer and never a difference in the input.
#
# Nothing is written inside the checkout, no analyzed project is compiled or
# executed, and nothing is downloaded. The Markdown report goes to stdout alone;
# every notice goes to stderr.

set -euo pipefail

# The corpus pin and the recorded baseline environment. Both are stated in the
# measurement baseline of docs/concept.md, which also lists the directories each
# group measures. The pin exports group1's targets only: groups 2 and 3 name
# directories on this machine, which the pin cannot fix.
corpus=28de3613c55523c04b5b7fadcdd0c0bde871c80a
baseline_go=go1.27.4
baseline_platform=Darwin/arm64

if [ "$#" -ne 2 ]; then
	echo "usage: bash tools/measure/measure.sh BASE CANDIDATE" >&2
	exit 1
fi

root=$(git rev-parse --show-toplevel) || exit 1
cd "$root"

# resolve prints one revision's full hash. An abbreviated or ambiguous revision
# is not a revision, and --end-of-options keeps a reference from reading as a flag.
resolve() {
	git rev-parse --verify --end-of-options "$1^{commit}" 2>/dev/null || {
		echo "measure: $1 is not a commit in this repository" >&2
		exit 1
	}
}

base=$(resolve "$1")
candidate=$(resolve "$2")
corpus=$(resolve "$corpus")
if [ "$base" = "$candidate" ]; then
	echo "measure: BASE and CANDIDATE are both $base, so nothing is being compared" >&2
	exit 1
fi
# The order carries the direction of every figure, so a reversed pair is refused
# rather than silently swapped.
if ! git merge-base --is-ancestor "$base" "$candidate"; then
	echo "measure: BASE must be an ancestor of CANDIDATE" >&2
	exit 1
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/gobigo-measure.XXXXXX") || {
	echo "measure: cannot create the private working directory" >&2
	exit 1
}
trap 'rm -rf "$work"' EXIT

# Offline only: no toolchain switch, no workspace, no module download. The
# environment is exported before the toolchain is even asked what it is, so the
# version reported is the one that actually runs, and not one a toolchain switch
# would have chosen after the fact.
offline=(env GOTOOLCHAIN=local GOWORK=off GOFLAGS=-mod=readonly GOPROXY=off)

goroot=$("${offline[@]}" go env GOROOT)
modcache=$("${offline[@]}" go env GOMODCACHE)
goversion=$("${offline[@]}" go version | awk '{print $3}')
platform=$(uname -sm | tr ' ' '/')
if [ "$platform/$goversion" != "$baseline_platform/$baseline_go" ]; then
	echo "measure: warning: $goversion on $platform is not the pinned baseline $baseline_go on $baseline_platform" >&2
fi

# export_revision unpacks one revision into its own directory. The corpus and
# each analyzer come from separate archives, so no side can read another's tree.
export_revision() {
	local hash=$1 destination=$2
	mkdir -p "$destination"
	git archive "$hash" | tar -x -C "$destination"
}

echo "measure: exporting the corpus at $corpus" >&2
export_revision "$corpus" "$work/corpus"

for side in "$base" "$candidate"; do
	label=base
	[ "$side" = "$candidate" ] && label=candidate
	echo "measure: building the $label analyzer at $side" >&2
	export_revision "$side" "$work/src/$label"
	(
		cd "$work/src/$label"
		"${offline[@]}" go build -trimpath -o "$work/bin-$label" ./cmd/gobigo
	) || {
		echo "measure: the $label analyzer did not build" >&2
		exit 1
	}
done

echo "measure: building the reconciliation tool" >&2
"${offline[@]}" go build -trimpath -o "$work/bin-reconcile" ./tools/measure || {
	echo "measure: the reconciliation tool did not build" >&2
	exit 1
}

capture="$work/capture"
outside="$work/outside"
mkdir -p "$capture" "$outside"

# group_targets names one group's targets. Group 1 selects this repository's own
# packages by pattern from the frozen corpus root. Groups 2 and 3 name absolute
# directories outside every target tree, because their paths are part of the
# evidence and a working directory inside them would change what is reported.
# Every local name is declared LOCAL: a shared name clobbers the caller's.
group_targets() {
	local group=$1
	local dir
	case "$group" in
	group1) printf '%s\n' 'cmd/...' 'internal/...' ;;
	group2)
		for dir in slices strings bytes sort strconv encoding/json math/bits; do
			printf '%s\n' "$goroot/src/$dir"
		done
		;;
	group3)
		for dir in \
			'github.com/google/uuid@v1.6.0' \
			'github.com/spf13/cobra@v1.10.2' \
			'github.com/spf13/pflag@v1.0.10' \
			'github.com/!burnt!sushi/toml@v1.6.0' \
			'github.com/buger/jsonparser@v1.6.1'
		do
			printf '%s\n' "$modcache/$dir"
		done
		;;
	*) return 1 ;;
	esac
}

# Every pinned directory must exist before anything runs, or the report would
# describe a smaller corpus than the pin names.
missing=0
for group in group2 group3; do
	while IFS= read -r dir; do
		[ -d "$dir" ] || {
			echo "measure: the pinned corpus directory $dir does not exist" >&2
			missing=1
		}
	done < <(group_targets "$group")
done
if [ "$missing" -ne 0 ]; then
	echo "measure: the pinned corpora are not all present; nothing was measured" >&2
	exit 1
fi

# capture_group runs one command twice against fixed files and compares the two
# runs, once per stream. A run that does not repeat has no measurement, so any
# difference ends the capture. The accepted statuses are those a completed run
# reports: a check decides 0, 2 or 3, and an explain only 0. Only the first run
# is kept, so the evidence names one file per stream and no run number.
capture_group() {
	local binary=$1 cwd=$2 destination=$3 group=$4 name=$5 accepted=$6
	shift 6
	local run status stream
	mkdir -p "$destination"
	for run in 1 2; do
		if (cd "$cwd" && "$binary" "$@") >"$destination/$name.$run.stdout" 2>"$destination/$name.$run.stderr"; then
			status=0
		else
			status=$?
		fi
		printf '%s\n' "$status" >"$destination/$name.$run.exit"
	done
	for stream in stdout stderr exit; do
		cmp -s "$destination/$name.1.$stream" "$destination/$name.2.$stream" || {
			echo "measure: $group $name run 2 differs from run 1 in $stream" >&2
			exit 1
		}
	done
	read -r status <"$destination/$name.1.exit"
	case " $accepted " in
	*" $status "*) ;;
	*)
		echo "measure: $group $name exited $status, which no completed run reports" >&2
		exit 1
		;;
	esac
	for stream in stdout stderr exit; do
		mv "$destination/$name.1.$stream" "$destination/$name.$stream"
		rm -f "$destination/$name.2.$stream"
	done
}

for side in base candidate; do
	hash=$base
	[ "$side" = candidate ] && hash=$candidate
	# The full hash keys the directory, so a capture can never carry a label the
	# revision it was made from does not have.
	destination="$capture/$hash"
	mkdir -p "$destination"
	for group in group1 group2 group3; do
		group_targets "$group" >"$work/$group.targets"
		targets=()
		while IFS= read -r target; do
			targets+=("$target")
		done <"$work/$group.targets"
		if [ "$group" = group1 ]; then
			cwd="$work/corpus"
		else
			cwd="$outside"
		fi
		echo "measure: $side $group" >&2
		capture_group "$work/bin-$side" "$cwd" "$destination/$group" "$group" check "0 2 3" \
			check --package --json --max-time=constant "${targets[@]}"
		capture_group "$work/bin-$side" "$cwd" "$destination/$group" "$group" explain "0" \
			explain --package "${targets[@]}"
	done
done

echo "measure: reconciling" >&2
"$work/bin-reconcile" "$capture" "$base" "$candidate" "$corpus" "$goversion" "$platform"