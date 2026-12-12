package docbrowser

import (
	"bytes"
	"encoding/json"
)

// copyAnswer frames a graph read only after its Store transaction succeeds.
// The final position and count commit the graph and local records together.
func (s *Sync) copyAnswer(cursor positionAnswer, reset bool, items []json.RawMessage) ([]byte, error) {
	var answer bytes.Buffer
	encoder := json.NewEncoder(&answer)
	if reset {
		if err := encoder.Encode(struct {
			Reset  bool   `json:"reset"`
			Source string `json:"source"`
			localRecords
		}{true, s.source, s.local}); err != nil {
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
