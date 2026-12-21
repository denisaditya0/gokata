package request

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
)

// File is one multipart upload part. Field is the form field name, Name is the
// file name sent to the server. ContentType defaults to application/octet-stream.
type File struct {
	Field       string
	Name        string
	ContentType string
	Data        []byte
}

type bodyKind int

const (
	bodyNone bodyKind = iota
	bodyJSON
	bodyForm
	bodyMultipart
	bodyRaw
)

// Request configures one HTTP request. Chain calls configure it; Build
// produces a *http.Request. A relative target stays relative so the client
// can resolve it against its base URL.
type Request struct {
	method  string
	target  string
	header  http.Header
	query   url.Values
	cookies []*http.Cookie
	basic   *[2]string
	bearer  string
	kind    bodyKind
	json    interface{}
	form    url.Values
	fields  map[string]string
	files   []File
	rawType string
	rawBody []byte
}

// New starts a request for method and target (a path or absolute URL).
func New(method, target string) *Request {
	return &Request{
		method: method,
		target: target,
		header: http.Header{},
		query:  url.Values{},
	}
}

// Header sets a header, replacing earlier values for key.
func (r *Request) Header(key, value string) *Request {
	r.header.Set(key, value)
	return r
}

// Query adds a query parameter, keeping any query already in the target.
func (r *Request) Query(key, value string) *Request {
	r.query.Add(key, value)
	return r
}

// Cookie adds a request cookie.
func (r *Request) Cookie(name, value string) *Request {
	r.cookies = append(r.cookies, &http.Cookie{Name: name, Value: value})
	return r
}

// BasicAuth sets HTTP basic credentials.
func (r *Request) BasicAuth(user, password string) *Request {
	r.basic = &[2]string{user, password}
	return r
}

// Bearer sets an Authorization header when token is not empty.
func (r *Request) Bearer(token string) *Request {
	r.bearer = token
	return r
}

// JSON encodes v as the JSON body and sets Content-Type unless a Header call
// already supplied one.
func (r *Request) JSON(v interface{}) *Request {
	r.kind = bodyJSON
	r.json = v
	return r
}

// Form sets a url-encoded body.
func (r *Request) Form(values url.Values) *Request {
	r.kind = bodyForm
	r.form = values
	return r
}

// Multipart sets a multipart body with text fields and optional file parts.
func (r *Request) Multipart(fields map[string]string, files ...File) *Request {
	r.kind = bodyMultipart
	r.fields = fields
	r.files = files
	return r
}

// Raw sets an unencoded body with the given content type.
func (r *Request) Raw(contentType string, body []byte) *Request {
	r.kind = bodyRaw
	r.rawType = contentType
	r.rawBody = body
	return r
}

// Build creates the HTTP request, returning every error instead of discarding
// it. The last body kind set wins; an explicit Content-Type header overrides
// the body's default.
func (r *Request) Build() (*http.Request, error) {
	if r.method == "" {
		return nil, fmt.Errorf("request: method is required")
	}
	if r.target == "" {
		return nil, fmt.Errorf("request: url is required")
	}
	u, err := url.Parse(r.target)
	if err != nil {
		return nil, fmt.Errorf("request: parse url %q: %w", r.target, err)
	}
	if len(r.query) > 0 {
		q := u.Query()
		for key, values := range r.query {
			for _, value := range values {
				q.Add(key, value)
			}
		}
		u.RawQuery = q.Encode()
	}
	body, contentType, err := r.body()
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(r.method, u.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}
	for key, values := range r.header {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if contentType != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, cookie := range r.cookies {
		req.AddCookie(cookie)
	}
	if r.basic != nil {
		req.SetBasicAuth(r.basic[0], r.basic[1])
	}
	if r.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
	}
	return req, nil
}

func (r *Request) body() ([]byte, string, error) {
	switch r.kind {
	case bodyJSON:
		data, err := json.Marshal(r.json)
		if err != nil {
			return nil, "", fmt.Errorf("request: encode JSON body: %w", err)
		}
		return data, "application/json", nil
	case bodyForm:
		return []byte(r.form.Encode()), "application/x-www-form-urlencoded", nil
	case bodyMultipart:
		return r.multipartBody()
	case bodyRaw:
		if !validHeaderValue(r.rawType) {
			return nil, "", fmt.Errorf("request: content type must not contain CR or LF")
		}
		return r.rawBody, r.rawType, nil
	default:
		return nil, "", nil
	}
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func validHeaderValue(s string) bool { return !strings.ContainsAny(s, "\r\n") }

func (r *Request) multipartBody() ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fieldNames := make([]string, 0, len(r.fields))
	for name := range r.fields {
		fieldNames = append(fieldNames, name)
	}
	sort.Strings(fieldNames)
	for _, name := range fieldNames {
		if err := w.WriteField(name, r.fields[name]); err != nil {
			return nil, "", fmt.Errorf("request: multipart field %q: %w", name, err)
		}
	}
	files := append([]File(nil), r.files...)
	sort.SliceStable(files, func(i, j int) bool {
		if files[i].Field != files[j].Field {
			return files[i].Field < files[j].Field
		}
		return files[i].Name < files[j].Name
	})
	for _, file := range files {
		if file.Field == "" {
			return nil, "", fmt.Errorf("request: multipart file %q has no field name", file.Name)
		}
		// Values land in a header; CR/LF would inject headers or parts.
		if !validHeaderValue(file.Field) || !validHeaderValue(file.Name) || !validHeaderValue(file.ContentType) {
			return nil, "", fmt.Errorf("request: multipart file %q: field, name and content type must not contain CR or LF", file.Name)
		}
		part, err := w.CreatePart(multipartHeader(file))
		if err != nil {
			return nil, "", fmt.Errorf("request: multipart file %q: %w", file.Name, err)
		}
		if _, err := part.Write(file.Data); err != nil {
			return nil, "", fmt.Errorf("request: multipart file %q: %w", file.Name, err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", fmt.Errorf("request: multipart body: %w", err)
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func multipartHeader(file File) textproto.MIMEHeader {
	contentType := file.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(
		`form-data; name="%s"; filename="%s"`,
		quoteEscaper.Replace(file.Field), quoteEscaper.Replace(file.Name),
	))
	header.Set("Content-Type", contentType)
	return header
}
