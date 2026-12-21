package suite

import (
	"encoding/json"
	"sort"

	"github.com/denisaditya0/gokata/events"
)

// Capture builds a model from registered scenarios plus the event stream of a
// scan run. It is the in-process counterpart of `gokata suite --events`.
func Capture(scenarios []Scenario, records []events.Record) Model {
	return Enrich(BuildModel(scenarios), records)
}

// Enrich merges captured scan data onto a model: asserts and dataflow onto
// keywords[], dataflow onto scenario steps, and scenario deps. The input is
// not mutated and the result is deterministic.
func Enrich(m Model, records []events.Record) Model {
	out := Model{SuiteVersion: m.SuiteVersion, Scenarios: cloneScenarios(m.Scenarios)}

	set := newKeywordSet()
	for _, k := range m.Keywords {
		set.get(k.Service, k.Endpoint).mergeStatic(k)
	}
	for i := range out.Scenarios {
		for j := range out.Scenarios[i].Steps {
			st := &out.Scenarios[i].Steps[j]
			set.get(st.Service, st.Endpoint).addCondition(st.Condition)
		}
	}

	stepRequires := map[string][]string{}
	stepProduces := map[string][]string{}
	for _, r := range records {
		switch r.Type {
		case events.EventProduces:
			var d eventKey
			if json.Unmarshal(r.Data, &d) != nil || d.Service == "" || d.Endpoint == "" {
				continue
			}
			kw := set.get(d.Service, d.Endpoint)
			kw.addProduces(d.Key)
			kw.branch(d.Condition).addProduces(d.Key)
			id := stepKeyID(d.Service, d.Endpoint, d.Condition)
			stepProduces[id] = appendUniqueString(stepProduces[id], d.Key)
		case events.EventRequires:
			var d eventKey
			if json.Unmarshal(r.Data, &d) != nil || d.Service == "" || d.Endpoint == "" {
				continue
			}
			kw := set.get(d.Service, d.Endpoint)
			kw.addRequires(d.Key)
			kw.branch(d.Condition).addRequires(d.Key)
			id := stepKeyID(d.Service, d.Endpoint, d.Condition)
			stepRequires[id] = appendUniqueString(stepRequires[id], d.Key)
		case events.EventAssertion:
			var d eventAssert
			if json.Unmarshal(r.Data, &d) != nil || d.Service == "" || d.Endpoint == "" {
				continue
			}
			a := Assert{Kind: d.Kind, Path: d.Path, Expected: d.Expected, Desc: d.Desc}
			kw := set.get(d.Service, d.Endpoint)
			kw.addAssert(a)
			kw.branch(d.Condition).addAssert(a)
		}
	}

	for i := range out.Scenarios {
		sc := &out.Scenarios[i]
		for _, steps := range [][]Step{sc.Before, sc.Steps, sc.After, sc.Defer} {
			for j := range steps {
				st := &steps[j]
				id := stepKeyID(st.Service, st.Endpoint, st.Condition)
				st.Requires = cloneStrings(stepRequires[id])
				st.Produces = cloneStrings(stepProduces[id])
			}
		}
		sc.Deps = scenarioDeps(sc.Steps)
	}

	out.Keywords = set.sorted()
	return out
}

// --- event payloads ---

type eventKey struct {
	Service   string `json:"service"`
	Endpoint  string `json:"endpoint"`
	Condition string `json:"condition"`
	Key       string `json:"key"`
}

type eventAssert struct {
	Service   string `json:"service"`
	Endpoint  string `json:"endpoint"`
	Condition string `json:"condition"`
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Expected  any    `json:"expected"`
	Desc      string `json:"desc"`
}

// --- keyword accumulation ---

type keywordSet struct{ byID map[string]*Keyword }

func newKeywordSet() *keywordSet { return &keywordSet{byID: map[string]*Keyword{}} }

func (s *keywordSet) get(service, endpoint string) *Keyword {
	id := service + "\x00" + endpoint
	if k, ok := s.byID[id]; ok {
		return k
	}
	k := &Keyword{Service: service, Endpoint: endpoint}
	s.byID[id] = k
	return k
}

// sorted returns the keywords with stable ordering, so repeated scans produce
// identical artifacts.
func (s *keywordSet) sorted() []Keyword {
	out := make([]Keyword, 0, len(s.byID))
	for _, k := range s.byID {
		sort.Strings(k.Conditions)
		sort.Strings(k.Requires)
		sort.Strings(k.Produces)
		sort.Strings(k.Fixtures)
		for i := range k.Branches {
			sort.Strings(k.Branches[i].Requires)
			sort.Strings(k.Branches[i].Produces)
			sort.Strings(k.Branches[i].Fixtures)
		}
		sort.Slice(k.Branches, func(i, j int) bool {
			return k.Branches[i].Condition < k.Branches[j].Condition
		})
		out = append(out, *k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].Endpoint < out[j].Endpoint
	})
	return out
}

func (k *Keyword) addCondition(condition string) {
	if condition != "" {
		k.Conditions = appendUniqueString(k.Conditions, condition)
	}
}

func (k *Keyword) addRequires(key string) {
	if key != "" {
		k.Requires = appendUniqueString(k.Requires, key)
	}
}

func (k *Keyword) addProduces(key string) {
	if key != "" {
		k.Produces = appendUniqueString(k.Produces, key)
	}
}

func (k *Keyword) addAssert(a Assert) {
	if a.Kind != "" {
		k.Asserts = mergeAssert(k.Asserts, a)
	}
}

func (k *Keyword) branch(condition string) *Branch {
	if condition == "" {
		condition = "default"
	}
	for i := range k.Branches {
		if k.Branches[i].Condition == condition {
			return &k.Branches[i]
		}
	}
	k.Branches = append(k.Branches, Branch{Condition: condition})
	return &k.Branches[len(k.Branches)-1]
}

// mergeStatic copies detail that astx can see (source, fixtures, branches)
// into the keyword without dropping anything captured at run time.
func (k *Keyword) mergeStatic(src Keyword) {
	if src.Source != "" {
		k.Source = src.Source
	}
	for _, c := range src.Conditions {
		k.addCondition(c)
	}
	for _, v := range src.Requires {
		k.addRequires(v)
	}
	for _, v := range src.Produces {
		k.addProduces(v)
	}
	for _, v := range src.Fixtures {
		k.Fixtures = appendUniqueString(k.Fixtures, v)
	}
	for _, a := range src.Asserts {
		k.addAssert(a)
	}
	for _, b := range src.Branches {
		dst := k.branch(b.Condition)
		for _, v := range b.Requires {
			dst.addRequires(v)
		}
		for _, v := range b.Produces {
			dst.addProduces(v)
		}
		for _, v := range b.Fixtures {
			dst.Fixtures = appendUniqueString(dst.Fixtures, v)
		}
		for _, a := range b.Asserts {
			dst.addAssert(a)
		}
	}
}

func (b *Branch) addRequires(key string) {
	if key != "" {
		b.Requires = appendUniqueString(b.Requires, key)
	}
}

func (b *Branch) addProduces(key string) {
	if key != "" {
		b.Produces = appendUniqueString(b.Produces, key)
	}
}

func (b *Branch) addAssert(a Assert) {
	if a.Kind != "" {
		b.Asserts = mergeAssert(b.Asserts, a)
	}
}

// --- dataflow ---

// scenarioDeps links a step that reads a key to the nearest earlier step in
// the same scenario that wrote it.
func scenarioDeps(steps []Step) []Dep {
	producedAt := map[string]int{}
	var deps []Dep
	for i := range steps {
		st := &steps[i]
		for _, key := range st.Requires {
			if j, ok := producedAt[key]; ok {
				deps = append(deps, Dep{
					From: steps[j].Endpoint, To: st.Endpoint, Key: key,
					FromService: steps[j].Service, ToService: st.Service,
				})
			}
		}
		for _, key := range st.Produces {
			producedAt[key] = i
		}
	}
	return deps
}

// --- helpers ---

func stepKeyID(service, endpoint, condition string) string {
	return service + "\x00" + endpoint + "\x00" + condition
}

// mergeAssert adds a unless an equivalent one exists; an existing assert
// without a desc inherits the captured one, since astx cannot see the intent
// string.
func mergeAssert(list []Assert, a Assert) []Assert {
	for i := range list {
		x := list[i]
		if x.Kind == a.Kind && x.Path == a.Path && sameValue(x.Expected, a.Expected) {
			if x.Desc == "" && a.Desc != "" {
				list[i].Desc = a.Desc
			}
			return list
		}
	}
	return append(list, a)
}

// sameValue compares expected values by their JSON form: map key order is
// fixed, unlike fmt.Sprint.
func sameValue(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(ab) == string(bb)
}

func appendUniqueString(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func cloneScenarios(in []Scenario) []Scenario {
	out := make([]Scenario, len(in))
	for i, sc := range in {
		out[i] = sc
		out[i].Before = append([]Step(nil), sc.Before...)
		out[i].Steps = append([]Step(nil), sc.Steps...)
		out[i].After = append([]Step(nil), sc.After...)
		out[i].Defer = append([]Step(nil), sc.Defer...)
		out[i].Labels = cloneLabels(sc.Labels)
		out[i].Deps = nil
	}
	return out
}

// cloneLabels copies the map and every value slice, so a caller may mutate the
// result without touching the input model.
func cloneLabels(in map[string][]string) map[string][]string {
	if in == nil {
		return nil
	}
	out := make(map[string][]string, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	return append([]string(nil), in...)
}
