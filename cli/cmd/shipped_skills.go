package cmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
)

// These relative paths were shipped under the DDx skill before the document
// release. Keep the list at file granularity to preserve local additions.
var retiredSkillPaths = []string{
	"bead-breakdown/SKILL.md",
	"bead-lifecycle/SKILL.md",
	"bead-lifecycle/examples/code-bug-lint.json",
	"bead-lifecycle/examples/deletion-rename-waiver.json",
	"bead-lifecycle/examples/doc-only-waiver.json",
	"bead-lifecycle/examples/epic-waiver.json",
	"bead-lifecycle/examples/feature-lint.json",
	"bead-lifecycle/examples/no-op-investigation-triage.json",
	"bead-lifecycle/examples/upstream-external-triage.json",
	"benchmark-suite/SKILL.md",
	"reference/agents.md",
	"reference/beads.md",
	"reference/work.md",
	"replay-bead/SKILL.md",
}

func retiredSkillFiles(base, skill string) ([]safewrite.File, error) {
	var files []safewrite.File
	for _, name := range retiredSkillPaths {
		rel := filepath.Join(skill, filepath.FromSlash(name))
		info, safe, err := skillPathInfo(base, rel)
		if err != nil {
			return nil, err
		}
		if safe && info != nil && info.Mode().IsRegular() {
			files = append(files, safewrite.File{Path: filepath.Join(base, rel), Remove: true})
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
			return nil, false, nil
		}
	}
	return nil, true, nil
}
