package ddxroot

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
)

const DirName = ".ddx"

func InTree(projectRoot string, elems ...string) string {
	parts := append([]string{projectRoot, DirName}, elems...)
	return filepath.Join(parts...)
}

func JoinHome(home string, elems ...string) string {
	parts := append([]string{home, DirName}, elems...)
	return filepath.Join(parts...)
}

func JoinRelative(elems ...string) string {
	parts := append([]string{DirName}, elems...)
	return filepath.Join(parts...)
}

// ExistingPath returns the DDx state root for projectRoot only when it already
// exists. It never creates state.
func ExistingPath(ctx context.Context, projectRoot string) (string, bool) {
	inTree := InTree(projectRoot)
	if info, err := os.Stat(inTree); err == nil && info.IsDir() {
		return inTree, true
	}
	root := cachedConventionRoot(ctx, projectRoot)
	if info, err := os.Stat(root); err == nil && info.IsDir() {
		return root, true
	}
	return "", false
}

// Location returns the DDx state root for projectRoot, whether or not it
// exists. It never creates state.
func Location(ctx context.Context, projectRoot string) string {
	if root, ok := ExistingPath(ctx, projectRoot); ok {
		return root
	}
	return cachedConventionRoot(ctx, projectRoot)
}

// JoinLocation joins elems to Location, so it creates nothing.
func JoinLocation(projectRoot string, elems ...string) string {
	return filepath.Join(append([]string{Location(context.Background(), projectRoot)}, elems...)...)
}

// Cache state locations per process. The key includes the data root so
// changing XDG_DATA_HOME selects a distinct location.
type pathCacheKey struct {
	projectsRoot string
	project      string
}

type pathCacheEntry struct {
	mu   sync.Mutex
	root string
}

var pathCache sync.Map // map[pathCacheKey]*pathCacheEntry

func cachedConventionRoot(ctx context.Context, projectRoot string) string {
	base := projectsRoot()
	abs, err := filepath.Abs(projectRoot)
	if err != nil {
		return filepath.Join(base, projectIdentity(ctx, projectRoot))
	}
	key := pathCacheKey{projectsRoot: base, project: abs}
	loaded, _ := pathCache.LoadOrStore(key, &pathCacheEntry{})
	entry := loaded.(*pathCacheEntry)

	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.root == "" {
		identity := projectIdentity(ctx, projectRoot)
		root := filepath.Join(base, identity)
		// Defense in depth: even with remote parsing hardened, never let an
		// identity resolve outside ${XDG_DATA_HOME}/ddx/projects.
		if !isWithin(root, base) {
			root = filepath.Join(base, localProjectIdentity(projectRoot))
		}
		entry.root = root
	}
	return entry.root
}

// isWithin reports whether path is dir itself or lives strictly under dir.
func isWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func projectsRoot() string {
	return filepath.Join(xdgDataHome(), "ddx", "projects")
}

// GlobalDir returns the DDx global state root: ${XDG_DATA_HOME}/ddx/global.
func GlobalDir() string {
	return filepath.Join(xdgDataHome(), "ddx", "global")
}

// DataDir returns a folder for data that belongs to no single project:
// ${XDG_DATA_HOME}/ddx/<name>.
func DataDir(name string) string {
	return filepath.Join(xdgDataHome(), "ddx", name)
}

func xdgDataHome() string {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return xdg
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "ddx-xdg")
	}
	return filepath.Join(home, ".local", "share")
}

func projectIdentity(ctx context.Context, projectRoot string) string {
	return projectIdentityFromRemote(projectRoot, resolveOriginURL(ctx, projectRoot))
}

func projectIdentityFromRemote(projectRoot, remoteURL string) string {
	if remoteProject, ok := parseRemoteProject(remoteURL); ok {
		return remoteProject
	}
	return localProjectIdentity(projectRoot)
}

func resolveOriginURL(ctx context.Context, projectRoot string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := gitpkg.Command(ctx, projectRoot, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func parseRemoteProject(remoteURL string) (string, bool) {
	remoteURL = strings.TrimSpace(remoteURL)
	if remoteURL == "" {
		return "", false
	}
	if host, repoPath, ok := parseSCPLikeRemote(remoteURL); ok {
		if !isValidHostSegment(host) {
			return "", false
		}
		return filepath.Join(host, repoPath), true
	}
	u, err := url.Parse(remoteURL)
	if err != nil || u.Host == "" {
		return "", false
	}
	if !isValidHostSegment(u.Host) {
		return "", false
	}
	repoPath := normalizeRepoPath(u.Path)
	if repoPath == "" {
		return "", false
	}
	return filepath.Join(u.Host, repoPath), true
}

// isValidHostSegment rejects hosts that could redirect state outside the
// projects root (empty, ".", "..", or hosts carrying path separators).
func isValidHostSegment(host string) bool {
	switch host {
	case "", ".", "..":
		return false
	}
	return !strings.ContainsAny(host, "/\\")
}

func parseSCPLikeRemote(remoteURL string) (host, repoPath string, ok bool) {
	if strings.Contains(remoteURL, "://") {
		return "", "", false
	}
	at := strings.IndexByte(remoteURL, '@')
	colon := strings.IndexByte(remoteURL, ':')
	if at <= 0 || colon <= at+1 {
		return "", "", false
	}
	host = strings.TrimSpace(remoteURL[at+1 : colon])
	repoPath = normalizeRepoPath(remoteURL[colon+1:])
	if host == "" || repoPath == "" {
		return "", "", false
	}
	return host, repoPath, true
}

func normalizeRepoPath(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, "/")
	raw = strings.TrimSuffix(raw, ".git")
	if raw == "" {
		return ""
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '/' || r == '\\'
	})
	if len(parts) == 0 {
		return ""
	}
	for _, part := range parts {
		// A repository path must be plain name segments; traversal or
		// self-referencing segments could steer state outside the projects
		// root, so reject the whole remote instead of sanitizing it.
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	return filepath.Join(parts...)
}

func localProjectIdentity(projectRoot string) string {
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		absRoot = filepath.Clean(projectRoot)
	}
	// Resolve symlinks so this converges with internal/workerstatus's own
	// canonicalPath: on macOS, t.TempDir() (and some real project layouts)
	// sit under /var, a symlink to /private/var, so hashing the raw form
	// here while workerstatus hashes the resolved form produces two
	// different identities for the same physical project.
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = resolved
	}
	base := filepath.Base(absRoot)
	if base == "." || base == string(filepath.Separator) || base == "" {
		base = "project"
	}
	return filepath.Join("local", base+"-"+shortPathHash(absRoot))
}

func shortPathHash(path string) string {
	sum := sha1.Sum([]byte(path))
	return hex.EncodeToString(sum[:])[:8]
}
