package docbrowser

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/scan"
)

type projectRecord struct {
	Name      string    `json:"name"`
	Revision  string    `json:"revision"`
	Dirty     bool      `json:"dirty"`
	ScannedAt time.Time `json:"scanned_at"`
}

type failedProjectRecord struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type contentRecord struct {
	Key         [2]string `json:"key"`
	Frontmatter string    `json:"frontmatter"`
	Body        string    `json:"body"`
}

type issueRecord struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type assetRecord struct {
	Project   string   `json:"project"`
	Path      string   `json:"path"`
	Data      []byte   `json:"data"`
	Documents []string `json:"documents"`
}

type localRecords struct {
	Projects       []projectRecord       `json:"projects"`
	FailedProjects []failedProjectRecord `json:"failed_projects"`
	Content        []contentRecord       `json:"content"`
	Issues         []issueRecord         `json:"issues"`
	Assets         []assetRecord         `json:"assets"`
}

func scanRecords(set *scan.Set) ([]graphstore.Project, localRecords, error) {
	graph := make([]graphstore.Project, 0, len(set.Projects))
	local := localRecords{
		Projects:       make([]projectRecord, 0, len(set.Projects)),
		FailedProjects: make([]failedProjectRecord, 0, len(set.Failures)),
		Content:        []contentRecord{},
		Issues:         []issueRecord{},
		Assets:         []assetRecord{},
	}
	for _, project := range set.Projects {
		local.Projects = append(local.Projects, projectRecord{
			Name: project.Name, Revision: project.Commit, Dirty: project.Dirty, ScannedAt: project.ScannedAt,
		})
		records := graphstore.Project{Name: project.Name}
		seen := make(map[graphstore.Ref]bool)
		for _, doc := range project.Documents {
			node, err := documentNode(doc)
			if err != nil {
				return nil, localRecords{}, err
			}
			records.Nodes = append(records.Nodes, node)
			local.Content = append(local.Content, contentRecord{Key: node.Key, Frontmatter: doc.Frontmatter, Body: doc.Body})
			for _, ref := range doc.Links {
				if ref.State != "resolved" {
					continue
				}
				link, err := documentLink(node.Ref, ref)
				if err != nil {
					return nil, localRecords{}, err
				}
				if !seen[link.Ref] {
					seen[link.Ref] = true
					records.Links = append(records.Links, link)
				}
			}
		}
		graph = append(graph, records)
		for _, issue := range project.Issues {
			local.Issues = append(local.Issues, issueRecord{
				Project: project.Name, Path: issue.Path, Kind: issue.Kind, Message: issue.Message,
			})
		}
		for _, asset := range project.Images {
			local.Assets = append(local.Assets, assetRecord{
				Project: project.Name, Path: asset.Path, Data: append([]byte{}, asset.Bytes...), Documents: asset.Documents,
			})
		}
	}
	for _, ref := range set.Unresolved {
		local.Issues = append(local.Issues, unresolvedIssue(ref))
	}
	for _, failure := range set.Failures {
		local.FailedProjects = append(local.FailedProjects, failedProjectRecord{Name: failure.Name, Reason: failure.Err.Error()})
		local.Issues = append(local.Issues, issueRecord{
			Project: failure.Name, Path: ".", Kind: "project_scan_error", Message: failure.Err.Error(),
		})
	}
	// Scanner errors can quote YAML values. Keep diagnostics readable and
	// represent NUL explicitly because PostgreSQL text and JSONB reject it.
	for i := range local.Issues {
		issue := &local.Issues[i]
		issue.Path = strings.ReplaceAll(issue.Path, "\x00", `\0`)
		issue.Message = strings.ReplaceAll(issue.Message, "\x00", `\0`)
	}
	for i := range local.FailedProjects {
		failure := &local.FailedProjects[i]
		failure.Reason = strings.ReplaceAll(failure.Reason, "\x00", `\0`)
	}
	return graph, local, nil
}

// publishFingerprint hashes exactly what one refresh would publish: the graph
// projects handed to the store, the retained-project removals, and the local
// records a reset answer carries. ScannedAt is wall-clock noise — two scans of
// identical files must fingerprint alike — so it is zeroed before hashing.
// An unmarshalable publication returns "", which never matches and therefore
// always publishes.
func publishFingerprint(projects []graphstore.Project, retain []string, local localRecords) string {
	stamped := append([]projectRecord(nil), local.Projects...)
	for i := range stamped {
		stamped[i].ScannedAt = time.Time{}
	}
	view := local
	view.Projects = stamped
	h := sha256.New()
	for _, part := range []any{projects, retain, view} {
		encoded, err := json.Marshal(part)
		if err != nil {
			return ""
		}
		h.Write(encoded)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func documentNode(doc scan.Document) (graphstore.Node, error) {
	ref, err := documentRef(doc.Key)
	if err != nil {
		return graphstore.Node{}, err
	}
	fields, err := json.Marshal(struct {
		Path  string `json:"path"`
		Title string `json:"title"`
	}{Path: doc.Path, Title: doc.Title})
	return graphstore.Node{Ref: ref, Fields: fields}, err
}

func documentLink(source graphstore.Ref, link scan.Link) (graphstore.Link, error) {
	target, err := documentRef(link.Key)
	if err != nil {
		return graphstore.Link{}, err
	}
	const linkType = "depends_on"
	identity, err := json.Marshal(struct {
		Source, Target     graphstore.Ref
		Type, Origin, Kind string
	}{Source: source, Target: target, Type: linkType, Origin: link.Origin, Kind: link.Kind})
	if err != nil {
		return graphstore.Link{}, err
	}
	hash := sha256.Sum256(identity)
	fields, err := json.Marshal(struct {
		Origin string `json:"origin"`
		Kind   string `json:"kind"`
	}{Origin: link.Origin, Kind: link.Kind})
	return graphstore.Link{
		Ref:    graphstore.Ref{Type: linkType, Key: [2]string{source.Key[0], hex.EncodeToString(hash[:])}},
		Source: source, Target: target, Fields: fields,
	}, err
}

func documentRef(raw string) (graphstore.Ref, error) {
	var key []string
	if err := json.Unmarshal([]byte(raw), &key); err != nil {
		return graphstore.Ref{}, fmt.Errorf("decode scan key: %w", err)
	}
	if len(key) != 2 || key[0] == "" || key[1] == "" {
		return graphstore.Ref{}, fmt.Errorf("invalid scan key %q", raw)
	}
	return graphstore.Ref{Type: "document", Key: [2]string{key[0], key[1]}}, nil
}

func unresolvedIssue(ref scan.Unresolved) issueRecord {
	var message strings.Builder
	fmt.Fprintf(&message, "%s: %s", ref.Reference, ref.Reason)
	for _, suggestion := range ref.Suggestions {
		fmt.Fprintf(&message, "; did you mean %s (%q)?", suggestion.Ref, suggestion.Title)
	}
	return issueRecord{Project: ref.Project, Path: ref.Path, Kind: "unresolved", Message: message.String()}
}
