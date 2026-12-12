// Package scan reads the declared document roots of a set of local projects.
package scan

import (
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

	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/russross/blackfriday/v2"
)

const maxCopyBytes = 2 * 1024 * 1024

type Config struct{ Name, Path string }

type Set struct {
	Projects   []Project
	Unresolved []Unresolved
}
type Project struct {
	Name, Path, Commit string
	Dirty              bool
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
	Path  string
	Bytes []byte
}
type Issue struct{ Kind, Path, ID, Message string }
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

func (s snapshot) equal(other snapshot) bool {
	return s.path == other.path && s.head == other.head && s.dirty == other.dirty &&
		slices.Equal(s.roots, other.roots) && maps.Equal(s.configs, other.configs) &&
		maps.Equal(s.docs, other.docs) && maps.Equal(s.images, other.images)
}

// Load returns a resolved set after verifying that its source files stayed stable.
func Load(ctx context.Context, projects []Config) (*Set, error) {
	return load(ctx, projects, nil)
}

func load(ctx context.Context, configs []Config, beforeRecheck func()) (*Set, error) {
	configs, err := configureProjects(configs)
	if err != nil {
		return nil, err
	}
	for range 2 {
		result := &Set{}
		snapshots := make([]snapshot, len(configs))
		candidates := make([][]string, len(configs))
		for i, config := range configs {
			project, before, images, err := scanProject(ctx, config, false, nil)
			if err != nil {
				return nil, fmt.Errorf("scan project %q: %w", config.Name, err)
			}
			snapshots[i], candidates[i] = before, images
			result.Projects = append(result.Projects, project)
		}
		resolve(result)
		if beforeRecheck != nil {
			beforeRecheck()
		}

		stable := true
		for i, config := range configs {
			_, after, _, err := scanProject(ctx, config, true, candidates[i])
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || !snapshots[i].equal(after) {
				stable = false
				break
			}
		}
		if stable {
			return result, nil
		}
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
		if !docgraph.ValidProjectName(config.Name) {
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

func scanProject(ctx context.Context, config Config, recheck bool, candidates []string) (Project, snapshot, []string, error) {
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
	roots, issues, err := loadRoots(root, path, s.configs)
	if err != nil {
		return Project{}, s, nil, err
	}
	s.roots = roots
	s.head, s.dirty, err = gitState(ctx, path, roots)
	if err != nil {
		return Project{}, s, nil, err
	}
	project := Project{Name: config.Name, Path: path, Commit: s.head, Dirty: s.dirty, ScannedAt: time.Now().UTC(), Issues: issues}
	candidateSet := make(map[string]bool)
	for _, relativeRoot := range roots {
		err := walkDocuments(ctx, root, relativeRoot, &project, s.docs, recheck, candidateSet)
		if err != nil {
			return Project{}, s, nil, err
		}
	}
	if !recheck {
		candidates = slices.Sorted(maps.Keys(candidateSet))
	}
	for _, path := range candidates {
		if err := ctx.Err(); err != nil {
			return Project{}, s, nil, err
		}
		data, err := readImage(root, project.Path, path)
		if err != nil {
			return Project{}, s, nil, err
		}
		if data == nil {
			s.images[path] = [sha256.Size]byte{}
			continue
		}
		s.images[path] = sha256.Sum256(data)
		if !recheck {
			project.Images = append(project.Images, Image{Path: path, Bytes: data})
		}
	}
	slices.SortFunc(project.Documents, func(a, b Document) int { return strings.Compare(a.Path, b.Path) })
	return project, s, candidates, nil
}

func walkDocuments(ctx context.Context, projectRoot *os.Root, relativeRoot string, project *Project, sources map[string]documentSource, recheck bool, images map[string]bool) error {
	root, err := projectRoot.OpenRoot(relativeRoot)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	dir := filepath.Join(project.Path, relativeRoot)
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if excludedPath(path) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		relative := filepath.ToSlash(filepath.Join(relativeRoot, filepath.FromSlash(path)))
		if _, seen := sources[relative]; seen {
			return nil
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(dir, filepath.FromSlash(path)))
		if errors.Is(err, fs.ErrNotExist) && entry.Type()&fs.ModeSymlink != 0 {
			sources[relative] = documentSource{skip: "broken_symlink"}
			project.Issues = append(project.Issues, Issue{Kind: "broken_symlink", Path: relative, Message: "document symlink target does not exist"})
			return nil
		}
		if err != nil {
			return err
		}
		local, inside := containedPath(dir, resolved)
		if !inside || excludedPath(local) {
			sources[relative] = documentSource{target: resolved, skip: "outside_root"}
			project.Issues = append(project.Issues, Issue{Kind: "outside_root", Path: relative, Message: "document target is outside its readable root"})
			return nil
		}
		info, err := root.Stat(local)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			sources[relative] = documentSource{target: resolved, skip: "non_regular"}
			return nil
		}
		raw, err := root.ReadFile(local)
		if err != nil {
			return err
		}
		sources[relative] = documentSource{target: resolved, digest: sha256.Sum256(raw)}
		if !recheck {
			recordDocument(project, relative, raw, images)
		}
		return nil
	})
}

func recordDocument(project *Project, path string, raw []byte, images map[string]bool) {
	parsed, err := docgraph.ParseContent(path, raw)
	if errors.Is(err, docgraph.ErrNotDocGraphDocument) {
		return
	}
	if err != nil {
		project.Issues = append(project.Issues, Issue{Kind: "parse_error", Path: path, Message: err.Error()})
		return
	}
	doc := parsed.Document
	oversize := len(raw) > maxCopyBytes
	body, frontmatter := parsed.Body, parsed.Frontmatter
	if oversize {
		body, frontmatter = "", ""
		project.Issues = append(project.Issues, Issue{Kind: "oversize", Path: path, ID: doc.ID, Message: "document exceeds 2 MiB"})
	}
	project.Documents = append(project.Documents, Document{
		ID: doc.ID, Path: path, Title: doc.Title, Status: doc.Status,
		Frontmatter: frontmatter, Body: body, ContentHash: doc.ContentHash(),
		Review: doc.Review, Oversize: oversize, refs: parsed.Refs,
	})
	collectImagePaths(path, parsed.Body, images)
}

func collectImagePaths(docPath, body string, paths map[string]bool) {
	if !strings.Contains(body, "![") {
		return
	}
	parser := blackfriday.New(blackfriday.WithExtensions(blackfriday.CommonExtensions))
	parser.Parse([]byte(body)).Walk(func(node *blackfriday.Node, entering bool) blackfriday.WalkStatus {
		if entering && node.Type == blackfriday.Image {
			if path, ok := imagePath(docPath, string(node.Destination)); ok {
				paths[path] = true
			}
		}
		return blackfriday.GoToNext
	})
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
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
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
	f, err := root.Open(local)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCopyBytes+1))
	if len(data) > maxCopyBytes {
		return nil, err
	}
	return data, err
}

func gitState(ctx context.Context, dir string, roots []string) (head string, dirty bool, err error) {
	git := func(args ...string) ([]byte, error) {
		prefix := []string{"--no-optional-locks", "--literal-pathspecs"}
		return internalgit.Command(ctx, dir, append(prefix, args...)...).Output()
	}
	inside, err := git("rev-parse", "--is-inside-work-tree")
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
	return head, len(status) > 0, nil
}
