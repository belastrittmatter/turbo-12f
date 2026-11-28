package unit

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The runner caps an output stream at its first and last MiB. A `go test -json` run of the factory's
// own unit tier prints 3.75 MB of events, nearly all of them output events of passing tests, so the
// failing test's events fell into the dropped middle and red was refused. A go-json capture drops the
// output events of passing tests as they stream; these tests feed a stream through it the way the
// pipe does (in chunks that split lines) and give what it kept to red.

// capEv is one event of a `go test -json` stream.
type capEv struct {
	pkg, action, test, output string
	elapsed                   float64
}

func capLines(events ...capEv) string {
	var out strings.Builder
	quote := func(s string) string { data, _ := json.Marshal(s); return string(data) }
	for _, e := range events {
		out.WriteString(`{"Time":"2026-11-17T10:00:00.123456789Z","Action":` + quote(e.action) + `,"Package":` + quote(e.pkg))
		if e.test != "" {
			out.WriteString(`,"Test":` + quote(e.test))
		}
		if e.action == "output" {
			out.WriteString(`,"Output":` + quote(e.output))
		}
		if e.elapsed > 0 {
			out.WriteString(`,"Elapsed":` + strconv.FormatFloat(e.elapsed, 'f', -1, 64))
		}
		out.WriteString("}\n")
	}
	return out.String()
}

// capNoise is tests passing tests of one package, each printing lines output events of 4 KB.
func capNoise(pkg string, tests, lines int) []capEv {
	var events []capEv
	chatter := "    progress:" + strings.Repeat(" step", 800) + "\n"
	for i := range tests {
		name := fmt.Sprintf("TestChatty%03d", i)
		events = append(events, capEv{pkg: pkg, action: "run", test: name},
			capEv{pkg: pkg, action: "output", test: name, output: "=== RUN   " + name + "\n"})
		for range lines {
			events = append(events, capEv{pkg: pkg, action: "output", test: name, output: chatter})
		}
		events = append(events,
			capEv{pkg: pkg, action: "output", test: name, output: "--- PASS: " + name + " (0.01s)\n"},
			capEv{pkg: pkg, action: "pass", test: name, elapsed: 0.01})
	}
	return events
}

// capFailing is one test failing at add_test.go:8.
func capFailing(pkg, name string) []capEv {
	return []capEv{
		{pkg: pkg, action: "run", test: name},
		{pkg: pkg, action: "output", test: name, output: "=== RUN   " + name + "\n"},
		{pkg: pkg, action: "output", test: name, output: engAssertLine("add_test.go", 8)},
		{pkg: pkg, action: "output", test: name, output: "--- FAIL: " + name + " (0.00s)\n"},
		{pkg: pkg, action: "fail", test: name, elapsed: 0.01},
	}
}

func capPkgEnd(pkg string, failed bool) []capEv {
	if failed {
		return []capEv{{pkg: pkg, action: "output", output: "FAIL\n"},
			{pkg: pkg, action: "output", output: "FAIL\t" + pkg + "\t0.5s\n"}, {pkg: pkg, action: "fail", elapsed: 0.5}}
	}
	return []capEv{{pkg: pkg, action: "output", output: "ok  \t" + pkg + "\t0.5s\n"}, {pkg: pkg, action: "pass", elapsed: 0.5}}
}

// capBig is 25 chatty passing tests, 1.3 MB of events.
var capBig = sync.OnceValue(func() string { return capLines(capNoise(capPackage, 25, 13)...) })

func capJoin(parts ...[]capEv) []capEv {
	var all []capEv
	for _, p := range parts {
		all = append(all, p...)
	}
	return all
}

// capture is what the runner keeps of stream written through a pipe in 4093-byte chunks.
func capture(goJSON bool, stream string) string {
	c := runner.NewCapture(goJSON)
	for len(stream) > 0 {
		n := min(4093, len(stream))
		_, _ = c.Write([]byte(stream[:n]))
		stream = stream[n:]
	}
	_ = c.Close()
	return c.String()
}

func capCount(output, action string) int {
	n := 0
	for line := range strings.SplitSeq(output, "\n") {
		if strings.Contains(line, `"Action":"`+action+`"`) {
			n++
		}
	}
	return n
}

const capPackage = "example.com/add"

// The stream of the bug: more than two MiB, one failing test in the middle of it.
func capMiddle() string {
	return capBig() + capLines(capJoin(capFailing(capPackage, "TestAdd"))...) + capBig() + capLines(capPkgEnd(capPackage, true)...)
}

func TestAGoJSONStreamOverTwoMiBLosesTheFailingTestWithoutTheFilter(t *testing.T) {
	t.Parallel()
	stream := capMiddle()
	if len(stream) < 2<<20 {
		t.Fatalf("the stream is %d bytes, want over 2 MiB", len(stream))
	}
	kept := capture(false, stream)
	engContains(t, "kept", kept, "bytes dropped from the middle")
	engEqual(t, "failing tests seen", len(tdd.ParseGoJSON(kept).Failed), 0)
	c := engGoCase(t, nil)
	_, err := c.goRed(engGoFailing(kept), nil)
	c.wantRefused(err, "red-assertion")
}

func TestAGoJSONStreamOverTwoMiBKeepsTheFailingTestAndRedAcceptsIt(t *testing.T) {
	t.Parallel()
	stream := capMiddle()
	kept := capture(true, stream)
	if len(kept) > 200<<10 {
		t.Errorf("the capture is %d bytes, want it far under the %d bytes of the stream", len(kept), len(stream))
	}
	engNotContains(t, "kept", kept, "bytes dropped from the middle")
	report := tdd.ParseGoJSON(kept)
	engEqual(t, "failing tests", report.Failed, []string{"TestAdd"})
	c := engGoCase(t, nil)
	out, err := c.goRed(engGoFailing(kept), map[string]any{"last_assertion_line": 8})
	if err != nil {
		t.Fatalf("red refused the filtered stream: %v\n%s", err, out)
	}
	engEqual(t, "step", c.step(), "green")
	d := engGoCase(t, nil)
	_, err = d.goRed(engGoFailing(kept), map[string]any{"last_assertion_line": 9})
	d.wantRefused(err, "red-location")
	engContains(t, "message", d.message(), "add_test.go:9")
}

func TestAGoJSONCaptureKeepsAFailedTestsEventsAndOnlyTheEndOfAPassingOne(t *testing.T) {
	t.Parallel()
	events := capJoin(capNoise(capPackage, 3, 5), capFailing(capPackage, "TestAdd"), capPkgEnd(capPackage, true))
	stream := capLines(events...)
	kept := capture(true, stream)
	// 3 passing tests of 7 output events each, and the failing test's 3 output events and the package's 2.
	engEqual(t, "output events in the stream", capCount(stream, "output"), 3*7+3+2)
	engEqual(t, "output events kept", capCount(kept, "output"), 3+2)
	engEqual(t, "run events kept: the failing test's", capCount(kept, "run"), 1)
	engEqual(t, "pass events kept: each passing test's end", capCount(kept, "pass"), 3)
	engEqual(t, "fail events kept", capCount(kept, "fail"), capCount(stream, "fail"))
	engNotContains(t, "kept", kept, "progress:")
	engContains(t, "kept", kept, "--- FAIL: TestAdd")
	slow := tdd.SlowestTests(kept, 3)
	engEqual(t, "slowest tests are still read", len(slow), 3)
}

func TestAGoJSONPausedAndContinuedParallelTestsAreHeldUntilTheyEnd(t *testing.T) {
	t.Parallel()
	events := []capEv{
		{pkg: capPackage, action: "run", test: "TestA"}, {pkg: capPackage, action: "pause", test: "TestA"},
		{pkg: capPackage, action: "run", test: "TestB"}, {pkg: capPackage, action: "pause", test: "TestB"},
		{pkg: capPackage, action: "cont", test: "TestA"}, {pkg: capPackage, action: "cont", test: "TestB"},
		{pkg: capPackage, action: "output", test: "TestB", output: engAssertLine("add_test.go", 8)},
		{pkg: capPackage, action: "pass", test: "TestA", elapsed: 0.2}, {pkg: capPackage, action: "fail", test: "TestB", elapsed: 0.1},
	}
	kept := capture(true, capLines(append(events, capPkgEnd(capPackage, true)...)...))
	engEqual(t, "pause events kept: the failing test's", capCount(kept, "pause"), 1)
	engEqual(t, "cont events kept", capCount(kept, "cont"), 1)
	engNotContains(t, "kept", kept, `"Test":"TestA","Time"`)
	engEqual(t, "failing tests", tdd.ParseGoJSON(kept).Failed, []string{"TestB"})
}

func TestAGoJSONParentWithOneFailingSubtestKeepsTheFailingSubtestAndItsParent(t *testing.T) {
	t.Parallel()
	const parent = "TestTable"
	table := []capEv{
		{pkg: capPackage, action: "run", test: parent},
		{pkg: capPackage, action: "output", test: parent, output: "=== RUN   " + parent + "\n"},
		{pkg: capPackage, action: "run", test: parent + "/pos"},
		{pkg: capPackage, action: "output", test: parent + "/pos", output: "    passing case chatter\n"},
		{pkg: capPackage, action: "pass", test: parent + "/pos", elapsed: 0.01},
		{pkg: capPackage, action: "run", test: parent + "/neg"},
		{pkg: capPackage, action: "output", test: parent + "/neg", output: engAssertLine("add_test.go", 12)},
		{pkg: capPackage, action: "output", test: parent + "/neg", output: "    --- FAIL: " + parent + "/neg (0.00s)\n"},
		{pkg: capPackage, action: "fail", test: parent + "/neg", elapsed: 0.01},
		{pkg: capPackage, action: "output", test: parent, output: "--- FAIL: " + parent + " (0.00s)\n"},
		{pkg: capPackage, action: "fail", test: parent, elapsed: 0.01},
	}
	stream := capBig() + capLines(table...) + capBig() + capLines(capPkgEnd(capPackage, true)...)
	kept := capture(true, stream)
	report := tdd.ParseGoJSON(kept)
	engEqual(t, "failing tests", report.Failed, []string{parent + "/neg"})
	engNotContains(t, "kept", kept, "passing case chatter")
	engContains(t, "kept", kept, "--- FAIL: "+parent+" (0.00s)")
	c := engGoCase(t, nil)
	if out, err := c.goRed(engGoFailing(kept), map[string]any{"last_assertion_line": 12}); err != nil {
		t.Fatalf("red refused: %v\n%s", err, out)
	}
	engEqual(t, "step", c.step(), "green")
}

func TestAGoJSONPackageBuildFailureInTheMiddleIsKeptAndRedRefusesIt(t *testing.T) {
	t.Parallel()
	const broken = "example.com/broken"
	build := []capEv{
		{pkg: broken, action: "output", output: "# " + broken + " [" + broken + ".test]\n"},
		{pkg: broken, action: "output", output: "./add_test.go:8:9: undefined: Add\n"},
		{pkg: broken, action: "output", output: "FAIL\t" + broken + " [build failed]\n"},
		{pkg: broken, action: "fail", elapsed: 0},
	}
	stream := capBig() + capLines(build...) + capBig() + capLines(capPkgEnd(capPackage, false)...)
	kept := capture(true, stream)
	engContains(t, "kept", kept, "undefined: Add")
	engContains(t, "kept", kept, "[build failed]")
	c := engGoCase(t, nil)
	_, err := c.goRed(engGoFailing(kept), nil)
	c.wantRefused(err, "red-not-red")
	engContains(t, "message", c.message(), "a panic or a build failure is not a proper red")
	engNotContains(t, "the stream without the filter", capture(false, stream), "[build failed]")
}

func TestAGoJSONPanicInTheMiddleIsKeptWhetherOrNotItsTestEnded(t *testing.T) {
	t.Parallel()
	const crashed = "example.com/crashed"
	// The process died: TestBoom has no end event, only the package does.
	panicked := []capEv{
		{pkg: crashed, action: "run", test: "TestBoom"},
		{pkg: crashed, action: "output", test: "TestBoom", output: "=== RUN   TestBoom\n"},
		{pkg: crashed, action: "output", test: "TestBoom", output: "panic: runtime error: index out of range [3] with length 3\n"},
		{pkg: crashed, action: "output", test: "TestBoom", output: "\ngoroutine 7 [running]:\n"},
		{pkg: crashed, action: "output", output: "FAIL\t" + crashed + "\t0.01s\n"},
		{pkg: crashed, action: "fail", elapsed: 0.01},
	}
	stream := capBig() + capLines(capJoin(panicked, capFailing(capPackage, "TestAdd"))...) + capBig() +
		capLines(capPkgEnd(capPackage, true)...)
	kept := capture(true, stream)
	engContains(t, "kept", kept, "panic: runtime error")
	engContains(t, "kept", kept, "goroutine 7 [running]")
	// The crashed package reported, so its held test was written out then, before the later events.
	engEqual(t, "the panic comes before what ran after the package", strings.Index(kept, "panic: runtime") < strings.Index(kept, "--- FAIL: TestAdd"), true)
	c := engGoCase(t, nil)
	_, err := c.goRed(engGoFailing(kept), nil)
	c.wantRefused(err, "red-not-red")
	// A panic whose test never ended and whose package never reported is kept when the stream ends.
	cut := capLines(capJoin(capNoise(capPackage, 2, 3), panicked[:4])...)
	engContains(t, "a stream cut short", capture(true, cut), "panic: runtime error")
}

func TestAGoJSONStreamOfPassingTestsIsKeptAsTheirTimesAndTheSummary(t *testing.T) {
	t.Parallel()
	stream := capBig() + capBig() + capLines(capPkgEnd(capPackage, false)...)
	if len(stream) < 2<<20 {
		t.Fatalf("the stream is %d bytes, want over 2 MiB", len(stream))
	}
	kept := capture(true, stream)
	if len(kept) > 100<<10 {
		t.Errorf("the capture is %d bytes", len(kept))
	}
	report := tdd.ParseGoJSON(kept)
	engEqual(t, "failing tests", len(report.Failed), 0)
	engEqual(t, "the summary is kept", strings.Contains(report.Text, "ok  \t"+capPackage), true)
	engEqual(t, "slowest tests", len(tdd.SlowestTests(kept, 5)), 5)
	c := engGoCase(t, nil)
	_, err := c.goRed(tdd.Outcome{ExitCode: 0, Output: kept}, nil)
	c.wantRefused(err, "red-tautology")
}

func TestAGoJSONFailingTestsOutputIsKeptWholeAcrossPackagesRunningTogether(t *testing.T) {
	t.Parallel()
	// Two packages interleave: the failing test of one is running while the other's tests pass.
	const other = "example.com/other"
	events := []capEv{
		{pkg: capPackage, action: "run", test: "TestAdd"},
		{pkg: other, action: "run", test: "TestAdd"},
		{pkg: capPackage, action: "output", test: "TestAdd", output: engAssertLine("add_test.go", 8)},
		{pkg: other, action: "output", test: "TestAdd", output: "other package's TestAdd passed noisily\n"},
		{pkg: other, action: "pass", test: "TestAdd", elapsed: 0.01},
		{pkg: capPackage, action: "output", test: "TestAdd", output: "--- FAIL: TestAdd (0.00s)\n"},
		{pkg: capPackage, action: "fail", test: "TestAdd", elapsed: 0.01},
	}
	kept := capture(true, capLines(append(events, capPkgEnd(capPackage, true)...)...))
	engContains(t, "kept", kept, "--- FAIL: TestAdd")
	engContains(t, "kept", kept, "add_test.go:8")
	engNotContains(t, "kept", kept, "passed noisily")
}

func TestAGoJSONOneTestPrintingWithoutEndKeepsItsStartAndItsEndAndIsBounded(t *testing.T) {
	t.Parallel()
	events := []capEv{{pkg: capPackage, action: "run", test: "TestAdd"},
		{pkg: capPackage, action: "output", test: "TestAdd", output: "=== RUN   TestAdd\n"}}
	chatter := "    progress:" + strings.Repeat(" step", 800) + "\n"
	for range 700 { // 2.8 MB from one test
		events = append(events, capEv{pkg: capPackage, action: "output", test: "TestAdd", output: chatter})
	}
	events = append(events, capEv{pkg: capPackage, action: "output", test: "TestAdd", output: engAssertLine("add_test.go", 8)},
		capEv{pkg: capPackage, action: "fail", test: "TestAdd", elapsed: 1})
	passing := append([]capEv(nil), events[:len(events)-2]...)
	passing = append(passing, capEv{pkg: capPackage, action: "pass", test: "TestAdd", elapsed: 1})

	kept := capture(true, capLines(events...))
	if len(kept) > 200<<10 {
		t.Errorf("a failing test's output is %d bytes, want it bounded", len(kept))
	}
	engContains(t, "kept", kept, "=== RUN   TestAdd")
	engContains(t, "kept", kept, "add_test.go:8")
	engContains(t, "kept", kept, "bytes of this test's events dropped")
	engEqual(t, "failing tests", tdd.ParseGoJSON(kept).Failed, []string{"TestAdd"})
	engEqual(t, "a passing test's output", len(capture(true, capLines(passing...))) < 2<<10, true)
}

func TestAGoJSONCaptureLeavesOtherOutputAlone(t *testing.T) {
	t.Parallel()
	plain := "--- PASS: TestX (0.00s)\nok  \texample.com/x\t0.01s\n{\"not\": \"an event\"}\n{broken\n\nno newline at the end"
	engEqual(t, "plain text, filter on", capture(true, plain), plain)
	engEqual(t, "plain text, filter off", capture(false, plain), plain)
	// Without the go-json flag the same events are kept as they are, and capped as before.
	stream := capMiddle()
	engEqual(t, "events, filter off", capture(false, stream[:1<<20]), stream[:1<<20])
	engContains(t, "events over the cap, filter off", capture(false, stream), "bytes dropped from the middle")
}

func TestAGoJSONLinesThatAreNotEventsKeepTheirPlaceBesideHeldOutput(t *testing.T) {
	t.Parallel()
	stream := "# example.com/add\n" + capLines(capEv{pkg: capPackage, action: "run", test: "TestAdd"},
		capEv{pkg: capPackage, action: "output", test: "TestAdd", output: "held\n"}) +
		"a line the go tool printed itself\n" +
		capLines(capEv{pkg: capPackage, action: "fail", test: "TestAdd"})
	kept := capture(true, stream)
	engEqual(t, "line order", strings.Index(kept, "# example.com/add") < strings.Index(kept, `"Action":"run"`), true)
	engContains(t, "kept", kept, "a line the go tool printed itself\n")
	engContains(t, "kept", kept, "held")
}
