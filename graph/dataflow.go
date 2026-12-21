package graph

import (
	"sort"

	"github.com/denisaditya0/gokata/suite"
)

// Dataflow is the context-key view: which steps write each key, which read it,
// and the edges observed inside scenarios. Keys with no readers are the K003
// coverage gap.
type Dataflow struct {
	Keys  []KeyFlow  `json:"keys"`
	Edges []FlowEdge `json:"edges"`
}

// KeyFlow is one context key and its uses.
type KeyFlow struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Producers []Use  `json:"producers,omitempty"`
	Consumers []Use  `json:"consumers,omitempty"`
	Consumed  bool   `json:"consumed"`
}

// Use is one read or write of a key by a step.
type Use struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Service   string `json:"service"`
	Endpoint  string `json:"endpoint"`
	Condition string `json:"condition,omitempty"`
	Scenario  string `json:"scenario,omitempty"`
}

// FlowEdge is a producer → consumer link observed in one scenario.
type FlowEdge struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Key         string `json:"key"`
	Scenario    string `json:"scenario"`
	FromService string `json:"fromService,omitempty"`
	ToService   string `json:"toService,omitempty"`
}

// BuildDataflow projects the captured model onto keys and their uses. Scenario
// steps are the primary source; keywords add declared uses for keys no step
// touched, so an unconsumed keyword output still shows up.
func BuildDataflow(m suite.Model) Dataflow {
	d := Dataflow{}
	keys := map[string]*KeyFlow{}
	get := func(key string) *KeyFlow {
		if kf, ok := keys[key]; ok {
			return kf
		}
		kf := &KeyFlow{ID: "key_" + sanitize(key), Key: key}
		keys[key] = kf
		return kf
	}

	seenEdge := map[string]bool{}
	for _, sc := range m.Scenarios {
		for _, st := range sc.Steps {
			u := newUse(st, sc.Name)
			for _, key := range st.Produces {
				kf := get(key)
				kf.Producers = appendUse(kf.Producers, u)
			}
			for _, key := range st.Requires {
				kf := get(key)
				kf.Consumers = appendUse(kf.Consumers, u)
			}
		}
		for _, dep := range sc.Deps {
			// Endpoints alone are ambiguous: one journey can touch the same
			// endpoint name in two services.
			id := dep.FromService + "\x00" + dep.From + "\x00" + dep.ToService + "\x00" + dep.To + "\x00" + dep.Key + "\x00" + sc.Name
			if seenEdge[id] {
				continue
			}
			seenEdge[id] = true
			d.Edges = append(d.Edges, FlowEdge{
				From: dep.From, To: dep.To, Key: dep.Key, Scenario: sc.Name,
				FromService: dep.FromService, ToService: dep.ToService,
			})
		}
	}

	// Keyword declarations are kept even when a step also uses the key: they
	// are different edges (declared vs observed) and render to one node.
	for _, kw := range m.Keywords {
		u := Use{
			ID:      "n_" + sanitize(kw.Service+"_"+kw.Endpoint),
			Label:   kw.Service + "/" + kw.Endpoint,
			Service: kw.Service, Endpoint: kw.Endpoint,
		}
		for _, key := range kw.Produces {
			kf := get(key)
			kf.Producers = appendUse(kf.Producers, u)
		}
		for _, key := range kw.Requires {
			kf := get(key)
			kf.Consumers = appendUse(kf.Consumers, u)
		}
	}

	for _, kf := range keys {
		sortUses(kf.Producers)
		sortUses(kf.Consumers)
		kf.Consumed = len(kf.Consumers) > 0
		d.Keys = append(d.Keys, *kf)
	}
	sort.Slice(d.Keys, func(i, j int) bool { return d.Keys[i].Key < d.Keys[j].Key })
	sort.Slice(d.Edges, func(i, j int) bool {
		a, b := d.Edges[i], d.Edges[j]
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Scenario < b.Scenario
	})
	return d
}

func newUse(st suite.Step, scenario string) Use {
	return Use{
		ID:      "n_" + sanitize(st.Service+"_"+st.Endpoint),
		Label:   st.Service + "/" + st.Endpoint,
		Service: st.Service, Endpoint: st.Endpoint,
		Condition: st.Condition, Scenario: scenario,
	}
}

func appendUse(list []Use, u Use) []Use {
	for _, x := range list {
		if x.ID == u.ID && x.Condition == u.Condition && x.Scenario == u.Scenario {
			return list
		}
	}
	return append(list, u)
}

func sortUses(list []Use) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].ID != list[j].ID {
			return list[i].ID < list[j].ID
		}
		if list[i].Condition != list[j].Condition {
			return list[i].Condition < list[j].Condition
		}
		return list[i].Scenario < list[j].Scenario
	})
}
