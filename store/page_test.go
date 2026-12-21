package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func seedPageRuns(t *testing.T, fs *FS, n int) []Run {
	t.Helper()
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	projects := []string{"core", "", "web"}
	refs := []string{"main", "dev"}
	statuses := []string{"passed", "failed", "error"}
	runs := make([]Run, 0, n)
	for i := 0; i < n; i++ {
		run := Run{
			ID:        fmt.Sprintf("run-%02d", i),
			Project:   projects[i%len(projects)],
			Ref:       refs[i%len(refs)],
			Status:    statuses[i%len(statuses)],
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}
		if i%4 == 0 {
			run.Labels = map[string][]string{"stage": {"sit"}}
		}
		if err := fs.Put(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		runs = append(runs, run)
	}
	return runs
}

func expectedCounts(runs []Run) map[string]map[string]int {
	counts := map[string]map[string]int{}
	for _, run := range runs {
		project := run.Project
		if project == "" {
			project = "default"
		}
		if counts[project] == nil {
			counts[project] = map[string]int{}
		}
		counts[project][run.Status]++
	}
	return counts
}

func TestFSListPageMatchesFilteredList(t *testing.T) {
	ctx := context.Background()
	fs, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seedPageRuns(t, fs, 12)

	all, err := fs.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cases := []Page{
		{},
		{Limit: 3},
		{Limit: 3, Offset: 3},
		{Limit: 3, Offset: 100},
		{Project: "core"},
		{Statuses: []string{"failed", "error"}},
		{Project: "core", Ref: "main", Limit: 2, Offset: 1},
		{Labels: []LabelFilter{{Namespace: "stage", Value: "sit"}}},
		{Labels: []LabelFilter{{Namespace: "stage", Value: "absent"}}},
	}
	for i, page := range cases {
		got, total, err := fs.ListPage(ctx, page)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		want, wantTotal := page.Slice(page.Filter(all))
		if total != wantTotal {
			t.Errorf("case %d: total = %d, want %d", i, total, wantTotal)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("case %d: got %v, want %v", i, got, want)
		}
		if got == nil {
			t.Errorf("case %d: empty page must be a non-nil slice (JSON [])", i)
		}
	}
}

func TestFSCountsAndCacheInvalidation(t *testing.T) {
	ctx := context.Background()
	fs, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seedPageRuns(t, fs, 7)

	counts, err := fs.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := fs.List(ctx)
	if want := expectedCounts(all); !reflect.DeepEqual(counts, want) {
		t.Fatalf("Counts = %v, want %v", counts, want)
	}

	// The cache must not leak through List: a caller mutating its slice cannot
	// change the next listing.
	all[0].Status = "mutated"
	again, _ := fs.List(ctx)
	if again[0].Status == "mutated" {
		t.Error("List exposed the cached slice")
	}

	before := counts["core"]["passed"]
	newRun := Run{ID: "run-new", Project: "core", Status: "passed", CreatedAt: time.Now().UTC()}
	if err := fs.Put(ctx, newRun); err != nil {
		t.Fatal(err)
	}
	counts, _ = fs.Counts(ctx)
	if got, want := counts["core"]["passed"], before+1; got != want {
		t.Errorf("post-Put counts[core][passed] = %d, want %d", got, want)
	}

	if err := fs.Remove(ctx, "run-new"); err != nil {
		t.Fatal(err)
	}
	if runs, _ := fs.List(ctx); len(runs) != 7 {
		t.Errorf("post-Remove runs = %d, want 7", len(runs))
	}

	if _, err := fs.Retain(ctx, Policy{MaxRuns: 1}); err != nil {
		t.Fatal(err)
	}
	counts, _ = fs.Counts(ctx)
	total := 0
	for _, statuses := range counts {
		for _, count := range statuses {
			total += count
		}
	}
	if total != 1 {
		t.Errorf("post-Retain total = %d, want 1 (%v)", total, counts)
	}
}
