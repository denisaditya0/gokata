package request

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"
)

func TestBuildJSONBody(t *testing.T) {
	req, err := New("POST", "/auth/login").JSON(map[string]string{"user": "alice"}).Build()
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" || req.URL.String() != "/auth/login" {
		t.Fatalf("request = %s %s", req.Method, req.URL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %q", got)
	}
	raw, _ := io.ReadAll(req.Body)
	var body map[string]string
	if err := json.Unmarshal(raw, &body); err != nil || body["user"] != "alice" {
		t.Errorf("body = %q (%v)", raw, err)
	}
}

func TestExplicitContentTypeWins(t *testing.T) {
	req, err := New("POST", "/x").
		Header("Content-Type", "application/vnd.api+json").
		JSON(map[string]int{"a": 1}).
		Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Content-Type"); got != "application/vnd.api+json" {
		t.Errorf("content type = %q", got)
	}
	raw, _ := io.ReadAll(req.Body)
	if string(raw) != `{"a":1}` {
		t.Errorf("body = %q", raw)
	}
}

func TestBuildFormBody(t *testing.T) {
	req, err := New("POST", "/x").Form(url.Values{"a": {"1"}, "b": {"two"}}).Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
		t.Errorf("content type = %q", got)
	}
	raw, _ := io.ReadAll(req.Body)
	if string(raw) != "a=1&b=two" {
		t.Errorf("body = %q", raw)
	}
}

func TestBuildRawBody(t *testing.T) {
	req, err := New("PUT", "/x").Raw("text/plain", []byte("hello")).Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Content-Type"); got != "text/plain" {
		t.Errorf("content type = %q", got)
	}
	raw, _ := io.ReadAll(req.Body)
	if string(raw) != "hello" {
		t.Errorf("body = %q", raw)
	}
}

func TestBuildMultipartBody(t *testing.T) {
	req, err := New("POST", "/upload").
		Multipart(map[string]string{"title": "doc"}, File{
			Field: "file", Name: "a.txt", ContentType: "text/plain", Data: []byte("content"),
		}).Build()
	if err != nil {
		t.Fatal(err)
	}
	mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		t.Fatalf("content type = %q (%v)", req.Header.Get("Content-Type"), err)
	}
	reader := multipart.NewReader(req.Body, params["boundary"])
	first, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if first.FormName() != "title" {
		t.Errorf("field = %q", first.FormName())
	}
	value, _ := io.ReadAll(first)
	if string(value) != "doc" {
		t.Errorf("field value = %q", value)
	}
	second, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if second.FormName() != "file" || second.FileName() != "a.txt" {
		t.Errorf("file part = %q %q", second.FormName(), second.FileName())
	}
	if got := second.Header.Get("Content-Type"); got != "text/plain" {
		t.Errorf("file content type = %q", got)
	}
	data, _ := io.ReadAll(second)
	if string(data) != "content" {
		t.Errorf("file data = %q", data)
	}
}

func TestBuildRejectsHeaderInjection(t *testing.T) {
	if _, err := New("POST", "/upload").
		Multipart(map[string]string{"f": "v"}, File{Field: "f", Name: "a\r\nX-Injected: 1", Data: []byte("x")}).
		Build(); err == nil {
		t.Error("multipart file name with CRLF must fail")
	}
	if _, err := New("POST", "/upload").
		Multipart(map[string]string{"f": "v"}, File{Field: "f", Name: "a.txt", ContentType: "text/plain\r\nX-Injected: 1", Data: []byte("x")}).
		Build(); err == nil {
		t.Error("multipart content type with CRLF must fail")
	}
	if _, err := New("POST", "/upload").
		Raw("text/plain\r\nX-Injected: 1", []byte("x")).
		Build(); err == nil {
		t.Error("raw content type with CRLF must fail")
	}
}

func TestMultipartDefaultFileContentType(t *testing.T) {
	header := multipartHeader(File{Field: "f", Name: "x.bin"})
	if got := header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("content type = %q", got)
	}
	if got, want := header.Get("Content-Disposition"), `form-data; name="f"; filename="x.bin"`; got != want {
		t.Errorf("disposition = %q, want %q", got, want)
	}
}

func TestMultipartFileRequiresField(t *testing.T) {
	_, err := New("POST", "/upload").Multipart(nil, File{Name: "a.txt"}).Build()
	if err == nil || !strings.Contains(err.Error(), "field") {
		t.Fatalf("err = %v, want field error", err)
	}
}

func TestBuildHeadersQueryCookiesAuth(t *testing.T) {
	req, err := New("GET", "/products/search?page=2").
		Header("X-Trace", "t1").
		Query("q", "red shoes").
		Query("q", "boots").
		Query("page", "3").
		Cookie("sid", "abc").
		Bearer("tok").
		Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("X-Trace"); got != "t1" {
		t.Errorf("header = %q", got)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer tok" {
		t.Errorf("authorization = %q", got)
	}
	query := req.URL.Query()
	if len(query["q"]) != 2 || query.Get("q") != "red shoes" {
		t.Errorf("q = %v", query["q"])
	}
	if len(query["page"]) != 2 || query["page"][0] != "2" || query["page"][1] != "3" {
		t.Errorf("page = %v", query["page"])
	}
	if cookie := req.Header.Get("Cookie"); cookie != "sid=abc" {
		t.Errorf("cookie = %q", cookie)
	}
}

func TestBasicAuthAndEmptyBearer(t *testing.T) {
	req, err := New("GET", "/x").BasicAuth("u", "p").Bearer("").Build()
	if err != nil {
		t.Fatal(err)
	}
	user, password, ok := req.BasicAuth()
	if !ok || user != "u" || password != "p" {
		t.Errorf("basic auth = %q %q %v", user, password, ok)
	}
	if got := req.Header.Get("Authorization"); !strings.HasPrefix(got, "Basic ") {
		t.Errorf("authorization = %q", got)
	}
}

func TestBuildKeepsAbsoluteTarget(t *testing.T) {
	req, err := New("GET", "http://example.com/x").Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := req.URL.String(); got != "http://example.com/x" {
		t.Errorf("url = %q", got)
	}
}

func TestBuildErrors(t *testing.T) {
	cases := []struct {
		name string
		req  *Request
		want string
	}{
		{"missing method", New("", "/x"), "method"},
		{"missing url", New("GET", ""), "url"},
		{"bad url", New("GET", "http://[::1"), "parse url"},
		{"bad method", New("GET PUT", "/x"), "method"},
		{"bad json", New("POST", "/x").JSON(make(chan int)), "JSON body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.req.Build()
			if err == nil {
				t.Fatalf("Build() = nil error, want %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestBuildTwiceIsIndependent(t *testing.T) {
	b := New("GET", "/x").Header("X-A", "1")
	first, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	first.Header.Set("X-A", "changed")
	second, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if got := second.Header.Get("X-A"); got != "1" {
		t.Errorf("second header = %q, want 1", got)
	}
}

func TestQuoteEscaper(t *testing.T) {
	got := quoteEscaper.Replace(`a"b\c`)
	if got != `a\"b\\c` {
		t.Errorf("escaped = %q", got)
	}
}
