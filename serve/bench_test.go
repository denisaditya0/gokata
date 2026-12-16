package serve

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/store/sqlite"
	"github.com/denisaditya0/gokata/suite"
)

const benchGinkgo = `{"suiteDescription":"suite","suiteSucceeded":true,"specReports":[{"leafNodeText":"Login","state":"passed"},{"leafNodeText":"Get product","state":"failed"}]}`

func benchFSStore(b *testing.B) store.Store {
	st, err := store.NewFS(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	return st
}

func benchSQLiteStore(b *testing.B) store.Store {
	st, err := sqlite.NewSQLite(filepath.Join(b.TempDir(), "runs.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { st.Close() })
	return st
}

func benchServeHandler(b *testing.B, st store.Store) http.Handler {
	ctx := context.Background()
	base := time.Now().UTC().Add(-30 * 24 * time.Hour)
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("run-%04d", i)
		status := "passed"
		if i%3 == 0 {
			status = "failed"
		}
		run := store.Run{ID: id, Status: status, CreatedAt: base.Add(time.Duration(i) * time.Minute),
			Labels: map[string][]string{"stage": {"sit"}}}
		if err := st.Put(ctx, run); err != nil {
			b.Fatal(err)
		}
		if err := st.PutArtifact(ctx, id, "ginkgo.json", []byte(benchGinkgo)); err != nil {
			b.Fatal(err)
		}
	}
	handler := New(st, suite.Model{SuiteVersion: suite.ModelVersion}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/runs", nil))
	if rec.Code != http.StatusOK {
		b.Fatalf("setup request = %d", rec.Code)
	}
	return handler
}

func benchServe(b *testing.B, factory func(*testing.B) store.Store, path string) {
	handler := benchServeHandler(b, factory(b))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			b.Fatalf("%s = %d", path, rec.Code)
		}
	}
}

func BenchmarkServeRunsList1000FS(b *testing.B) {
	benchServe(b, benchFSStore, "/v1/runs")
}
func BenchmarkServeRunsList1000SQLite(b *testing.B) {
	benchServe(b, benchSQLiteStore, "/v1/runs")
}
func BenchmarkServeTrend1000FS(b *testing.B) {
	benchServe(b, benchFSStore, "/v1/runs/trend?window=1000&buckets=10")
}
func BenchmarkServeTrend1000SQLite(b *testing.B) {
	benchServe(b, benchSQLiteStore, "/v1/runs/trend?window=1000&buckets=10")
}
func BenchmarkServeFlakes1000FS(b *testing.B) {
	benchServe(b, benchFSStore, "/v1/runs/flakes?window=1000&minRuns=3")
}
func BenchmarkServeFlakes1000SQLite(b *testing.B) {
	benchServe(b, benchSQLiteStore, "/v1/runs/flakes?window=1000&minRuns=3")
}
