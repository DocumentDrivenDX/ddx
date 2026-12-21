// Package scan reads the declared document roots of a set of local projects.
package scan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/russross/blackfriday/v2"
)

const (
	maxCopyBytes     = 2 * 1024 * 1024
	maxScanBytes     = 32 * 1024 * 1024
	maxReferenceWork = 500_000_000
	maxTitleBytes    = 4096
	maxIDBytes       = 512
)

var errReferenceBudget = errors.New("Markdown reference search exceeded the document budget")

type Config struct{ Name, Path string }

type Set struct {
	Projects   []Project
	Unresolved []Unresolved
	Failures   []ProjectFailure
}

type ProjectFailure struct {
	Name string
	Err  error
}

func (f ProjectFailure) Error() string {
	return fmt.Sprintf("scan project %q: %v", f.Name, f.Err)
}

type Project struct {
	Name, Path, Commit string
	Dirty              bool
	DefaultDocs        bool
	ScannedAt          time.Time
	Documents          []Document
	Images             []Image
	Issues             []Issue
}
type Document struct {
	Key, ID, Path, Title, Status, Frontmatter, Body, ContentHash string
	Review                                                       docgraph.ReviewMetadata
	Oversize                                                     bool
	Links                                                        []Link

	refs []docgraph.Ref
}
type Link struct{ Origin, Kind, Raw, Project, ID, Key, State string }
type Image struct {
	Path      string
	Bytes     []byte
	Documents []string
}
type Issue struct{ Kind, Path, ID, Message string }

// Incomplete reports whether the issue prevented checking references in a
// document or discovering documents under a configured root.
func (i Issue) Incomplete() bool {
	switch i.Kind {
	case "scan_error", "invalid_root", "outside_project", "outside_root", "broken_symlink", "parse_error", "reference_budget":
		return true
	case "oversize":
		return i.ID == "" // A document that was not opened has no parsed ID.
	default:
		return false
	}
}

type Unresolved struct {
	Project, Path, DocID, Reference, Reason string
	Suggestions                             []Suggestion
}
type Suggestion struct{ Ref, Title string }

type snapshot struct {
	path, head      string
	dirty           bool
	roots           []string
	configs, images map[string][sha256.Size]byte
	docs            map[string]documentSource
}

type documentSource struct {
	target string
	skip   string
	digest [sha256.Size]byte
}

type imageCandidate struct{ path, document string }

func (s snapshot) equal(other snapshot) bool {
	return s.path == other.path && s.head == other.head && s.dirty == other.dirty &&
		slices.Equal(s.roots, other.roots) && maps.Equal(s.configs, other.configs) &&
		maps.Equal(s.docs, other.docs) && maps.Equal(s.images, other.images)
}

// Load reports failed projects alongside any stable projects. It fails outright
// if no configured project can be scanned.
func Load(ctx context.Context, projects []Config) (*Set, error) {
	return load(ctx, projects, nil)
}

func load(ctx context.Context, configs []Config, beforeRecheck func()) (*Set, error) {
	configs, err := configureProjects(configs)
	if err != nil {
		return nil, err
	}
	for attempt := range 2 {
		result := &Set{}
		type scanned struct {
			config     Config
			project    Project
			snapshot   snapshot
			candidates []imageCandidate
		}
		var pending []scanned
		fail := func(config Config, err error) {
			result.Failures = append(result.Failures, ProjectFailure{Name: config.Name, Err: err})
		}
		for _, config := range configs {
			project, before, images, err := scanProject(ctx, config, false, nil)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				fail(config, err)
				continue
			}
			pending = append(pending, scanned{config, project, before, images})
		}
		if beforeRecheck != nil && len(pending) > 0 {
			beforeRecheck()
		}

		retry := false
		for _, item := range pending {
			_, after, _, err := scanProject(ctx, item.config, true, item.candidates)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || !item.snapshot.equal(after) {
				if attempt == 0 {
					retry = true
					break
				}
				fail(item.config, errors.Join(errors.New("checkout changed during scan"), err))
				continue
			}
			result.Projects = append(result.Projects, item.project)
		}
		if retry {
			continue
		}
		if len(result.Projects) == 0 && len(result.Failures) > 0 {
			errs := make([]error, 0, len(result.Failures))
			for _, failure := range result.Failures {
				errs = append(errs, failure)
			}
			return nil, errors.Join(errs...)
		}
		slices.SortFunc(result.Failures, func(a, b ProjectFailure) int { return strings.Compare(a.Name, b.Name) })
		resolve(result)
		return result, nil
	}
	return nil, errors.New("checkout changed during scan")
}

func configureProjects(configs []Config) ([]Config, error) {
	configs = slices.Clone(configs)
	names := make(map[string]bool)
	for i := range configs {
		config := &configs[i]
		if config.Path == "" {
			return nil, errors.New("project path is required")
		}
		if config.Name == "" {
			name, err := docgraph.ProjectName(config.Path)
			if err != nil {
				return nil, err
			}
			config.Name = name
		}
		if len(config.Name) > maxIDBytes || !docgraph.ValidProjectName(config.Name) {
			return nil, fmt.Errorf("invalid project name %q", config.Name)
		}
		if names[config.Name] {
			return nil, fmt.Errorf("duplicate project name %q", config.Name)
		}
		names[config.Name] = true
	}
	slices.SortFunc(configs, func(a, b Config) int { return strings.Compare(a.Name, b.Name) })
	return configs, nil
}

func scanProject(ctx context.Context, config Config, recheck bool, candidates []imageCandidate) (Project, snapshot, []imageCandidate, error) {
	s := snapshot{
		configs: make(map[string][sha256.Size]byte),
		docs:    make(map[string]documentSource),
		images:  make(map[string][sha256.Size]byte),
	}
	path, err := projectPath(config.Path)
	if err != nil {
		return Project{}, s, nil, err
	}
	s.path = path
	root, err := os.OpenRoot(path)
	if err != nil {
		return Project{}, s, nil, err
	}
	defer func() { _ = root.Close() }()
	roots, issues, defaultDocs, err := loadRoots(root, path, s.configs)
	if err != nil {
		return Project{}, s, nil, err
	}
	s.roots = roots
	s.head, s.dirty, err = gitState(ctx, path, roots)
	if ctx.Err() != nil {
		return Project{}, s, nil, ctx.Err()
	}
	if err != nil {
		issues = append(issues, Issue{Kind: "git_status", Path: ".", Message: err.Error()})
	}
	project := Project{Name: config.Name, Path: path, Commit: s.head, Dirty: s.dirty, DefaultDocs: defaultDocs, ScannedAt: time.Now().UTC(), Issues: issues}
	candidateSet := make(map[imageCandidate]bool)
	var readable []string
	for _, relativeRoot := range roots {
		err := walkDocuments(ctx, root, relativeRoot, &project, s.docs, recheck, candidateSet)
		if ctx.Err() != nil {
			return Project{}, s, nil, ctx.Err()
		}
		if err != nil {
			project.Issues = append(project.Issues, Issue{Kind: "invalid_root", Path: filepath.ToSlash(relativeRoot), Message: err.Error()})
			continue
		}
		readable = append(readable, relativeRoot)
	}
	if len(readable) == 0 {
		return Project{}, s, nil, unusableRoots(project.Issues)
	}
	s.roots = readable
	if !recheck {
		candidates = slices.SortedFunc(maps.Keys(candidateSet), func(a, b imageCandidate) int {
			if order := strings.Compare(a.path, b.path); order != 0 {
				return order
			}
			return strings.Compare(a.document, b.document)
		})
	}
	var previousPath string
	var imageErr error
	imageIndex := -1
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return Project{}, s, nil, err
		}
		if candidate.path != previousPath {
			previousPath = candidate.path
			imageIndex = -1
			var data []byte
			data, imageErr = readImage(root, project.Path, candidate.path)
			switch {
			case imageErr != nil:
				s.images[candidate.path] = sha256.Sum256([]byte(imageErr.Error()))
			case data == nil:
				s.images[candidate.path] = [sha256.Size]byte{}
			default:
				s.images[candidate.path] = sha256.Sum256(data)
				if !recheck {
					imageIndex = len(project.Images)
					project.Images = append(project.Images, Image{Path: candidate.path, Bytes: data})
				}
			}
		}
		if imageIndex >= 0 {
			image := &project.Images[imageIndex]
			image.Documents = append(image.Documents, candidate.document)
		}
		if imageErr != nil && !recheck {
			project.Issues = append(project.Issues, Issue{
				Kind: "image_error", Path: candidate.document, Message: fmt.Sprintf("image %q: %v", candidate.path, imageErr),
			})
		}
	}
	slices.SortFunc(project.Documents, func(a, b Document) int { return strings.Compare(a.Path, b.Path) })
	return project, s, candidates, nil
}

func walkDocuments(ctx context.Context, projectRoot *os.Root, relativeRoot string, project *Project, sources map[string]documentSource, recheck bool, images map[imageCandidate]bool) error {
	root, err := projectRoot.OpenRoot(relativeRoot)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	dir := filepath.Join(project.Path, relativeRoot)
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		relative := filepath.ToSlash(filepath.Join(relativeRoot, filepath.FromSlash(path)))
		skip := func(kind, message string) error {
			sources[relative] = documentSource{skip: kind, digest: sha256.Sum256([]byte(message))}
			project.Issues = append(project.Issues, Issue{Kind: kind, Path: relative, Message: message})
			return nil
		}
		if err != nil {
			if path == "." {
				return err
			}
			return skip("scan_error", err.Error())
		}
		if excludedPath(path) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		markdown := strings.EqualFold(filepath.Ext(path), ".md")
		symlink := entry.Type()&fs.ModeSymlink != 0
		if entry.IsDir() || (!markdown && !symlink) {
			return nil
		}
		if _, seen := sources[relative]; seen {
			return nil
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(dir, filepath.FromSlash(path)))
		if errors.Is(err, fs.ErrNotExist) && symlink {
			return skip("broken_symlink", "symlink target does not exist")
		}
		if err != nil {
			return skip("scan_error", err.Error())
		}
		if !markdown {
			return nil
		}
		local, inside := containedPath(dir, resolved)
		if !inside || excludedPath(local) {
			sources[relative] = documentSource{target: resolved, skip: "outside_root"}
			project.Issues = append(project.Issues, Issue{Kind: "outside_root", Path: relative, Message: "document target is outside its readable root"})
			return nil
		}
		info, err := root.Stat(local)
		if err != nil {
			return skip("scan_error", err.Error())
		}
		if !info.Mode().IsRegular() {
			return skip("scan_error", "document target is not a regular file")
		}
		if info.Size() > maxScanBytes {
			return skip("oversize", "document exceeds the 32 MiB scan limit")
		}
		raw, err := readBounded(root, local, maxScanBytes)
		if err != nil {
			return skip("scan_error", err.Error())
		}
		if len(raw) > maxScanBytes {
			return skip("oversize", "document exceeds the 32 MiB scan limit")
		}
		sources[relative] = documentSource{target: resolved, digest: sha256.Sum256(raw)}
		if !recheck {
			recordDocument(project, relative, raw, images)
		}
		return nil
	})
}

func recordDocument(project *Project, path string, raw []byte, images map[imageCandidate]bool) {
	addIssue := func(kind, id, message string) {
		project.Issues = append(project.Issues, Issue{Kind: kind, Path: path, ID: id, Message: message})
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		addIssue("parse_error", "", "document contains a NUL byte")
		return
	}
	parsed, err := docgraph.ParseContent(path, raw)
	if errors.Is(err, docgraph.ErrNotDocGraphDocument) {
		return
	}
	if err != nil {
		addIssue("parse_error", "", err.Error())
		return
	}
	doc := parsed.Document
	if len(doc.ID) > maxIDBytes || strings.IndexByte(doc.ID, 0) >= 0 {
		addIssue("parse_error", "", fmt.Sprintf("document id must fit in %d bytes and contain no NUL", maxIDBytes))
		return
	}
	refs := slices.DeleteFunc(parsed.Refs, func(ref docgraph.Ref) bool {
		if strings.IndexByte(ref.Raw, 0) < 0 && strings.IndexByte(ref.Target, 0) < 0 && strings.IndexByte(ref.Kind, 0) < 0 {
			return false
		}
		addIssue("parse_error", doc.ID, "reference contains a NUL: "+fmt.Sprintf("%q", ref.Raw))
		return true
	})
	title := doc.Title
	if len(title) > maxTitleBytes {
		end := maxTitleBytes
		for end > 0 && !utf8.RuneStart(title[end]) {
			end--
		}
		title = strings.Clone(title[:end])
	}
	oversize := len(raw) > maxCopyBytes
	body, frontmatter := parsed.Body, parsed.Frontmatter
	if oversize {
		body, frontmatter = "", ""
		project.Issues = append(project.Issues, Issue{Kind: "oversize", Path: path, ID: doc.ID, Message: "document exceeds 2 MiB"})
	}
	project.Documents = append(project.Documents, Document{
		ID: doc.ID, Path: path, Title: title, Status: doc.Status,
		Frontmatter: frontmatter, Body: body, ContentHash: doc.ContentHash(),
		Review: doc.Review, Oversize: oversize, refs: refs,
	})
	if !oversize {
		if err := collectImagePaths(path, body, images); err != nil {
			kind := "parse_error"
			if errors.Is(err, errReferenceBudget) {
				kind = "reference_budget"
			}
			project.Issues = append(project.Issues, Issue{Kind: kind, Path: path, ID: doc.ID, Message: err.Error()})
		}
	}
}

func collectImagePaths(docPath, body string, paths map[imageCandidate]bool) error {
	if !strings.Contains(body, "![") || !strings.Contains(body, "]") {
		return nil
	}
	// The wikilink search is linear. Budget a full Markdown scan for
	// each syntax byte. A pass can itself revisit runs of spaces or escapes.
	scanCost := len(body)
	syntaxBytes, spaces, escapes := 0, 0, 0
	for i := range len(body) {
		c := body[i]
		switch c {
		case ' ', '\t':
			width := 1
			if c == '\t' {
				width = 4 // The parser expands tabs before scanning runs of spaces.
			}
			spaces += width
			scanCost += spaces * width
			escapes = 0
		case '\\':
			escapes++
			scanCost += escapes
			spaces = 0
		default:
			spaces, escapes = 0, 0
		}
		switch {
		case '!' <= c && c <= '/', ':' <= c && c <= '@', '[' <= c && c <= '`', '{' <= c && c <= '~':
			syntaxBytes++
		}
		if scanCost > maxReferenceWork/(1+syntaxBytes) {
			return errReferenceBudget
		}
	}
	parser := blackfriday.New(blackfriday.WithExtensions(blackfriday.CommonExtensions &^ blackfriday.Autolink))
	tree, err := parseImageMarkdown(parser.Parse, body)
	if err != nil {
		return err
	}
	tree.Walk(func(node *blackfriday.Node, entering bool) blackfriday.WalkStatus {
		if entering && node.Type == blackfriday.Image {
			if path, ok := imagePath(docPath, string(node.Destination)); ok {
				paths[imageCandidate{path: path, document: docPath}] = true
			}
		}
		return blackfriday.GoToNext
	})
	return nil
}

func parseImageMarkdown(parse func([]byte) *blackfriday.Node, body string) (_ *blackfriday.Node, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("Markdown parser failed while reading image references")
		}
	}()
	// Blackfriday expects a line ending after a reference definition at EOF.
	return parse([]byte(body + "\n")), nil
}

func imagePath(docPath, raw string) (string, bool) {
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "" || target.Host != "" ||
		strings.HasPrefix(target.Path, "/") || strings.ContainsAny(raw, "?#") ||
		strings.Contains(target.Path, "\\") || strings.IndexFunc(target.Path, unicode.IsControl) >= 0 {
		return "", false
	}
	dest := filepath.Join(filepath.Dir(filepath.FromSlash(docPath)), filepath.FromSlash(target.Path))
	if !filepath.IsLocal(dest) || excludedImagePath(dest) {
		return "", false
	}
	switch strings.ToLower(filepath.Ext(dest)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return filepath.ToSlash(dest), true
	default:
		return "", false
	}
}

func readImage(root *os.Root, dir, path string) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil {
		return nil, err
	}
	local, inside := containedPath(dir, resolved)
	if !inside || excludedImagePath(local) {
		return nil, nil
	}
	info, err := root.Stat(local)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxCopyBytes {
		return nil, nil
	}
	data, err := readBounded(root, local, maxCopyBytes)
	if len(data) > maxCopyBytes {
		return nil, err
	}
	return data, err
}

func readBounded(root *os.Root, path string, limit int64) ([]byte, error) {
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}

func gitState(ctx context.Context, dir string, roots []string) (head string, dirty bool, err error) {
	git := func(args ...string) ([]byte, error) {
		prefix := []string{"--no-optional-locks", "--literal-pathspecs"}
		return internalgit.Command(ctx, dir, append(prefix, args...)...).Output()
	}
	inside, err := git("rev-parse", "--is-inside-work-tree")
	if errors.Is(err, internalgit.ErrUnsupportedGit) {
		return "", false, err
	}
	if err != nil || strings.TrimSpace(string(inside)) != "true" {
		return "", false, ctx.Err()
	}
	out, _ := git("rev-parse", "--verify", "HEAD")
	head = strings.TrimSpace(string(out))
	if len(roots) == 0 {
		return head, false, ctx.Err()
	}
	status, err := git(append([]string{"status", "--porcelain", "--"}, roots...)...)
	if err != nil {
		return "", false, fmt.Errorf("git status: %w", err)
	}
	if len(status) > 0 {
		return head, true, nil
	}
	dirty, err = internalgit.SubmodulesDirty(ctx, dir, roots...)
	if err != nil {
		return "", false, fmt.Errorf("git submodule status: %w", err)
	}
	return head, dirty, nil
}
