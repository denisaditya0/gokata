package store

import (
	"strings"
	"testing"
)

func TestFromConfigDefaultsToFilesystem(t *testing.T) {
	st, err := FromConfig(nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.(*FS); !ok {
		t.Fatalf("default store = %T, want *FS", st)
	}
}

func TestFromConfigSelectsSQLite(t *testing.T) {
	st, err := FromConfig(map[string]map[string]any{
		"store": {"type": "sqlite", "dsn": ":memory:"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	db, ok := st.(*SQLite)
	if !ok {
		t.Fatalf("store = %T, want *SQLite", st)
	}
	db.Close()
}

func TestFromConfigRejectsNonStringSQLiteDSN(t *testing.T) {
	_, err := FromConfig(map[string]map[string]any{
		"store": {"type": "sqlite", "dsn": 123},
	}, "")
	if err == nil || !strings.Contains(err.Error(), "dsn must be a non-empty string") {
		t.Fatalf("error = %v", err)
	}
}

func TestFromConfigFilesystemPath(t *testing.T) {
	root := t.TempDir()
	st, err := FromConfig(map[string]map[string]any{
		"store": {"type": "filesystem"},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	fs, ok := st.(*FS)
	if !ok || fs.Root != root {
		t.Fatalf("store = %+v, want FS root %s", st, root)
	}
}

func TestOpenUnknownTypeListsRegistered(t *testing.T) {
	_, err := Open("nope", nil)
	if err == nil || !strings.Contains(err.Error(), `unknown type "nope"`) ||
		!strings.Contains(err.Error(), "filesystem, sqlite") {
		t.Fatalf("error = %v", err)
	}
}

func TestRegisterStoreRejectsDuplicate(t *testing.T) {
	err := RegisterStore("filesystem", func(map[string]any) (Store, error) { return nil, nil })
	if err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("error = %v", err)
	}
	if err := RegisterStore("", nil); err == nil {
		t.Error("empty registration accepted")
	}
}
