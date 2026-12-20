package state

import "testing"

func fakeEnv(pairs map[string]string) func(string) string {
	return func(key string) string { return pairs[key] }
}

func TestResolveMode(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want Mode
	}{
		{"scan", map[string]string{"GOKATA_MODE": "scan"}, Scan},
		{"dry", map[string]string{"GOKATA_MODE": "dry"}, Dry},
		{"validate", map[string]string{"GOKATA_MODE": "validate"}, Validate},
		{"real", map[string]string{"GOKATA_MODE": "real"}, Real},
		{"removed list flag ignored", map[string]string{"LIST_MODE": "true"}, Real},
		{"removed dry flag ignored", map[string]string{"DRY_RUN": "true"}, Real},
		{"default", map[string]string{}, Real},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveMode(fakeEnv(c.env)); got != c.want {
				t.Fatalf("resolveMode(%v) = %q, want %q", c.env, got, c.want)
			}
		})
	}
}

func TestResolveModeRejectsUnknown(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("unknown GOKATA_MODE did not panic")
		}
	}()
	resolveMode(fakeEnv(map[string]string{"GOKATA_MODE": "scna"}))
}

func TestResolveEmits(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want []Emit
	}{
		{"list", map[string]string{"GOKATA_EMIT": "graph, mindmap ,events"}, []Emit{EmitGraph, EmitMindmap, EmitEvents}},
		{"dataflow and coverage", map[string]string{"GOKATA_EMIT": "dataflow,coverage"}, []Emit{EmitDataflow, EmitCoverage}},
		{"dashboard", map[string]string{"GOKATA_EMIT": "dashboard"}, []Emit{EmitDashboard}},
		{"report with format", map[string]string{"GOKATA_EMIT": "report:junit"}, []Emit{EmitReport}},
		{"removed graph flag ignored", map[string]string{"GRAPH_MODE": "true"}, nil},
		{"removed events flag ignored", map[string]string{"EVENTS_FILE": "events.jsonl"}, nil},
		{"events file", map[string]string{"GOKATA_EVENTS_FILE": "events.jsonl"}, []Emit{EmitEvents}},
		{"none", map[string]string{}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := resolveEmits(fakeEnv(c.env))
			if len(got) != len(c.want) {
				t.Fatalf("resolveEmits(%v) = %v, want %v", c.env, got, c.want)
			}
			for _, e := range c.want {
				if !got[e] {
					t.Fatalf("resolveEmits(%v) missing %q", c.env, e)
				}
			}
		})
	}
}

func TestResolveEmitsRejectsUnknown(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("unknown emit did not panic")
		}
	}()
	resolveEmits(fakeEnv(map[string]string{"GOKATA_EMIT": "graphs"}))
}
