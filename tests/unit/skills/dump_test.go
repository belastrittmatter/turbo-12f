package skills

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/skills"
)

func dumped(t *testing.T, text string) string {
	t.Helper()
	v, err := skills.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return skills.Dump(v)
}

func TestAShortValueStaysOnOneLineWithPythonsSeparators(t *testing.T) {
	t.Parallel()
	in := `{"a":1,"b":[1,2,{"c":null}],"d":true,"e":false,"f":"x"}`
	want := `{"a": 1, "b": [1, 2, {"c": null}], "d": true, "e": false, "f": "x"}`
	if got := dumped(t, in); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	for _, empty := range []string{`{}`, `[]`} {
		if got := dumped(t, empty); got != empty {
			t.Errorf("empty %s dumped as %s", empty, got)
		}
	}
}

func TestALongValueIsSplitOnePerLineAndTheKeyOrderIsKept(t *testing.T) {
	t.Parallel()
	rev, sum := strings.Repeat("a", 40), strings.Repeat("c", 64)
	in := `{"version": 1, "name": "p", "skills": {"vitest": {"repo": "owner/name", "rev": "` + rev +
		`", "path": "skills/vitest", "include": ["SKILL.md", "references/**"], "roles": ["red"], "sha256": "` + sum +
		`"}}, "aaa": 2}`
	want := "{\n" +
		"  \"version\": 1,\n" +
		"  \"name\": \"p\",\n" +
		"  \"skills\": {\n" +
		"    \"vitest\": {\n" +
		"      \"repo\": \"owner/name\",\n" +
		"      \"rev\": \"" + rev + "\",\n" +
		"      \"path\": \"skills/vitest\",\n" +
		"      \"include\": [\"SKILL.md\", \"references/**\"],\n" +
		"      \"roles\": [\"red\"],\n" +
		"      \"sha256\": \"" + sum + "\"\n" +
		"    }\n" +
		"  },\n" +
		"  \"aaa\": 2\n" +
		"}"
	if got := dumped(t, in); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAnArrayThatDoesNotFitIsSplitToo(t *testing.T) {
	t.Parallel()
	item := `"` + strings.Repeat("x", 30) + `"`
	got := dumped(t, `[`+item+`,`+item+`,`+item+`]`)
	want := "[\n  " + item + ",\n  " + item + ",\n  " + item + "\n]"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheWidthRuleCountsCharactersAndIndent(t *testing.T) {
	t.Parallel()
	// 88 columns exactly stays flat, 89 is split; two spaces per level count against the 88.
	fits := `{"k": "` + strings.Repeat("x", 88-len(`{"k": ""}`)) + `"}`
	if got := dumped(t, fits); got != fits {
		t.Errorf("a value of 88 columns was split: %s", got)
	}
	over := `{"k": "` + strings.Repeat("x", 89-len(`{"k": ""}`)) + `"}`
	if got := dumped(t, over); !strings.HasPrefix(got, "{\n  \"k\": ") {
		t.Errorf("a value of 89 columns stayed flat: %s", got)
	}
	// non-ASCII characters count once, not by byte
	wide := `{"k": "` + strings.Repeat("\u00e9", 88-len(`{"k": ""}`)) + `"}`
	if got := dumped(t, wide); got != wide {
		t.Errorf("a value of 88 characters was split: %s", got)
	}
	nested := `{"a": {"k": "` + strings.Repeat("x", 86-len(`{"a": {"k": ""}}`)) + `"}, "b": 1}`
	got := dumped(t, nested)
	if !strings.Contains(got, "\n  \"a\": {\"k\": ") {
		t.Errorf("the inner value fits with its indent and must stay on one line:\n%s", got)
	}
}

func TestStringsAreEscapedAsPythonDoes(t *testing.T) {
	t.Parallel()
	in := `{"s": "a\"b\\c\n\t\r\b\f\u0001\u007f \u00e9\u2028 \ud83d\ude00 </script> & >"}`
	want := "{\"s\": \"a\\\"b\\\\c\\n\\t\\r\\b\\f\\u0001\u007f \u00e9\u2028 \U0001F600 </script> & >\"}"
	if got := dumped(t, in); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestKeysOfASplitObjectAreEscapedToASCII(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("y", 90)
	got := dumped(t, `{"\u00e9\ud83d\ude00": "`+long+`"}`)
	want := "{\n  \"\\u00e9\\ud83d\\ude00\": \"" + long + "\"\n}"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestNumbersAreWrittenAsPythonWritesThem(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"1": "1", "-0": "0", "7": "7", "1.0": "1.0", "1e5": "100000.0", "0.1": "0.1", "1.5E-7": "1.5e-07",
		"1e16": "1e+16", "123456789012345678901234567890": "123456789012345678901234567890", "-2.50": "-2.5",
		"0.0001": "0.0001", "0.00001": "1e-05", "1e22": "1e+22", "12345678901234567.0": "1.2345678901234568e+16",
		"1E400": "Infinity", "-0.0": "-0.0",
	} {
		if got := dumped(t, "["+in+"]"); got != "["+want+"]" {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestARepeatedKeyKeepsItsFirstPlaceAndItsLastValue(t *testing.T) {
	t.Parallel()
	if got := dumped(t, `{"a": 1, "b": 2, "a": 3}`); got != `{"a": 3, "b": 2}` {
		t.Errorf("got %s", got)
	}
}

func TestInvalidJSONIsRefused(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "{", `{"a": 1} extra`, `{"a": NaN}`, "{'a': 1}", "\xff", `{"a": 1,}`} {
		if _, err := skills.DecodeJSON([]byte(text)); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}
