package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestADR023CodifiesOperatorAcceptanceSignal(t *testing.T) {
	path := filepath.Join("..", "..", "docs/helix/02-design/adr/ADR-023-bead-lifecycle-quality-policy.md")
	data, err := os.ReadFile(path)
	require.NoError(t, err, "read ADR-023")
	adr023 := string(data)

	// Verify WARN-ONLY default is documented
	for _, want := range []string{
		"WARN-ONLY",
		"default",
		"proceed",
	} {
		if !strings.Contains(adr023, want) {
			t.Errorf("ADR-023 missing WARN-ONLY default documentation: %q", want)
		}
	}

	// Verify operator-acceptance signal is codified as durable
	for _, want := range []string{
		"Operator-Promotion Non-Regression Clause",
		"durable override",
		"must honor",
		"operator-promoted",
		"status=open",
		"status=proposed",
		"prevents readiness from recreating a proposed→open→proposed",
	} {
		if !strings.Contains(adr023, want) {
			t.Errorf("ADR-023 missing operator-acceptance signal specification: %q", want)
		}
	}

	// Verify the non-regression clause is explicit
	if !strings.Contains(adr023, "Non-regression requirement") {
		t.Error("ADR-023 must explicitly state the non-regression requirement")
	}
}
