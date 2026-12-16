package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func seedBenchRuns(b *testing.B, s Store) string {
	b.Helper()
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var first string
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("run-%04d", i)
		if first == "" {
			first = id
		}
		run := Run{ID: id, Status: "passed", CreatedAt: base.Add(time.Duration(i) * time.Minute),
			Labels: map[string][]string{"stage": {"sit"}}}
		if err := s.Put(ctx, run); err != nil {
			b.Fatal(err)
		}
		if err := s.PutArtifact(ctx, id, "ginkgo.json", []byte(`{"suiteDescription":"suite","suiteSucceeded":true}`)); err != nil {
			b.Fatal(err)
		}
	}
	return first
}

func benchNewFS(b *testing.B) Store {
	s, err := NewFS(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkFSList1000(b *testing.B) {
	s := benchNewFS(b)
	seedBenchRuns(b, s)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.List(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFSGetArtifact1000(b *testing.B) {
	s := benchNewFS(b)
	id := seedBenchRuns(b, s)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.GetArtifact(ctx, id, "ginkgo.json"); err != nil {
			b.Fatal(err)
		}
	}
}
