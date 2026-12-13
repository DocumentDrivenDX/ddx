package cmd

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/bead"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/spf13/cobra"
)

// newBeadDoctorCommand wires `ddx bead doctor` / `ddx bead doctor --fix`.
//
// Scan mode (no flags): exits non-zero if any field on any bead exceeds the
// per-field cap (ddx-f8a11202) or if a dependency points back into the bead's
// parent chain. Safe to run on any tree — no mutations.
//
// Fix mode (--fix): rewrites oversized fields in place and removes dependency
// edges that point back into the bead's parent chain. Before touching the
// tracker the command writes a timestamped backup under .ddx/backups/ so
// the original file is always recoverable. Overflow content persists as
// artifacts under .ddx/executions/<bead-id>/repair-<timestamp>/ and a
// repair event is appended to each rewritten bead. Idempotent — the second
// invocation exits 0 without writing because the scan is clean.
func (f *CommandFactory) newBeadDoctorCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Detect (and optionally repair) beads.jsonl rows with oversized fields or back-edge deps",
		Long: `Scan the bead tracker for fields that exceed the per-field size cap.

Bead fields (description, acceptance, notes, events[].body, events[].summary)
are capped at 65,535 bytes so DDx-authored beads round-trip cleanly through
bd import (upstream's Dolt TEXT column limit). Fields over the cap usually
come from a writer bug that landed before the cap was enforced — for
example a reviewer stream dumped verbatim into an event body.

The doctor also scans for dependency edges whose targets appear in the bead's
parent chain. Those findings are reported as parent_ancestor_in_deps and
--fix removes only the offending edges, leaving the rest of the dependency
list untouched.

Without --fix this command only reports offending rows and exits non-zero.
With --fix it:

  1. Writes a timestamped backup to .ddx/backups/ before any mutation.
  2. Truncates each oversized field to the cap using head+tail+marker.
  3. Writes the full original payload for truncated fields to
     .ddx/executions/<bead>/repair-<timestamp>/<field>.log so forensics
     remain possible.
  4. Removes dependency edges that point back into the bead's parent chain.
  5. Appends a kind=repair event to every rewritten bead.

Idempotent: once a tracker is clean, running --fix again is a no-op.
`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("dangling") {
				return retiredNotice(cmd, retiredBeadDoctorDangling)
			}
			workspace := f.beadWorkspaceRoot()
			if workspace == "" {
				return fmt.Errorf("bead doctor: no .ddx workspace found")
			}
			path := ddxroot.JoinProject(workspace, "beads.jsonl")

			doFix, _ := cmd.Flags().GetBool("fix")
			asJSON, _ := cmd.Flags().GetBool("json")
			var report bead.DoctorReport
			var err error
			if doFix {
				report, err = bead.BeadDoctorFix(path, nil)
			} else {
				report, err = bead.BeadDoctor(path)
			}
			if err != nil {
				return err
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(struct {
					Path     string               `json:"path"`
					Fixed    bool                 `json:"fixed"`
					Clean    bool                 `json:"clean"`
					Findings []bead.DoctorFinding `json:"findings"`
				}{
					Path:     report.Path,
					Fixed:    doFix && !report.Clean(),
					Clean:    report.Clean(),
					Findings: report.Findings,
				})
			}

			out := cmd.OutOrStdout()
			if report.Clean() {
				fmt.Fprintf(out, "bead doctor: %s — clean (no oversized fields or parent-ancestor deps detected)\n", path)
				return nil
			}
			fmt.Fprintf(out, "bead doctor: %s — %d finding(s):\n", path, len(report.Findings))
			for _, f := range report.Findings {
				fmt.Fprintln(out, formatBeadDoctorFinding(f))
			}
			if doFix {
				fmt.Fprintf(out, "\nrepair complete. backup written to %s/backups/.\n", filepath.Dir(path))
				if hasBeadDoctorKind(report.Findings, "oversized_field") {
					fmt.Fprintf(out, "truncated fields were captured under %s/executions/<bead>/repair-*/\n", filepath.Dir(path))
				}
				return nil
			}
			// Non-fix scan: non-zero exit via cobra error so CI can catch it.
			return fmt.Errorf("bead doctor: %d finding(s) — run `ddx bead doctor --fix` to repair", len(report.Findings))
		},
	}
	cmd.Flags().Bool("fix", false, "Rewrite oversized fields in place after writing a backup")
	cmd.Flags().Bool("json", false, "Output findings as JSON")
	cmd.Flags().Bool("dangling", false, "")
	_ = cmd.Flags().MarkHidden("dangling")
	return cmd
}

func formatBeadDoctorFinding(f bead.DoctorFinding) string {
	switch f.Kind {
	case "parent_ancestor_in_deps":
		chain := f.SampleHead
		if len(f.ParentChain) > 0 {
			chain = strings.Join(f.ParentChain, " -> ")
		}
		return fmt.Sprintf("  %s  %s  %s  dependency=%s  ancestor=%s  chain=%s", f.BeadID, f.Kind, f.FieldPath, f.DependencyID, f.AncestorID, chain)
	case "unparseable_line":
		return fmt.Sprintf("  %s  %s  size=%d  head=%q", f.BeadID, f.Kind, f.SizeBytes, f.SampleHead)
	default:
		return fmt.Sprintf("  %s  %s  %s  %d bytes  head=%q", f.BeadID, f.Kind, f.FieldPath, f.SizeBytes, f.SampleHead)
	}
}

func hasBeadDoctorKind(findings []bead.DoctorFinding, kind string) bool {
	for _, f := range findings {
		if f.Kind == kind {
			return true
		}
	}
	return false
}
