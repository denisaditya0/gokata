package trend

import (
	"sort"
	"time"
)

// Spec is one scenario outcome in a run. The caller maps report.Spec to it.
type Spec struct {
	Name  string
	State string
}

// Point is one finished run with its per-scenario outcomes.
type Point struct {
	RunID     string
	Status    string
	StartedAt time.Time
	Specs     []Spec
}

// Bucket aggregates outcomes over one time bucket.
type Bucket struct {
	From         time.Time `json:"from"`
	To           time.Time `json:"to"`
	Runs         int       `json:"runs"`
	RunPassed    int       `json:"runPassed"`
	RunFailed    int       `json:"runFailed"`
	RunOther     int       `json:"runOther"`
	RunPassRate  float64   `json:"runPassRate"`
	SpecPassed   int       `json:"specPassed"`
	SpecFailed   int       `json:"specFailed"`
	SpecSkipped  int       `json:"specSkipped"`
	SpecPassRate float64   `json:"specPassRate"`
}

// Trend buckets points oldest-first into up to count equal-width time buckets.
// Empty buckets are dropped; equal timestamps produce a single bucket.
func Trend(points []Point, count int) []Bucket {
	if len(points) == 0 {
		return []Bucket{}
	}
	if count < 1 {
		count = 1
	}
	first, last := points[0].StartedAt, points[0].StartedAt
	for _, point := range points {
		if point.StartedAt.Before(first) {
			first = point.StartedAt
		}
		if point.StartedAt.After(last) {
			last = point.StartedAt
		}
	}
	width := last.Sub(first) / time.Duration(count)
	if width <= 0 {
		width = 1
	}
	buckets := make([]Bucket, count)
	for i := range buckets {
		buckets[i].From = first.Add(time.Duration(i) * width)
		buckets[i].To = first.Add(time.Duration(i+1) * width)
	}
	if count > 1 {
		buckets[count-1].To = last
	}
	for _, point := range points {
		index := int(point.StartedAt.Sub(first) / width)
		if index < 0 {
			index = 0
		}
		if index >= count {
			index = count - 1
		}
		bucket := &buckets[index]
		bucket.Runs++
		switch {
		case runPassed(point.Status):
			bucket.RunPassed++
		case runFailed(point.Status):
			bucket.RunFailed++
		default:
			bucket.RunOther++
		}
		for _, spec := range point.Specs {
			switch {
			case specPassed(spec.State):
				bucket.SpecPassed++
			case specFailed(spec.State):
				bucket.SpecFailed++
			case specSkipped(spec.State):
				bucket.SpecSkipped++
			}
		}
	}
	result := make([]Bucket, 0, count)
	for _, bucket := range buckets {
		if bucket.Runs == 0 {
			continue
		}
		decided := bucket.RunPassed + bucket.RunFailed
		if decided > 0 {
			bucket.RunPassRate = float64(bucket.RunPassed) / float64(decided)
		}
		decided = bucket.SpecPassed + bucket.SpecFailed
		if decided > 0 {
			bucket.SpecPassRate = float64(bucket.SpecPassed) / float64(decided)
		}
		result = append(result, bucket)
	}
	return result
}

// Flake is a scenario seen with both pass and fail outcomes in the window.
type Flake struct {
	Name    string    `json:"name"`
	Runs    int       `json:"runs"`
	Passed  int       `json:"passed"`
	Failed  int       `json:"failed"`
	States  []string  `json:"states"`
	FirstAt time.Time `json:"firstAt"`
	LastAt  time.Time `json:"lastAt"`
}

type tally struct {
	passed int
	failed int
	states map[string]bool
	first  time.Time
	last   time.Time
}

// Flakes returns scenarios that appear with a pass/fail outcome in at least
// minRuns runs and show both outcomes. Skips do not count toward the threshold.
func Flakes(points []Point, minRuns int) []Flake {
	if minRuns < 2 {
		return nil
	}
	tallies := map[string]*tally{}
	for _, point := range points {
		seen := map[string]bool{}
		for _, spec := range point.Specs {
			if seen[spec.Name] {
				continue // duplicate within a run: first occurrence wins
			}
			seen[spec.Name] = true
			passed, failed := specPassed(spec.State), specFailed(spec.State)
			if !passed && !failed {
				continue
			}
			item := tallies[spec.Name]
			if item == nil {
				item = &tally{states: map[string]bool{}}
				tallies[spec.Name] = item
			}
			if passed {
				item.passed++
			} else {
				item.failed++
			}
			item.states[spec.State] = true
			if item.first.IsZero() || point.StartedAt.Before(item.first) {
				item.first = point.StartedAt
			}
			if point.StartedAt.After(item.last) {
				item.last = point.StartedAt
			}
		}
	}
	result := []Flake{}
	for name, item := range tallies {
		if item.passed+item.failed < minRuns || item.passed == 0 || item.failed == 0 {
			continue
		}
		states := make([]string, 0, len(item.states))
		for state := range item.states {
			states = append(states, state)
		}
		sort.Strings(states)
		result = append(result, Flake{
			Name: name, Runs: item.passed + item.failed,
			Passed: item.passed, Failed: item.failed,
			States: states, FirstAt: item.first, LastAt: item.last,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func runPassed(status string) bool { return status == "passed" }

func runFailed(status string) bool { return status == "failed" }

func specPassed(state string) bool { return state == "passed" }

func specFailed(state string) bool {
	switch state {
	case "failed", "panicked", "timedout", "aborted", "interrupted", "error":
		return true
	}
	return false
}

func specSkipped(state string) bool {
	switch state {
	case "skipped", "pending", "ignored":
		return true
	}
	return false
}
