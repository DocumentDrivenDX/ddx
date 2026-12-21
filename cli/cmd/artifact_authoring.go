package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docconvert"
	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
	"github.com/spf13/cobra"
)

// Check-in and check-out implement the external-tool authoring cycle the HELIX
// artifact schema defines but leaves to the executable layer:
//
//	checked-out  the document is being edited in the external tool; the body
//	             is the last known copy and is not dependable.
//	checked-in   the body was extracted from the committed export and matches
//	             the external document as of that extraction.
//
// Check-in is what makes `checked-in` a producible state rather than an
// aspiration, and the export_sha256 it records is what makes the claim
// checkable afterwards.

func (f *CommandFactory) newArtifactCheckInCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check-in <artifact-id>",
		Short: "Land an external-tool artifact's exported content into its Markdown body",
		Long: `Extract the committed export of an external-tool artifact into its Markdown body.

The artifact must declare ddx.authoring.home: external-tool and
ddx.authoring.export, the repository-relative path to the original file
exported from the authoring tool. That file is converted to Markdown, the
artifact's body is replaced with the result, and ddx.authoring.state is set to
checked-in alongside ddx.authoring.export_sha256 — the digest of the export the
body was extracted from, so the match is verifiable later.

The frontmatter is preserved; only the body and the authoring state change.
ddx.authoring.origin remains the write surface: edits go to the tool, not to
the Markdown.

Supported export formats: ` + strings.Join(docconvert.SupportedExtensions(), ", ") + `.

` + backupHelp,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return f.runArtifactCheckIn(cmd, strings.TrimSpace(args[0]))
		},
	}
	cmd.Flags().Bool("json", false, "Output JSON")
	return cmd
}

func (f *CommandFactory) newArtifactCheckOutCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check-out <artifact-id>",
		Short: "Mark an external-tool artifact as being authored in its external tool",
		Long: `Set ddx.authoring.state to checked-out on an external-tool artifact.

Checking out marks the body as not dependable while the document is edited in
the tool at ddx.authoring.origin. It never deletes content the repository
already has: the body and ddx.authoring.export from the previous check-in stay
in place as the last known copy until the next check-in replaces them.

` + backupHelp,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return f.runArtifactCheckOut(cmd, strings.TrimSpace(args[0]))
		},
	}
	cmd.Flags().Bool("json", false, "Output JSON")
	return cmd
}

func (f *CommandFactory) runArtifactCheckIn(cmd *cobra.Command, artifactID string) error {
	// Lock before reading the document that will be rewritten.
	w, err := safewrite.New(f.docRoot())
	if err != nil {
		return err
	}
	w.Notice = cmd.ErrOrStderr()
	if err := w.Lock(); err != nil {
		return err
	}
	defer w.Close()
	artifact, err := f.loadExternalToolArtifact(artifactID)
	if err != nil {
		return err
	}

	export := strings.TrimSpace(artifact.Authoring.Export)
	if export == "" {
		return fmt.Errorf("artifact %q declares no ddx.authoring.export; add the repository-relative path of the file exported from %s before checking in",
			artifactID, describeAuthoringTool(artifact.Authoring.Tool))
	}
	exportPath, err := artifact.resolve(export)
	if err != nil {
		return fmt.Errorf("artifact %q declares ddx.authoring.export %q: %w", artifactID, export, err)
	}
	exportBytes, err := artifact.readExportBytes(exportPath)
	if err != nil {
		return fmt.Errorf("artifact %q declares ddx.authoring.export %q, but export cannot be read: %w", artifactID, export, err)
	}

	tmpExport, err := os.CreateTemp("", "ddx-export-*"+filepath.Ext(export))
	if err != nil {
		return err
	}
	tmpPath := tmpExport.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmpExport.Write(exportBytes); err != nil {
		_ = tmpExport.Close()
		return err
	}
	if err := tmpExport.Close(); err != nil {
		return err
	}

	body, err := docconvert.Convert(tmpPath, export)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(exportBytes)
	digest := hex.EncodeToString(sum[:])

	if err := docgraph.SetAuthoringFields(artifact.Frontmatter.Raw, map[string]string{
		"state":         docgraph.AuthoringStateCheckedIn,
		"export_sha256": digest,
	}); err != nil {
		return err
	}
	if err := artifact.write(w, body); err != nil {
		return err
	}

	result := artifactAuthoringResult{
		ID:           artifactID,
		Path:         artifact.RelPath,
		State:        docgraph.AuthoringStateCheckedIn,
		Tool:         artifact.Authoring.Tool,
		Origin:       artifact.Authoring.Origin,
		Export:       export,
		ExportSHA256: digest,
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return writeJSON(cmd.OutOrStdout(), result)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "checked in %s from %s (sha256:%s)\n", artifactID, export, digest[:12])
	return nil
}

func (f *CommandFactory) runArtifactCheckOut(cmd *cobra.Command, artifactID string) error {
	// Lock before reading the document that will be rewritten.
	w, err := safewrite.New(f.docRoot())
	if err != nil {
		return err
	}
	w.Notice = cmd.ErrOrStderr()
	if err := w.Lock(); err != nil {
		return err
	}
	defer w.Close()
	artifact, err := f.loadExternalToolArtifact(artifactID)
	if err != nil {
		return err
	}

	if err := docgraph.SetAuthoringFields(artifact.Frontmatter.Raw, map[string]string{
		"state": docgraph.AuthoringStateCheckedOut,
	}); err != nil {
		return err
	}
	// The body is written back unchanged: a checkout leaves the previous
	// check-in in place as the last known copy.
	if err := artifact.write(w, artifact.Body); err != nil {
		return err
	}

	result := artifactAuthoringResult{
		ID:           artifactID,
		Path:         artifact.RelPath,
		State:        docgraph.AuthoringStateCheckedOut,
		Tool:         artifact.Authoring.Tool,
		Origin:       artifact.Authoring.Origin,
		Export:       artifact.Authoring.Export,
		ExportSHA256: artifact.Authoring.ExportSHA256,
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return writeJSON(cmd.OutOrStdout(), result)
	}
	if artifact.Authoring.Origin != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "checked out %s; author at %s\n", artifactID, artifact.Authoring.Origin)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "checked out %s\n", artifactID)
	return nil
}

// artifactAuthoringResult is the --json shape shared by check-in and check-out.
type artifactAuthoringResult struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	State        string `json:"state"`
	Tool         string `json:"tool,omitempty"`
	Origin       string `json:"origin,omitempty"`
	Export       string `json:"export,omitempty"`
	ExportSHA256 string `json:"export_sha256,omitempty"`
}

// externalToolArtifact is one artifact document resolved on disk, with its
// frontmatter node kept live so callers can edit and re-encode it.
type externalToolArtifact struct {
	ID          string
	RootDir     string
	RelPath     string
	AbsPath     string
	Frontmatter docgraph.Frontmatter
	Body        string
	Authoring   docgraph.DocAuthoring
}

// resolve turns a repository-relative path from the frontmatter into an
// absolute one, against the document-graph root — the repository root under
// normal invocation.
//
// The schema calls export "a path, not a URL", and specifically a
// repository-relative one. A path that is absolute or climbs out of the root
// is rejected rather than followed: check-in copies whatever it is pointed at
// into a committed file, so it must not be steerable outside the repository.
func (a *externalToolArtifact) resolve(relative string) (string, error) {
	if filepath.IsAbs(relative) || filepath.IsAbs(filepath.FromSlash(relative)) {
		return "", fmt.Errorf("must be a repository-relative path, not an absolute one")
	}
	root, err := filepath.EvalSymlinks(a.RootDir)
	if err != nil {
		return "", fmt.Errorf("repository root: %w", err)
	}
	candidate := filepath.Join(root, filepath.FromSlash(relative))
	if _, inside := containedRepositoryPath(root, candidate); !inside {
		return "", fmt.Errorf("resolves outside the repository root %s", root)
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return candidate, nil
		}
		return "", fmt.Errorf("export path: %w", err)
	}
	if _, inside := containedRepositoryPath(root, resolved); !inside {
		return "", fmt.Errorf("resolves outside the repository root %s", root)
	}
	return resolved, nil
}

func containedRepositoryPath(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	return rel, err == nil && filepath.IsLocal(rel)
}

// write re-encodes the frontmatter and writes it back with the given body.
func (a *externalToolArtifact) write(w *safewrite.Writer, body string) error {
	frontmatterText, err := docgraph.EncodeFrontmatter(a.Frontmatter.Raw)
	if err != nil {
		return err
	}
	updated := "---\n" + frontmatterText + "\n---\n" + body
	return w.Write([]safewrite.File{{Path: a.AbsPath, Data: []byte(updated)}})
}

// loadExternalToolArtifact looks up an externally authored document by ID.
func (f *CommandFactory) loadExternalToolArtifact(artifactID string) (*externalToolArtifact, error) {
	if artifactID == "" {
		return nil, fmt.Errorf("artifact ID is required")
	}

	graph, err := f.buildDocGraph()
	if err != nil {
		return nil, err
	}
	doc, ok := graph.Show(artifactID)
	if !ok {
		return nil, fmt.Errorf("artifact %q not found in document graph", artifactID)
	}

	absPath := doc.Path
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(graph.RootDir, doc.Path)
	}
	content, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("read artifact %q: %w", artifactID, err)
	}
	frontmatter, body, err := docgraph.ParseFrontmatter(content)
	if err != nil {
		return nil, fmt.Errorf("parse artifact %q: %w", artifactID, err)
	}
	if !frontmatter.HasFrontmatter || frontmatter.Raw == nil {
		return nil, fmt.Errorf("artifact %q at %s has no frontmatter", artifactID, doc.Path)
	}

	authoring := frontmatter.Doc.Authoring
	switch authoring.Home {
	case docgraph.AuthoringHomeExternalTool:
	case "":
		return nil, fmt.Errorf("artifact %q declares no ddx.authoring.home; check-in and check-out apply only to artifacts with home: %s",
			artifactID, docgraph.AuthoringHomeExternalTool)
	default:
		return nil, fmt.Errorf("artifact %q has ddx.authoring.home: %s; check-in and check-out apply only to artifacts with home: %s",
			artifactID, authoring.Home, docgraph.AuthoringHomeExternalTool)
	}

	return &externalToolArtifact{
		ID:          artifactID,
		RootDir:     graph.RootDir,
		RelPath:     doc.Path,
		AbsPath:     absPath,
		Frontmatter: frontmatter,
		Body:        body,
		Authoring:   authoring,
	}, nil
}

func describeAuthoringTool(tool string) string {
	if strings.TrimSpace(tool) == "" {
		return "the authoring tool"
	}
	return tool
}

const maxArtifactExportBytes = 32 << 20

// readExportBytes reads a path returned by resolve. Symlinks are already
// followed there; os.Root would reject an absolute one even inside the root.
func (a *externalToolArtifact) readExportBytes(resolved string) ([]byte, error) {
	rootDir, err := filepath.EvalSymlinks(a.RootDir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	rel, err := filepath.Rel(rootDir, resolved)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", resolved)
	}
	if info.Size() > maxArtifactExportBytes {
		return nil, fmt.Errorf("%s exceeds %d byte export limit", resolved, maxArtifactExportBytes)
	}
	file, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxArtifactExportBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxArtifactExportBytes {
		return nil, fmt.Errorf("%s exceeds %d byte export limit", resolved, maxArtifactExportBytes)
	}
	return data, nil
}

func writeJSON(out io.Writer, value any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
