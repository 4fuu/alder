// Package runtime tests the minimal Alder C11 runtime by compiling and
// running strict-warning C11 test programs with the system C compiler, and
// by running them under ASan/UBSan when the host toolchain supports it.
package runtime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// strictFlags is the canonical strict C11 warning set for handwritten runtime
// and generated code. Keep synchronized with AGENTS.md and CONTRIBUTING.md.
var strictFlags = []string{
	"-std=c11",
	"-Wall", "-Wextra", "-Werror", "-pedantic",
	"-Wshadow", "-Wconversion", "-ffp-contract=off",
}

// testPrograms are the runtime behavior test programs, one per runtime area.
// Each program is added to this list as its runtime section lands.
var testPrograms = []string{"domains", "arithmetic", "bounds", "cleanup", "table", "utf8", "hostargs", "hash", "task", "task_pool", "task_lanes", "task_blocking", "task_idle"}

func findCompiler(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"gcc", "cc", "clang"} {
		if path, err := exec.LookPath(name); err == nil {
			t.Logf("C compiler: %s", path)
			return path
		}
	}
	t.Skip("no C compiler found (gcc, cc, or clang); runtime tests skipped")
	return ""
}

// buildRuntimeObject compiles the runtime once under the strict warning set
// and returns the object path, so the behavior fixtures link the runtime
// instead of recompiling the same source for every case. Call it from a
// top-level test and pass the path down: the object lives in that test's
// temporary directory, which outlives its parallel subtests. extra must carry
// the same flags the caller links with, so a sanitizer run links a sanitized
// runtime rather than silently dropping instrumentation.
func buildRuntimeObject(t *testing.T, cc string, extra ...string) string {
	t.Helper()
	object := filepath.Join(t.TempDir(), "alder.o")
	args := append(append([]string{}, strictFlags...), extra...)
	args = append(args, "-I", filepath.Join("c"), "-c", filepath.Join("c", "alder.c"), "-o", object)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("strict C11 compile of the runtime: %v\n%s", err, out)
	}
	return object
}

// compileProgram builds one behavior fixture and returns its executable.
func compileProgram(t *testing.T, cc, object, name string, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, name+".exe")
	args := []string{}
	args = append(args, strictFlags...)
	args = append(args, extra...)
	args = append(args, "-pthread",
		"-I", filepath.Join("c"),
		filepath.Join("testdata", name+".c"),
		object, "-o", exe)
	out, err := exec.Command(cc, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("compile %s.c failed: %v\n%s", name, err, out)
	}
	return exe
}

func compileAndRun(t *testing.T, cc, object, name string, extra ...string) {
	t.Helper()
	exe := compileProgram(t, cc, object, name, extra...)
	run, err := exec.Command(exe).CombinedOutput()
	if err != nil {
		t.Fatalf("run %s failed: %v\n%s", name, err, run)
	}
	if len(run) > 0 {
		t.Logf("%s output: %s", name, run)
	}
}

// TestRuntimePanic checks that alder_runtime_panic prints its message and
// exits with the documented invariant status 101.
func TestRuntimePanic(t *testing.T) {
	cc := findCompiler(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "panic.exe")
	args := []string{}
	args = append(args, strictFlags...)
	args = append(args, "-pthread",
		"-I", filepath.Join("c"),
		filepath.Join("testdata", "panic.c"),
		filepath.Join("c", "alder.c"), "-o", exe)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("compile panic.c failed: %v\n%s", err, out)
	}
	out, err := exec.Command(exe).CombinedOutput()
	if err == nil {
		t.Fatal("panic program exited zero")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 101 {
		t.Fatalf("panic status = %v, want 101; output=%s", err, out)
	}
	if !strings.Contains(string(out), "intentional panic") {
		t.Fatalf("panic message missing from output: %s", out)
	}
}

// TestRuntimePrograms compiles and runs every behavior test under the strict
// warning set.
func TestRuntimePrograms(t *testing.T) {
	cc := findCompiler(t)
	object := buildRuntimeObject(t, cc)
	for _, name := range testPrograms {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compileAndRun(t, cc, object, name)
		})
	}
}

// TestRuntimeTaskContractPanics checks the documented contract-violation
// terminations of the task runtime. One scenario per process, because the
// first violation exits with the invariant status.
func TestRuntimeTaskContractPanics(t *testing.T) {
	cc := findCompiler(t)
	object := buildRuntimeObject(t, cc)
	exe := compileProgram(t, cc, object, "task_panic")
	scenarios := []struct {
		name string
		want string
	}{
		{"release-parked", "task.release with a live activation stack"},
		{"release-timer", "task.release with a live registration"},
		{"release-foreign", "task.release of a released or foreign id"},
		{"cancel-released", "task.cancel of a released or foreign id"},
		{"shield-underflow", "task.shield_pop at depth zero"},
		{"call-without-publication", "step.call without a task.call publication"},
		{"invalid-status", "step returned an invalid status"},
		{"await-self", "task.await of the current task"},
	}
	for _, scenario := range scenarios {
		scenario := scenario
		t.Run(scenario.name, func(t *testing.T) {
			out, err := exec.Command(exe, scenario.name).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 101 {
				t.Fatalf("scenario %s status = %v, want 101; output=%s", scenario.name, err, out)
			}
			if !strings.Contains(string(out), scenario.want) {
				t.Fatalf("scenario %s output missing %q: %s", scenario.name, scenario.want, out)
			}
		})
	}
}

// sanitizersSupported probes whether the host toolchain can build and run
// ASan/UBSan binaries.
func sanitizersSupported(t *testing.T, cc string) bool {
	t.Helper()
	dir := t.TempDir()
	probe := filepath.Join(dir, "probe.c")
	if err := os.WriteFile(probe, []byte("int main(void) { return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "probe.exe")
	args := []string{"-fsanitize=address,undefined", probe, "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Logf("sanitizer build unsupported on this host: %v\n%s", err, out)
		return false
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Logf("sanitizer run unsupported on this host: %v\n%s", err, out)
		return false
	}
	return true
}

// TestRuntimeSanitizers reruns every behavior test under ASan/UBSan when the
// host toolchain supports them, and skips otherwise.
func TestRuntimeSanitizers(t *testing.T) {
	cc := findCompiler(t)
	if !sanitizersSupported(t, cc) {
		t.Skip("ASan/UBSan not supported by this host toolchain")
	}
	object := buildRuntimeObject(t, cc, "-fsanitize=address,undefined", "-g", "-fno-omit-frame-pointer")
	for _, name := range testPrograms {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compileAndRun(t, cc, object, name,
				"-fsanitize=address,undefined",
				"-g", "-fno-omit-frame-pointer")
		})
	}
}

// threadSanitizerSupported probes whether the host toolchain can build and run
// ThreadSanitizer binaries; the probe can fail at run time on hosts whose
// kernel layout TSan does not support.
func threadSanitizerSupported(t *testing.T, cc string) bool {
	t.Helper()
	dir := t.TempDir()
	probe := filepath.Join(dir, "tsan_probe.c")
	source := "#include <pthread.h>\n" +
		"static void *run(void *p) { return p; }\n" +
		"int main(void) { pthread_t t; if (pthread_create(&t, 0, run, 0) != 0) return 1; " +
		"if (pthread_join(t, 0) != 0) return 2; return 0; }\n"
	if err := os.WriteFile(probe, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "tsan_probe.exe")
	args := []string{"-fsanitize=thread", "-g", "-O1", "-fno-omit-frame-pointer",
		probe, "-pthread", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Logf("ThreadSanitizer build unsupported on this host: %v\n%s", err, out)
		return false
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Logf("ThreadSanitizer run unsupported on this host: %v\n%s", err, out)
		return false
	}
	return true
}

// TestRuntimeTaskThreadsTSan runs the task fixtures under ThreadSanitizer so
// the wakeup latch, lane queues, timer handoff, and blocking retain are
// checked for data races as well as memory errors.
func TestRuntimeTaskThreadsTSan(t *testing.T) {
	cc := findCompiler(t)
	if !threadSanitizerSupported(t, cc) {
		t.Skip("ThreadSanitizer not supported by this host toolchain")
	}
	extra := []string{"-fsanitize=thread", "-g", "-O1", "-fno-omit-frame-pointer"}
	object := buildRuntimeObject(t, cc, extra...)
	for _, name := range []string{"task", "task_pool", "task_lanes", "task_blocking", "task_idle"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compileAndRun(t, cc, object, name, extra...)
		})
	}
}

// TestSimIoDeadlockText pins the SimIo idle panic text independently of the
// Alder lowering: the header-only hook panics with the fixed first line and a
// blocked-task line carrying the task's one-based spawn index.
// TestTaskAwaitAny exercises the two-child await.any entry: the fast child
// wins, its result is read through the most-recent-await accessors, and the
// cancelled loser is awaited normally afterwards.
func TestTaskAwaitAny(t *testing.T) {
	cc := findCompiler(t)
	object := buildRuntimeObject(t, cc)
	dir := t.TempDir()
	exe := filepath.Join(dir, "task_await_any.exe")
	args := append(append([]string{}, strictFlags...),
		"-pthread", "-I", "c",
		filepath.Join("testdata", "task_await_any.c"), object, "-o", exe)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("compile task_await_any.c: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Fatalf("task_await_any: %v\n%s", err, out)
	}
}

// TestTaskAwaitAnyPark exercises the parked path: the parent registers both
// children before either completes, the second child wins on the virtual
// clock, and the resumed call claims that winner.
func TestTaskAwaitAnyPark(t *testing.T) {
	cc := findCompiler(t)
	object := buildRuntimeObject(t, cc)
	dir := t.TempDir()
	exe := filepath.Join(dir, "task_await_any_park.exe")
	args := append(append([]string{}, strictFlags...),
		"-pthread", "-I", "c",
		filepath.Join("testdata", "task_await_any_park.c"), object, "-o", exe)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("compile task_await_any_park.c: %v\n%s", err, out)
	}
	if out, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Fatalf("task_await_any_park: %v\n%s", err, out)
	}
}

func TestSimIoDeadlockText(t *testing.T) {
	cc := findCompiler(t)
	object := buildRuntimeObject(t, cc)
	dir := t.TempDir()
	exe := filepath.Join(dir, "task_sim_text.exe")
	args := append(append([]string{}, strictFlags...),
		"-pthread", "-I", "c", "-I", filepath.Join("..", "sysroot"),
		filepath.Join("testdata", "task_sim_text.c"), object, "-o", exe)
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("compile task_sim_text.c: %v\n%s", err, out)
	}
	run := exec.Command(exe)
	output, err := run.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 101 {
		t.Fatalf("SimIo deadlock exit = %v, want 101\n%s", err, output)
	}
	want := "panic: SimIo deadlock\n  blocked task 1\n"
	if string(output) != want {
		t.Fatalf("SimIo deadlock text = %q, want %q", output, want)
	}
}
