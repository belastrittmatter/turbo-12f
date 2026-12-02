package mutate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

const (
	KindEqToNe     = "eq-to-ne"
	KindNeToEq     = "ne-to-eq"
	KindLtToLe     = "lt-to-le"
	KindLeToLt     = "le-to-lt"
	KindGtToGe     = "gt-to-ge"
	KindGeToGt     = "ge-to-gt"
	KindAndToOr    = "and-to-or"
	KindOrToAnd    = "or-to-and"
	KindIfNegate   = "if-negate"
	KindReturnNil  = "return-err-nil"
	KindCallDelete = "call-delete"
	KindZeroToOne  = "zero-to-one"
	KindOneToZero  = "one-to-zero"
)

var binaryKinds = map[token.Token]struct{ kind, repl string }{
	token.EQL:  {KindEqToNe, "!="},
	token.NEQ:  {KindNeToEq, "=="},
	token.LSS:  {KindLtToLe, "<="},
	token.LEQ:  {KindLeToLt, "<"},
	token.GTR:  {KindGtToGe, ">="},
	token.GEQ:  {KindGeToGt, ">"},
	token.LAND: {KindAndToOr, "||"},
	token.LOR:  {KindOrToAnd, "&&"},
}

type Mutant struct {
	File     string
	Function string
	Kind     string
	Line     int
	Col      int
	Start    int
	End      int
	Repl     string
	Original string
	Mutated  string
	LineHash string
	Ordinal  int
}

func (m Mutant) Fingerprint() string {
	h := sha256.Sum256([]byte(strings.Join([]string{m.File, m.Function, m.Kind, m.LineHash, strconv.Itoa(m.Ordinal)}, "\x00")))
	return hex.EncodeToString(h[:8])
}

func (m Mutant) Apply(src []byte) []byte {
	out := make([]byte, 0, len(src)+len(m.Repl))
	out = append(out, src[:m.Start]...)
	out = append(out, m.Repl...)
	return append(out, src[m.End:]...)
}

func hashLine(line string) string {
	h := sha256.Sum256([]byte(line))
	return hex.EncodeToString(h[:])
}

func Find(file string, src []byte) ([]Mutant, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(src), "\n")
	var found []Mutant
	add := func(fn, kind string, from, to token.Pos, repl string) {
		start, end := fset.Position(from), fset.Position(to)
		found = append(found, Mutant{
			File: file, Function: fn, Kind: kind, Line: start.Line, Col: start.Column,
			Start: start.Offset, End: end.Offset, Repl: repl,
		})
	}
	text := func(a, b ast.Node) string {
		return string(src[fset.Position(a.Pos()).Offset:fset.Position(b.End()).Offset])
	}
	for _, decl := range f.Decls {
		if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			continue
		}
		fn := funcName(decl)
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.GenDecl:
				return n.Tok != token.CONST
			case *ast.BinaryExpr:
				if k, ok := binaryKinds[n.Op]; ok {
					add(fn, k.kind, n.OpPos, n.OpPos+token.Pos(len(n.Op.String())), k.repl)
				}
			case *ast.IfStmt:
				add(fn, KindIfNegate, n.Cond.Pos(), n.Cond.End(), "!("+text(n.Cond, n.Cond)+")")
			case *ast.ReturnStmt:
				if last := len(n.Results) - 1; last >= 0 {
					if id, ok := n.Results[last].(*ast.Ident); ok && id.Name == "err" {
						add(fn, KindReturnNil, id.Pos(), id.End(), "nil")
					}
				}
			case *ast.ExprStmt:
				if call, ok := n.X.(*ast.CallExpr); ok && !isPanic(call) {
					add(fn, KindCallDelete, n.Pos(), n.End(), "")
				}
			case *ast.BasicLit:
				switch {
				case n.Kind == token.INT && n.Value == "0":
					add(fn, KindZeroToOne, n.Pos(), n.End(), "1")
				case n.Kind == token.INT && n.Value == "1":
					add(fn, KindOneToZero, n.Pos(), n.End(), "0")
				}
			}
			return true
		})
	}
	seen := map[string]int{}
	kept := found[:0]
	for _, m := range found {
		mutated := m.Apply(src)
		m.Original = strings.TrimSpace(lines[m.Line-1])
		m.Mutated = strings.TrimSpace(strings.Split(string(mutated), "\n")[m.Line-1])
		m.LineHash = hashLine(m.Original)
		key := fmt.Sprintf("%s\x00%s\x00%s", m.Function, m.Kind, m.LineHash)
		m.Ordinal = seen[key]
		seen[key]++
		kept = append(kept, m)
	}
	return kept, nil
}

func isPanic(call *ast.CallExpr) bool {
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "panic"
}

func funcName(decl ast.Decl) string {
	fd, ok := decl.(*ast.FuncDecl)
	if !ok {
		return "(package)"
	}
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	switch t := fd.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		return "(*" + typeName(t.X) + ")." + fd.Name.Name
	default:
		return "(" + typeName(t) + ")." + fd.Name.Name
	}
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	}
	return "?"
}
