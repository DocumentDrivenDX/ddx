// test-timing reads go test -json output from stdin and writes a Markdown
// table of the top N slowest tests to stdout, plus package elapsed time.
//
// Usage:
//
//	go test -json ./... | go run ./tools/test-timing
//	go run ./tools/test-timing -n 30 < test-output.json
//	go run ./tools/test-timing -timeout 600 -headroom-pct 20 -fail-on-headroom-loss -package internal/docbrowser < test-output.json
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

type testEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
}

type options struct {
	topN          int
	timeout       float64
	headroomPct   float64
	packageFilter string
}

func main() {
	n := flag.Int("n", 20, "number of slowest tests to show")
	timeout := flag.Float64("timeout", 0, "package timeout budget in seconds; enables the headroom verdict")
	headroomPct := flag.Float64("headroom-pct", 20, "percent of the timeout that must remain free")
	pkg := flag.String("package", "", "limit package headroom rows to this package path or suffix")
	fail := flag.Bool("fail-on-headroom-loss", false, "exit non-zero when a reported package exceeds its headroom target")
	flag.Parse()

	text, exceeded, err := summarize(os.Stdin, options{
		topN:          *n,
		timeout:       *timeout,
		headroomPct:   *headroomPct,
		packageFilter: *pkg,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "read error: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(text)
	if *fail && exceeded {
		os.Exit(1)
	}
}

// summarize renders the top-N test table and the package elapsed section.
// The bool is true when a reported package's elapsed time exceeds
// timeout * (1 - headroomPct/100).
func summarize(r io.Reader, opt options) (string, bool, error) {
	if opt.topN <= 0 {
		opt.topN = 20
	}
	var tests []testEvent
	packages := map[string]testEvent{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		var ev testEvent
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			continue
		}
		if ev.Action != "pass" && ev.Action != "fail" {
			continue
		}
		if ev.Test == "" {
			if ev.Package != "" && packageSelected(ev.Package, opt.packageFilter) {
				packages[ev.Package] = ev
			}
			continue
		}
		tests = append(tests, ev)
	}
	if err := scanner.Err(); err != nil {
		return "", false, err
	}

	sort.Slice(tests, func(i, j int) bool {
		return tests[i].Elapsed > tests[j].Elapsed
	})
	top := tests
	if len(top) > opt.topN {
		top = top[:opt.topN]
	}

	var b strings.Builder
	if len(top) == 0 {
		b.WriteString("# Test Timing Summary\n\nNo test results found.\n")
	} else {
		fmt.Fprintf(&b, "# Top %d Slowest Tests\n\n", len(top))
		b.WriteString("| Rank | Test | Package | Elapsed (s) | Result |\n")
		b.WriteString("|------|------|---------|-------------|--------|\n")
		for i, ev := range top {
			status := "PASS"
			if ev.Action == "fail" {
				status = "FAIL"
			}
			fmt.Fprintf(&b, "| %d | `%s` | `%s` | %.3f | %s |\n", i+1, ev.Test, ev.Package, ev.Elapsed, status)
		}
	}

	target, checkHeadroom := headroomTarget(opt)
	exceeded := false
	if len(packages) > 0 {
		rows := make([]testEvent, 0, len(packages))
		for _, ev := range packages {
			rows = append(rows, ev)
		}
		sort.Slice(rows, func(i, j int) bool {
			return rows[i].Elapsed > rows[j].Elapsed
		})
		b.WriteString("\n# Package Elapsed\n\n")
		if checkHeadroom {
			fmt.Fprintf(&b, "Headroom target is %.3fs (%g%% of the %.3fs timeout must stay free).\n\n", target, opt.headroomPct, opt.timeout)
			b.WriteString("| Package | Elapsed (s) | Headroom target (s) | Verdict |\n")
			b.WriteString("|---------|-------------|---------------------|----------|\n")
		} else {
			b.WriteString("| Package | Elapsed (s) |\n")
			b.WriteString("|---------|-------------|\n")
		}
		for _, ev := range rows {
			if checkHeadroom {
				verdict := "headroom PASS"
				if ev.Elapsed > target {
					verdict = "headroom FAIL"
					exceeded = true
				}
				fmt.Fprintf(&b, "| `%s` | %.3f | %.3f | %s |\n", ev.Package, ev.Elapsed, target, verdict)
				continue
			}
			fmt.Fprintf(&b, "| `%s` | %.3f |\n", ev.Package, ev.Elapsed)
		}
	}
	return b.String(), exceeded, nil
}

func headroomTarget(opt options) (float64, bool) {
	if opt.timeout <= 0 {
		return 0, false
	}
	pct := opt.headroomPct
	if pct < 0 {
		pct = 0
	}
	return opt.timeout * (1 - pct/100), true
}

func packageSelected(pkg, filter string) bool {
	if filter == "" {
		return true
	}
	return pkg == filter || strings.HasSuffix(pkg, "/"+filter)
}
