package compiler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4fuu/alder/cgen"
	"github.com/4fuu/alder/frontend"
	"github.com/4fuu/alder/mir"
)

// coreConformanceSourceManifest is the exact fixed union closure for the
// checker, MIR printer, and MIR verifier V1-V10 harnesses. Production main.al is
// deliberately excluded, and no source is discovered from the filesystem.
var coreConformanceSourceManifest = []string{
	"checker.al",
	"cgen/body.al",
	"cgen/program.al",
	"cgen/types.al",
	"cgen/writer.al",
	"host.al",
	"lexer.al",
	"lower.al",
	"mir_build.al",
	"mir_model.al",
	"mir_print.al",
	"model.al",
	"output.al",
	"parser.al",
	"storage_analysis.al",
	"verify_analysis.al",
	"verify_model.al",
	"verify_phase1.al",
	"verify_phase2.al",
	"verify_phase3.al",
	"verify_phase4.al",
	"verify_phase5.al",
	"verify_phase6.al",
	"verify_phase7.al",
	"verify_phase8.al",
	"verify_phase9.al",
	"verify_phase10.al",
}

const coreConformanceDispatch = `
fn host_path_is(source: U64, word: __s0_String) -> Bool {
    if unsafe c { alderhost_source_path_len(source) } != len(word) { return false }
    var at: U64 = 0
    while at < len(word) {
        if unsafe c { alderhost_source_path_byte(source, at) } != word[at] { return false }
        at = at + 1
    }
    return true
}

fn main(d: Domain) -> I32 {
    if unsafe c { alderhost_source_count() } == 0 { return 2 }
    if host_path_is(0, "!alder-core-checker") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-k") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-m") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-w") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-x") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-g") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-v") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-h") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-q") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-l") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-e") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-ea") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-y") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-c") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-u") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-n") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-ca") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-eliteral") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-j") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-gactive") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-lower-bad-wduplicate") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-cgen-resources") { return checker_mode(d) }
	if host_path_is(0, "!alder-core-cgen") { return cgen_mode(d) }
    if host_path_is(0, "!alder-core-printer") { return printer_mode(d) }
    if host_path_is(0, "!alder-core-verifier") { return verifier_mode(d) }
	if host_path_is(0, "!alder-core-storage") { return storage_mode(d) }
    return 2
}
`

const checkerSentinelLoader = `
fn checker_load_sources(d: Domain, state: State) -> Result(State, __s0_Error) {
    var paths = state.paths
    var texts = state.texts
    var sources = state.sources
    let count = unsafe c { alderhost_source_count() }
    var source: U64 = 1
    while source < count {
        let path_len = unsafe c { alderhost_source_path_len(source) }
        let text_len = unsafe c { alderhost_source_text_len(source) }
        let path_start = __s0_buffer_len(U8, paths)
        paths = try copy_host_path(d, paths, source, path_len)
        let text_start = __s0_buffer_len(U8, texts)
        texts = try copy_host_text(d, texts, source, text_len)
        sources = try __s0_buffer_append(SourceRec, d, sources, SourceRec(path_start: path_start, path_end: path_start + path_len, text_start: text_start, text_end: text_start + text_len))
        source = source + 1
    }
    return Ok(State(paths: paths, texts: texts, values: state.values, sources: sources, tokens: state.tokens, diagnostics: state.diagnostics))
}
fn loaded(d: Domain,state: State) -> I32 { return match checker_load_sources(d,state) {
    Err(error) => 3
    Ok(value) => pi_nodes(d,value)
} }
`

func coreConformanceWrapper() string {
	checker := strings.ReplaceAll(checkerWrapper, " { Err", " {\n Err")
	checker = strings.ReplaceAll(checker, " 3 Ok", " 3\n Ok")
	checker = strings.ReplaceAll(checker, " Err(", "\n Err(")
	checker = strings.ReplaceAll(checker, " Ok(", "\n Ok(")
	checker = strings.Replace(checker, "fn loaded(d: Domain,state: State) -> I32 { return match load_sources(d,state) {\n\n Err(e)=>3\n Ok(s)=>pi_nodes(d,s) } }", checkerSentinelLoader, 1)
	checker = strings.Replace(checker, "fn checker_good(state: State, parse: ParseStore, store: CheckStore) -> I32 {\n if !emit_check_manifest(state, parse, store) { return 4 }\n return 0\n}", "fn checker_good(d: Domain, state: State, parse: ParseStore, store: CheckStore) -> I32 {\n if host_path_is(0, \"!alder-core-lower\") { return lower_mode(d, state, parse, store) }\n if !emit_check_manifest(state, parse, store) { return 4 }\n return 0\n}", 1)
	checker = strings.Replace(checker, "if host_path_is(0, \"!alder-core-lower\") { return lower_mode(d, state, parse, store) }", "if host_path_is(0, \"!alder-core-lower\") || host_path_is(0, \"!alder-core-cgen-resources\") || host_path_is(0, \"!alder-core-lower-bad\") || host_path_is(0, \"!alder-core-lower-bad-k\") || host_path_is(0, \"!alder-core-lower-bad-m\") || host_path_is(0, \"!alder-core-lower-bad-w\") || host_path_is(0, \"!alder-core-lower-bad-x\") || host_path_is(0, \"!alder-core-lower-bad-g\") || host_path_is(0, \"!alder-core-lower-bad-v\") || host_path_is(0, \"!alder-core-lower-bad-h\") || host_path_is(0, \"!alder-core-lower-bad-q\") || host_path_is(0, \"!alder-core-lower-bad-l\") || host_path_is(0, \"!alder-core-lower-bad-e\") || host_path_is(0, \"!alder-core-lower-bad-ea\") || host_path_is(0, \"!alder-core-lower-bad-y\") || host_path_is(0, \"!alder-core-lower-bad-c\") || host_path_is(0, \"!alder-core-lower-bad-u\") || host_path_is(0, \"!alder-core-lower-bad-n\") || host_path_is(0, \"!alder-core-lower-bad-ca\") || host_path_is(0, \"!alder-core-lower-bad-eliteral\") || host_path_is(0, \"!alder-core-lower-bad-j\") || host_path_is(0, \"!alder-core-lower-bad-gactive\") || host_path_is(0, \"!alder-core-lower-bad-wduplicate\") { return lower_mode(d, state, parse, store) }", 1)
	checker = strings.Replace(checker, "fn checker_done(state: State, parse: ParseStore, result: CheckResult) -> I32", "fn checker_done(d: Domain, state: State, parse: ParseStore, result: CheckResult) -> I32", 1)
	checker = strings.Replace(checker, "CheckGood(store) => checker_good(state, parse, store)", "CheckGood(store) => checker_good(d, state, parse, store)", 1)
	checker = strings.Replace(checker, "Ok(result) => checker_done(output.state, output.store, result)", "Ok(result) => checker_done(d, output.state, output.store, result)", 1)
	checker = strings.Replace(checker, "fn main(d: Domain)", "fn checker_mode(d: Domain)", 1)

	printer := strings.TrimPrefix(mirPrinterWrapper, "\nimport c alderhost_stdout_byte: fn(U8) -> Bool\nimport c alderhost_stdout_f64_bits: fn(U64) -> Bool\n")
	printer = strings.Replace(printer, "fn main(d: Domain)", "fn printer_mode(d: Domain)", 1)

	verifier := strings.TrimPrefix(mirVerifyWrapper, "\nimport c alderhost_stdout_byte: fn(U8) -> Bool\n")
	verifier = strings.Replace(verifier, "fn main(d: Domain)", "fn verifier_mode(d: Domain)", 1)
	return checker + printer + verifier + storageAnalysisWrapper + cgenBodyWrapper + cgenSkeletonWrapper + `
fn lower_print(d: Domain, mir: MirStore) -> I32 {
    if mir_print(d, mir) { return 0 }
    return 5
}
fn lower_cgen_status(wrote: Bool) -> I32 {
    if wrote { return 0 }
    return 5
}
fn lower_cgen_verified(d: Domain, mir: MirStore, verified: MirVerifyCompleteOutput) -> I32 {
    if !verified.complete {
        if emit_complete(71, verified) { return 5 }
        return 3
    }
    return match cgen_generate_verified(d, mir, verified) {
        Err(error) => 3
        Ok(wrote) => lower_cgen_status(wrote)
    }
}
fn lower_emit(d: Domain, mir: MirStore) -> I32 {
    if host_path_is(0, "!alder-core-cgen-resources") {
        return match mir_verify_complete(d, mir, 5, false) {
            Err(error) => 3
            Ok(verified) => lower_cgen_verified(d, mir, verified)
        }
    }
    return lower_print(d, mir)
}
fn lower_expect_bad(result: LowerResult) -> I32 { return match result {
    LowerBad => 0
    LowerModelBad => 0
    LowerGood(good) => 5
} }
fn lower_bad_done(result: Result(LowerResult, __s0_Error)) -> I32 { return match result {
    Err(error) => 3
    Ok(value) => lower_expect_bad(value)
} }
fn lower_bad_blocks(d: Domain, state: State, spans: __s0_Buffer(CheckedSpanRec), store: CheckStore, blocks: __s0_Buffer(CheckedBlockRec)) -> I32 {
    return match __s0_buffer_append(CheckedBlockRec, d, blocks, CheckedBlockRec(owner: 999, syntax: 1, environment: 0, statements: 0, guaranteed_return: 0)) {
        Err(error) => 3
        Ok(bad_blocks) => lower_bad_done(lower_checked(d, state, spans, CheckStore(symbols: store.symbols, type_params: store.type_params, types: store.types, type_args: store.type_args, type_annotations: store.type_annotations, uses: store.uses, indexes: store.indexes, locals: store.locals, environments: store.environments, expressions: store.expressions, call_annotations: store.call_annotations, expression_children: store.expression_children, returns: store.returns, bindings: store.bindings, control: CheckedControlStore(blocks: bad_blocks, statement_links: store.control.statement_links, statements: store.control.statements, places: store.control.places, matches: store.control.matches, match_arms: store.control.match_arms, tries: store.control.tries, cleanups: store.control.cleanups, table_views: store.control.table_views), diagnostics: store.diagnostics, traits: store.traits, closures: store.closures, interp: store.interp)))    }
}
fn lower_bad_control(d: Domain, state: State, spans: __s0_Buffer(CheckedSpanRec), store: CheckStore) -> Result(I32, __s0_Error) {
    var control = store.control
    if host_path_is(0, "!alder-core-lower-bad-k") { control = CheckedControlStore(blocks: control.blocks, statement_links: try __s0_buffer_append(CheckedStatementLinkRec, d, control.statement_links, CheckedStatementLinkRec(statement: 999, next: 0)), statements: control.statements, places: control.places, matches: control.matches, match_arms: control.match_arms, tries: control.tries, cleanups: control.cleanups, table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-m") { control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: control.places, matches: try __s0_buffer_append(CheckedMatchRec, d, control.matches, CheckedMatchRec(owner: 999, syntax: 1, scrutinee: 1, scrutinee_type: 1, checked_type: 1, first_arm: 1, arm_count: 1)), match_arms: control.match_arms, tries: control.tries, cleanups: control.cleanups, table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-w") { control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: control.places, matches: control.matches, match_arms: try __s0_buffer_append(CheckedMatchArmRec, d, control.match_arms, CheckedMatchArmRec(owner: 999, syntax: 1, checked_match: 999, variant_use: 0, variant_kind: 7, binding: 0, environment: 0, body: 1, block: 0, guard: 0, statement: 0)), tries: control.tries, cleanups: control.cleanups, table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-x") { control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: control.places, matches: control.matches, match_arms: control.match_arms, tries: try __s0_buffer_append(CheckedTryRec, d, control.tries, CheckedTryRec(owner: 999, syntax: 1, expression: 999, result_type: 1, ok_type: 1, error_type: 1)), cleanups: control.cleanups, table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-g") { control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: control.places, matches: control.matches, match_arms: control.match_arms, tries: control.tries, cleanups: try __s0_buffer_append(CheckedCleanupRec, d, control.cleanups, CheckedCleanupRec(owner: 999, syntax: 1, environment: 999, binding: 999, initializer: 999, callback: 999, drain: 0, normal_exit: 1, return_exit: 1, try_exit: 1)), table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-j") { control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: try __s0_buffer_append(CheckedStatementRec, d, control.statements, CheckedStatementRec(owner: 1, syntax: 1, kind: 99, environment: 0, expression: 0, place: 0, binding: 0, body: 0, alternative: 0, diverges: false)), places: control.places, matches: control.matches, match_arms: control.match_arms, tries: control.tries, cleanups: control.cleanups, table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-gactive") {
        let cleanup = __s0_buffer_get(CheckedCleanupRec, control.cleanups, 0)
        control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: control.places, matches: control.matches, match_arms: control.match_arms, tries: control.tries, cleanups: try __s0_buffer_append(CheckedCleanupRec, d, control.cleanups, cleanup), table_views: control.table_views)
    }
    if host_path_is(0, "!alder-core-lower-bad-wduplicate") {
        let first = __s0_buffer_get(CheckedMatchArmRec, control.match_arms, 0)
        let second = __s0_buffer_get(CheckedMatchArmRec, control.match_arms, 1)
        var arms = try __s0_buffer_new(CheckedMatchArmRec, d)
        arms = try __s0_buffer_append(CheckedMatchArmRec, d, arms, first)
        arms = try __s0_buffer_append(CheckedMatchArmRec, d, arms, CheckedMatchArmRec(owner: second.owner, syntax: second.syntax, checked_match: second.checked_match, variant_use: first.variant_use, variant_kind: first.variant_kind, binding: first.binding, environment: second.environment, body: second.body, block: 0, guard: second.guard, statement: 0))
        control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: control.places, matches: control.matches, match_arms: arms, tries: control.tries, cleanups: control.cleanups, table_views: control.table_views)
    }
    return Ok(lower_bad_done(lower_checked(d, state, spans, CheckStore(symbols: store.symbols, type_params: store.type_params, types: store.types, type_args: store.type_args, type_annotations: store.type_annotations, uses: store.uses, indexes: store.indexes, locals: store.locals, environments: store.environments, expressions: store.expressions, call_annotations: store.call_annotations, expression_children: store.expression_children, returns: store.returns, bindings: store.bindings, control: control, diagnostics: store.diagnostics, traits: store.traits, closures: store.closures, interp: store.interp))))
}
fn lower_bad_family(d: Domain, state: State, spans: __s0_Buffer(CheckedSpanRec), store: CheckStore) -> Result(I32, __s0_Error) {
    var symbols = store.symbols
    var types = store.types
    var type_args = store.type_args
    var uses = store.uses
    var locals = store.locals
    var environments = store.environments
    var children = store.expression_children
    var annotations = store.call_annotations
    var expressions = store.expressions
    var control = store.control
    if host_path_is(0, "!alder-core-lower-bad-l") { locals = try __s0_buffer_append(LocalRec, d, locals, LocalRec(owner: 999, kind: 2, syntax: 1, source: 0, name_start: 0, name_end: 0, mutable: 0, checked_type: 1)) }
    if host_path_is(0, "!alder-core-lower-bad-h") { children = try __s0_buffer_append(CheckedExprChildRec, d, children, CheckedExprChildRec(expression: 999)) }
    if host_path_is(0, "!alder-core-lower-bad-q") { annotations = try __s0_buffer_append(CallAnnotationRec, d, annotations, CallAnnotationRec(owner: 1, kind: 5, target: 0, checked_type: 1, variant_use: 0, builtin: 1, place: 0, suspends: 0)) }
    if host_path_is(0, "!alder-core-lower-bad-v") { control = CheckedControlStore(blocks: control.blocks, statement_links: control.statement_links, statements: control.statements, places: try __s0_buffer_append(CheckedPlaceRec, d, control.places, CheckedPlaceRec(owner: 999, syntax: 1, kind: 1, base: 0, root: 999, field: 0, index: 0, checked_type: 1)), matches: control.matches, match_arms: control.match_arms, tries: control.tries, cleanups: control.cleanups, table_views: control.table_views) }
    if host_path_is(0, "!alder-core-lower-bad-e") { expressions = try __s0_buffer_append(CheckedExprRec, d, expressions, CheckedExprRec(owner: 1, owner_previous: 0, syntax: 1, kind: 1, checked_type: 1, parameter_use: 999, bool_value: 0, left: 0, right: 0, annotation: 0, first_child: 0, child_count: 0, operator: 0, site_kind: 0, site_syntax: 0, field_move: 0)) }
    if host_path_is(0, "!alder-core-lower-bad-ea") { expressions = try __s0_buffer_append(CheckedExprRec, d, expressions, CheckedExprRec(owner: 1, owner_previous: 0, syntax: 1, kind: 8, checked_type: 1, parameter_use: 0, bool_value: 0, left: 0, right: 0, annotation: 999, first_child: 0, child_count: 0, operator: 0, site_kind: 0, site_syntax: 0, field_move: 0)) }
    if host_path_is(0, "!alder-core-lower-bad-y") { symbols = try __s0_buffer_append(SymbolRec, d, symbols, SymbolRec(kind: 12, node: 1, source: 0, name_start: 0, name_end: 0, type_arity: 0, declaration: 999, first_instance_arg: 0, instance_arg_count: 0, discovery_parent: 0, inherent_owner: 0, module_source: 0, public: false, c_export: false)) }
    if host_path_is(0, "!alder-core-lower-bad-c") { types = try __s0_buffer_append(CheckedTypeRec, d, types, CheckedTypeRec(kind: 11, syntax: 0, target: 0, first_arg: 0, arg_count: 0)) }
    if host_path_is(0, "!alder-core-lower-bad-u") { uses = try __s0_buffer_append(DeclTypeUseRec, d, uses, DeclTypeUseRec(owner: 999, role: 1, ordinal: 0, node: 1, source: 0, name_start: 0, name_end: 0, syntax: 1, checked_type: 1, public: 0)) }
    if host_path_is(0, "!alder-core-lower-bad-n") { environments = try __s0_buffer_append(EnvironmentRec, d, environments, EnvironmentRec(owner: 999, parent: 0, binding: 0)) }
    if host_path_is(0, "!alder-core-lower-bad-ca") {
        type_args = try __s0_buffer_append(U64, d, type_args, __s0_buffer_len(CheckedTypeRec, types) + 1)
        types = try __s0_buffer_append(CheckedTypeRec, d, types, CheckedTypeRec(kind: 8, syntax: 0, target: 0, first_arg: __s0_buffer_len(U64, type_args), arg_count: 1))
    }
    if host_path_is(0, "!alder-core-lower-bad-eliteral") { expressions = try __s0_buffer_append(CheckedExprRec, d, expressions, CheckedExprRec(owner: 1, owner_previous: 0, syntax: 1, kind: 2, checked_type: 9, parameter_use: 0, bool_value: 1, left: 0, right: 0, annotation: 0, first_child: 0, child_count: 0, operator: 0, site_kind: 4, site_syntax: 1, field_move: 0)) }
    let bad = CheckStore(symbols: symbols, type_params: store.type_params, types: types, type_args: type_args, type_annotations: store.type_annotations, uses: uses, indexes: store.indexes, locals: locals, environments: environments, expressions: expressions, call_annotations: annotations, expression_children: children, returns: store.returns, bindings: store.bindings, control: control, diagnostics: store.diagnostics, traits: store.traits, closures: store.closures, interp: store.interp)
    return Ok(lower_bad_done(lower_checked(d, state, spans, bad)))
}
fn lower_mode_spans(d: Domain, state: State, spans: __s0_Buffer(CheckedSpanRec), store: CheckStore) -> I32 {
    if host_path_is(0, "!alder-core-lower-bad") {
        return match __s0_buffer_new(CheckedBlockRec, d) {
            Err(error) => 3
            Ok(blocks) => lower_bad_blocks(d, state, spans, store, blocks)
        }
    }
    if host_path_is(0, "!alder-core-lower-bad-k") || host_path_is(0, "!alder-core-lower-bad-m") || host_path_is(0, "!alder-core-lower-bad-w") || host_path_is(0, "!alder-core-lower-bad-x") || host_path_is(0, "!alder-core-lower-bad-g") || host_path_is(0, "!alder-core-lower-bad-j") || host_path_is(0, "!alder-core-lower-bad-gactive") || host_path_is(0, "!alder-core-lower-bad-wduplicate") { return match lower_bad_control(d, state, spans, store) {
        Err(error) => 3
        Ok(status) => status
    } }
    if host_path_is(0, "!alder-core-lower-bad-v") || host_path_is(0, "!alder-core-lower-bad-h") || host_path_is(0, "!alder-core-lower-bad-q") || host_path_is(0, "!alder-core-lower-bad-l") || host_path_is(0, "!alder-core-lower-bad-e") || host_path_is(0, "!alder-core-lower-bad-ea") || host_path_is(0, "!alder-core-lower-bad-y") || host_path_is(0, "!alder-core-lower-bad-c") || host_path_is(0, "!alder-core-lower-bad-u") || host_path_is(0, "!alder-core-lower-bad-n") || host_path_is(0, "!alder-core-lower-bad-ca") || host_path_is(0, "!alder-core-lower-bad-eliteral") { return match lower_bad_family(d, state, spans, store) {
        Err(error) => 3
        Ok(status) => status
    } }
    return match lower_checked(d, state, spans, store) {
        Err(error) => 3
        Ok(result) => match result {
            LowerBad => 5
            LowerModelBad => 5
            LowerGood(good) => lower_emit(d, good.mir)
        }
    }
}
fn lower_mode(d: Domain, state: State, parse: ParseStore, store: CheckStore) -> I32 { return match checked_spans(d, parse) {
    Err(error) => 3
    Ok(spans) => lower_mode_spans(d, state, spans, store)
} }
` + coreConformanceDispatch
}

// writeCoreConformance builds the core conformance artifacts into dir: the
// printed MIR, the generated C, and the strict C11 executable. The printed
// MIR is kept so a cached entry can be re-parsed for the module assertions
// without repeating the Go-side compile.
func writeCoreConformance(dir string, t *testing.T, cc, root string, sources []frontend.Source) ([]string, error) {
	t.Helper()
	module, diagnostics, err := frontend.CompileSourcesPrivate(sources)
	if err != nil || module == nil || len(diagnostics) != 0 {
		return nil, fmt.Errorf("compile core closure: module=%v diagnostics=%v error=%v", module, diagnostics, err)
	}
	generated, err := cgen.GenerateProgramTrusted(module)
	if err != nil {
		return nil, fmt.Errorf("generate core conformance C: %v", err)
	}
	mirText := mir.Print(module)
	if err := os.WriteFile(filepath.Join(dir, "core-conformance.mir"), []byte(mirText), 0o644); err != nil {
		return nil, err
	}
	cfile := filepath.Join(dir, "core-conformance.c")
	if err := os.WriteFile(cfile, []byte(generated), 0o644); err != nil {
		return nil, err
	}
	exe := filepath.Join(dir, "core-conformance.exe")
	// The checker half of this executable walks one C frame per checked
	// statement (check_body_event recursion), exactly like the production
	// compiler. The production link raises the host stack to 64 MiB with
	// ALDER_HOST_LARGE_STACK; without the same flag here the unoptimized
	// test object sits within a few hundred kilobytes of the default 8 MiB
	// stack on the deep-blocks fixture, so any growth of the checked-store
	// records tips it over. Both builds must use the same stack contract.
	// The generated C is split and parallel-compiled exactly like the
	// production compiler build, through the same bootstrap/split-c.awk.
	parts := t.TempDir()
	objects := splitCompilerC(t, cc, root, cfile, parts, dir, "-DALDER_HOST_CONFORMANCE", "-DALDER_HOST_LARGE_STACK")
	linkGeneratedObjects(t, cc, root, objects, filepath.Join(root, "bootstrap", "alder_host.c"), exe, "-DALDER_HOST_CONFORMANCE", "-DALDER_HOST_LARGE_STACK")
	return []string{"core-conformance.mir", "core-conformance.c", "part0.o", "part1.o", "part2.o", "part3.o", "core-conformance.exe"}, nil
}

// loadCoreConformanceModule re-parses the printed MIR of a core conformance
// entry. Printing and re-parsing is the same round trip TestE2ERoundTrip
// pins, so the module assertions see the module the entry was built from.
func loadCoreConformanceModule(t *testing.T, dir string) (*mir.Module, error) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(dir, "core-conformance.mir"))
	if err != nil {
		return nil, err
	}
	return mir.Parse(string(text))
}

func TestAlderCoreConformance(t *testing.T) {
	skipUnlessFullSuite(t)
	parallel := os.Getenv("UPDATE_GOLDEN") == ""
	if parallel {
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

	sources := make([]frontend.Source, 0, len(coreConformanceSourceManifest)+1)
	for i, name := range coreConformanceSourceManifest {
		text, readErr := os.ReadFile(filepath.Join(root, "compiler", "src", name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		sources = append(sources, frontend.Source{ID: frontend.SourceID(i + 1), Path: "compiler/src/" + name, Text: string(text)})
	}
	wrapper := coreConformanceWrapper()
	if strings.Contains(wrapper, "match load_sources(d,state)") {
		t.Fatal("checker sentinel loader was not installed")
	}
	sources = append(sources, frontend.Source{ID: frontend.SourceID(len(sources) + 1), Path: "compiler/test/core_conformance_main.al", Text: wrapper})

	// TestMultiSourcePermutationsProduceIdenticalMIRAndC owns source-order
	// determinism at the shared Compile-to-CompileSources canonicalization
	// boundary. Checker and production argv permutations plus repeated printer
	// and verifier processes retain executable-level determinism coverage here.
	digest := sha256.New()
	for _, source := range sources {
		fmt.Fprintln(digest, source.Path)
		fmt.Fprintln(digest, source.Text)
	}
	for _, rel := range []string{
		filepath.Join("runtime", "c", "alder.c"),
		filepath.Join("bootstrap", "alder_host.c"),
	} {
		if err := hashFile(digest, filepath.Join(root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	key := artifactKey(t, "core-conformance",
		hex.EncodeToString(digest.Sum(nil)),
		compilerVersion(t, cc),
		strings.Join(strictC11Flags(), " "),
		"-DALDER_HOST_CONFORMANCE",
		root,
	)
	dir := loadOrBuild(t, key, func(dir string) ([]string, error) {
		return writeCoreConformance(dir, t, cc, root, sources)
	})
	module, err := loadCoreConformanceModule(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"collect_cycle_edges", "reject_value_cycles", "interpreted_type_equal", "interpreted_may_reach_ancestry", "direct_type_concrete", "interpreted_contains_reference", "interpreted_map_key_ok", "validate_concrete_type", "revalidate_aggregate_roots"} {
		id, ok := module.Function(name)
		if !ok {
			t.Fatalf("core conformance MIR has no %s function", name)
		}
		for _, block := range module.Functions[id].Blocks {
			for _, instruction := range block.Instrs {
				if instruction.Op == mir.OpCall && instruction.Callee == id {
					t.Fatalf("%s recursively calls itself", name)
				}
			}
		}
	}

	exe := filepath.Join(dir, "core-conformance.exe")

	t.Run("checker", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runCheckerConformance(t, exe)
	})
	t.Run("lower", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runLowerConformance(t, exe)
	})
	t.Run("cgen-skeleton", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runCgenSkeletonConformance(t, cc, root, exe)
	})
	t.Run("cgen-scalar-cfg", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runCgenBodyConformance(t, cc, root, exe)
	})
	t.Run("printer", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runMIRPrinterConformance(t, exe)
	})
	t.Run("verifier-v1-v10", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runMIRVerifierConformance(t, exe)
	})
	t.Run("storage-analysis", func(t *testing.T) {
		if parallel {
			t.Parallel()
		}
		runStorageAnalysisConformance(t, exe)
	})
}
