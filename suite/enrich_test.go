package suite

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/events"
)

func event(t *testing.T, typ string, data any) events.Record {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal %s: %v", typ, err)
	}
	return events.Record{Type: typ, Data: raw}
}

func findKeyword(t *testing.T, m Model, service, endpoint string) Keyword {
	t.Helper()
	for _, k := range m.Keywords {
		if k.Service == service && k.Endpoint == endpoint {
			return k
		}
	}
	t.Fatalf("keyword %s/%s not found in %v", service, endpoint, m.Keywords)
	return Keyword{}
}

func TestCaptureEnrichesKeywordsStepsAndDeps(t *testing.T) {
	scenarios := []Scenario{{
		Name: "E2E: Login then get product",
		Steps: []Step{
			{Endpoint: "login", Service: "auth", Condition: "success"},
			{Endpoint: "get-product", Service: "products", Condition: "success"},
		},
	}}
	records := []events.Record{
		event(t, events.EventProduces, map[string]string{
			"service": "auth", "endpoint": "login", "condition": "success", "key": "token",
		}),
		event(t, events.EventRequires, map[string]string{
			"service": "products", "endpoint": "get-product", "condition": "success", "key": "token",
		}),
		event(t, events.EventAssertion, map[string]any{
			"service": "auth", "endpoint": "login", "condition": "success",
			"kind": "status", "expected": 200, "desc": "status is 200",
		}),
	}

	model := Capture(scenarios, records)

	login := findKeyword(t, model, "auth", "login")
	if !reflect.DeepEqual(login.Conditions, []string{"success"}) {
		t.Errorf("login conditions = %v, want [success]", login.Conditions)
	}
	if !reflect.DeepEqual(login.Produces, []string{"token"}) {
		t.Errorf("login produces = %v, want [token]", login.Produces)
	}
	if len(login.Asserts) != 1 || login.Asserts[0].Kind != "status" || login.Asserts[0].Path != "" {
		t.Errorf("login asserts = %+v, want one status assert", login.Asserts)
	}
	if len(login.Branches) != 1 || login.Branches[0].Condition != "success" {
		t.Fatalf("login branches = %+v, want one success branch", login.Branches)
	}
	if !reflect.DeepEqual(login.Branches[0].Produces, []string{"token"}) {
		t.Errorf("success branch produces = %v, want [token]", login.Branches[0].Produces)
	}

	get := findKeyword(t, model, "products", "get-product")
	if !reflect.DeepEqual(get.Requires, []string{"token"}) {
		t.Errorf("get-product requires = %v, want [token]", get.Requires)
	}

	sc := model.Scenarios[0]
	if !reflect.DeepEqual(sc.Steps[1].Requires, []string{"token"}) {
		t.Errorf("step requires = %v, want [token]", sc.Steps[1].Requires)
	}
	want := Dep{From: "login", To: "get-product", Key: "token", FromService: "auth", ToService: "products"}
	if len(sc.Deps) != 1 || sc.Deps[0] != want {
		t.Errorf("deps = %+v, want [%+v]", sc.Deps, want)
	}

	if scenarios[0].Steps[0].Produces != nil {
		t.Fatal("Enrich mutated the input scenarios")
	}
}

func TestEnrichClonesHookSlices(t *testing.T) {
	scenarios := []Scenario{{
		Name:   "Hooks",
		Before: []Step{{Endpoint: "prep", Service: "auth", Condition: "ok"}},
		Steps:  []Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		After:  []Step{{Endpoint: "cleanup", Service: "auth", Condition: "ok"}},
		Defer:  []Step{{Endpoint: "logout", Service: "auth", Condition: "ok"}},
	}}
	out := Enrich(BuildModel(scenarios), nil)
	out.Scenarios[0].Before[0].Endpoint = "mutated"
	out.Scenarios[0].After[0].Endpoint = "mutated"
	out.Scenarios[0].Defer[0].Endpoint = "mutated"
	if scenarios[0].Before[0].Endpoint != "prep" ||
		scenarios[0].After[0].Endpoint != "cleanup" ||
		scenarios[0].Defer[0].Endpoint != "logout" {
		t.Errorf("Enrich mutated hook slices: %+v", scenarios[0])
	}
}

func TestEnrichKeepsStaticKeywordDetail(t *testing.T) {
	model := Model{
		SuiteVersion: ModelVersion,
		Scenarios: []Scenario{{
			Name:  "Login",
			Steps: []Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		}},
		Keywords: []Keyword{{
			Service:    "auth",
			Endpoint:   "login",
			Conditions: []string{"success", "invalid"},
			Source:     "tests/steps/service/auth/login.go:18",
			Branches:   []Branch{{Condition: "success", Produces: []string{"token"}}},
			Asserts:    []Assert{{Kind: "status", Expected: 200}},
		}},
	}

	out := Enrich(model, nil)
	login := findKeyword(t, out, "auth", "login")
	if login.Source != "tests/steps/service/auth/login.go:18" {
		t.Errorf("source = %q, want the astx source", login.Source)
	}
	if !reflect.DeepEqual(login.Conditions, []string{"invalid", "success"}) {
		t.Errorf("conditions = %v, want sorted [invalid success]", login.Conditions)
	}
	if len(login.Asserts) != 1 || login.Asserts[0].Kind != "status" {
		t.Errorf("asserts = %+v, want the static status assert", login.Asserts)
	}
	if len(login.Branches) != 1 || login.Branches[0].Condition != "success" {
		t.Fatalf("branches = %+v, want the static success branch", login.Branches)
	}
}

func TestEnrichFillsDescFromCaptureWithoutDuplicating(t *testing.T) {
	model := Model{
		SuiteVersion: ModelVersion,
		Scenarios: []Scenario{{
			Name:  "Login",
			Steps: []Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		}},
		Keywords: []Keyword{{
			Service:  "auth",
			Endpoint: "login",
			Asserts:  []Assert{{Kind: "status", Expected: float64(200)}},
		}},
	}
	records := []events.Record{
		event(t, events.EventAssertion, map[string]any{
			"service": "auth", "endpoint": "login", "condition": "success",
			"kind": "status", "expected": float64(200), "desc": "status is 200",
		}),
	}

	login := findKeyword(t, Enrich(model, records), "auth", "login")
	if len(login.Asserts) != 1 {
		t.Fatalf("asserts = %+v, want one deduped assert", login.Asserts)
	}
	if login.Asserts[0].Desc != "status is 200" {
		t.Errorf("desc = %q, want the captured intent", login.Asserts[0].Desc)
	}
}

func TestRedactedJSONMasksNestedSecrets(t *testing.T) {
	model := Model{
		SuiteVersion: ModelVersion,
		Keywords: []Keyword{{
			Service:  "auth",
			Endpoint: "login",
			Asserts: []Assert{{
				Kind:     "field",
				Path:     "body",
				Expected: map[string]any{"token": "abc123"},
			}},
		}},
	}

	raw, err := model.RedactedJSON()
	if err != nil {
		t.Fatalf("RedactedJSON: %v", err)
	}
	got := string(raw)
	if strings.Contains(got, "abc123") {
		t.Fatalf("secret leaked into model: %s", got)
	}
	if !strings.Contains(got, "***") {
		t.Fatalf("expected a mask in model: %s", got)
	}
}
