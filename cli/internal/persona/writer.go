package persona

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
	"gopkg.in/yaml.v3"
)

// ProjectPersonaWriter owns create/update/delete operations for project-local
// personas (files under `.ddx/personas/*.md`). Library personas are never
// mutated by this type; attempting to do so returns an ErrorReadOnlyLibrary.
type ProjectPersonaWriter struct {
	workingDir string
	loader     *PersonaLoaderImpl
}

// NewProjectPersonaWriter returns a writer rooted at the given working
// directory. Passing an empty working dir returns a writer that errors on
// all calls because there is no project context.
func NewProjectPersonaWriter(workingDir string) *ProjectPersonaWriter {
	loader := &PersonaLoaderImpl{
		personasDir: resolveLibraryPersonasDir(workingDir),
		projectDir:  resolveProjectPersonasDir(workingDir),
	}
	return &ProjectPersonaWriter{workingDir: workingDir, loader: loader}
}

// lock returns a locked writer for the project's persona folder. Take it before
// looking at the files there.
func (w *ProjectPersonaWriter) lock() (*safewrite.Writer, error) {
	// The state folder, and the personas in it, can be outside the project.
	outside := w.loader.projectDir
	if rel, err := filepath.Rel(w.workingDir, outside); err == nil && filepath.IsLocal(rel) {
		return lockFiles(w.workingDir)
	}
	// Name the state folder, not the personas in it: the writer follows a link at
	// the folder it is given, but none below.
	return lockFiles(w.workingDir, filepath.Dir(outside))
}

func lockFiles(project string, derived ...string) (*safewrite.Writer, error) {
	files, err := safewrite.New(project, derived...)
	if err == nil {
		files.Notice = os.Stderr
		err = files.Lock()
	}
	if err != nil {
		return nil, NewPersonaError(ErrorFileOperation, "failed to prepare the write", err)
	}
	return files, nil
}

// Create writes a new project-local persona. Fails if a project persona
// with the same name already exists. A library persona with the same name
// is allowed (the project file will override it).
func (w *ProjectPersonaWriter) Create(name string, body string) (*Persona, error) {
	if w.workingDir == "" {
		return nil, NewPersonaError(ErrorNoProjectContext, "a project working directory is required to create a persona", nil)
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	files, err := w.lock()
	if err != nil {
		return nil, err
	}
	defer files.Close()
	filePath := filepath.Join(w.loader.projectDir, name+PersonaFileExtension)
	if fileExists(filePath) {
		return nil, NewPersonaError(ErrorAlreadyExists,
			fmt.Sprintf("persona '%s' already exists at %s", name, filePath), nil)
	}
	normalized, err := normalizePersonaBody(name, body)
	if err != nil {
		return nil, err
	}
	if err := files.Write([]safewrite.File{{Path: filePath, Data: []byte(normalized)}}); err != nil {
		return nil, NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("failed to write persona %s", filePath), err)
	}
	return readPersonaFile(filePath, SourceProject)
}

// Update overwrites an existing project-local persona. If the target
// persona exists only as a library persona, the update is rejected with
// ErrorReadOnlyLibrary.
func (w *ProjectPersonaWriter) Update(name string, body string) (*Persona, error) {
	return w.update(name, nil, body)
}

// UpdateFrom is Update for an edit that began with the text original. It fails
// if the persona has changed since.
func (w *ProjectPersonaWriter) UpdateFrom(name string, original []byte, body string) (*Persona, error) {
	return w.update(name, &original, body)
}

// Read returns the text of a project persona that can be edited. It reads
// nothing outside the persona folder and follows no link.
func (w *ProjectPersonaWriter) Read(name string) ([]byte, error) {
	files, filePath, err := w.open(name)
	if err != nil {
		return nil, err
	}
	defer files.Close()
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("failed to read persona file %s", filePath), err)
	}
	return content, nil
}

// open finds a project persona that can be edited, and locks.
func (w *ProjectPersonaWriter) open(name string) (*safewrite.Writer, string, error) {
	if w.workingDir == "" {
		return nil, "", NewPersonaError(ErrorNoProjectContext, "a project working directory is required to update a persona", nil)
	}
	if err := validateName(name); err != nil {
		return nil, "", err
	}
	files, err := w.lock()
	if err != nil {
		return nil, "", err
	}
	filePath := filepath.Join(w.loader.projectDir, name+PersonaFileExtension)
	if err := files.CheckRemove(filePath); err != nil {
		files.Close()
		return nil, "", NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("cannot edit persona '%s'", name), err)
	}
	if !fileExists(filePath) {
		files.Close()
		// If a library persona exists, advise the user to fork first.
		libraryPath := filepath.Join(w.loader.personasDir, name+PersonaFileExtension)
		if fileExists(libraryPath) {
			return nil, "", NewPersonaError(ErrorReadOnlyLibrary,
				fmt.Sprintf("persona '%s' is a library persona and cannot be edited; fork it first", name), nil)
		}
		return nil, "", NewPersonaError(ErrorPersonaNotFound,
			fmt.Sprintf("project persona '%s' not found", name), nil)
	}
	return files, filePath, nil
}

func (w *ProjectPersonaWriter) update(name string, original *[]byte, body string) (*Persona, error) {
	files, filePath, err := w.open(name)
	if err != nil {
		return nil, err
	}
	defer files.Close()
	if original != nil {
		current, err := os.ReadFile(filePath)
		if err != nil || !bytes.Equal(current, *original) {
			return nil, NewPersonaError(ErrorFileOperation,
				fmt.Sprintf("persona '%s' was changed by someone else during the edit", name), err)
		}
	}
	normalized, err := normalizePersonaBody(name, body)
	if err != nil {
		return nil, err
	}
	if err := files.Write([]safewrite.File{{Path: filePath, Data: []byte(normalized)}}); err != nil {
		return nil, NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("failed to write persona %s", filePath), err)
	}
	return readPersonaFile(filePath, SourceProject)
}

// Delete removes a project-local persona. Library personas are never
// deleted by this method.
func (w *ProjectPersonaWriter) Delete(name string) error {
	if w.workingDir == "" {
		return NewPersonaError(ErrorNoProjectContext, "a project working directory is required to delete a persona", nil)
	}
	if err := validateName(name); err != nil {
		return err
	}
	files, err := w.lock()
	if err != nil {
		return err
	}
	defer files.Close()
	filePath := filepath.Join(w.loader.projectDir, name+PersonaFileExtension)
	if !fileExists(filePath) {
		libraryPath := filepath.Join(w.loader.personasDir, name+PersonaFileExtension)
		if fileExists(libraryPath) {
			return NewPersonaError(ErrorReadOnlyLibrary,
				fmt.Sprintf("persona '%s' is a library persona and cannot be deleted", name), nil)
		}
		return NewPersonaError(ErrorPersonaNotFound,
			fmt.Sprintf("project persona '%s' not found", name), nil)
	}
	if err := files.Write([]safewrite.File{{Path: filePath, Remove: true}}); err != nil {
		return NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("failed to delete persona %s", filePath), err)
	}
	return nil
}

// Fork copies a library persona into the project-local directory.
// `newName` may be empty to reuse the library name; if the target already
// exists, ErrorAlreadyExists is returned.
func (w *ProjectPersonaWriter) Fork(libraryName, newName string) (*Persona, error) {
	if w.workingDir == "" {
		return nil, NewPersonaError(ErrorNoProjectContext, "a project working directory is required to fork a persona", nil)
	}
	libraryPath := filepath.Join(w.loader.personasDir, libraryName+PersonaFileExtension)
	if !fileExists(libraryPath) {
		return nil, NewPersonaError(ErrorPersonaNotFound,
			fmt.Sprintf("library persona '%s' not found", libraryName), nil)
	}
	targetName := newName
	if targetName == "" {
		targetName = libraryName
	}
	if err := validateName(targetName); err != nil {
		return nil, err
	}
	content, err := os.ReadFile(libraryPath)
	if err != nil {
		return nil, NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("failed to read library persona %s", libraryPath), err)
	}
	if targetName != libraryName {
		// Rewrite the frontmatter name so the forked file matches its new
		// filename and is discoverable under the new name.
		content = []byte(rewriteFrontmatterName(string(content), targetName))
	}
	files, err := w.lock()
	if err != nil {
		return nil, err
	}
	defer files.Close()
	targetPath := filepath.Join(w.loader.projectDir, targetName+PersonaFileExtension)
	if fileExists(targetPath) {
		return nil, NewPersonaError(ErrorAlreadyExists,
			fmt.Sprintf("persona '%s' already exists at %s", targetName, targetPath), nil)
	}
	if err := files.Write([]safewrite.File{{Path: targetPath, Data: content}}); err != nil {
		return nil, NewPersonaError(ErrorFileOperation,
			fmt.Sprintf("failed to write forked persona %s", targetPath), err)
	}
	return readPersonaFile(targetPath, SourceProject)
}

// ProjectDir returns the absolute path to the project-local persona dir.
func (w *ProjectPersonaWriter) ProjectDir() string { return w.loader.projectDir }

// validateName keeps names safe for filesystem use.
func validateName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return NewPersonaError(ErrorValidation, "persona name cannot be empty", nil)
	}
	if strings.ContainsAny(trimmed, "/\\") || strings.HasPrefix(trimmed, ".") {
		return NewPersonaError(ErrorValidation,
			fmt.Sprintf("invalid persona name %q", name), nil)
	}
	return nil
}

// normalizePersonaBody ensures the persona body has valid frontmatter and a
// name matching the file name. If the caller supplies a full markdown
// document with frontmatter, the frontmatter's name is forced to `name`.
// If the caller supplies raw body text without frontmatter, a minimal
// frontmatter block is synthesized.
func normalizePersonaBody(name string, body string) (string, error) {
	body = strings.TrimLeft(body, "\n")
	if body == "" {
		return "", NewPersonaError(ErrorValidation, "persona body cannot be empty", nil)
	}
	if !strings.HasPrefix(body, "---") {
		body = fmt.Sprintf("---\nname: %s\nroles: [general]\ndescription: %s\ntags: []\n---\n\n%s", name, name, body)
	}
	// Validate by parsing.
	parsed, err := parsePersona([]byte(body))
	if err != nil {
		return "", err
	}
	if parsed.Name != name {
		body = rewriteFrontmatterName(body, name)
	}
	if len(body) > MaxPersonaFileSize {
		return "", NewPersonaError(ErrorValidation,
			fmt.Sprintf("persona '%s' exceeds maximum size of %d bytes", name, MaxPersonaFileSize), nil)
	}
	return body, nil
}

// rewriteFrontmatterName rewrites the `name:` key in a persona document's
// YAML frontmatter. If no frontmatter is present, the content is returned
// unchanged.
func rewriteFrontmatterName(content string, newName string) string {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return content
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			end = i
			break
		}
	}
	if end == -1 {
		return content
	}
	frontmatter := strings.Join(lines[1:end], "\n")
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(frontmatter), &node); err != nil {
		return content
	}
	// node.Content[0] is the document's mapping node.
	if len(node.Content) == 0 {
		return content
	}
	mapping := node.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return content
	}
	foundName := false
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "name" {
			mapping.Content[i+1].Value = newName
			foundName = true
			break
		}
	}
	if !foundName {
		mapping.Content = append([]*yaml.Node{
			{Kind: yaml.ScalarNode, Value: "name"},
			{Kind: yaml.ScalarNode, Value: newName},
		}, mapping.Content...)
	}
	rewritten, err := yaml.Marshal(&node)
	if err != nil {
		return content
	}
	newFrontmatter := strings.TrimRight(string(rewritten), "\n")
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(newFrontmatter)
	b.WriteString("\n---\n")
	if end+1 < len(lines) {
		b.WriteString(strings.Join(lines[end+1:], "\n"))
	}
	return b.String()
}
