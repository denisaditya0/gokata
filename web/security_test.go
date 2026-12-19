package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type signalRecorder struct {
	*httptest.ResponseRecorder
	wrote chan struct{}
	once  sync.Once
}

func newSignalRecorder() *signalRecorder {
	return &signalRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
}

func (w *signalRecorder) markWrote() {
	w.once.Do(func() { close(w.wrote) })
}

func (w *signalRecorder) WriteHeader(code int) {
	w.markWrote()
	w.ResponseRecorder.WriteHeader(code)
}

func (w *signalRecorder) Write(data []byte) (int, error) {
	w.markWrote()
	return w.ResponseRecorder.Write(data)
}

func TestSecurityHeadersOnAllResponses(t *testing.T) {
	_, api := newTestApp(t)
	app := New(api.URL)
	cases := []struct{ path, auth string }{
		{"/", ""},
		{"/runs", ""},
		{"/runs/run-1/report?format=html", ""},
		{"/runs/run-1/events", ""},
		{"/static/app.css", ""},
		{"/does-not-exist", ""},
		{"/runs", "Basic dXNlcjpwYXNz"},
	}
	for _, tc := range cases {
		rec := getPage(t, app, tc.path, tc.auth)
		want := map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "no-referrer",
		}
		for header, value := range want {
			if got := rec.Header().Get(header); got != value {
				t.Errorf("GET %s %s = %q, want %q", tc.path, header, got, value)
			}
		}
	}
}

func TestEventsCapAndRelease(t *testing.T) {
	fake, api := newTestApp(t)
	fake.eventHold = true
	app := newApp(api.URL)
	app.sse.limit = 1

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	writer := newSignalRecorder()
	firstDone := make(chan struct{}, 1)
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/runs/run-1/events", nil).WithContext(ctx)
		app.ServeHTTP(writer, req)
		firstDone <- struct{}{}
	}()
	select {
	case <-writer.wrote:
	case <-time.After(2 * time.Second):
		t.Fatal("first event stream did not start")
	}
	second := getPage(t, app, "/runs/run-1/events", "")
	if second.Code != http.StatusServiceUnavailable {
		t.Fatalf("second stream = %d %s", second.Code, second.Body.String())
	}
	if second.Header().Get("Retry-After") == "" {
		t.Error("503 stream is missing Retry-After")
	}

	cancel()
	select {
	case <-firstDone:
		if writer.Code != http.StatusOK {
			t.Errorf("first stream = %d", writer.Code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first event stream did not stop after cancel")
	}
	if got := len(app.sse.slots); got != 0 {
		t.Errorf("active SSE slots = %d, want 0", got)
	}
}

func TestEventsIdleTimeoutClosesProxy(t *testing.T) {
	fake, api := newTestApp(t)
	fake.eventHold = true
	app := newApp(api.URL)
	app.sse.idle = 60 * time.Millisecond
	start := time.Now()
	rec := getPage(t, app, "/runs/run-1/events", "")
	elapsed := time.Since(start)
	if rec.Code != http.StatusOK {
		t.Fatalf("idle stream = %d %s", rec.Code, rec.Body.String())
	}
	if elapsed > 2*time.Second {
		t.Errorf("idle stream took %s, want under 2s", elapsed)
	}
	if got := len(app.sse.slots); got != 0 {
		t.Errorf("active SSE slots = %d, want 0", got)
	}
}

func TestUnauthorizedResponseHasSecurityHeaders(t *testing.T) {
	fake, api := newTestApp(t)
	fake.unauthorized = true
	rec := getPage(t, New(api.URL), "/runs", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized = %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("auth failure headers = %v", rec.Header())
	}
}
