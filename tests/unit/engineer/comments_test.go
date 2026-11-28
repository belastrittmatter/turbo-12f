package engineer_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
)

func texts(lang engineer.Lang, src string) []string {
	var out []string
	for _, c := range engineer.Comments(lang, src) {
		out = append(out, strings.TrimSpace(c.Text))
	}
	return out
}

func TestTheLexerFindsCommentsAndSkipsWhatOnlyLooksLikeOne(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		lang engineer.Lang
		src  string
		want []string
	}{
		{"line", engineer.LangJS, "const a = 1; // one\nconst b = 2;\n", []string{"one"}},
		{"block", engineer.LangJS, "/* a\n b */ const a = 1;\n", []string{"a\n b"}},
		{"url in a double quoted string", engineer.LangJS, `const u = "http://example.com/a"; // real` + "\n", []string{"real"}},
		{"url in single quotes", engineer.LangJS, "const u = 'https://x.dev'\n", nil},
		{"escaped quote", engineer.LangJS, `const s = "a \" // not"; // yes` + "\n", []string{"yes"}},
		{"template literal", engineer.LangJS, "const s = `a // b ${x} /* c */`;\n", nil},
		{"template expression holds code", engineer.LangJS, "const s = `a ${ f(\"}\") /* real */ } b`;\n", []string{"real"}},
		{"nested template", engineer.LangJS, "const s = `a ${ `b ${c} // no` } // no`; // yes\n", []string{"yes"}},
		{"regex literal with slashes and quotes", engineer.LangJS, `const re = /["'/]+\/\/x/g; // yes` + "\n", []string{"yes"}},
		{"regex class holds a slash", engineer.LangJS, "const re = /[/]x/; // yes\n", []string{"yes"}},
		{"division", engineer.LangJS, "const q = a / b / c; // yes\n", []string{"yes"}},
		{"return regex", engineer.LangJS, "function f() { return /\\/\\//.test(s) }\n", nil},
		{"shebang is no comment", engineer.LangJS, "#!/usr/bin/env node\nrun();\n", nil},
		{"jsx apostrophe stays on its line", engineer.LangJS, "const a = <p>Don't</p>;\nconst b = 1; // yes\n", []string{"yes"}},
		{"go raw string", engineer.LangGo, "var s = `// not\n/* not */`\n// yes\n", []string{"yes"}},
		{"go rune", engineer.LangGo, "var r = '\"' // yes\n", []string{"yes"}},
		{"css has block comments only", engineer.LangCSS, "a { background: url(//x.png); } /* yes */\n", []string{"yes"}},
		{"scss has both", engineer.LangSCSS, "a { background: url(//x.png); } // yes\n", []string{"yes"}},
		{"python line and shebang", engineer.LangPython, "#!/usr/bin/env python3\nx = 1 # yes\n", []string{"yes"}},
		{"python floor div is not comment", engineer.LangPython, "q = a // b\n", nil},
		{"python triple quoted strings", engineer.LangPython, "s = \"\"\"line1\n# not a comment\n\"\"\"\nt = '''\n# also not\n'''\nx = 1 # real\n", []string{"real"}},
		{"python prefixed strings", engineer.LangPython, "a = r\"# no\" + r'# no' + b\"# no\" + u\"# no\" + rf\"\"\"\n# no\n\"\"\" + rb'''# no'''\nb = f\"val {x:#x} # no\" # yes\n", []string{"yes"}},
		{"python 3.12 fstring nested quotes", engineer.LangPython, "s = f\"hi {d[\"k\"]} # no\" # real\n", []string{"real"}},
		{"rust line and doc comments", engineer.LangRust, "/// doc\n//! inner\nlet x = 1; // yes\n", []string{"/ doc", "! inner", "yes"}},
		{"rust nested block comments", engineer.LangRust, "/* outer /* inner // inside */ still outer */ let x = 1; // yes\n", []string{"outer /* inner // inside */ still outer", "yes"}},
		{"rust raw and byte strings", engineer.LangRust, "let a = r\"// no\";\nlet b = r#\"/* no */\"#;\nlet c = br##\"// \"# still\"##;\nlet d = cr#\"# // no\"#;\nlet e = b\"// no\";\nlet f = \"line1\n// no\"; // yes\n", []string{"yes"}},
		{"rust attributes are not comments", engineer.LangRust, "#![allow(unused)]\n#[derive(Debug)]\n#[doc = \"// no\"]\nfn f() {} // yes\n", []string{"yes"}},
		{"rust lifetimes and char literals", engineer.LangRust, "fn f<'a, 'b>(s: &'a str, c: char) -> char { let _ = '\\''; let _ = '\"'; 'x' } // yes\n", []string{"yes"}},
	}
	for _, c := range cases {
		got := texts(c.lang, c.src)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCommentLinesAreOneBasedAndBlocksSpanLines(t *testing.T) {
	t.Parallel()
	got := engineer.Comments(engineer.LangJS, "const a = 1;\n/* x\ny */\nconst b = 2; // z\n")
	if len(got) != 2 || got[0].Line != 2 || got[0].EndLine != 3 || !got[0].Block || got[1].Line != 4 || got[1].Block {
		t.Fatalf("%+v", got)
	}
}

func TestOnlyAddedCommentsOutsideTheDirectiveAllowlistAreRefused(t *testing.T) {
	t.Parallel()
	src := strings.Join([]string{
		"/**",
		" * Copyright 2026 Example, licensed under MIT",
		" */",
		"// @ts-expect-error the type is wrong on purpose",
		"// eslint-disable-next-line no-console",
		"/// <reference types=\"vite/client\" />",
		"// old comment nobody touched",
		"export const a = 1; // trailing words",
		"/* block",
		"   words */",
		"// custom: keep",
		"",
	}, "\n")
	added := []gitio.LineRange{{From: 1, To: 6}, {From: 8, To: 11}}
	hits := engineer.AddedComments("src/a.ts", src, added, []string{"custom:"})
	if len(hits) != 2 || hits[0].Line != 8 || hits[0].Text != "trailing words" || hits[1].Line != 9 {
		t.Fatalf("%+v", hits)
	}
}

func TestALicenceHeaderIsOnlyAllowedBeforeAnyCode(t *testing.T) {
	t.Parallel()
	all := []gitio.LineRange{{From: 1, To: 10}}
	if hits := engineer.AddedComments("a.ts", "// SPDX-License-Identifier: MIT\nconst a = 1;\n", all, nil); len(hits) != 0 {
		t.Fatalf("%+v", hits)
	}
	if hits := engineer.AddedComments("a.ts", "const a = 1;\n// Copyright is mine\n", all, nil); len(hits) != 1 {
		t.Fatalf("a licence comment after code is a comment: %+v", hits)
	}
	if hits := engineer.AddedComments("a.ts", "// the helper\nconst a = 1;\n", all, nil); len(hits) != 1 {
		t.Fatalf("%+v", hits)
	}
}

func TestGoDirectivesAndLanguagesTheBanDoesNotReadAreLeftAlone(t *testing.T) {
	t.Parallel()
	all := []gitio.LineRange{{From: 1, To: 10}}
	if hits := engineer.AddedComments("a.go", "//go:build linux\n\npackage a\n\n//nolint:errcheck\nvar x = 1\n", all, nil); len(hits) != 0 {
		t.Fatalf("%+v", hits)
	}
	if hits := engineer.AddedComments("README.md", "<!-- note -->\n", all, nil); len(hits) != 0 {
		t.Fatalf("%+v", hits)
	}
	if engineer.LangOf("a.txt") != engineer.LangNone || engineer.LangOf("A.TSX") != engineer.LangJS ||
		engineer.LangOf("mod.py") != engineer.LangPython || engineer.LangOf("stubs.pyi") != engineer.LangPython ||
		engineer.LangOf("lib.rs") != engineer.LangRust {
		t.Fatal("LangOf")
	}
}

func TestPythonDirectivesAndRustCommentsInAddedComments(t *testing.T) {
	t.Parallel()
	all := []gitio.LineRange{{From: 1, To: 30}}
	pySrc := strings.Join([]string{
		"#!/usr/bin/env python3",
		"# -*- coding: utf-8 -*-",
		"# coding: utf-8",
		"x = 1  # noqa: E501",
		"y = 2  # type: ignore[assignment]",
		"z = 3  # pyright: ignore",
		"w = 4  # mypy: ignore-errors",
		"p = 5  # pylint: disable=unused-variable",
		"q = 6  # ruff: noqa: F401",
		"# fmt: off",
		"# isort: skip",
		"if a:  # pragma: no cover",
		"    pass  # nosec",
		"real = 1  # explain this",
		"",
	}, "\n")
	pyHits := engineer.AddedComments("app.py", pySrc, all, nil)
	if len(pyHits) != 1 || pyHits[0].Line != 14 || pyHits[0].Text != "explain this" {
		t.Fatalf("pyHits = %+v", pyHits)
	}
	rsSrc := "fn f<'a>(s: &'a str) -> &'a str { s } // why\n"
	rsHits := engineer.AddedComments("src/lib.rs", rsSrc, all, nil)
	if len(rsHits) != 1 || rsHits[0].Line != 1 || rsHits[0].Text != "why" {
		t.Fatalf("rsHits = %+v", rsHits)
	}
}
