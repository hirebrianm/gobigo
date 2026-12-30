package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The driver tests run the real measure.sh against a synthetic checkout with a
// synthetic git and toolchain first on PATH. Nothing here touches the repository's
// own history, the real corpus or the real module cache, and no test hashes a
// real file: the stubs answer the few questions the driver asks with the fixed
// figures named below, and the tests hold the driver to those figures and to the
// records the stubs keep.

const (
	driverBase      = "1111111111111111111111111111111111111111"
	driverCandidate = "2222222222222222222222222222222222222222"
	driverCorpus    = "3333333333333333333333333333333333333333"
	driverHead      = "4444444444444444444444444444444444444444"
	// The synthetic blob IDs the stub git reports for the driver script and for
	// the binary the driver builds, whichever file it is handed.
	driverScriptBlob     = "5555555555555555555555555555555555555555"
	driverReconcilerBlob = "6666666666666666666666666666666666666666"
)

// driverFingerprints are the 64-hex digests the stub reconciler states per group,
// one repeated digit each.
var driverFingerprints = map[string]string{
	"group1": strings.Repeat("1", 64),
	"group2": strings.Repeat("2", 64),
	"group3": strings.Repeat("3", 64),
}

// driverCheckExits are the statuses the three groups decide, so one successful run
// covers every status a completed check reports.
var driverCheckExits = map[string]string{"group1": "0", "group2": "2", "group3": "3"}

// driverGitStub answers the handful of Git questions the driver asks. Revisions
// come from a name-to-hash list, the working tree state from a fixture file, an
// archive from a directory of the same name, and every hash-object the same two
// figures by argument, so no test needs a repository and none hashes a file.
const driverGitStub = `#!/usr/bin/env bash
set -euo pipefail
fixture=$MEASURE_FIXTURE
case ${1-} in
rev-parse)
	case ${2-} in
	--show-toplevel) (cd "$fixture/checkout" && pwd -P) ;;
	*)
		name=${!#}
		name=${name%\^\{commit\}}
		value=$(awk -v name="$name" '$1 == name {print $2}' "$fixture/refs")
		[ -n "$value" ] || exit 128
		echo "$value"
		;;
	esac
	;;
merge-base) [ -f "$fixture/ancestor" ] ;;
archive) exec tar -cf - -C "$fixture/trees/$2" . ;;
status) cat "$fixture/status" ;;
hash-object)
	printf '%s\n' "$*" >>"$fixture/hashed"
	target=
	for argument in "$@"; do
		target=$argument
	done
	case $target in
	*measure.sh) printf '%s\n' "$MEASURE_SCRIPT_BLOB" ;;
	*) printf '%s\n' "$MEASURE_RECONCILER_BLOB" ;;
	esac
	;;
*) exit 2 ;;
esac
`

// driverGoStub answers the toolchain questions and installs the two dummy
// programs the driver asks for, so no module is compiled and no toolchain is
// consulted.
const driverGoStub = `#!/usr/bin/env bash
set -euo pipefail
fixture=$MEASURE_FIXTURE
case ${1-} in
env)
	case ${2-} in
	GOROOT) echo "$fixture/goroot" ;;
	GOMODCACHE) echo "$fixture/modcache" ;;
	esac
	;;
version) echo 'go version go1.27.4 darwin/arm64' ;;
build)
	shift
	output=
	package=
	while [ "$#" -gt 0 ]; do
		case $1 in
		-o) output=$2; shift 2 ;;
		-*) shift ;;
		*) package=$1; shift ;;
		esac
	done
	here=$(cd -- "$(dirname -- "$0")" && pwd)
	case $package in
	./cmd/gobigo) program=$here/analyzer ;;
	./tools/measure) program=$here/reconciler ;;
	*) exit 2 ;;
	esac
	cp "$program" "$output"
	chmod +x "$output"
	;;
*) exit 2 ;;
esac
`

// driverAnalyzerStub is the dummy analyzer both revisions build. Its targets name
// the group it runs for, which decides the status it reports, and its fixtures
// drive the refusals the driver must make: a status no run reports, a repeated
// run that says something else, sources that drift under the runs, and a tool
// state that moves.
const driverAnalyzerStub = `#!/usr/bin/env bash
set -euo pipefail
fixture=$MEASURE_FIXTURE
run=$(cat "$fixture/runs" 2>/dev/null || echo 0)
run=$((run + 1))
echo "$run" >"$fixture/runs"
if [ -f "$fixture/drift-source" ]; then
	printf '// restated\n' >>"$fixture/$(cat "$fixture/drift-source")"
fi
if [ -f "$fixture/tool-drift" ]; then
	printf ' M tools/measure/main.go\n' >>"$fixture/status"
fi
case ${1-} in
check)
	case " $* " in
	*"cmd/..."*) status=0 ;;
	*/src/*) status=2 ;;
	*) status=3 ;;
	esac
	if [ -f "$fixture/exit-one" ]; then
		status=1
	fi
	;;
explain) status=0 ;;
*) exit 2 ;;
esac
if [ -f "$fixture/vary-stdout" ] && [ "$run" -gt 1 ]; then
	printf 'a restatement\n'
fi
if [ -f "$fixture/vary-stderr" ] && [ "$run" -gt 1 ]; then
	printf 'a restatement\n' >&2
fi
printf '{"outcome":"complete"}\n'
if [ -f "$fixture/vary-status" ] && [ "$run" -gt 1 ]; then
	exit 1
fi
exit "$status"
`

// driverReconcilerStub stands in for the built reconciliation tool. Its
// fingerprint mode states one fixed 64-hex digest per group, one repeated digit
// each, and a sentinel that names a group turns its later digests to a repeated f,
// which is how a test drifts the corpus under a run. Its reconciliation mode
// records the arguments and keeps a copy of the capture for the test to read.
const driverReconcilerStub = `#!/usr/bin/env bash
set -euo pipefail
fixture=$MEASURE_FIXTURE
if [ ${1-} = fingerprint ]; then
	group=
	while [ "$#" -gt 0 ]; do
		case $1 in
		--group) group=$2; shift 2 ;;
		*) shift ;;
		esac
	done
	case $group in
	group1) digit=1 ;;
	group2) digit=2 ;;
	group3) digit=3 ;;
	*) exit 2 ;;
	esac
	seen=$(cat "$fixture/fingerprints.$group" 2>/dev/null || echo 0)
	seen=$((seen + 1))
	echo "$seen" >"$fixture/fingerprints.$group"
	if [ -f "$fixture/drift" ] && [ "$(<"$fixture/drift")" = "$group" ] && [ "$seen" -gt 1 ]; then
		digit=f
	fi
	repeat=
	while [ "${#repeat}" -lt 64 ]; do
		repeat="$repeat$digit"
	done
	printf '%s\n' "$repeat"
	exit 0
fi
printf '%s\n' "$@" >"$fixture/args"
cp -R "$1" "$fixture/capture"
printf 'reconciled\n'
`

// driverFixture is one synthetic checkout with its stubs on PATH.
type driverFixture struct {
	fixture  string
	checkout string
	bin      string
	// script is the driver script to invoke, relative to the checkout, when a test
	// runs something other than the repository's own copy.
	script string
}

// newDriver lays one synthetic checkout: the repository's own driver script copied
// to its own path, a tree per revision, one source in every corpus target, and
// the four stub programs.
func newDriver(t *testing.T) *driverFixture {
	t.Helper()
	fixture := t.TempDir()
	f := &driverFixture{
		fixture:  fixture,
		checkout: filepath.Join(fixture, "checkout"),
		bin:      filepath.Join(fixture, "bin"),
	}
	dirs := []string{f.bin, filepath.Join(f.checkout, "tools", "measure")}
	for _, hash := range []string{driverBase, driverCandidate, driverCorpus} {
		tree := filepath.Join(fixture, "trees", hash)
		dirs = append(dirs, filepath.Join(tree, "cmd"), filepath.Join(tree, "internal"))
		writeSource(t, filepath.Join(tree, "cmd", "app.go"), "package main\n")
		writeSource(t, filepath.Join(tree, "internal", "x.go"), "package internal\n")
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	// Every pinned directory of groups 2 and 3 must exist before the driver
	// measures anything, so the fixture stands one source in for each.
	writePinned := func(root string, targets []string) {
		for _, dir := range targets {
			writeSource(t, filepath.Join(root, dir, "local.go"), "package local\n")
		}
	}
	writePinned(filepath.Join(fixture, "goroot", "src"), driverGroup2)
	writePinned(filepath.Join(fixture, "modcache"), driverGroup3)

	script, err := os.ReadFile("measure.sh")
	if err != nil {
		t.Fatalf("read the driver: %v", err)
	}
	if err := os.WriteFile(filepath.Join(f.checkout, "tools", "measure", "measure.sh"), script, 0o755); err != nil {
		t.Fatalf("copy the driver: %v", err)
	}
	f.write(t, "git", driverGitStub)
	f.write(t, "go", driverGoStub)
	f.write(t, "analyzer", driverAnalyzerStub)
	f.write(t, "reconciler", driverReconcilerStub)
	f.set(t, "refs", "base "+driverBase+"\ncandidate "+driverCandidate+"\ncorpus "+driverCorpus+
		"\nHEAD "+driverHead+"\n"+corpusPinRef+" "+driverCorpus+"\n")
	f.set(t, "status", "")
	f.touch(t, "ancestor")
	return f
}

// corpusPinRef is the corpus pin the driver resolves before it measures anything.
const corpusPinRef = "28de3613c55523c04b5b7fadcdd0c0bde871c80a"

// driverGroup2 and driverGroup3 are the pinned directories the driver requires
// every run to find, as the measurement baseline names them.
var (
	driverGroup2 = []string{"slices", "strings", "bytes", "sort", "strconv", "encoding/json", "math/bits"}
	driverGroup3 = []string{
		"github.com/google/uuid@v1.6.0",
		"github.com/spf13/cobra@v1.10.2",
		"github.com/spf13/pflag@v1.0.10",
		"github.com/!burnt!sushi/toml@v1.6.0",
		"github.com/buger/jsonparser@v1.6.1",
	}
)

func (f *driverFixture) write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.bin, name), []byte(body), 0o755); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func (f *driverFixture) set(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.fixture, name), []byte(text), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func (f *driverFixture) touch(t *testing.T, name string) {
	t.Helper()
	f.set(t, name, "")
}

// read states one file the fixture keeps, such as the records a stub wrote.
func (f *driverFixture) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.fixture, name)) // #nosec G304 -- the fixture is this test's own directory.
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

// driverResult is one driver run as its streams and exit status state it.
type driverResult struct {
	err    error
	stdout string
	stderr string
}

// run executes the real driver against the synthetic checkout.
func (f *driverFixture) run(t *testing.T, args ...string) driverResult {
	t.Helper()
	if len(args) == 0 {
		args = []string{"base", "candidate"}
	}
	script := f.script
	if script == "" {
		script = "tools/measure/measure.sh"
	}
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = f.checkout
	cmd.Env = append(os.Environ(),
		"PATH="+f.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"MEASURE_FIXTURE="+f.fixture,
		"MEASURE_SCRIPT_BLOB="+driverScriptBlob,
		"MEASURE_RECONCILER_BLOB="+driverReconcilerBlob)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	return driverResult{err: cmd.Run(), stdout: stdout.String(), stderr: stderr.String()}
}

// capture states one file of the capture the reconciler was handed, keyed by the
// full hash of the revision that measured it.
func (f *driverFixture) capture(t *testing.T, pattern string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(f.fixture, "capture", pattern))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("%s matches %d capture file(s), want 1", pattern, len(found))
	}
	data, err := os.ReadFile(found[0]) // #nosec G304 -- the path comes from the glob of this test's own capture.
	if err != nil {
		t.Fatalf("read the capture: %v", err)
	}
	return string(data)
}

// TestDriverMeasuresBothRevisionsAndStatesItsOwnProvenance holds one complete run
// to its evidence: a capture for both revisions and all three groups, the status
// each group's check decided, one fingerprint per group, and the four provenance
// lines naming the commit, the tool's condition and the two binaries that ran. A
// dirty tree states the same capture with a dirty condition.
func TestDriverMeasuresBothRevisionsAndStatesItsOwnProvenance(t *testing.T) {
	for _, condition := range []struct{ name, status, stated string }{
		{name: "clean", status: "", stated: "clean"},
		{name: "dirty", status: " M tools/measure/main.go\n", stated: "dirty"},
	} {
		t.Run(condition.name+" tool sources", func(t *testing.T) {
			f := newDriver(t)
			f.set(t, "status", condition.status)
			result := f.run(t)
			if result.err != nil {
				t.Fatalf("the driver failed: %v\n%s", result.err, result.stderr)
			}
			if got := strings.TrimSpace(result.stdout); got != "reconciled" {
				t.Errorf("the driver printed %q, want the reconciler's own line", got)
			}
			for _, hash := range []string{driverBase, driverCandidate} {
				for group, status := range driverCheckExits {
					if got := strings.TrimSpace(f.capture(t, hash+"/"+group+"/check.exit")); got != status {
						t.Errorf("%s %s check exited %q, want %s", hash, group, got, status)
					}
					if got := strings.TrimSpace(f.capture(t, hash+"/"+group+"/explain.exit")); got != "0" {
						t.Errorf("%s %s explain exited %q, want 0", hash, group, got)
					}
				}
			}
			for group, want := range driverFingerprints {
				if got := strings.TrimSpace(f.capture(t, group+".sha256")); got != want {
					t.Errorf("%s fingerprint = %q, want %q", group, got, want)
				}
			}
			provenance := "head\t" + driverHead + "\nstate\t" + condition.stated +
				"\nscript\t" + driverScriptBlob + "\nreconciler\t" + driverReconcilerBlob + "\n"
			if got := f.capture(t, "provenance"); got != provenance {
				t.Errorf("the provenance states %q, want %q", got, provenance)
			}
			// The two figures come from hashing the script actually running, once
			// per state sample, and the binary actually built, and neither may pass
			// through a filter.
			hashed := strings.Split(strings.TrimSpace(f.read(t, "hashed")), "\n")
			for _, want := range []struct {
				path  string
				calls int
			}{{"tools/measure/measure.sh", 2}, {"bin-reconcile", 1}} {
				found := 0
				for _, line := range hashed {
					if !strings.Contains(line, want.path) {
						continue
					}
					found++
					if !strings.Contains(line, "--no-filters") {
						t.Errorf("the hashing call for %s passes through a filter:\n%s", want.path, line)
					}
				}
				if found != want.calls {
					t.Errorf("the driver hashed %s %d time(s), want %d:\n%s",
						want.path, found, want.calls, strings.Join(hashed, "\n"))
				}
			}
		})
	}
}

// TestDriverRefusesEvidenceItCannotAttribute holds the refusals that end a run
// before the reconciliation: a reversed pair, a status no completed run reports,
// a repeated run that says something else in any stream, sources that drift under
// the runs, and a tool state that moves.
func TestDriverRefusesEvidenceItCannotAttribute(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		want  string
		ready func(t *testing.T, f *driverFixture)
	}{
		{
			name: "the pair is reversed",
			args: []string{"candidate", "base"},
			want: "BASE must be an ancestor of CANDIDATE",
			ready: func(t *testing.T, f *driverFixture) {
				if err := os.Remove(filepath.Join(f.fixture, "ancestor")); err != nil {
					t.Fatalf("remove: %v", err)
				}
			},
		},
		{
			name:  "the check exits with a status no completed run reports",
			want:  "exited 1, which no completed run reports",
			ready: func(t *testing.T, f *driverFixture) { f.touch(t, "exit-one") },
		},
		{
			name:  "the second run's stdout differs from the first",
			want:  "differs from run 1 in stdout",
			ready: func(t *testing.T, f *driverFixture) { f.touch(t, "vary-stdout") },
		},
		{
			name:  "the second run's stderr differs from the first",
			want:  "differs from run 1 in stderr",
			ready: func(t *testing.T, f *driverFixture) { f.touch(t, "vary-stderr") },
		},
		{
			name:  "the second run's exit status differs from the first",
			want:  "differs from run 1 in exit",
			ready: func(t *testing.T, f *driverFixture) { f.touch(t, "vary-status") },
		},
		{
			name:  "a corpus source changes under the runs",
			want:  "the group2 sources changed",
			ready: func(t *testing.T, f *driverFixture) { f.set(t, "drift", "group2\n") },
		},
		{
			name:  "the tool's own state changes while it measures",
			want:  "the tool's own state changed",
			ready: func(t *testing.T, f *driverFixture) { f.touch(t, "tool-drift") },
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			f := newDriver(t)
			testCase.ready(t, f)
			result := f.run(t, testCase.args...)
			if result.err == nil {
				t.Fatalf("the driver completed, want a mention of %q:\n%s", testCase.want, result.stderr)
			}
			if !strings.Contains(result.stderr, testCase.want) {
				t.Errorf("the driver = %v, want a mention of %q:\n%s", result.err, testCase.want, result.stderr)
			}
			if result.stdout != "" {
				t.Errorf("the refused run printed %q on stdout", result.stdout)
			}
			if _, err := os.Stat(filepath.Join(f.fixture, "capture")); err == nil {
				t.Error("the driver handed a capture to the reconciler although it refused the run")
			}
		})
	}
}

// TestDriverRefusesACopyOfItselfElsewhere holds the driver to its own path: a copy
// run from another directory would state the provenance of a tool this checkout
// does not hold.
func TestDriverRefusesACopyOfItselfElsewhere(t *testing.T) {
	f := newDriver(t)
	elsewhere := filepath.Join(f.checkout, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	script, err := os.ReadFile(filepath.Join(f.checkout, "tools", "measure", "measure.sh"))
	if err != nil {
		t.Fatalf("read the driver: %v", err)
	}
	if err := os.WriteFile(filepath.Join(elsewhere, "measure.sh"), script, 0o755); err != nil {
		t.Fatalf("write the copy: %v", err)
	}
	f.script = "elsewhere/measure.sh"
	result := f.run(t)
	if result.err == nil {
		t.Fatalf("the driver completed from a copy:\n%s", result.stdout)
	}
	if !strings.Contains(result.stderr, "run the repository's own tools/measure/measure.sh") {
		t.Errorf("the driver = %v, want a refusal to run a copy:\n%s", result.err, result.stderr)
	}
}
