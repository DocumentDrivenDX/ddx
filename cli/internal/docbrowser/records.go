package docbrowser

import (
	"bytes"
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
	linkFields := make(map[[2]string]json.RawMessage)
	for _, project := range set.Projects {
		local.Projects = append(local.Projects, projectRecord{
			Name: project.Name, Revision: project.Commit, Dirty: project.Dirty, ScannedAt: project.ScannedAt,
		})
		records := graphstore.Project{Name: project.Name}
		seenDocs := make(map[graphstore.Ref]bool, len(project.Documents))
		hasDupDoc := false
		for _, doc := range project.Documents {
			ref, err := documentRef(doc.Key)
			if err != nil {
				return nil, localRecords{}, err
			}
			if seenDocs[ref] {
				hasDupDoc = true
				break
			}
			seenDocs[ref] = true
		}
		var projectSeen map[graphstore.Ref]bool
		if hasDupDoc {
			projectSeen = make(map[graphstore.Ref]bool)
		}
		docSeen := make(map[graphstore.Ref]bool)
		for _, doc := range project.Documents {
			node, err := documentNode(doc)
			if err != nil {
				return nil, localRecords{}, err
			}
			records.Nodes = append(records.Nodes, node)
			local.Content = append(local.Content, contentRecord{Key: node.Key, Frontmatter: doc.Frontmatter, Body: doc.Body})
			seen := docSeen
			if hasDupDoc {
				seen = projectSeen
			} else {
				clear(docSeen)
			}
			for _, ref := range doc.Links {
				if ref.State != "resolved" {
					continue
				}
				link, err := documentLink(node.Ref, ref, linkFields)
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
	h := sha256.New()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	write := func(tag string, v any) bool {
		buf.Reset()
		if err := enc.Encode(v); err != nil {
			return false
		}
		h.Write([]byte(tag))
		h.Write(buf.Bytes())
		h.Write([]byte{0})
		return true
	}
	writeCount := func(tag string, n int) {
		fmt.Fprintf(h, "%s:%d\x00", tag, n)
	}
	writeCount("projects", len(projects))
	for _, project := range projects {
		if !write("p", project.Name) {
			return ""
		}
		writeCount("n", len(project.Nodes))
		for _, node := range project.Nodes {
			if !write("node", node) {
				return ""
			}
		}
		writeCount("l", len(project.Links))
		for _, link := range project.Links {
			if !write("link", link) {
				return ""
			}
		}
	}
	if !write("retain", retain) {
		return ""
	}
	writeCount("lprojects", len(local.Projects))
	for _, p := range local.Projects {
		p.ScannedAt = time.Time{}
		if !write("lp", p) {
			return ""
		}
	}
	if !write("failed", local.FailedProjects) {
		return ""
	}
	writeCount("content", len(local.Content))
	for _, c := range local.Content {
		if !write("c", c) {
			return ""
		}
	}
	writeCount("issues", len(local.Issues))
	for _, issue := range local.Issues {
		if !write("i", issue) {
			return ""
		}
	}
	writeCount("assets", len(local.Assets))
	for _, asset := range local.Assets {
		if !write("a", asset) {
			return ""
		}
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

func documentLink(source graphstore.Ref, link scan.Link, fieldCache map[[2]string]json.RawMessage) (graphstore.Link, error) {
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
	cacheKey := [2]string{link.Origin, link.Kind}
	fields, ok := fieldCache[cacheKey]
	if !ok {
		fields, err = json.Marshal(struct {
			Origin string `json:"origin"`
			Kind   string `json:"kind"`
		}{Origin: link.Origin, Kind: link.Kind})
		if err != nil {
			return graphstore.Link{}, err
		}
		fieldCache[cacheKey] = fields
	}
	return graphstore.Link{
		Ref:    graphstore.Ref{Type: linkType, Key: [2]string{source.Key[0], hex.EncodeToString(hash[:])}},
		Source: source, Target: target, Fields: fields,
	}, nil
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
