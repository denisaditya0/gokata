package state

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestLazyDataFromSingleEnvFile(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("DATA_ENV", "sit")
	t.Setenv("GOKATA_DATA_SOURCE", "auto")
	writeFixture(t, filepath.Join(root, "tests", "data", "sit.yaml"), "Login:\n  user: emily\n")
	ResetData()
	defer ResetData()

	ctx := &TestContext{}
	ctx.LoadTestData("Login")
	if got := ctx.TDString("user"); got != "emily" {
		t.Errorf("TD(user) = %q, want emily", got)
	}
}

func TestLazyDataMergesServiceFiles(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("DATA_ENV", "sit")
	t.Setenv("GOKATA_DATA_SOURCE", "auto")
	writeFixture(t, filepath.Join(root, "tests", "data", "service", "demo", "sit.yaml"), "Login:\n  user: emily\n")
	writeFixture(t, filepath.Join(root, "tests", "data", "service", "product", "sit.yaml"), "Search:\n  term: phone\n")
	ResetData()
	defer ResetData()

	login, search := &TestContext{}, &TestContext{}
	login.LoadTestData("Login")
	search.LoadTestData("Search")
	if got := login.TDString("user"); got != "emily" {
		t.Errorf("TD(user) = %q", got)
	}
	if got := search.TDString("term"); got != "phone" {
		t.Errorf("TD(term) = %q", got)
	}
}

func TestInvalidDataEnvIsIgnored(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("DATA_ENV", "../../secrets")
	t.Setenv("GOKATA_DATA_SOURCE", "auto")
	ResetData()
	defer ResetData()

	ctx := &TestContext{}
	ctx.LoadTestData("Login")
	if got := ctx.TDString("user"); got != "" {
		t.Errorf("invalid env should not load data: %q", got)
	}
}

func TestDataSourceHooksSkipsAutoLoad(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("DATA_ENV", "sit")
	t.Setenv("GOKATA_DATA_SOURCE", "hooks")
	writeFixture(t, filepath.Join(root, "tests", "data", "sit.yaml"), "Login:\n  user: emily\n")
	ResetData()
	defer ResetData()

	ctx := &TestContext{}
	ctx.LoadTestData("Login")
	if got := ctx.TDString("user"); got != "" {
		t.Errorf("hooks source should not auto-load: %q", got)
	}
}
