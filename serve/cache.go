package serve

import (
	"crypto/sha256"
	"encoding/json"
	"sync"

	"github.com/denisaditya0/gokata/suite"
)

// projectionCache reuses rendered journey/coverage bytes for an unchanged
// suite model. Both entries are invalidated together when the model changes.
type projectionCache struct {
	mu       sync.Mutex
	key      [32]byte
	valid    bool
	journey  []byte
	coverage []byte
}

func (c *projectionCache) journeyBytes(model suite.Model, render func(suite.Model) ([]byte, error)) ([]byte, error) {
	return c.get(model, &c.journey, render)
}

func (c *projectionCache) coverageBytes(model suite.Model, render func(suite.Model) ([]byte, error)) ([]byte, error) {
	return c.get(model, &c.coverage, render)
}

func (c *projectionCache) get(model suite.Model, slot *[]byte, render func(suite.Model) ([]byte, error)) ([]byte, error) {
	raw, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(raw)

	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.valid || c.key != key {
		c.key = key
		c.valid = true
		c.journey = nil
		c.coverage = nil
	}
	if *slot != nil {
		return *slot, nil
	}
	data, err := render(model)
	if err != nil {
		return nil, err
	}
	*slot = data
	return data, nil
}
