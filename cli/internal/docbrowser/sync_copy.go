package docbrowser

import (
	"bytes"
	"encoding/json"
	"strings"
)

// copyAnswer frames a graph read only after its Store transaction succeeds.
// The final position and count commit the graph and local records together.
func (s *Sync) copyAnswer(cursor positionAnswer, reset bool, items []json.RawMessage) ([]byte, error) {
	if reset {
		items = s.withoutRetainedItems(items)
	}
	var answer bytes.Buffer
	encoder := json.NewEncoder(&answer)
	if reset {
		if err := encoder.Encode(struct {
			Reset  bool   `json:"reset"`
			Source string `json:"source"`
			localRecords
		}{true, trussSource, s.local}); err != nil {
			return nil, err
		}
		for _, item := range items {
			answer.Write(item)
			answer.WriteByte('\n')
		}
	}
	err := encoder.Encode(struct {
		positionAnswer
		Items int `json:"items"`
	}{cursor, len(items)})
	return answer.Bytes(), err
}

// withoutRetainedItems drops the records of projects that stay configured but
// whose scan failed this run and were never rescanned: a restarted server has
// no prior scan to publish for them. Their scopes remain in Truss, and sending
// their records again would collide with the copy a browser already holds and
// would list documents the header carries no content for. A browser keeps what
// it saved for those projects until a later scan publishes them again; only
// projects dropped from the configuration lose their rows.
func (s *Sync) withoutRetainedItems(items []json.RawMessage) []json.RawMessage {
	retained := make(map[string]bool, len(s.local.FailedProjects))
	for _, failure := range s.local.FailedProjects {
		retained[failure.Name] = true
	}
	for _, project := range s.local.Projects {
		delete(retained, project.Name)
	}
	if len(retained) == 0 {
		return items
	}
	kept := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		if name, ok := itemProject(item); ok && retained[name] {
			continue
		}
		kept = append(kept, item)
	}
	return kept
}

// itemProject names the project a copy item belongs to: the first key cell of
// a node record, or the prefix ahead of the "/" in a link record's key. An
// item that does not decode reports false so it passes through untouched for
// the page to reject.
func itemProject(item json.RawMessage) (string, bool) {
	var envelope struct {
		Node *struct {
			Key []struct {
				Text string `json:"text"`
			} `json:"key"`
		} `json:"node"`
		Link *struct {
			Key []struct {
				Text string `json:"text"`
			} `json:"key"`
		} `json:"link"`
	}
	if err := json.Unmarshal(item, &envelope); err != nil {
		return "", false
	}
	if envelope.Node != nil && len(envelope.Node.Key) > 0 {
		return envelope.Node.Key[0].Text, true
	}
	if envelope.Link != nil && len(envelope.Link.Key) > 0 {
		name, _, ok := strings.Cut(envelope.Link.Key[0].Text, "/")
		return name, ok
	}
	return "", false
}
