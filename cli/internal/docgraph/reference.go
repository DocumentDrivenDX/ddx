package docgraph

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
)

var projectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
var referencePattern = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*):([^:\s]+)$`)

// ValidProjectName reports whether a name can qualify a document reference.
func ValidProjectName(name string) bool {
	switch name {
	case "node", "refs", "code_refs", "paths":
		return false
	default:
		return projectNamePattern.MatchString(name)
	}
}

// SplitReference splits a qualified reference. Bare references are returned as-is.
func SplitReference(s string) (project, id string) {
	if strings.Contains(s, "://") {
		return "", s
	}
	match := referencePattern.FindStringSubmatch(s)
	if match != nil && ValidProjectName(match[1]) {
		return match[1], match[2]
	}
	return "", s
}

// ProjectName derives the default project name from origin or the directory.
func ProjectName(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	base := filepath.Base(abs)
	if out, err := internalgit.Command(context.Background(), abs, "remote", "get-url", "origin").Output(); err == nil {
		remote := strings.TrimSpace(string(out))
		if parsed, err := url.Parse(remote); err == nil && (parsed.Host != "" || parsed.Scheme == "file") {
			remote = parsed.Path
		} else if host, repo, ok := strings.Cut(remote, ":"); ok && !strings.Contains(host, "/") {
			remote = repo
		}
		if repo := path.Base(strings.ReplaceAll(remote, "\\", "/")); repo != "." && repo != "/" {
			base = strings.TrimSuffix(repo, ".git")
		}
	}
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(base))
	if !ValidProjectName(name) {
		return "", fmt.Errorf("invalid project name %q derived from %q", name, base)
	}
	return name, nil
}

// ResolveWikilink tries the authored text before its ID slug.
func ResolveWikilink(text string, has func(string) bool) string {
	if has(text) {
		return text
	}
	if slug := slugifyID(text); slug != text && slug != "" && has(slug) {
		return slug
	}
	return ""
}

// projectReferences changes the CLI graph projection of own-project references.
func projectReferences(workingDir string, documents map[string]*Document) {
	name := ""
	checked := false
	own := func(reference string) (string, bool) {
		project, id := SplitReference(reference)
		if project == "" {
			return reference, false
		}
		if !checked {
			name, _ = ProjectName(workingDir)
			checked = true
		}
		return id, project == name
	}
	for _, doc := range documents {
		for i, reference := range doc.DependsOn {
			if id, ok := own(reference); ok {
				doc.DependsOn[i] = id
			}
		}
		doc.DependsOn = dedupeSortedStrings(doc.DependsOn)
		for reference, hash := range doc.Review.Deps {
			if id, ok := own(reference); ok {
				if _, alreadyBare := doc.Review.Deps[id]; !alreadyBare {
					doc.Review.Deps[id] = hash
				}
				delete(doc.Review.Deps, reference)
			}
		}
	}
}
