package secrets

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingSensitiveNameReportsOnlyTheName(t *testing.T) {
	_, err := (Files{Dir: t.TempDir()}).Lookup(context.Background(), "DB_TOKEN")
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("error = %v, want ErrMissing", err)
	}
	if !strings.Contains(err.Error(), "DB_TOKEN") || !strings.Contains(err.Error(), "E007") {
		t.Errorf("error = %q", err)
	}
}

func TestInterpolateNestedValues(t *testing.T) {
	t.Setenv("GOKATA_TEST_USER", "alice")
	t.Setenv("GOKATA_TEST_PASS", "s3cr3t")
	in := map[string]any{
		"url":   "https://${GOKATA_TEST_USER}@example.com",
		"items": []any{"${GOKATA_TEST_PASS}", []string{"${GOKATA_TEST_USER}"}},
	}

	out, err := Interpolate(context.Background(), Env{}, in)
	if err != nil {
		t.Fatal(err)
	}
	got := out.(map[string]any)
	if got["url"] != "https://alice@example.com" {
		t.Errorf("url = %v", got["url"])
	}
	items := got["items"].([]any)
	if items[0] != "s3cr3t" || items[1].([]string)[0] != "alice" {
		t.Errorf("items = %v", items)
	}
	// The input is untouched, so the same fixture can be reused per scenario.
	if in["url"] != "https://${GOKATA_TEST_USER}@example.com" {
		t.Error("Interpolate mutated the input")
	}
}

func TestMalformedPlaceholderFails(t *testing.T) {
	for _, in := range []string{"${lower}", "${API-KEY}", "${1KEY}", "${CON}"} {
		if _, err := Interpolate(context.Background(), Env{}, in); err == nil {
			t.Errorf("placeholder %q must be rejected", in)
		}
	}
}

func TestFilesTrimsOnlyOneNewline(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "PEM_KEY"), []byte("line\r\n\n"), 0644); err != nil {
		t.Fatal(err)
	}
	v, err := (Files{Dir: dir}).Lookup(context.Background(), "PEM_KEY")
	if err != nil || v != "line\r\n" {
		t.Fatalf("Lookup = %q, %v; want one trailing newline removed", v, err)
	}
}

func TestMissingVariableReportsNameNotValue(t *testing.T) {
	_, err := Interpolate(context.Background(), Env{}, "x=${GOKATA_TEST_ABSENT}")
	if !errors.Is(err, ErrMissing) {
		t.Fatalf("want ErrMissing, got %v", err)
	}
	var missing *Missing
	if !errors.As(err, &missing) || missing.Var != "GOKATA_TEST_ABSENT" {
		t.Fatalf("missing = %+v", err)
	}
	if !strings.Contains(err.Error(), "E007") || strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("error = %q", err)
	}
}

func TestFilesProvider(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "API_TOKEN"), []byte("file-value\n"), 0644); err != nil {
		t.Fatal(err)
	}
	p := Files{Dir: dir}

	v, err := p.Lookup(context.Background(), "API_TOKEN")
	if err != nil || v != "file-value" {
		t.Fatalf("Lookup = %q, %v", v, err)
	}
	if _, err := p.Lookup(context.Background(), "ABSENT"); !errors.Is(err, ErrMissing) {
		t.Errorf("absent file = %v", err)
	}
	for _, name := range []string{"../secret", "sub/KEY", "key.txt", "lower"} {
		if _, err := p.Lookup(context.Background(), name); err == nil {
			t.Errorf("name %q must be rejected", name)
		}
	}
}

func TestChainFallsBackToFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "API_TOKEN"), []byte("fallback"), 0644); err != nil {
		t.Fatal(err)
	}
	p := Chain{Env{}, Files{Dir: dir}}
	v, err := p.Lookup(context.Background(), "API_TOKEN")
	if err != nil || v != "fallback" {
		t.Fatalf("Chain Lookup = %q, %v", v, err)
	}
	if _, err := p.Lookup(context.Background(), "ABSENT"); !errors.Is(err, ErrMissing) {
		t.Errorf("absent from all providers = %v", err)
	}
}

func TestInterpolateRespectsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Interpolate(ctx, Env{}, "${GOKATA_TEST_USER}"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled = %v", err)
	}
	if _, err := (Env{}).Lookup(ctx, "GOKATA_TEST_ABSENT"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled with missing var = %v", err)
	}
}
