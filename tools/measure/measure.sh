#!/usr/bin/env bash
#
# Measure two revisions of GoBigO over one frozen corpus and reconcile the
# evidence.
#
# Usage: bash tools/measure/measure.sh BASE CANDIDATE
#
# BASE must be a strict ancestor of CANDIDATE. Group 1's sources are exported
# once from the pinned baseline revision and both analyzers run against that
# one export; groups 2 and 3 name directories on this machine, which the pin
# cannot fix. A fingerprint of every group's actual sources is taken before the
# first run and re-checked around every run after it. These are sampled checks:
# they cannot exclude a transient change inside one run, so a report that differs
# may differ in the analyzer or in the input the runs read. Groups 2 and 3 carry
# no historical digest: equivalence with the baseline is assumed, and the report
# states that.
#
# The report also states the tool's own provenance: the commit this checkout is
# at, the condition Git reports for the tool's own sources over it, and the blob
# IDs of the script and of the reconciler that ran. A dirty run's report
# qualifies that Git reported changes over the tool's source scope.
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

# The driver must be this repository's own copy at its own path: a script run
# from anywhere else would state the provenance of a tool this checkout does not
# hold.
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P) || exit 1
root=$(git rev-parse --show-toplevel) || exit 1
if [ "$here/$(basename -- "${BASH_SOURCE[0]}")" != "$root/tools/measure/measure.sh" ]; then
	echo "measure: run the repository's own tools/measure/measure.sh" >&2
	exit 1
fi
driver=$root/tools/measure/measure.sh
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

# tool_state states the tool's own provenance as four fixed lines: the commit this
# checkout is at, the condition Git reports for the tool's own scope over it, and
# the blob ID of the script actually running. The scope is the tool's own sources,
# because the analyzers are built from the archived revisions, and the status read
# takes no index lock. A Git error is a refusal rather than an empty figure, and
# the state is taken again after the last run so a change during the measurement
# is caught instead of reported as a figure.
tool_state() {
	local head blob state
	head=$(git rev-parse --verify --end-of-options HEAD) || {
		echo "measure: HEAD cannot be read, so the tool's state is unknown" >&2
		exit 1
	}
	blob=$(git hash-object --no-filters -- "$driver") || {
		echo "measure: the driver script cannot be hashed" >&2
		exit 1
	}
	state=$(GIT_OPTIONAL_LOCKS=0 git status --porcelain --untracked-files=all -- \
		tools/measure internal go.mod go.sum) || {
		echo "measure: the working tree state of the tool cannot be read" >&2
		exit 1
	}
	if [ -n "$state" ]; then
		state=dirty
	else
		state=clean
	fi
	printf 'head\t%s\nstate\t%s\nscript\t%s\n' "$head" "$state" "$blob"
}

tool_state >"$work/tool.before"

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
# The reconciler is the only binary built from this working tree rather than from
# an archived revision, so it is built without VCS stamping: the report states the
# bytes through their blob ID, and unrelated build metadata would only make that
# figure move.
"${offline[@]}" go build -trimpath -buildvcs=false -o "$work/bin-reconcile" ./tools/measure || {
	echo "measure: the reconciliation tool did not build" >&2
	exit 1
}
reconciler_blob=$(git hash-object --no-filters -- "$work/bin-reconcile") || {
	echo "measure: the built reconciliation tool cannot be hashed" >&2
	exit 1
}

capture="$work/capture"
outside="$work/outside"
mkdir -p "$capture" "$outside"

# group_targets names one group's targets as logical-ID<TAB>target pairs, one
# pair per line. Group 1 selects this repository's own packages by pattern from
# the frozen corpus root, and its logical ID is the pattern itself. Groups 2
# and 3 name absolute directories outside every target tree, because their
# paths are part of the evidence and a working directory inside them would
# change what is reported; their logical IDs are the stable names the baseline
# records, so a fingerprint never carries a machine path. The same list feeds
# the analyzer's targets and the fingerprint helper's target list, so the two
# can never disagree about what a group is. Every local name is declared LOCAL:
# a shared name clobbers the caller's.
group_targets() {
	local group=$1
	local dir
	case "$group" in
	group1) printf 'cmd/...\tcmd/...\ninternal/...\tinternal/...\n' ;;
	group2)
		for dir in slices strings bytes sort strconv encoding/json math/bits; do
			printf '%s\t%s\n' "$dir" "$goroot/src/$dir"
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
			printf '%s\t%s\n' "$dir" "$modcache/$dir"
		done
		;;
	*) return 1 ;;
	esac
}

# Every pinned directory must exist before anything runs, or the report would
# describe a smaller corpus than the pin names.
missing=0
for group in group2 group3; do
	while IFS=$'\t' read -r _ dir; do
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

# The target lists are written once, before the first run: the same file feeds
# the analyzer's targets and the fingerprint helper, so the two can never
# disagree about what a group is.
for group in group1 group2 group3; do
	group_targets "$group" >"$work/$group.targets"
done

# fingerprint_group prints the group's current fingerprint: a SHA-256 over every
# .go file the group's targets name, framed by logical ID and path so the figure
# is the same wherever the sources sit. Group 1's targets are patterns under the
# corpus export and name the root; groups 2 and 3 are read in place, because
# their absolute paths are part of the evidence and the baseline measured these
# very directories, and moving them would alter what the runs report.
fingerprint_group() {
	local group=$1
	if [ "$group" = group1 ]; then
		"$work/bin-reconcile" fingerprint --group "$group" --root "$work/corpus" \
			--targets "$work/$group.targets"
	else
		"$work/bin-reconcile" fingerprint --group "$group" --targets "$work/$group.targets"
	fi
}

# Every group is fingerprinted once, before the first run: the fingerprint the
# capture states and the figure every later check compares against.
for group in group1 group2 group3; do
	fingerprint_group "$group" >"$work/$group.fingerprint" || {
		echo "measure: the $group input sources cannot be fingerprinted" >&2
		exit 1
	}
done

# verify_group refuses the run when a group's sources differ from the fingerprint
# taken before the first run, and names the phase it guards so the notice says
# where the drift sits.
verify_group() {
	local group=$1 phase=$2 current
	current=$(fingerprint_group "$group") || {
		echo "measure: the $group sources cannot be re-fingerprinted $phase" >&2
		exit 1
	}
	if [ "$current" != "$(<"$work/$group.fingerprint")" ]; then
		echo "measure: the $group sources changed $phase; nothing was measured" >&2
		exit 1
	fi
}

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
		verify_group "$group" "before run $run of $name"
		if (cd "$cwd" && "$binary" "$@") >"$destination/$name.$run.stdout" 2>"$destination/$name.$run.stderr"; then
			status=0
		else
			status=$?
		fi
		printf '%s\n' "$status" >"$destination/$name.$run.exit"
		verify_group "$group" "after run $run of $name"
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
	for group in group1 group2 group3; do
		targets=()
		while IFS=$'\t' read -r _ target; do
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

# Every group is fingerprinted once more after the last run, so no group is
# carried into the report on the strength of its earlier checks alone. The
# digests then travel with the capture: the reconciler reads one file per group
# and states them in the report's provenance.
for group in group1 group2 group3; do
	verify_group "$group" "after the last run"
	cp "$work/$group.fingerprint" "$capture/$group.sha256"
done

# The tool's own state is read once more after the last run: a checkout that
# moved while the measurement ran would otherwise state a provenance for bytes
# that never produced this evidence.
tool_state >"$work/tool.after"
cmp -s "$work/tool.before" "$work/tool.after" || {
	echo "measure: the tool's own state changed while it measured; nothing was measured" >&2
	exit 1
}
# The provenance travels with the capture, beside the digests it describes: the
# tool's state as it was before the first run, and the blob ID of the bytes the
# reconciliation itself ran from.
cp "$work/tool.before" "$capture/provenance"
printf 'reconciler\t%s\n' "$reconciler_blob" >>"$capture/provenance"

echo "measure: reconciling" >&2
"$work/bin-reconcile" "$capture" "$base" "$candidate" "$corpus" "$goversion" "$platform"
