package mutate_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

const mod = "example.com/m"

func TestParseTestJSONReportsFailedTopLevelTestsWithTheirMessage(t *testing.T) {
	t.Parallel()
	in := strings.Join([]string{
		`{"Action":"run","Package":"example.com/m/tests/unit","Test":"TestA"}`,
		`{"Action":"output","Package":"example.com/m/tests/unit","Test":"TestA","Output":"=== RUN   TestA\n"}`,
		`{"Action":"output","Package":"example.com/m/tests/unit","Test":"TestA/sub","Output":"    a_test.go:9: got 1, want 2\n"}`,
		`{"Action":"output","Package":"example.com/m/tests/unit","Test":"TestA/sub","Output":"--- FAIL: TestA/sub (0.00s)\n"}`,
		`{"Action":"output","Package":"example.com/m/tests/unit","Test":"TestA","Output":"FAIL\n"}`,
		`{"Action":"fail","Package":"example.com/m/tests/unit","Test":"TestA/sub"}`,
		`{"Action":"fail","Package":"example.com/m/tests/unit","Test":"TestA"}`,
		`{"Action":"pass","Package":"example.com/m/tests/unit","Test":"TestB"}`,
		`{"Action":"fail","Package":"example.com/m/tests/unit"}`,
		`go: some stray line`,
	}, "\n")
	failed, build, err := mutate.ParseTestJSON(strings.NewReader(in), mod)
	if err != nil || build {
		t.Fatalf("err %v build %v", err, build)
	}
	if len(failed) != 1 || failed[0].Test != "tests/unit.TestA" || failed[0].Msg != "a_test.go:9: got 1, want 2" {
		t.Errorf("got %+v", failed)
	}
}

func TestParseTestJSONSeesABuildFailureAndACrash(t *testing.T) {
	t.Parallel()
	build := `{"Action":"output","Package":"example.com/m/tests/unit","Output":"FAIL\texample.com/m/tests/unit [build failed]\n"}` + "\n" +
		`{"Action":"fail","Package":"example.com/m/tests/unit"}`
	failed, bf, err := mutate.ParseTestJSON(strings.NewReader(build), mod)
	if err != nil || !bf || len(failed) != 0 {
		t.Errorf("build failure: %+v %v %v", failed, bf, err)
	}
	crash := `{"Action":"output","Package":"example.com/m/tests/lanes","Output":"panic: boom\n"}` + "\n" +
		`{"Action":"fail","Package":"example.com/m/tests/lanes"}`
	failed, bf, err = mutate.ParseTestJSON(strings.NewReader(crash), mod)
	if err != nil || bf || len(failed) != 1 || failed[0].Test != "tests/lanes.(package)" || failed[0].Msg != "panic: boom" {
		t.Errorf("crash: %+v %v %v", failed, bf, err)
	}
}

func TestParseTestJSONOfAPassingRunIsEmpty(t *testing.T) {
	t.Parallel()
	in := `{"Action":"pass","Package":"example.com/m/tests/unit","Test":"TestA"}` + "\n" + `{"Action":"pass","Package":"example.com/m/tests/unit"}`
	failed, bf, err := mutate.ParseTestJSON(strings.NewReader(in), mod)
	if err != nil || bf || len(failed) != 0 {
		t.Errorf("%+v %v %v", failed, bf, err)
	}
}

const profile = `mode: set
example.com/m/internal/x/x.go:5.10,7.2 2 1
example.com/m/internal/x/x.go:8.2,9.3 1 0
`

func TestReachingNamesTheProfilesThatHitTheCode(t *testing.T) {
	t.Parallel()
	hit, err := mutate.ParseCover(strings.NewReader(profile))
	if err != nil {
		t.Fatal(err)
	}
	other, err := mutate.ParseCover(strings.NewReader("mode: set\nexample.com/m/internal/x/x.go:5.10,7.2 2 0\nexample.com/m/internal/x/x.go:8.2,9.3 1 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	profiles := [][]mutate.Block{hit, other}
	f := "example.com/m/internal/x/x.go"
	for _, c := range []struct {
		line, col int
		want      []int
	}{
		{5, 10, []int{0}},   // first column of a block only the first profile hit
		{6, 1, []int{0}},    // inside it
		{8, 2, []int{1}},    // a block only the second profile hit
		{9, 2, []int{1}},    // still inside it
		{7, 2, []int{0, 1}}, // the end column is outside the block, no block describes it: run everything
		{20, 1, []int{0, 1}},
	} {
		if got := mutate.Reaching(profiles, f, c.line, c.col); !slices.Equal(got, c.want) {
			t.Errorf("line %d col %d: got %v, want %v", c.line, c.col, got, c.want)
		}
	}
	if got := mutate.Reaching([][]mutate.Block{hit[1:]}, f, 8, 2); len(got) != 0 {
		t.Errorf("a block nobody hit: got %v, want none (uncovered)", got)
	}
	if got := mutate.Reaching(profiles, "example.com/m/other.go", 8, 2); len(got) != 0 {
		t.Errorf("a file no test package links: got %v, want none", got)
	}
}

func TestParseCoverRefusesGarbage(t *testing.T) {
	t.Parallel()
	if _, err := mutate.ParseCover(strings.NewReader("mode: set\nnot a profile line\n")); err == nil {
		t.Error("garbage accepted")
	}
}

func TestAFailureMessageIsCutShort(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 500)
	in := `{"Action":"output","Package":"example.com/m/tests/unit","Test":"TestA","Output":"` + long + `\n"}` + "\n" +
		`{"Action":"fail","Package":"example.com/m/tests/unit","Test":"TestA"}`
	failed, _, err := mutate.ParseTestJSON(strings.NewReader(in), mod)
	if err != nil || len(failed) != 1 || len(failed[0].Msg) != 200 {
		t.Errorf("%+v %v", failed, err)
	}
}

func TestBuildFailedOutputTellsACompileFailureFromAFailingTest(t *testing.T) {
	t.Parallel()
	for out, want := range map[string]bool{
		"FAIL\texample.com/m/a [build failed]\nFAIL\n":                                                    true,
		"FAIL\texample.com/m/a [setup failed]\n":                                                          true,
		"# example.com/m/a\n./a.go:3:9: undefined: x\nFAIL\n":                                             true,
		"--- FAIL: TestA (0.00s)\n    a_test.go:9: got \"b.go:1:2: bad\"\nFAIL\texample.com/m/a\t0.01s\n": false,
	} {
		if got := mutate.BuildFailedOutput(out); got != want {
			t.Errorf("BuildFailedOutput(%q) = %t, want %t", out, got, want)
		}
	}
}
