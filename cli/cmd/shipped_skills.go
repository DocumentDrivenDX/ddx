package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
)

// These paths were shipped under a harness skills folder. Keep the list at
// file granularity to preserve local additions.
var retiredSkillPaths = []string{
	"ddx/bead-breakdown/SKILL.md",
	"ddx/bead-lifecycle/SKILL.md",
	"ddx/bead-lifecycle/examples/code-bug-lint.json",
	"ddx/bead-lifecycle/examples/deletion-rename-waiver.json",
	"ddx/bead-lifecycle/examples/doc-only-waiver.json",
	"ddx/bead-lifecycle/examples/epic-waiver.json",
	"ddx/bead-lifecycle/examples/feature-lint.json",
	"ddx/bead-lifecycle/examples/no-op-investigation-triage.json",
	"ddx/bead-lifecycle/examples/upstream-external-triage.json",
	"ddx/benchmark-suite/SKILL.md",
	"ddx/reference/agents.md",
	"ddx/reference/beads.md",
	"ddx/reference/work.md",
	"ddx/replay-bead/SKILL.md",
	"ddx-agent/SKILL.md",
	"ddx-bead/SKILL.md",
	"ddx-doctor/SKILL.md",
	"ddx-install/SKILL.md",
	"ddx-review/SKILL.md",
	"ddx-run/SKILL.md",
	"ddx-status/SKILL.md",
}

func retiredSkillFiles(base, root string) ([]safewrite.File, error) {
	var files []safewrite.File
	for _, name := range retiredSkillPaths {
		rel := filepath.Join(root, filepath.FromSlash(name))
		info, safe, err := skillPathInfo(base, rel)
		if err != nil {
			return nil, err
		}
		if safe && info != nil && info.Mode().IsRegular() {
			stop := filepath.Join(base, root)
			if strings.HasPrefix(name, "ddx/") {
				stop = filepath.Join(stop, "ddx")
			}
			files = append(files, safewrite.File{Path: filepath.Join(base, rel), Remove: true, PruneEmptyTo: stop})
		}
	}
	return files, nil
}

// skillPathInfo checks each parent from base without traversing links. A
// missing path is safe to create. A linked leaf is returned as a link.
func skillPathInfo(base, rel string) (fs.FileInfo, bool, error) {
	parts := strings.Split(rel, string(filepath.Separator))
	at := base
	for i, part := range parts {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, true, nil
		}
		if err != nil {
			return nil, false, err
		}
		if i == len(parts)-1 {
			return info, true, nil
		}
		if !info.IsDir() {
			return info, false, nil
		}
	}
	return nil, true, nil
}

// skipSkillTree reports that the project refresh will leave a linked tree alone.
func skipSkillTree(info fs.FileInfo, tree string, notice io.Writer) bool {
	if info == nil || info.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	if notice != nil {
		fmt.Fprintf(notice, "Skipped %s: its skill tree is linked.\n", tree)
	}
	return true
}
