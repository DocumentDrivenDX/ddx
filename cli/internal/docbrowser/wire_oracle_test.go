package docbrowser

import (
	"encoding/json"
	"errors"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/graphstore"
)

// The helpers below pin the canonical ddx copy wire format independently of
// the store implementation: expected items are built literally here and
// compared against whatever the server publishes. They are test scaffolding,
// not a production encoding path. They mirror graphstore/wire_test.go.

type wireChange struct {
	Node        *graphstore.Node
	Link        *graphstore.Link
	DeletedNode *graphstore.Ref
	DeletedLink *graphstore.Ref
}

type copyCell struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type copyAddress struct {
	Type [3]string  `json:"type"`
	Key  []copyCell `json:"key"`
}

func nodeAddress(ref graphstore.Ref) copyAddress {
	return copyAddress{[3]string{"ddx-doc-browser", "docs", "Document"},
		[]copyCell{{"string", ref.Key[0]}, {"string", ref.Key[1]}}}
}

func linkAddress(ref graphstore.Ref) copyAddress {
	return copyAddress{[3]string{"ddx-doc-browser", "docs", "links"},
		[]copyCell{{"string", ref.Key[0] + "/" + ref.Key[1]}}}
}

func encodeWireCopyChange(change wireChange) (json.RawMessage, error) {
	type item struct {
		copyAddress
		Source  *copyAddress        `json:"source,omitempty"`
		Target  *copyAddress        `json:"target,omitempty"`
		Values  map[string]copyCell `json:"values"`
		Version string              `json:"version"`
	}
	values := func(fields json.RawMessage) map[string]copyCell {
		if fields == nil {
			return map[string]copyCell{}
		}
		return map[string]copyCell{"payload": {"string", string(fields)}}
	}
	switch {
	case change.Node != nil:
		return json.Marshal(map[string]item{"node": {
			copyAddress: nodeAddress(change.Node.Ref), Values: values(change.Node.Fields), Version: "1",
		}})
	case change.Link != nil:
		source, target := nodeAddress(change.Link.Source), nodeAddress(change.Link.Target)
		return json.Marshal(map[string]item{"link": {
			copyAddress: linkAddress(change.Link.Ref), Source: &source, Target: &target,
			Values: values(change.Link.Fields), Version: "1",
		}})
	case change.DeletedNode != nil:
		return json.Marshal(map[string]copyAddress{"deletedNode": nodeAddress(*change.DeletedNode)})
	case change.DeletedLink != nil:
		return json.Marshal(map[string]copyAddress{"deletedLink": linkAddress(*change.DeletedLink)})
	default:
		return nil, errors.New("empty graph change")
	}
}
