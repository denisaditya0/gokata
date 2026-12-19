package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func benchWebHandler(b *testing.B) http.Handler {
	b.Helper()
	api := httptest.NewServer(&fakeAPI{t: b})
	b.Cleanup(api.Close)
	handler := New(api.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		b.Fatalf("warmup page = %d %s", rec.Code, rec.Body.String())
	}
	return handler
}

func BenchmarkRenderJourneyPage(b *testing.B) {
	handler := benchWebHandler(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			b.Fatalf("journey page = %d %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkRenderRunsPage(b *testing.B) {
	handler := benchWebHandler(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/runs", nil))
		if rec.Code != http.StatusOK {
			b.Fatalf("runs page = %d %s", rec.Code, rec.Body.String())
		}
	}
}
