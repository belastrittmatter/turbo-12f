package ui_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type tsTokKind int

const (
	tokEOF tsTokKind = iota
	tokIdent
	tokString
	tokNumber
	tokPunct
)

type tsTok struct {
	kind tsTokKind
	val  string
}

func tokenizeTS(src string) []tsTok {
	var toks []tsTok
	for i := 0; i < len(src); {
		c := src[i]
		if unicode.IsSpace(rune(c)) {
			i++
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			i++
			start := i
			for i < len(src) && src[i] != q {
				if src[i] == '\\' && i+1 < len(src) {
					i += 2
					continue
				}
				i++
			}
			toks = append(toks, tsTok{kind: tokString, val: src[start:i]})
			if i < len(src) {
				i++
			}
			continue
		}
		if unicode.IsLetter(rune(c)) || c == '_' || c == '$' {
			start := i
			for i < len(src) && (unicode.IsLetter(rune(src[i])) || unicode.IsDigit(rune(src[i])) || src[i] == '_' || src[i] == '$') {
				i++
			}
			toks = append(toks, tsTok{kind: tokIdent, val: src[start:i]})
			continue
		}
		if unicode.IsDigit(rune(c)) {
			start := i
			for i < len(src) && (unicode.IsDigit(rune(src[i])) || src[i] == '.') {
				i++
			}
			toks = append(toks, tsTok{kind: tokNumber, val: src[start:i]})
			continue
		}
		toks = append(toks, tsTok{kind: tokPunct, val: string(c)})
		i++
	}
	return append(toks, tsTok{kind: tokEOF})
}

type tsExprKind int

const (
	exprPrim tsExprKind = iota
	exprRef
	exprObject
	exprArray
	exprRecord
	exprOmit
	exprUnion
	exprIntersect
)

type tsProp struct {
	name     string
	optional bool
	expr     *tsExpr
}

type tsExpr struct {
	kind     tsExprKind
	name     string
	primKind string
	props    []tsProp
	elem     *tsExpr
	parts    []*tsExpr
	omitted  []string
}

type tsParser struct {
	toks []tsTok
	pos  int
}

func (p *tsParser) peek() tsTok { return p.toks[p.pos] }

func (p *tsParser) next() tsTok {
	t := p.toks[p.pos]
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func (p *tsParser) matchPunct(s string) bool {
	if p.peek().kind == tokPunct && p.peek().val == s {
		p.next()
		return true
	}
	return false
}

func (p *tsParser) parseFile(t *testing.T) map[string]*tsExpr {
	t.Helper()
	defs := map[string]*tsExpr{}
	for p.peek().kind != tokEOF {
		if p.peek().kind == tokIdent && p.peek().val == "export" {
			p.next()
		}
		if p.peek().kind != tokIdent || p.peek().val != "type" {
			t.Fatalf("unexpected token %+v while parsing types.ts", p.peek())
		}
		p.next()
		name := p.next()
		if name.kind != tokIdent {
			t.Fatalf("expected type name, got %+v", name)
		}
		if !p.matchPunct("=") {
			t.Fatalf("expected '=' after type %s, got %+v", name.val, p.peek())
		}
		defs[name.val] = p.parseUnion(t)
		p.matchPunct(";")
	}
	return defs
}

func (p *tsParser) parseUnion(t *testing.T) *tsExpr {
	p.matchPunct("|")
	parts := []*tsExpr{p.parseIntersect(t)}
	for p.matchPunct("|") {
		parts = append(parts, p.parseIntersect(t))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return &tsExpr{kind: exprUnion, parts: parts}
}

func (p *tsParser) parseIntersect(t *testing.T) *tsExpr {
	parts := []*tsExpr{p.parsePostfix(t)}
	for p.matchPunct("&") {
		parts = append(parts, p.parsePostfix(t))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return &tsExpr{kind: exprIntersect, parts: parts}
}

func (p *tsParser) parsePostfix(t *testing.T) *tsExpr {
	e := p.parsePrimary(t)
	for p.peek().kind == tokPunct && p.peek().val == "[" {
		p.next()
		if !p.matchPunct("]") {
			t.Fatalf("expected ']' in array type, got %+v", p.peek())
		}
		e = &tsExpr{kind: exprArray, elem: e}
	}
	return e
}

func (p *tsParser) parsePrimary(t *testing.T) *tsExpr {
	tok := p.peek()
	switch {
	case tok.kind == tokPunct && tok.val == "{":
		p.next()
		var props []tsProp
		for !(p.peek().kind == tokPunct && p.peek().val == "}") {
			key := p.next()
			if key.kind != tokIdent && key.kind != tokString {
				t.Fatalf("expected property name, got %+v", key)
			}
			opt := p.matchPunct("?")
			if !p.matchPunct(":") {
				t.Fatalf("expected ':' after property %s, got %+v", key.val, p.peek())
			}
			val := p.parseUnion(t)
			props = append(props, tsProp{name: key.val, optional: opt, expr: val})
			p.matchPunct(";")
			p.matchPunct(",")
		}
		p.next()
		return &tsExpr{kind: exprObject, props: props}
	case tok.kind == tokPunct && tok.val == "(":
		p.next()
		inner := p.parseUnion(t)
		if !p.matchPunct(")") {
			t.Fatalf("expected ')', got %+v", p.peek())
		}
		return inner
	case tok.kind == tokString:
		p.next()
		return &tsExpr{kind: exprPrim, name: tok.val, primKind: "string"}
	case tok.kind == tokNumber:
		p.next()
		return &tsExpr{kind: exprPrim, name: tok.val, primKind: "number"}
	case tok.kind == tokIdent:
		p.next()
		switch tok.val {
		case "string":
			return &tsExpr{kind: exprPrim, name: tok.val, primKind: "string"}
		case "number":
			return &tsExpr{kind: exprPrim, name: tok.val, primKind: "number"}
		case "boolean", "true", "false":
			return &tsExpr{kind: exprPrim, name: tok.val, primKind: "boolean"}
		case "null":
			return &tsExpr{kind: exprPrim, name: tok.val, primKind: "null"}
		case "unknown", "any":
			return &tsExpr{kind: exprPrim, name: tok.val, primKind: "unknown"}
		case "Record":
			if !p.matchPunct("<") {
				t.Fatalf("expected '<' after Record")
			}
			_ = p.parseUnion(t)
			if !p.matchPunct(",") {
				t.Fatalf("expected ',' in Record")
			}
			val := p.parseUnion(t)
			if !p.matchPunct(">") {
				t.Fatalf("expected '>' closing Record")
			}
			return &tsExpr{kind: exprRecord, elem: val}
		case "Omit":
			if !p.matchPunct("<") {
				t.Fatalf("expected '<' after Omit")
			}
			base := p.parseUnion(t)
			if !p.matchPunct(",") {
				t.Fatalf("expected ',' in Omit")
			}
			keysExpr := p.parseUnion(t)
			if !p.matchPunct(">") {
				t.Fatalf("expected '>' closing Omit")
			}
			var omitted []string
			collectLiterals(keysExpr, &omitted)
			return &tsExpr{kind: exprOmit, elem: base, omitted: omitted}
		default:
			return &tsExpr{kind: exprRef, name: tok.val}
		}
	default:
		t.Fatalf("unexpected token in primary type: %+v", tok)
		return nil
	}
}

func collectLiterals(e *tsExpr, out *[]string) {
	switch e.kind {
	case exprPrim:
		*out = append(*out, e.name)
	case exprUnion:
		for _, p := range e.parts {
			collectLiterals(p, out)
		}
	}
}

type tsSchemaKind int

const (
	schemaPrim tsSchemaKind = iota
	schemaObject
	schemaArray
	schemaRecord
	schemaUnion
)

type tsField struct {
	optional bool
	schema   *tsSchema
}

type tsSchema struct {
	kind     tsSchemaKind
	primKind string
	nullable bool
	fields   map[string]tsField
	elem     *tsSchema
	branches []*tsSchema
}

func resolveTS(t *testing.T, defs map[string]*tsExpr, e *tsExpr) *tsSchema {
	t.Helper()
	switch e.kind {
	case exprPrim:
		return &tsSchema{kind: schemaPrim, primKind: e.primKind, nullable: e.primKind == "null"}
	case exprRef:
		def, ok := defs[e.name]
		if !ok {
			t.Fatalf("unresolved TS type %q", e.name)
		}
		return resolveTS(t, defs, def)
	case exprArray:
		return &tsSchema{kind: schemaArray, elem: resolveTS(t, defs, e.elem)}
	case exprRecord:
		return &tsSchema{kind: schemaRecord, elem: resolveTS(t, defs, e.elem)}
	case exprObject:
		fields := map[string]tsField{}
		for _, prop := range e.props {
			if _, dup := fields[prop.name]; dup {
				t.Errorf("duplicate TS object property %q", prop.name)
			}
			fields[prop.name] = tsField{optional: prop.optional, schema: resolveTS(t, defs, prop.expr)}
		}
		return &tsSchema{kind: schemaObject, fields: fields}
	case exprIntersect:
		fields := map[string]tsField{}
		for _, part := range e.parts {
			sub := resolveTS(t, defs, part)
			if sub.kind != schemaObject {
				t.Fatalf("intersection operand did not resolve to object: %+v", sub)
			}
			for k, v := range sub.fields {
				if _, dup := fields[k]; dup {
					t.Errorf("duplicate TS property %q across intersection", k)
				}
				fields[k] = v
			}
		}
		return &tsSchema{kind: schemaObject, fields: fields}
	case exprOmit:
		base := resolveTS(t, defs, e.elem)
		if base.kind != schemaObject {
			t.Fatalf("Omit base did not resolve to object: %+v", base)
		}
		fields := make(map[string]tsField, len(base.fields))
		for k, v := range base.fields {
			if !slices.Contains(e.omitted, k) {
				fields[k] = v
			}
		}
		return &tsSchema{kind: schemaObject, fields: fields}
	case exprUnion:
		nullable := false
		var nonNull []*tsSchema
		for _, part := range e.parts {
			sub := resolveTS(t, defs, part)
			if sub.kind == schemaPrim && sub.primKind == "null" {
				nullable = true
				continue
			}
			if sub.kind == schemaUnion {
				nonNull = append(nonNull, sub.branches...)
				nullable = nullable || sub.nullable
				continue
			}
			if sub.nullable {
				nullable = true
				cp := *sub
				cp.nullable = false
				nonNull = append(nonNull, &cp)
				continue
			}
			nonNull = append(nonNull, sub)
		}
		if len(nonNull) == 0 {
			return &tsSchema{kind: schemaPrim, primKind: "null", nullable: true}
		}
		if len(nonNull) == 1 {
			cp := *nonNull[0]
			cp.nullable = cp.nullable || nullable
			return &cp
		}
		if pk := nonNull[0].primKind; nonNull[0].kind == schemaPrim && (pk == "string" || pk == "number" || pk == "boolean") {
			samePrim := true
			for _, b := range nonNull[1:] {
				if b.kind != schemaPrim || b.primKind != pk {
					samePrim = false
					break
				}
			}
			if samePrim {
				return &tsSchema{kind: schemaPrim, primKind: pk, nullable: nullable}
			}
		}
		return &tsSchema{kind: schemaUnion, nullable: nullable, branches: nonNull}
	default:
		t.Fatalf("unknown TS expr kind %v", e.kind)
		return nil
	}
}

type goFieldInfo struct {
	typ       reflect.Type
	omitempty bool
}

func jsonTagName(sf reflect.StructField) (name string, omitempty, skip bool) {
	if !sf.IsExported() {
		return "", false, true
	}
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return "", false, true
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	for _, opt := range parts[1:] {
		if opt == "omitempty" || opt == "omitzero" {
			omitempty = true
		}
	}
	if name == "" {
		name = sf.Name
	}
	return name, omitempty, false
}

func checkNoShadowing(t *testing.T, root reflect.Type, visited map[reflect.Type]bool) {
	t.Helper()
	for root.Kind() == reflect.Pointer || root.Kind() == reflect.Slice || root.Kind() == reflect.Array || root.Kind() == reflect.Map {
		root = root.Elem()
	}
	if root.Kind() != reflect.Struct || visited[root] {
		return
	}
	visited[root] = true

	seen := map[string]string{}
	var walkEmbedded func(cur reflect.Type, prefix string)
	walkEmbedded = func(cur reflect.Type, prefix string) {
		for i := range cur.NumField() {
			sf := cur.Field(i)
			ft := sf.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if sf.Anonymous && ft.Kind() == reflect.Struct && sf.Tag.Get("json") == "" {
				walkEmbedded(ft, prefix+sf.Name+".")
				continue
			}
			name, _, skip := jsonTagName(sf)
			if skip {
				continue
			}
			path := prefix + sf.Name
			if prev, dup := seen[name]; dup {
				t.Errorf("struct %s has shadowed JSON key %q: %s vs %s", root, name, prev, path)
			}
			seen[name] = path
			checkNoShadowing(t, sf.Type, visited)
		}
	}
	walkEmbedded(root, "")
}

func collectGoFields(t reflect.Type) map[string]goFieldInfo {
	out := map[string]goFieldInfo{}
	var walk func(cur reflect.Type)
	walk = func(cur reflect.Type) {
		for i := range cur.NumField() {
			sf := cur.Field(i)
			ft := sf.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if sf.Anonymous && ft.Kind() == reflect.Struct && sf.Tag.Get("json") == "" {
				walk(ft)
				continue
			}
			name, omitempty, skip := jsonTagName(sf)
			if skip {
				continue
			}
			out[name] = goFieldInfo{typ: sf.Type, omitempty: omitempty}
		}
	}
	walk(t)
	return out
}

func isTSPrimKind(ts *tsSchema, want string) bool {
	return ts.kind == schemaPrim && ts.primKind == want
}

func compareGoAndTS(t *testing.T, ctx string, goTyp reflect.Type, ts *tsSchema) {
	t.Helper()
	for goTyp.Kind() == reflect.Pointer {
		goTyp = goTyp.Elem()
	}
	// time.Time marshals itself as an RFC 3339 string.
	if goTyp == reflect.TypeFor[time.Time]() {
		if !isTSPrimKind(ts, "string") {
			t.Errorf("%s: Go time.Time mapped to non-string TS schema %+v", ctx, ts)
		}
		return
	}
	switch goTyp.Kind() {
	case reflect.Struct:
		if ts.kind != schemaObject {
			t.Errorf("%s: Go struct %s mapped to non-object TS schema %+v", ctx, goTyp, ts)
			return
		}
		goFields := collectGoFields(goTyp)
		for name, gf := range goFields {
			tf, ok := ts.fields[name]
			if !ok {
				t.Errorf("%s: Go field %q (%s) missing in TypeScript", ctx, name, gf.typ)
				continue
			}
			if gf.typ.Kind() == reflect.Pointer && !gf.omitempty && !tf.schema.nullable {
				t.Errorf("%s.%s: Go pointer field (%s) without omitempty must be nullable in TypeScript", ctx, name, gf.typ)
			}
			if gf.omitempty && !tf.optional {
				t.Errorf("%s.%s: Go field has omitempty but TypeScript property is not optional", ctx, name)
			}
			if !gf.omitempty && tf.optional {
				t.Errorf("%s.%s: Go field is always emitted (no omitempty) but TypeScript property is optional", ctx, name)
			}
			compareGoAndTS(t, ctx+"."+name, gf.typ, tf.schema)
		}
		for name := range ts.fields {
			if _, ok := goFields[name]; !ok {
				t.Errorf("%s: TypeScript property %q missing in Go struct %s", ctx, name, goTyp)
			}
		}
	case reflect.Slice, reflect.Array:
		if ts.kind != schemaArray {
			t.Errorf("%s: Go slice %s mapped to non-array TS schema %+v", ctx, goTyp, ts)
			return
		}
		compareGoAndTS(t, ctx+"[]", goTyp.Elem(), ts.elem)
	case reflect.Map:
		if ts.kind != schemaRecord {
			t.Errorf("%s: Go map %s mapped to non-Record TS schema %+v", ctx, goTyp, ts)
			return
		}
		compareGoAndTS(t, ctx+"{}", goTyp.Elem(), ts.elem)
	case reflect.String:
		if !isTSPrimKind(ts, "string") {
			t.Errorf("%s: Go string %s mapped to non-string TS schema %+v", ctx, goTyp, ts)
		}
	case reflect.Bool:
		if !isTSPrimKind(ts, "boolean") {
			t.Errorf("%s: Go bool %s mapped to non-boolean TS schema %+v", ctx, goTyp, ts)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		if !isTSPrimKind(ts, "number") {
			t.Errorf("%s: Go number %s mapped to non-number TS schema %+v", ctx, goTyp, ts)
		}
	default:
		t.Errorf("%s: unsupported Go type %s (%s) for TS schema %+v", ctx, goTyp, goTyp.Kind(), ts)
	}
}

func matchesLiveJSON(raw any, ts *tsSchema) bool {
	if raw == nil {
		return ts.nullable
	}
	switch ts.kind {
	case schemaPrim:
		switch ts.primKind {
		case "string":
			_, ok := raw.(string)
			return ok
		case "number":
			_, ok := raw.(float64)
			return ok
		case "boolean":
			_, ok := raw.(bool)
			return ok
		case "unknown":
			return true
		default:
			return false
		}
	case schemaObject:
		obj, ok := raw.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range obj {
			tf, exists := ts.fields[k]
			if !exists || !matchesLiveJSON(v, tf.schema) {
				return false
			}
		}
		for k, tf := range ts.fields {
			if !tf.optional {
				if _, exists := obj[k]; !exists {
					return false
				}
			}
		}
		return true
	case schemaArray:
		arr, ok := raw.([]any)
		if !ok {
			return false
		}
		for _, elem := range arr {
			if !matchesLiveJSON(elem, ts.elem) {
				return false
			}
		}
		return true
	case schemaRecord:
		obj, ok := raw.(map[string]any)
		if !ok {
			return false
		}
		for _, v := range obj {
			if !matchesLiveJSON(v, ts.elem) {
				return false
			}
		}
		return true
	case schemaUnion:
		for _, b := range ts.branches {
			if matchesLiveJSON(raw, b) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func validateLiveJSON(t *testing.T, ctx string, raw any, ts *tsSchema) {
	t.Helper()
	if raw == nil {
		if !ts.nullable {
			t.Errorf("%s: got JSON null for non-nullable TS schema", ctx)
		}
		return
	}
	switch ts.kind {
	case schemaPrim:
		switch ts.primKind {
		case "string":
			if _, ok := raw.(string); !ok {
				t.Errorf("%s: expected JSON string, got %T", ctx, raw)
			}
		case "number":
			if _, ok := raw.(float64); !ok {
				t.Errorf("%s: expected JSON number, got %T", ctx, raw)
			}
		case "boolean":
			if _, ok := raw.(bool); !ok {
				t.Errorf("%s: expected JSON boolean, got %T", ctx, raw)
			}
		case "unknown":
			return
		default:
			t.Errorf("%s: unexpected JSON %T for TS primitive %q", ctx, raw, ts.primKind)
		}
	case schemaObject:
		obj, ok := raw.(map[string]any)
		if !ok {
			t.Errorf("%s: expected JSON object, got %T", ctx, raw)
			return
		}
		for k, v := range obj {
			tf, exists := ts.fields[k]
			if !exists {
				t.Errorf("%s: live JSON emitted undeclared key %q", ctx, k)
				continue
			}
			validateLiveJSON(t, ctx+"."+k, v, tf.schema)
		}
		for k, tf := range ts.fields {
			if !tf.optional {
				if _, exists := obj[k]; !exists {
					t.Errorf("%s: live JSON missing required TS key %q", ctx, k)
				}
			}
		}
	case schemaArray:
		arr, ok := raw.([]any)
		if !ok {
			t.Errorf("%s: expected JSON array, got %T", ctx, raw)
			return
		}
		for _, elem := range arr {
			validateLiveJSON(t, ctx+"[]", elem, ts.elem)
		}
	case schemaRecord:
		obj, ok := raw.(map[string]any)
		if !ok {
			t.Errorf("%s: expected JSON map object, got %T", ctx, raw)
			return
		}
		for k, v := range obj {
			validateLiveJSON(t, ctx+"["+k+"]", v, ts.elem)
		}
	case schemaUnion:
		for _, b := range ts.branches {
			if matchesLiveJSON(raw, b) {
				return
			}
		}
		t.Errorf("%s: value %T did not match any branch of TS union", ctx, raw)
	}
}

func seedContractApp(t *testing.T) (*app, string, string) {
	t.Helper()
	a := newApp(t)
	srv := &ui.Server{
		Home:    a.home,
		Access:  a.acc,
		BaseURL: base,
		Log:     a.log,
		T12:     filepath.Join(filepath.Dir(a.calls), "t12"),
		Metrics: seedMetrics(t, a),
		ListGitHubRepos: func(string, int) ([]ghrepo.Repo, error) {
			return []ghrepo.Repo{{FullName: "acme/bakery", Owner: "acme", Name: "bakery", DefaultBranch: "main", HTMLURL: "https://github.com/acme/bakery"}}, nil
		},
		ListGitHubIssues: func(string, string, string, int) ([]ghissue.IssueSummary, error) {
			return []ghissue.IssueSummary{{Owner: "acme", Repo: "bakery", Number: 1, Ref: "acme/bakery#1", URL: "https://github.com/acme/bakery/issues/1", Title: "Fix oven", State: "open"}}, nil
		},
		ListWorkflowRuns: func(string, int) ([]ui.WorkflowRunSummary, error) {
			return []ui.WorkflowRunSummary{{ID: 7, Name: "CI", Title: "Fix oven", Status: "completed", Conclusion: "success", URL: "https://github.com/acme/bakery/actions/runs/7", Branch: "main", SHA: "abc1234", Event: "push", Actor: "lan", RunNumber: 3}}, nil
		},
	}
	a.srv = srv.Handler()
	t.Cleanup(srv.Close)

	op := a.operator()
	a.worked(t, "lan@example.com")
	events, _ := a.home.Events(bakeryReq)
	repoDir, _ := events[1].Detail["repo"].(string)
	gitIn(t, repoDir, "checkout", "-q", "staging")
	if _, err := spec.Write(repoDir, commentsChange()); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repoDir, "add", "-A")
	gitIn(t, repoDir, "commit", "-q", "-m", "contract change")
	gitIn(t, repoDir, "checkout", "-q", "main")
	const bbReq = "r-20261122-100000-bb01"
	if _, err := a.home.Create(bbReq, map[string]any{"title": "Comments bugbash", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(bbReq, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repoDir, "change": "reader-comments"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "bakery-blog",
		RepoDir:       repoDir,
		Repository:    "acme/bakery",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}
	accStore := access.Open(a.home.DB)
	stAcc, _ := accStore.Read()
	for _, u := range stAcc.Users {
		if u.Operator {
			_, _ = accStore.CreateTeam(u, "core-team", "Core Team", "Main web apps")
			_ = accStore.AssignProjectToTeam(u, "bakery-blog", "core-team")
			break
		}
	}
	askID, err := approvals.Ask(a.home, approvals.Approval{
		Request: workedReq, Lane: "t1", Role: "engineer", Harness: "omp", Command: "go test ./...", Cwd: "/w", Session: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	decidedID, err := approvals.Ask(a.home, approvals.Approval{
		Request: workedReq, Lane: "t1", Role: "engineer", Harness: "omp", Command: "npm test", Cwd: "/w",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := approvals.Decide(a.home, decidedID, approvals.Decision{Decision: approvals.Allow, By: "lan@example.com", Reason: "ok"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.DB.AppendLog(t.Context(), observer.LogStream, observer.Entry{
		At: "2026-11-22T20:00:00Z", Request: workedReq, Kind: observer.Command, Item: askID,
		Options: []string{"allow", "deny"}, Chosen: observer.ActAllow, Reason: "safe", Evidence: []string{"tests"},
		Result: observer.Done, By: "observer", For: "lan@example.com", EnabledBy: "lan@example.com",
	}); err != nil {
		t.Fatal(err)
	}
	return a, op, bbReq
}

func TestUIContractsMatchTypeScriptAndLiveHandlers(t *testing.T) {
	t.Parallel()
	factoryRoot := filepath.Join("..", "..", "..")
	typesSrc, err := os.ReadFile(filepath.Join(factoryRoot, "internal", "ui", "web", "src", "api", "types.ts"))
	if err != nil {
		t.Fatal(err)
	}
	p := &tsParser{toks: tokenizeTS(string(typesSrc))}
	tsDefs := p.parseFile(t)
	bindings := ui.ContractTypes()

	t.Run("routes-covered", func(t *testing.T) {
		serverSrc, err := os.ReadFile(filepath.Join(factoryRoot, "internal", "ui", "server.go"))
		if err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile(`mux\.HandleFunc\("(GET /api/[^"]+)"`)
		convRe := regexp.MustCompile(`mux\.HandleFunc\("GET "\+prefix(?:\+"([^"]*)")?`)
		nonJSON := map[string]bool{
			"GET /api/r/{id}/stream":                               true,
			"GET /api/r/{id}/evidence/{name}":                      true,
			"GET /api/r/{id}/images/{name}":                        true,
			"GET /api/p/{project}/board/issues/{issue}/images/{n}": true,
			"GET /api/signin/github":                               true, // a browser navigation that redirects to GitHub
			"GET /api/avatar/{sha}":                                true, // a PNG picture
			"GET /api/feedback/{id}/images/{n}":                    true, // a picture of a report
		}
		var serverRoutes []string
		for _, m := range re.FindAllStringSubmatch(string(serverSrc), -1) {
			if !nonJSON[m[1]] {
				serverRoutes = append(serverRoutes, m[1])
			}
		}
		for _, m := range convRe.FindAllStringSubmatch(string(serverSrc), -1) {
			route := "GET /api/r/{id}" + m[1]
			if !nonJSON[route] {
				serverRoutes = append(serverRoutes, route)
			}
		}
		slices.Sort(serverRoutes)
		var boundRoutes []string
		for _, b := range bindings {
			boundRoutes = append(boundRoutes, b.Route)
		}
		slices.Sort(boundRoutes)
		if !slices.Equal(serverRoutes, boundRoutes) {
			t.Fatalf("GET /api routes mismatch:\nserver: %v\nbound:  %v", serverRoutes, boundRoutes)
		}
	})

	t.Run("no-shadowed-json-tags", func(t *testing.T) {
		visited := map[reflect.Type]bool{}
		for _, b := range bindings {
			for _, typ := range b.Types {
				checkNoShadowing(t, typ, visited)
			}
		}
	})

	t.Run("go-ts-parity", func(t *testing.T) {
		for _, b := range bindings {
			expr, ok := tsDefs[b.TSType]
			if !ok {
				t.Errorf("%s: TS type %q not found in types.ts", b.Route, b.TSType)
				continue
			}
			schema := resolveTS(t, tsDefs, expr)
			if len(b.Types) == 1 {
				compareGoAndTS(t, b.Route+"("+b.TSType+")", b.Types[0], schema)
				continue
			}
			if schema.kind != schemaUnion || len(schema.branches) != len(b.Types) {
				t.Errorf("%s: expected TS union with %d branches for %s, got %+v", b.Route, len(b.Types), b.TSType, schema)
				continue
			}
			for i, typ := range b.Types {
				compareGoAndTS(t, b.Route+"("+b.TSType+")", typ, schema.branches[i])
			}
		}
	})

	t.Run("live-get-endpoints", func(t *testing.T) {
		a, op, bbReq := seedContractApp(t)

		schemaOf := func(name string) *tsSchema {
			return resolveTS(t, tsDefs, tsDefs[name])
		}
		checkLive := func(path, session string, schema *tsSchema) {
			t.Helper()
			rec := a.get(path, session)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: status %d %s", path, rec.Code, rec.Body.String())
			}
			var raw any
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatalf("GET %s invalid JSON: %v", path, err)
			}
			validateLiveJSON(t, path, raw, schema)
		}

		sessionSchema := schemaOf("Session")
		checkLive("/api/session", "", sessionSchema.branches[0])
		checkLive("/api/session", op, sessionSchema.branches[1])

		endpoints := []struct {
			path   string
			tsType string
		}{
			{"/api/account/profile", "ProfileResponse"},
			{"/api/account/settings", "AccountSettingsPage"},
			{"/api/home", "Home"},
			{"/api/projects", "ProjectsPage"},
			{"/api/access", "AccessPage"},
			{"/api/agent", "Agent"},
			{"/api/mode", "ModePage"},
			{"/api/approvals", "ApprovalsPage"},
			{"/api/observer", "ObserverPage"},
			{"/api/github/repos", "GitHubReposResponse"},
			{"/api/github/owners", "GitHubOwnersResponse"},
			{"/api/github/issues?repo=acme/bakery", "GitHubIssuesResponse"},
			{"/api/setup/status", "SetupStatus"},
			{"/api/r/" + workedReq, "ProgressPage"},
			{"/api/r/" + workedReq + "/overview", "OverviewPage"},
			{"/api/r/" + workedReq + "/graph?view=detailed", "FlowGraphPage"},
			{"/api/r/" + workedReq + "/settings", "SettingsPage"},
			{"/api/r/" + workedReq + "/conversation", "ConversationPage"},
			{"/api/r/" + workedReq + "/decisions?view=detailed", "DecisionsPage"},
			{"/api/r/" + workedReq + "/questions", "QuestionsPage"},
			{"/api/r/" + workedReq + "/report?view=detailed", "ReportPage"},
			{"/api/r/" + workedReq + "/acceptance", "AcceptancePage"},
			{"/api/r/" + workedReq + "/trace?view=detailed", "TracePage"},
			{"/api/r/" + workedReq + "/quality", "QualityPage"},
			{"/api/r/" + workedReq + "/release", "ReleasePage"},
			{"/api/r/" + bbReq + "/bugbash", "BugbashPage"},
			{"/api/scorecard", "ScorecardPage"},
			{"/api/p/bakery-blog", "ProjectPage"},
			{"/api/p/bakery-blog/access", "ProjectAccessPage"},
			{"/api/p/bakery-blog/preferences?view=detailed", "PrefsPage"},
			{"/api/p/bakery-blog/deployments", "DeploymentsPage"},
			{"/api/p/bakery-blog/ci", "CIPage"},
			{"/api/p/bakery-blog/logs", "LogsPage"},
			{"/api/p/bakery-blog/env", "EnvPage"},
			{"/api/p/bakery-blog/storage", "StoragePage"},
			{"/api/p/bakery-blog/usage", "ScorecardPage"},
			{"/api/t/core-team", "TeamPage"},
			{"/api/r/" + workedReq + "/timeline", "TimelinePage"},
			{"/api/p/bakery-blog/metrics?range=30d", "ProjectMetricsPage"},
			{"/api/metrics/sloppiness?range=30d", "SloppinessPage"},
			{"/api/feedback", "FeedbackPage"},
		}
		for _, ep := range endpoints {
			checkLive(ep.path, op, schemaOf(ep.tsType))
		}
	})
}
