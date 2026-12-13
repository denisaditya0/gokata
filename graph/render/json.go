package render

import (
	"encoding/json"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/graph"
)

// JourneyJSON renders the journey graph as indented JSON with §5.3 secrets
// masked, so the artifact is safe to serve or commit.
func JourneyJSON(j graph.Journey) ([]byte, error) {
	raw, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	return json.MarshalIndent(events.Redact(generic), "", "  ")
}
