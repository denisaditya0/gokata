package graph

import (
	"sort"

	"github.com/denisaditya0/gokata/suite"
)

// Coverage mirrors lint K002 (unreferenced keywords/conditions) and K003
// (produced keys nobody reads) as a view over the suite model. It reports, it
// does not lint: no finding is raised here.
type Coverage struct {
	Keywords               []KeywordCoverage   `json:"keywords"`
	Conditions             []ConditionCoverage `json:"conditions"`
	Keys                   []KeyCoverage       `json:"keys"`
	UnusedKeywords         int                 `json:"unusedKeywords"`
	UnreferencedConditions int                 `json:"unreferencedConditions"`
	UnconsumedKeys         int                 `json:"unconsumedKeys"`
}

// KeywordCoverage is one keyword and whether any scenario references it.
type KeywordCoverage struct {
	Service    string `json:"service"`
	Endpoint   string `json:"endpoint"`
	Source     string `json:"source,omitempty"`
	Referenced bool   `json:"referenced"`
}

// ConditionCoverage is one keyword condition and the scenarios that use it.
type ConditionCoverage struct {
	Service    string   `json:"service"`
	Endpoint   string   `json:"endpoint"`
	Condition  string   `json:"condition"`
	Referenced bool     `json:"referenced"`
	Scenarios  []string `json:"scenarios,omitempty"`
}

// KeyCoverage is one context key with its writers and readers.
type KeyCoverage struct {
	Key       string   `json:"key"`
	Producers []string `json:"producers,omitempty"`
	Consumers []string `json:"consumers,omitempty"`
	Covered   bool     `json:"covered"`
}

// BuildCoverage projects the model onto the K002/K003 matrix.
func BuildCoverage(m suite.Model) Coverage {
	c := Coverage{}
	stepData := scenarioFlow(m.Scenarios)
	steps := map[stepKey]bool{}
	usedIn := map[stepKey][]string{}
	for _, sc := range m.Scenarios {
		for _, st := range sc.Steps {
			key := stepKey{st.Service, st.Endpoint, st.Condition}
			steps[key] = true
			usedIn[key] = appendUniques(usedIn[key], sc.Name)
		}
	}

	keywordUsed := map[string]bool{}
	conditionUsed := map[stepKey]bool{}
	for key := range steps {
		keywordUsed[keywordID(key.service, key.endpoint)] = true
		conditionUsed[key] = true
	}

	producers := map[string]map[string]bool{}
	consumers := map[string]map[string]bool{}
	for _, kw := range m.Keywords {
		where := kw.Service + "/" + kw.Endpoint
		kc := KeywordCoverage{
			Service:    kw.Service,
			Endpoint:   kw.Endpoint,
			Source:     kw.Source,
			Referenced: keywordUsed[keywordID(kw.Service, kw.Endpoint)],
		}
		if !kc.Referenced {
			c.UnusedKeywords++
		}
		c.Keywords = append(c.Keywords, kc)

		for _, name := range conditionsOf(kw, stepData) {
			key := stepKey{kw.Service, kw.Endpoint, name}
			cc := ConditionCoverage{
				Service: kw.Service, Endpoint: kw.Endpoint, Condition: name,
				Referenced: conditionUsed[key], Scenarios: appendUniques(nil, usedIn[key]...),
			}
			if !cc.Referenced {
				c.UnreferencedConditions++
			}
			c.Conditions = append(c.Conditions, cc)
		}

		for _, key := range kw.Produces {
			addUse(producers, key, where)
		}
		for _, key := range kw.Requires {
			addUse(consumers, key, where)
		}
		for _, b := range kw.Branches {
			for _, key := range b.Produces {
				addUse(producers, key, where)
			}
			for _, key := range b.Requires {
				addUse(consumers, key, where)
			}
		}
	}
	for _, sc := range m.Scenarios {
		for _, st := range sc.Steps {
			where := st.Service + "/" + st.Endpoint
			for _, key := range st.Produces {
				addUse(producers, key, where)
			}
			for _, key := range st.Requires {
				addUse(consumers, key, where)
			}
		}
	}

	for key := range producers {
		c.Keys = append(c.Keys, KeyCoverage{
			Key: key, Producers: sortedSet(producers[key]),
			Consumers: sortedSet(consumers[key]), Covered: len(consumers[key]) > 0,
		})
	}
	for key := range consumers {
		if _, ok := producers[key]; ok {
			continue
		}
		c.Keys = append(c.Keys, KeyCoverage{
			Key: key, Consumers: sortedSet(consumers[key]), Covered: false,
		})
	}
	for _, k := range c.Keys {
		if !k.Covered {
			c.UnconsumedKeys++
		}
	}

	sort.Slice(c.Keywords, func(i, j int) bool {
		a, b := c.Keywords[i], c.Keywords[j]
		if a.Service != b.Service {
			return a.Service < b.Service
		}
		return a.Endpoint < b.Endpoint
	})
	sort.Slice(c.Conditions, func(i, j int) bool {
		a, b := c.Conditions[i], c.Conditions[j]
		if a.Service != b.Service {
			return a.Service < b.Service
		}
		if a.Endpoint != b.Endpoint {
			return a.Endpoint < b.Endpoint
		}
		return a.Condition < b.Condition
	})
	sort.Slice(c.Keys, func(i, j int) bool { return c.Keys[i].Key < c.Keys[j].Key })
	return c
}

func addUse(set map[string]map[string]bool, key, where string) {
	if set[key] == nil {
		set[key] = map[string]bool{}
	}
	set[key][where] = true
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
