package httpx

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/state"
)

func BenchmarkRequestBuildJSON(b *testing.B) {
	payload := map[string]any{"username": "emily", "password": "secret", "tags": []string{"a", "b"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, err := request.New("POST", "/auth/login").Header("X-Trace", "t").JSON(payload).Build()
		if err != nil {
			b.Fatal(err)
		}
		_ = req
	}
}

func BenchmarkResponseDecodeQuery(b *testing.B) {
	raw := []byte(`{"id":7,"title":"Item","items":[1,2,3],"data":{"total":3}}`)
	header := http.Header{"Content-Type": {"application/json"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := response.New(http.StatusOK, header, raw, 5*time.Millisecond, false)
		total, err := resp.QueryInt("data.total")
		if err != nil || total != 3 {
			b.Fatalf("QueryInt = %d, %v", total, err)
		}
	}
}

func BenchmarkClientDryRun(b *testing.B) {
	previous := state.Console()
	state.SetConsole(io.Discard)
	b.Cleanup(func() { state.SetConsole(previous) })
	client := &Client{BaseURL: "http://example.test", Log: false}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, err := http.NewRequest("GET", "/items?token=secret", nil)
		if err != nil {
			b.Fatal(err)
		}
		if resp := client.do(req, true); resp.Error != nil {
			b.Fatal(resp.Error)
		}
	}
}

func BenchmarkRedactJSON(b *testing.B) {
	raw := []byte(`{"user":"emily","password":"secret","note":"https://user:secret@example.test/x?token=abc"}`)
	redactor := events.NewRedactor()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = redactJSON(redactor, nil, raw)
	}
}
