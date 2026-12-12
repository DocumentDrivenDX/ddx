package scan

import (
	"cmp"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
)

type documentIndex map[string]map[string][]*Document

// RetainFailedProjects keeps the last readable scan for projects that failed
// this time, then resolves references across the combined project set.
func (s *Set) RetainFailedProjects(previous *Set) {
	if previous == nil || len(s.Failures) == 0 {
		return
	}
	failed := make(map[string]bool, len(s.Failures))
	for _, failure := range s.Failures {
		failed[failure.Name] = true
	}
	for _, project := range previous.Projects {
		if failed[project.Name] {
			project.Documents = slices.Clone(project.Documents)
			project.Issues = slices.Clone(project.Issues)
			s.Projects = append(s.Projects, project)
		}
	}
	slices.SortFunc(s.Projects, func(a, b Project) int { return strings.Compare(a.Name, b.Name) })
	resolve(s)
}

func resolve(set *Set) {
	set.Unresolved = nil
	failed := make(map[string]bool, len(set.Failures))
	for _, failure := range set.Failures {
		failed[failure.Name] = true
	}
	index := make(documentIndex, len(set.Projects))
	for i := range set.Projects {
		project := &set.Projects[i]
		byID := make(map[string][]*Document)
		index[project.Name] = byID
		for j := range project.Documents {
			doc := &project.Documents[j]
			doc.Key = documentKey(project.Name, doc.ID)
			if first := byID[doc.ID]; len(first) > 0 {
				sum := sha1.Sum([]byte(doc.Path))
				doc.Key = documentKey(project.Name, doc.ID+"~"+hex.EncodeToString(sum[:4]))
				project.Issues = append(project.Issues, Issue{
					Kind: "duplicate_id", Path: doc.Path, ID: doc.ID,
					Message: fmt.Sprintf("duplicate document id %q in %q and %q", doc.ID, first[0].Path, doc.Path),
				})
			}
			byID[doc.ID] = append(byID[doc.ID], doc)
		}
	}

	for i := range set.Projects {
		project := &set.Projects[i]
		for j := range project.Documents {
			doc := &project.Documents[j]
			doc.Links = nil
			for _, ref := range doc.refs {
				link, reason := index.resolve(project.Name, ref)
				if link.State == "unloaded" && failed[link.Project] {
					reason = fmt.Sprintf("project %q could not be read in the last refresh", link.Project)
				}
				if link.Project == project.Name && link.ID == doc.ID {
					continue
				}
				doc.Links = append(doc.Links, link)
				if reason != "" {
					set.Unresolved = append(set.Unresolved, Unresolved{
						Project: project.Name, Path: doc.Path, DocID: doc.ID,
						Reference: ref.Raw, Reason: reason,
						Suggestions: index.suggest(set.Projects, project.Name, link.Project, link.ID),
					})
				}
			}
			slices.SortFunc(doc.Links, compareLinks)
		}
		slices.SortFunc(project.Issues, func(a, b Issue) int {
			return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Kind, b.Kind),
				cmp.Compare(a.ID, b.ID), cmp.Compare(a.Message, b.Message))
		})
		project.Issues = slices.Compact(project.Issues)
	}
	slices.SortFunc(set.Unresolved, func(a, b Unresolved) int {
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Reference, b.Reference), cmp.Compare(a.Reason, b.Reason))
	})
}

func (index documentIndex) resolve(project string, ref docgraph.Ref) (Link, string) {
	link := Link{Origin: ref.Origin, Kind: ref.Kind, Raw: ref.Raw, Project: project, ID: ref.Target}
	if ref.Origin == "body" {
		id := docgraph.ResolveWikilink(ref.Target, func(id string) bool {
			return len(index[project][id]) > 0
		})
		if id != "" {
			link.ID = id
		}
	} else if targetProject, id := docgraph.SplitReference(ref.Target); targetProject != "" {
		link.Project, link.ID = targetProject, id
	}
	target, loaded := index[link.Project]
	if !loaded {
		link.State = "unloaded"
		return link, fmt.Sprintf("project %q is not loaded", link.Project)
	}
	matches := target[link.ID]
	switch len(matches) {
	case 0:
		link.State = "missing"
		if link.Project == project {
			return link, "not found"
		}
		return link, fmt.Sprintf("not found in %q", link.Project)
	case 1:
		link.Key, link.State = matches[0].Key, "resolved"
		return link, ""
	default:
		link.Key, link.State = matches[0].Key, "ambiguous"
		return link, fmt.Sprintf("defined more than once in %q", link.Project)
	}
}

func (index documentIndex) suggest(projects []Project, source, target, id string) []Suggestion {
	var suggestions []Suggestion
	for _, project := range projects {
		if project.Name == source {
			continue
		}
		for candidate, docs := range index[project.Name] {
			if strings.EqualFold(candidate, id) && (project.Name != target || candidate != id) {
				suggestions = append(suggestions, Suggestion{Ref: project.Name + ":" + candidate, Title: docs[0].Title})
			}
		}
	}
	slices.SortFunc(suggestions, func(a, b Suggestion) int { return strings.Compare(a.Ref, b.Ref) })
	return suggestions
}

func documentKey(project, id string) string {
	b, _ := json.Marshal([2]string{project, id})
	return string(b)
}

func compareLinks(a, b Link) int {
	return cmp.Or(cmp.Compare(a.Origin, b.Origin), cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.Raw, b.Raw), cmp.Compare(a.Project, b.Project), cmp.Compare(a.ID, b.ID))
}
