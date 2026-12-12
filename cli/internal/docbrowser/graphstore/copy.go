package graphstore

import (
	"context"
	"encoding/json"
	"errors"
)

// CopyChanges reads the Weft copy wire form. A Truss-backed store can forward
// its native changes without decoding them into the legacy browser records.
func CopyChanges(ctx context.Context, store Store, after Position, each func(json.RawMessage) error) (Position, error) {
	if native, ok := store.(interface {
		copyChanges(context.Context, Position, func(json.RawMessage) error) (Position, error)
	}); ok {
		return native.copyChanges(ctx, after, each)
	}
	return store.Changes(ctx, after, func(change Change) error {
		item, err := encodeCopyChange(change)
		if err != nil {
			return err
		}
		return each(item)
	})
}

const catalogDocument = "ddx-doc-browser"

type copyCell struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type copyAddress struct {
	Type [3]string  `json:"type"`
	Key  []copyCell `json:"key"`
}

func nodeAddress(ref Ref) copyAddress {
	return copyAddress{[3]string{catalogDocument, "docs", "Document"},
		[]copyCell{{"string", ref.Key[0]}, {"string", ref.Key[1]}}}
}

func linkAddress(ref Ref) copyAddress {
	return copyAddress{[3]string{catalogDocument, "docs", "links"},
		[]copyCell{{"string", ref.Key[0] + "/" + ref.Key[1]}}}
}

func encodeCopyChange(change Change) (json.RawMessage, error) {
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
