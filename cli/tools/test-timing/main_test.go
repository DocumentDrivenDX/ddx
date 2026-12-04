package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSummarizeIncludesPackageElapsedAndHeadroom(t *testing.T) {
	within := testJSON(t, []testEvent{
		{Action: "pass", Package: "github.com/DocumentDrivenDX/ddx/internal/agent", Test: "TestFast", Elapsed: 1.25},
		{Action: "pass", Package: "github.com/DocumentDrivenDX/ddx/internal/agent", Test: "", Elapsed: 100},
	})
	text, exceeded, err := summarize(strings.NewReader(within), options{
		topN:        20,
		timeout:     600,
		headroomPct: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if exceeded {
		t.Fatal("package inside the headroom target was reported as exceeded")
	}
	for _, want := range []string{"TestFast", "100.000", "480.000", "headroom PASS"} {
		if !strings.Contains(text, want) {
			t.Fatalf("within-budget summary missing %q\n%s", want, text)
		}
	}

	over := testJSON(t, []testEvent{
		{Action: "pass", Package: "github.com/DocumentDrivenDX/ddx/internal/agent", Test: "TestSlow", Elapsed: 12},
		{Action: "pass", Package: "github.com/DocumentDrivenDX/ddx/internal/agent", Test: "", Elapsed: 500},
		{Action: "pass", Package: "github.com/DocumentDrivenDX/ddx/cmd", Test: "", Elapsed: 900},
	})
	text, exceeded, err = summarize(strings.NewReader(over), options{
		topN:          20,
		timeout:       600,
		headroomPct:   20,
		packageFilter: "internal/agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !exceeded {
		t.Fatal("package over the headroom target was not reported as exceeded")
	}
	if !strings.Contains(text, "500.000") || !strings.Contains(text, "headroom FAIL") {
		t.Fatalf("over-budget summary missing the failure verdict\n%s", text)
	}
	if strings.Contains(text, "github.com/DocumentDrivenDX/ddx/cmd") {
		t.Fatalf("package filter leaked an unselected package\n%s", text)
	}
}

func testJSON(t *testing.T, events []testEvent) string {
	t.Helper()
	var b strings.Builder
	for _, ev := range events {
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return b.String()
}
