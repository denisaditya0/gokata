// Package webui renders gokata's REST API as server-rendered pages. It holds
// no store and reads every view over HTTP.
package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/trend"
	"github.com/denisaditya0/gokata/workspace"
)

// Client is a thin REST client. All methods bound response sizes and accept a
// context so page requests cannot hang indefinitely.
type Client struct {
	base   string
	http   *http.Client
	stream *http.Client
}

func NewClient(base string) *Client {
	redirect := func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{
		base: strings.TrimRight(base, "/"),
		http: &http.Client{
			Timeout: 30 * time.Second,
			// Never forward Authorization to a redirect target.
			CheckRedirect: redirect,
		},
		// SSE stays open until the run is terminal; context cancellation bounds it.
		stream: &http.Client{CheckRedirect: redirect},
	}
}

func readBounded(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("api: response exceeds %d bytes", limit)
	}
	return data, nil
}

type authKey struct{}

// WithAuth attaches the browser's Authorization header to a page request. The
// value lives only for the lifetime of that request and is never cached.
func WithAuth(ctx context.Context, header string) context.Context {
	return context.WithValue(ctx, authKey{}, header)
}

type apiError struct {
	Status          int
	Body            string
	WWWAuthenticate string
}

func (e *apiError) Error() string { return fmt.Sprintf("api %d: %s", e.Status, e.Body) }

type apiResponse struct {
	body        []byte
	contentType string
	total       int
}

func (c *Client) getRaw(ctx context.Context, path string) (apiResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return apiResponse{}, err
	}
	if auth, ok := ctx.Value(authKey{}).(string); ok && auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return apiResponse{}, err
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, 16<<20)
	if err != nil {
		return apiResponse{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return apiResponse{}, &apiError{
			Status: resp.StatusCode, Body: strings.TrimSpace(string(body)),
			WWWAuthenticate: resp.Header.Get("WWW-Authenticate"),
		}
	}
	total, _ := strconv.Atoi(resp.Header.Get("X-Total-Count"))
	return apiResponse{body: body, contentType: resp.Header.Get("Content-Type"), total: total}, nil
}

func (c *Client) getJSON(ctx context.Context, path string, out any) (apiResponse, error) {
	response, err := c.getRaw(ctx, path)
	if err != nil {
		return response, err
	}
	if err := json.Unmarshal(response.body, out); err != nil {
		return response, fmt.Errorf("api: invalid JSON: %w", err)
	}
	return response, nil
}

// SourceStatus is the dev rebuild state. A 404 means dev mode is off.
type SourceStatus struct {
	Head  string `json:"head"`
	Key   string `json:"key"`
	Dirty bool   `json:"dirty"`
}

func (c *Client) SourceStatus(ctx context.Context) (SourceStatus, error) {
	var status SourceStatus
	_, err := c.getJSON(ctx, "/v1/source/status", &status)
	return status, err
}

func (c *Client) Rebuild(ctx context.Context) (int, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/source/rebuild", nil)
	if err != nil {
		return 0, "", "", err
	}
	if auth, ok := ctx.Value(authKey{}).(string); ok && auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, 1<<20)
	return resp.StatusCode, strings.TrimSpace(string(body)), resp.Header.Get("WWW-Authenticate"), err
}

func (c *Client) Journey(ctx context.Context, project string) (graph.Journey, error) {
	var journey graph.Journey
	_, err := c.getJSON(ctx, withProject("/v1/suite/journey", project), &journey)
	return journey, err
}

func (c *Client) Coverage(ctx context.Context, project string) (graph.Coverage, error) {
	var coverage graph.Coverage
	_, err := c.getJSON(ctx, withProject("/v1/suite/coverage", project), &coverage)
	return coverage, err
}

// Refs lists a project's branches and tags for the console's ref filter.
func (c *Client) Refs(ctx context.Context, project string) (workspace.Refs, error) {
	var refs workspace.Refs
	path := "/v1/projects/" + url.PathEscape(project) + "/refs"
	_, err := c.getJSON(ctx, path, &refs)
	return refs, err
}

func withProject(path, project string) string {
	if project == "" {
		return path
	}
	return path + "?project=" + url.QueryEscape(project)
}

// Runs returns a page of runs and the total count from X-Total-Count.
func (c *Client) Runs(ctx context.Context, query string) ([]store.Run, int, error) {
	path := "/v1/runs"
	if query != "" {
		path += "?" + query
	}
	var runs []store.Run
	response, err := c.getJSON(ctx, path, &runs)
	if err != nil {
		return nil, 0, err
	}
	total := response.total
	if total < len(runs) {
		total = len(runs)
	}
	return runs, total, nil
}

func (c *Client) Run(ctx context.Context, id string) (store.Run, error) {
	var run store.Run
	_, err := c.getJSON(ctx, "/v1/runs/"+url.PathEscape(id), &run)
	return run, err
}

func (c *Client) History(ctx context.Context, id string) ([]events.Record, error) {
	var payload struct {
		Events []events.Record `json:"events"`
	}
	_, err := c.getJSON(ctx, "/v1/runs/"+url.PathEscape(id)+"/history", &payload)
	return payload.Events, err
}

// OpenEvents opens the API's SSE stream for one run. The caller closes the body.
func (c *Client) OpenEvents(ctx context.Context, id string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/runs/"+url.PathEscape(id)+"/events", nil)
	if err != nil {
		return nil, err
	}
	if auth, ok := ctx.Value(authKey{}).(string); ok && auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.stream.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, _ := readBounded(resp.Body, 1<<20)
		return nil, &apiError{
			Status: resp.StatusCode, Body: strings.TrimSpace(string(body)),
			WWWAuthenticate: resp.Header.Get("WWW-Authenticate"),
		}
	}
	return resp, nil
}

// Report returns the rendered report body and content type unchanged.
func (c *Client) Report(ctx context.Context, id, format string) ([]byte, string, error) {
	path := "/v1/runs/" + url.PathEscape(id) + "/report?format=" + url.QueryEscape(format)
	response, err := c.getRaw(ctx, path)
	return response.body, response.contentType, err
}

func (c *Client) Trend(ctx context.Context, query string) ([]trend.Bucket, error) {
	path := "/v1/runs/trend"
	if query != "" {
		path += "?" + query
	}
	var payload struct {
		Buckets []trend.Bucket `json:"buckets"`
	}
	_, err := c.getJSON(ctx, path, &payload)
	return payload.Buckets, err
}

func (c *Client) Flakes(ctx context.Context, query string) ([]trend.Flake, error) {
	path := "/v1/runs/flakes"
	if query != "" {
		path += "?" + query
	}
	var payload struct {
		Flakes []trend.Flake `json:"flakes"`
	}
	_, err := c.getJSON(ctx, path, &payload)
	return payload.Flakes, err
}

func (c *Client) Scenarios(ctx context.Context, project string) ([]suite.Scenario, error) {
	var scenarios []suite.Scenario
	_, err := c.getJSON(ctx, withProject("/v1/scenarios", project), &scenarios)
	return scenarios, err
}

// Projects lists the API's configured project names.
func (c *Client) Projects(ctx context.Context) ([]string, error) {
	var names []string
	_, err := c.getJSON(ctx, "/v1/projects", &names)
	return names, err
}

func (c *Client) WriteScenario(ctx context.Context, file, yamlText string) (int, string, string, error) {
	payload, err := json.Marshal(map[string]string{"file": file, "yaml": yamlText})
	if err != nil {
		return 0, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/scenarios", strings.NewReader(string(payload)))
	if err != nil {
		return 0, "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if auth, ok := ctx.Value(authKey{}).(string); ok && auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, 1<<20)
	return resp.StatusCode, strings.TrimSpace(string(body)), resp.Header.Get("WWW-Authenticate"), err
}
