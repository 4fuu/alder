package compiler

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/4fuu/alder/frontend"
	"github.com/4fuu/alder/mir"
	"github.com/4fuu/alder/mir/verify"
)

var bootstrapAcceptFixtures = []string{
	"basic",
	"generics",
	"match",
	"try",
	"cleanup",
	"ffi",
	"buffer",
}

var bootstrapE2EFixtures = []string{
	"arith",
	"structs",
	"enums",
	"option",
	"strings",
	"generic",
	"domains",
	"maps",
	"buffer",
	"collections",
	"storage",
	"cleanup",
	"ffi",
}

var bootstrapRejectFixtures = []string{
	"syntax-unterminated-comment",
	"syntax-bad-escape",
	"syntax-missing-semicolon",
	"unknown-name",
	"unknown-type",
	"type-mismatch",
	"type-mismatch-declared",
	"immutable-assign",
	"map-key-signed",
	"map-value-string",
	"nested-slice",
	"type-cycle",
	"match-nonexhaustive",
	"match-unknown-variant",
	"try-not-result",
	"try-error-mismatch",
	// using-in-loop moved to the Go Stage 0 rejection list only: the Alder
	// compiler registers a using in a loop body for that iteration's scope.
	"using-callback-type",
	"literal-out-of-range",
	"fall-off-end",
	"reserved-name",
	"duplicate-decl",
	"alloc-as-slice-param",
	"bind-mark",
	"bind-unit",
	"ffi-unsupported-type",
	// float-arithmetic moved to the Go Stage 0 rejection list only: the
	// Alder checker accepts F32/F64 + - * / since the IEEE-754 float commit.
	"index-not-u64",
	"shadowing",
	"unreachable-statement",
	// function-value moved to the Alder-only M7.5 function-value fixtures:
	// the Alder checker accepts a non-generic function name as a value.
	"type-parameter-after-runtime",
	// The bootstrap-* fixtures pin the ordinary-mode bootstrap-surface gate
	// in both compilers. bootstrap-type-map moved to the Alder-only M7.5
	// ordered-collection fixtures: the public Map is the ordered kind-23
	// collection now, so only the Go oracle still rejects it there.
	"bootstrap-type-domain",
	"bootstrap-type-domainmark",
	"bootstrap-type-s0error",
	"bootstrap-type-s0string",
	"bootstrap-type-s0buffer",
	"bootstrap-op-alloc",
	"bootstrap-op-buffer-new",
	"bootstrap-op-map-create",
	"bootstrap-op-get",
	"bootstrap-entry-domain-main",
}

// privateProfileReject keeps testing its original diagnostic under the
// private bootstrap profile.
var privateProfileReject = map[string]bool{
	"alloc-as-slice-param.al": true,
	"bind-mark.al":            true,
	"bind-unit.al":            true,
	"map-key-signed.al":       true,
	"map-value-string.al":     true,
	// The callback `using` clause is bootstrap-private since M7.5, so its
	// rejects (and the Go oracle that still accepts the form) run privately.
	"using-callback-type.al": true,
	// The narrow direct C import is bootstrap-private since M8; its
	// unsupported-signature reject keeps testing the signature diagnostic
	// under the profile instead of the new import gate.
	"ffi-unsupported-type.al": true,
}

// privateProfileFiles reports whether a self-hosting acceptance corpus still
// uses the S0 bridges and needs the private bootstrap profile. The
// `with cleanup_function` clause is one of those bridges since M7.5 gated it
// behind the profile.
func privateProfileFiles(files map[string]string) bool {
	for _, text := range files {
		if strings.Contains(text, "__s0_") || strings.Contains(text, "Domain") || strings.Contains(text, "Map(") {
			return true
		}
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "using ") && strings.Contains(line, " with ") {
				return true
			}
			if hasNarrowCImport(line) {
				return true
			}
		}
	}
	return false
}

func TestAlder1SelfHostingCapableCorpus(t *testing.T) {
	skipUnlessFullSuite(t)
	if os.Getenv("UPDATE_GOLDEN") == "" {
		t.Parallel()
	}
	cc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc not available")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	_, exe, _ := getSharedProductionBuild(t, cc, root)
	object := buildRuntimeObject(t, cc, root)
	noGo := noGoEnv(t, cc)
	t.Run("i64-min", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"i64min.al": "fn main() -> I32 {\n    if -9223372036854775808 == -9223372036854775807 - 1 { return 0 }\n    return 1\n}\n"}
		assertAlder1VerifiedArtifact(t, exe, cc, root, object, noGo, files, "i64min.al", "", 0)
	})
	t.Run("s0-error-limit", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"limit.al": "fn f() -> Result(U64, __s0_Error) { return Err(Limit) }\nfn main() -> I32 { return 0 }\n"}
		assertAlder1VerifiedArtifact(t, exe, cc, root, object, noGo, files, "limit.al", "", 0)
	})
	t.Run("buffer-new-without-slice", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"noslice.al": "fn make(d: Domain) -> Result(__s0_Buffer(U64), __s0_Error) {\n    let b = try __s0_buffer_new(U64, d)\n    return Ok(b)\n}\nfn main() -> I32 { return 0 }\n"}
		assertAlder1VerifiedArtifact(t, exe, cc, root, object, noGo, files, "noslice.al", "", 0)
	})
	t.Run("buffer-match-result", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"matchbuf.al": "fn consume(b: __s0_Buffer(U64)) -> I32 { return 0 }\nfn main(d: Domain) -> I32 {\n    return match __s0_buffer_new(U64, d) {\n        Err(error) => 1\n        Ok(b) => consume(b)\n    }\n}\n"}
		assertAlder1VerifiedArtifact(t, exe, cc, root, object, noGo, files, "matchbuf.al", "", 0)
	})

	for _, name := range bootstrapAcceptFixtures {
		name := name
		t.Run("accept/"+name, func(t *testing.T) {
			t.Parallel()
			text := readBootstrapFixture(t, root, filepath.Join("frontend", "testdata", "accept", name+".al"))
			files := map[string]string{name + ".al": text}
			assertAlder1VerifiedArtifact(t, exe, cc, root, object, noGo, files, name+".al", extraSymbolsFor(name), 0)
		})
	}
	for _, name := range bootstrapE2EFixtures {
		name := name
		t.Run("e2e/"+name, func(t *testing.T) {
			t.Parallel()
			text := readBootstrapFixture(t, root, filepath.Join("frontend", "testdata", "e2e", name+".al"))
			files := map[string]string{name + ".al": text}
			assertAlder1VerifiedArtifact(t, exe, cc, root, object, noGo, files, name+".al", extraSymbolsFor(name), 0)
		})
	}
	for _, name := range bootstrapRejectFixtures {
		name := name
		t.Run("reject/"+name, func(t *testing.T) {
			t.Parallel()
			text := readBootstrapFixture(t, root, filepath.Join("frontend", "testdata", "reject", name+".al"))
			files := map[string]string{name + ".al": text}
			assertAlder1RejectsLikeGo(t, exe, noGo, files, name+".al")
		})
	}

	// Regression: the alder1 MIR print/validation layer used to rescan the
	// whole module for every operand and value lookup, so a module of this
	// size never completed before the go test timeout (the pre-fix binary
	// took 114.6 s on a 4x smaller module and was still running after
	// 240 s on this one, both without the per-key indexes the fix builds
	// once). The fixed build finishes this module in single-digit seconds,
	// so assert completion and well-formed output, not a wall-clock bound.
	// Malformed-MIR rejection stays covered by mir.TestInvalidParseFixtures
	// and the reject fixtures above; accept/output equivalence for every
	// fixture module stays covered by the verified-artifact subtests.
	t.Run("bind-probe", func(t *testing.T) {
		t.Parallel()
		const header = `#ifndef ABI_PROBE_H
#define ABI_PROBE_H
typedef long abi_word;
typedef struct abi_pair { abi_word left; abi_word right; } abi_pair;
int abi_sum(abi_pair pair);
#endif
`
		const binding = `import c "abi_probe.h" as abi {
    scalar type Word = "abi_word"
    record type Pair = "abi_pair" {
        left: Word = "left"
        right: Word = "right"
    }
    raw fn sum = "abi_sum"(pair: Pair) -> c.Int
}
`
		dir := t.TempDir()
		files := map[string]string{"abi_probe.h": header, "bind.al": binding}
		got := runAlder1AtRoot(t, exe, dir, noGo, files, "compile", "--emit=bind", "bind.al")
		if got.status != 0 || got.stderr != "" || !strings.Contains(got.stdout, "Standalone C binding and target-ABI probes") || !strings.Contains(got.stdout, "CHAR_BIT == 8") || !strings.Contains(got.stdout, "scalar binding spelling must resolve to a C scalar type") {
			t.Fatalf("bind probe failed: %+v", got)
		}
		cfile := filepath.Join(dir, "bind.c")
		if err := os.WriteFile(cfile, []byte(got.stdout), 0o644); err != nil {
			t.Fatal(err)
		}
		args := append(strictC11Flags(), "-fsyntax-only", "-I", dir, cfile)
		if output, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
			t.Fatalf("compile bind probe: %v\n%s", err, output)
		}
		// A field spelling with the same size but the wrong C type must fail
		// the generated _Generic check, not pass through a size-only probe.
		wrong := strings.Replace(header, "abi_word right", "long long right", 1)
		if err := os.WriteFile(filepath.Join(dir, "abi_probe.h"), []byte(wrong), 0o644); err != nil {
			t.Fatal(err)
		}
		output, err := exec.Command(cc, args...).CombinedOutput()
		if err == nil || !strings.Contains(string(output), "field type does not match") {
			t.Fatalf("mismatched bind probe: err=%v output=%s", err, output)
		}
	})
	t.Run("emit-mir-scale", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		b.WriteString("fn base(n: U64) -> U64 {\n    if n > 5 {\n        return n - 5\n    }\n    return n\n}\n")
		const fnCount = 500
		const stmtCount = 40
		for i := 0; i < fnCount; i++ {
			prev := i - 1
			if prev < 0 {
				prev = 0
			}
			fmt.Fprintf(&b, "fn f%d(a: U64, b: U64) -> U64 {\n", i)
			fmt.Fprintf(&b, "    var acc: U64 = a + %d\n", i)
			for s := 0; s < stmtCount; s++ {
				k := s*7 + 1
				switch s % 4 {
				case 0:
					fmt.Fprintf(&b, "    let t%d = acc * b + %d\n", s, k)
					fmt.Fprintf(&b, "    acc = acc + t%d\n", s)
				case 1:
					b.WriteString("    if acc > b {\n")
					fmt.Fprintf(&b, "        acc = acc - %d\n", k)
					b.WriteString("    } else {\n")
					b.WriteString("        acc = acc + b\n")
					b.WriteString("    }\n")
				case 2:
					fmt.Fprintf(&b, "    let u%d = f%d(acc, %d)\n", s, prev, k)
					fmt.Fprintf(&b, "    acc = acc + u%d / 3\n", s)
				case 3:
					fmt.Fprintf(&b, "    var w%d: U64 = acc %% 997\n", s)
					fmt.Fprintf(&b, "    w%d = w%d * a + %d\n", s, s, k)
					fmt.Fprintf(&b, "    acc = acc + base(w%d)\n", s)
				}
			}
			b.WriteString("    return acc\n}\n")
		}
		b.WriteString("fn main() -> I32 {\n    let r = f0(3, 5)\n")
		fmt.Fprintf(&b, "    let z = f%d(r, 9)\n", fnCount-1)
		b.WriteString("    if r + z == 0 {\n        return 1\n    }\n    return 0\n}\n")
		files := map[string]string{"scale.al": b.String()}
		got := runAlder1(t, exe, noGo, files, "compile", "--emit=mir", "scale.al")
		if got.status != 0 || got.stderr != "" || !strings.HasPrefix(got.stdout, "mir 6\n") || len(got.stdout) < 1_000_000 {
			t.Fatalf("scale emit=mir failed or truncated: status=%d stderr=%q stdoutBytes=%d", got.status, got.stderr, len(got.stdout))
		}
		if _, err := mir.Parse(got.stdout); err != nil {
			t.Fatalf("parse scale MIR: %v", err)
		}
	})

	t.Run("no-repair", func(t *testing.T) {
		files := map[string]string{"library.al": "fn helper() -> I32 { return 0 }\n"}
		const missingEntry = "MIR verifier phase 10, kind 70"
		got := runProductionCompiler(t, exe, files, "compile", "--emit=c", "library.al")
		if got.status != 4 || got.stdout != "" || !strings.Contains(got.stderr, "internal compiler failure") || !strings.Contains(got.stderr, missingEntry) {
			t.Fatalf("unhosted library emitted bytes or wrong class: %+v", got)
		}
		got = runProductionCompiler(t, exe, files, "compile", "--format=json", "--emit=c", "library.al")
		if got.status != 4 || !strings.Contains(got.stdout, `"failure":{"kind":"internal","message":"internal compiler failure: verification refused"}`) || !strings.Contains(got.stderr, missingEntry) {
			t.Fatalf("verifier rejection did not keep JSON response and stderr details separate: %+v", got)
		}
	})
}

func buildAlder1(t *testing.T, cc, root string) string {
	t.Helper()
	var sources []frontend.Source
	for i, name := range compilerSourceManifest {
		text, err := os.ReadFile(filepath.Join(root, "compiler", "src", name))
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, frontend.Source{ID: frontend.SourceID(i + 1), Path: "compiler/src/" + name, Text: string(text)})
	}
	compiled, err := Compile(Request{Sources: sources, Emit: EmitC, BootstrapPrivate: true})
	if err != nil || compiled.Artifact == nil || len(compiled.Diagnostics) != 0 {
		t.Fatalf("compile production root: result=%+v error=%v", compiled, err)
	}
	dir := t.TempDir()
	cfile := filepath.Join(dir, "compiler.c")
	exe := filepath.Join(dir, "alder1")
	if err := os.WriteFile(cfile, []byte(compiled.Artifact.Text), 0o644); err != nil {
		t.Fatal(err)
	}
	linkGeneratedProgram(t, cc, root, compileGeneratedObject(t, cc, root, cfile, alder1OptimizeFlags()...), filepath.Join(root, "bootstrap", "alder_host.c"), exe, alder1LinkFlags()...)
	return exe
}

func assertAlder1VerifiedArtifact(t *testing.T, exe, cc, root, object string, noGo []string, files map[string]string, source string, extra string, want int) {
	t.Helper()
	private := privateProfileFiles(files)
	alderArgs := func(kind string) []string {
		args := []string{"compile", kind}
		if private {
			args = append(args, "--bootstrap-private")
		}
		return append(args, source)
	}
	first := runAlder1(t, exe, noGo, files, alderArgs("--emit=mir")...)
	second := runAlder1(t, exe, noGo, files, alderArgs("--emit=mir")...)
	if first.status != 0 || first.stderr != "" || !strings.HasPrefix(first.stdout, "mir 6\n") || first != second {
		t.Fatalf("MIR failed or was nondeterministic: first=%+v second=%+v", first, second)
	}
	module, err := mir.Parse(first.stdout)
	if err != nil {
		t.Fatalf("parse alder1 MIR: %v\n%s", err, first.stdout)
	}
	if diagnostics := verify.Module(module); len(diagnostics) != 0 {
		t.Fatalf("independently verify alder1 MIR: %s\n%s", verify.Errors(diagnostics).String(), first.stdout)
	}
	cFirst := runAlder1(t, exe, noGo, files, alderArgs("--emit=c")...)
	cSecond := runAlder1(t, exe, noGo, files, alderArgs("--emit=c")...)
	if cFirst.status != 0 || cFirst.stderr != "" || !strings.HasPrefix(cFirst.stdout, "/* Generated by the Alder C11 backend.") || cFirst.stdout != cSecond.stdout {
		t.Fatalf("C failed or was nondeterministic: first=%+v second=%+v", cFirst, cSecond)
	}
	if extra == "" {
		compileAndRunProductionArtifact(t, cc, root, object, cFirst.stdout, want)
		return
	}
	compileAndRunWithExtras(t, cc, root, object, cFirst.stdout, extra, want)
}

func assertAlder1RejectsLikeGo(t *testing.T, exe string, noGo []string, files map[string]string, source string) {
	t.Helper()
	text := files[source]
	compileOracle := frontend.CompileSource
	if privateProfileReject[source] {
		compileOracle = frontend.CompileSourcePrivate
	}
	oracle, diagnostics, err := compileOracle(frontend.Source{ID: 1, Path: source, Text: text})
	if err != nil || oracle != nil || len(diagnostics) == 0 {
		t.Fatalf("Go diagnostic oracle: module=%v diagnostics=%+v error=%v", oracle, diagnostics, err)
	}
	want := diagnostics[0]
	src := frontend.Source{ID: 1, Path: source, Text: text}
	startLine, startColumn := src.LineColumn(want.Primary.Start)
	wantHuman := fmt.Sprintf("%s:%d:%d: %s[%s]: %s\n", source, startLine, startColumn, want.Severity, want.Code, want.Message)

	var firstHuman, firstJSON string
	rejectArgs := func(format string) []string {
		args := []string{"compile"}
		if format != "" {
			args = append(args, format)
		}
		if privateProfileReject[source] {
			args = append(args, "--bootstrap-private")
		}
		return append(args, "--emit=mir", "-o", "out.mir", source)
	}
	for range 2 {
		root := t.TempDir()
		human := runAlder1AtRoot(t, exe, root, noGo, files, rejectArgs("")...)
		if human.status != 1 || human.stdout != "" || !strings.HasPrefix(human.stderr, wantHuman) {
			t.Fatalf("human diagnostic mismatch: got=%+v want prefix=%q", human, wantHuman)
		}
		if len(want.Related) != 0 && !strings.Contains(human.stderr, "related:") {
			t.Fatalf("human diagnostic missing related range: %q", human.stderr)
		}
		assertProductionArtifactAbsent(t, root)
		machine := runAlder1AtRoot(t, exe, root, noGo, files, rejectArgs("--format=json")...)
		envelope := decodeProductionEnvelope(t, machine.stdout)
		if machine.status != 1 || machine.stderr != "" || envelope.Artifact != nil || len(envelope.Diagnostics) != 1 {
			t.Fatalf("JSON reject protocol: result=%+v envelope=%+v", machine, envelope)
		}
		got := envelope.Diagnostics[0]
		if got.Code != string(want.Code) || got.Message != want.Message || got.Range.Path != source ||
			got.Range.StartByte != want.Primary.Start || got.Range.EndByte != want.Primary.End {
			t.Fatalf("JSON diagnostic mismatch: got=%+v want=%+v", got, want)
		}
		assertProductionArtifactAbsent(t, root)
		if firstHuman == "" {
			firstHuman, firstJSON = human.stderr, machine.stdout
		} else if human.stderr != firstHuman || machine.stdout != firstJSON {
			t.Fatal("reject diagnostics changed across fresh processes")
		}
	}
}

func extraSymbolsFor(name string) string {
	switch name {
	case "ffi":
		return `static int64_t g_value = 0;
uint64_t magic(uint64_t v) { return v + 2; }
void store(int64_t v) { g_value = v; }
int64_t load(void) { return g_value; }
`
	case "cleanup":
		return `static int64_t g_count = 0;
void counter(int64_t v) { g_count += v; }
int64_t read_counter(void) { return g_count; }
`
	default:
		return ""
	}
}

func compileAndRunWithExtras(t *testing.T, cc, root, object, generated, extra string, want int) {
	t.Helper()
	dir := t.TempDir()
	cfile := filepath.Join(dir, "program.c")
	driver := filepath.Join(dir, "driver.c")
	exe := filepath.Join(dir, "program")
	if err := os.WriteFile(cfile, []byte(generated), 0o644); err != nil {
		t.Fatal(err)
	}
	text := `#include "alder_host.h"
#include <stdint.h>
` + extra + `
int main(void) { int context = 0; return (int)alder_program_entry(&context); }
`
	if err := os.WriteFile(driver, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"-std=c11", "-Wall", "-Wextra", "-Werror", "-pedantic", "-Wshadow", "-Wconversion", "-ffp-contract=off", "-I", filepath.Join(root, "runtime", "c"), "-I", filepath.Join(root, "bootstrap"), cfile, driver, object, "-o", exe}
	if output, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("strict generated C compile: %v\n%s", err, output)
	}
	err := exec.Command(exe).Run()
	if want == 0 {
		if err != nil {
			t.Fatalf("generated program status: err=%v want=0", err)
		}
		return
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != want {
		t.Fatalf("generated program status: err=%v want=%d", err, want)
	}
}

func runAlder1(t *testing.T, exe string, env []string, files map[string]string, args ...string) productionResult {
	t.Helper()
	return runAlder1AtRoot(t, exe, t.TempDir(), env, files, args...)
}

func runAlder1AtRoot(t *testing.T, exe, dir string, env []string, files map[string]string, args ...string) productionResult {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	tmp := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(append([]string{}, env...), "TMPDIR="+tmp)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	status := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run alder1: %v", err)
		}
		status = exit.ExitCode()
	}
	return productionResult{status: status, stdout: stdout.String(), stderr: stderr.String()}
}

func noGoEnv(t *testing.T, cc string) []string {
	t.Helper()
	pathList := []string{filepath.Dir(cc)}
	if runtime.GOOS == "windows" {
		if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" {
			pathList = append(pathList, filepath.Join(systemRoot, "System32"))
		}
	} else {
		pathList = append(pathList, "/usr/bin", "/bin")
	}
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, item := range env {
		if strings.HasPrefix(strings.ToUpper(item), "PATH=") {
			continue
		}
		out = append(out, item)
	}
	out = append(out, "PATH="+strings.Join(pathList, string(os.PathListSeparator)))
	probe := "command"
	args := []string{"-v", "go"}
	if runtime.GOOS == "windows" {
		probe = "where"
		args = []string{"go"}
	}
	cmd := exec.Command(probe, args...)
	cmd.Env = out
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("constructed PATH still contains a go executable:\n%s", output)
	}
	return out
}

func TestAlder1CompilesCompilerSource(t *testing.T) {
	if os.Getenv("ALDER_BOOTSTRAP_SELFCOMPILE") == "" {
		t.Skip("set ALDER_BOOTSTRAP_SELFCOMPILE=1 to run alder1 on compiler/src")
	}
	if os.Getenv("UPDATE_GOLDEN") == "" {
		t.Parallel()
	}
	cc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc not available")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	exe := buildAlder1(t, cc, root)
	noGo := noGoEnv(t, cc)
	files := make(map[string]string, len(compilerSourceManifest))
	compileArgs := []string{"compile", "--emit=c", "--bootstrap-private"}
	for _, name := range compilerSourceManifest {
		files[name] = readBootstrapFixture(t, root, filepath.Join("compiler", "src", name))
		compileArgs = append(compileArgs, name)
	}
	c2 := runAlder1(t, exe, noGo, files, compileArgs...)
	if c2.status != 0 || c2.stderr != "" || !strings.HasPrefix(c2.stdout, "/* Generated by the Alder C11 backend.") {
		t.Fatalf("alder1 compile of compiler/src failed: %+v", c2)
	}
	dir := t.TempDir()
	c2file := filepath.Join(dir, "c2.c")
	if err := os.WriteFile(c2file, []byte(c2.stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	alder2 := filepath.Join(dir, "alder2")
	linkGeneratedProgram(t, cc, root, compileGeneratedObject(t, cc, root, c2file, alder1OptimizeFlags()...), filepath.Join(root, "bootstrap", "alder_host.c"), alder2, alder1LinkFlags()...)
	c3 := runAlder1(t, alder2, noGo, files, compileArgs...)
	if c3.status != 0 || c3.stderr != "" || c3.stdout != c2.stdout {
		t.Fatalf("fixed point failed: c3=%+v c2_len=%d", c3, len(c2.stdout))
	}
}

// TestAlderBindProbeCrossTarget runs the same generated bind probe through a
// target C compiler. It is used by the separate Linux AArch64 and Windows
// LLP64 CI lanes; the host compiler still generates the probe.
func TestAlderBindProbeCrossTarget(t *testing.T) {
	targetCC := os.Getenv("ALDER_BIND_CC")
	if targetCC == "" {
		t.Skip("set ALDER_BIND_CC to a target C compiler")
	}
	hostCC, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc not available")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	_, exe, _ := getSharedProductionBuild(t, hostCC, root)
	dir := t.TempDir()
	files := map[string]string{
		"abi_probe.h": "#ifndef ABI_PROBE_H\n#define ABI_PROBE_H\ntypedef long abi_word;\ntypedef struct abi_pair { abi_word left; abi_word right; } abi_pair;\nint abi_sum(abi_pair pair);\n#endif\n",
		"bind.al":     "import c \"abi_probe.h\" as abi {\n    scalar type Word = \"abi_word\"\n    record type Pair = \"abi_pair\" {\n        left: Word = \"left\"\n        right: Word = \"right\"\n    }\n    raw fn sum = \"abi_sum\"(pair: Pair) -> c.Int\n}\n",
	}
	emitted := runProductionCompilerAtRoot(t, exe, dir, files, "compile", "--emit=bind", "bind.al")
	if emitted.status != 0 || emitted.stderr != "" {
		t.Fatalf("bind probe: %+v stderr=%s", emitted, emitted.stderr)
	}
	for _, want := range []string{"CHAR_BIT == 8", "offsetof(", "_Alignof(", "_Generic(&abi_sum"} {
		if !strings.Contains(emitted.stdout, want) {
			t.Fatalf("bind probe misses %q", want)
		}
	}
	cfile := filepath.Join(dir, "bind.c")
	if err := os.WriteFile(cfile, []byte(emitted.stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	args := append(strictC11Flags(), "-fsyntax-only", "-I", dir, cfile)
	output, err := exec.Command(targetCC, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s bind probe: %v\n%s", targetCC, err, output)
	}

	// The sysroot C shims are compiled by generated programs on every target.
	// Compile them in the same cross-target lane so the Windows locale branch
	// and the POSIX shim include paths are checked even though only the host
	// runs the formatting behavior tests.
	shims := filepath.Join(dir, "sysroot_shims.c")
	shimText := "#include <stddef.h>\n#include \"std/c/env_shim.h\"\n#include \"std/c/format_shim.h\"\n#ifndef _WIN32\n#include \"std/c/io_shim.h\"\n#endif\nint main(void) { return 0; }\n"
	if err := os.WriteFile(shims, []byte(shimText), 0o644); err != nil {
		t.Fatal(err)
	}
	shimArgs := append(strictC11Flags(), "-fsyntax-only", "-I", filepath.Join(root, "sysroot"), shims)
	shimOutput, err := exec.Command(targetCC, shimArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s sysroot shim probe: %v\n%s", targetCC, err, shimOutput)
	}
}

func TestCommittedSourceBootstrap(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	order, err := os.ReadFile(filepath.Join(root, "bootstrap", "compiler-sources.order"))
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := "ALDER-COMPILER-ORDER 1\n"
	for _, name := range compilerSourceManifest {
		wantOrder += "compiler/src/" + name + "\n"
	}
	if string(order) != wantOrder {
		t.Fatal("committed compiler source order differs from compilerSourceManifest")
	}
	inventory, err := os.ReadFile(filepath.Join(root, "bootstrap", "compiler-sources.manifest"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(inventory), "\n")
	if len(lines) != len(compilerSourceManifest)+3 || lines[0] != "ALDER-COMPILER-SOURCES 1" || lines[len(lines)-1] != "" {
		t.Fatal("committed compiler source inventory has an unexpected entry count or framing")
	}
	inventoried := make(map[string]bool, len(compilerSourceManifest))
	for _, line := range lines[1 : len(lines)-2] {
		fields := strings.Split(line, " ")
		if len(fields) != 3 || inventoried[fields[2]] {
			t.Fatal("committed compiler source inventory has a malformed or duplicate entry")
		}
		inventoried[fields[2]] = true
	}
	for _, name := range compilerSourceManifest {
		if !inventoried["compiler/src/"+name] {
			t.Fatalf("committed compiler source inventory is missing %s", name)
		}
	}
	bootstrap, err := os.ReadFile(filepath.Join(root, "bootstrap", "alder.c"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(bootstrap)
	if got, want := fmt.Sprintf("%x", digest), "495f27bc26bad97336267313e7d89b223b4e9bbaaa0c6f3305f4d31c441f57a3"; got != want {
		t.Fatalf("bootstrap/alder.c digest = %s, want %s", got, want)
	}
	// The shared splitter feeds both the stage-0 build in regenerate.sh and
	// this package's two heavy builds. Its bytes are part of the stage-0
	// cache key, so the test only pins that the committed file is the
	// splitter both consumers expect.
	splitter, err := os.ReadFile(filepath.Join(root, "bootstrap", "split-c.awk"))
	if err != nil || len(splitter) == 0 || !strings.Contains(string(splitter), "alder_program_entry") {
		t.Fatal("committed bootstrap/split-c.awk is missing or does not reference the program entry it splits on")
	}
}

func readBootstrapFixture(t *testing.T, root, rel string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
