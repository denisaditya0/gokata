package serve

import (
	"bytes"
	"encoding/json"
	"sort"
	"sync"
	"time"
)

// runTimings records how long each run phase took and the facts behind it, so
// "why did this take so long" is answerable after the run instead of from logs.
type runTimings struct {
	mu     sync.Mutex
	start  time.Time
	last   time.Time
	phases map[string]int64
	facts  map[string]any
}

func newRunTimings() *runTimings {
	now := time.Now()
	return &runTimings{start: now, last: now, phases: map[string]int64{}, facts: map[string]any{}}
}

// mark closes the current phase and starts the next one.
func (t *runTimings) mark(phase string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	t.phases[phase] = now.Sub(t.last).Milliseconds()
	t.last = now
}

func (t *runTimings) set(name string, value any) {
	t.mu.Lock()
	t.facts[name] = value
	t.mu.Unlock()
}

// report renders the nested timings written as timings.json. Checkout facts
// (fetch, worktree, cache hit) arrive from workspace telemetry.
func (t *runTimings) report(telemetry map[string]any) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	phases := t.phases
	collecting := phases["events"] + phases["report"] + phases["artifacts"]

	out := map[string]any{
		"validating": phases["validating"],
		"provisioning": map[string]any{
			"total_ms":    phases["provisioning"],
			"fetch_ms":    factMS(telemetry, "fetch_ms"),
			"worktree_ms": factMS(telemetry, "worktree_ms"),
		},
		"building": map[string]any{
			"total_ms":  phases["building"],
			"cache_hit": telemetry["build_cache_hit"] == true,
		},
		"running": map[string]any{
			"total_ms":        phases["running"],
			"setup_ms":        factMS(t.facts, "setup_ms"),
			"execute_wall_ms": factMS(t.facts, "execute_wall_ms"),
			"execute_busy_ms": factMS(t.facts, "execute_busy_ms"),
			"teardown_ms":     factMS(t.facts, "teardown_ms"),
		},
		"collecting": map[string]any{
			"total_ms":     collecting,
			"events_ms":    phases["events"],
			"report_ms":    phases["report"],
			"artifacts_ms": phases["artifacts"],
		},
		"total_ms": time.Since(t.start).Milliseconds(),
	}
	if slowest, ok := t.facts["slowest_specs"]; ok {
		out["slowest_specs"] = slowest
	}
	return out
}

func factMS(facts map[string]any, name string) int64 {
	if value, ok := facts[name].(int64); ok {
		return value
	}
	return 0
}

type specTime struct {
	Name string `json:"name"`
	MS   int64  `json:"ms"`
}

type ginkgoReport struct {
	SpecReports []struct {
		LeafNodeText string `json:"LeafNodeText"`
		StartTime    string `json:"StartTime"`
		RunTime      int64  `json:"RunTime"`
	} `json:"SpecReports"`
}

// executionStages splits the suite process wall time into setup, execute and
// teardown using the report's spec start times. Report parsing is passive: no
// suite has to emit timing.
func executionStages(raw []byte, processStart, processEnd time.Time) (setup, busy, wall, teardown int64, slowest []specTime) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, 0, 0, 0, nil
	}
	var reports []ginkgoReport
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &reports); err != nil {
			return 0, 0, 0, 0, nil
		}
	} else {
		var single ginkgoReport
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return 0, 0, 0, 0, nil
		}
		reports = []ginkgoReport{single}
	}

	var first, last time.Time
	all := []specTime{}
	for _, report := range reports {
		for _, spec := range report.SpecReports {
			busy += spec.RunTime / int64(time.Millisecond)
			all = append(all, specTime{Name: spec.LeafNodeText, MS: spec.RunTime / int64(time.Millisecond)})
			started, err := time.Parse(time.RFC3339Nano, spec.StartTime)
			if err != nil {
				continue
			}
			ended := started.Add(time.Duration(spec.RunTime))
			if first.IsZero() || started.Before(first) {
				first = started
			}
			if last.IsZero() || ended.After(last) {
				last = ended
			}
		}
	}
	if first.IsZero() {
		return 0, busy, 0, 0, topSlowest(all)
	}
	wall = last.Sub(first).Milliseconds()
	if gap := first.Sub(processStart).Milliseconds(); gap > 0 {
		setup = gap
	}
	if gap := processEnd.Sub(last).Milliseconds(); gap > 0 {
		teardown = gap
	}
	return setup, busy, wall, teardown, topSlowest(all)
}

func topSlowest(specs []specTime) []specTime {
	sort.SliceStable(specs, func(i, j int) bool { return specs[i].MS > specs[j].MS })
	if len(specs) > 5 {
		specs = specs[:5]
	}
	if len(specs) == 0 {
		return nil
	}
	return specs
}
