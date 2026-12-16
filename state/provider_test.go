package state

import "testing"

type stubProvider struct{}

func (stubProvider) Load(name, dataKey string, labels map[string][]string) map[string]interface{} {
	return map[string]interface{}{
		"name": name, "dataKey": dataKey, "labels": len(labels),
	}
}

func TestYAMLProviderSelectionOrder(t *testing.T) {
	ResetDataProvider()
	defer ResetDataProvider()
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("DATA_ENV", "sit")
	t.Setenv("GOKATA_DATA_SOURCE", "auto")
	writeFixture(t, root+"/tests/data/sit.yaml",
		"fixture-key:\n  id: fixture\ndata-key:\n  id: data\nexplicit:\n  id: explicit\nname:\n  id: name\n")
	ResetData()
	defer ResetData()
	cases := []struct {
		name    string
		dataKey string
		labels  map[string][]string
		want    string
	}{
		{"name", "explicit", map[string][]string{"fixture": {"fixture-key"}, "data": {"data-key"}}, "fixture"},
		{"name", "explicit", map[string][]string{"data": {"data-key"}}, "data"},
		{"name", "explicit", nil, "explicit"},
		{"name", "", nil, "name"},
	}
	for _, tc := range cases {
		ctx := &TestContext{}
		ctx.LoadTestDataFor(tc.name, tc.dataKey, tc.labels)
		if got := ctx.TDString("id"); got != tc.want {
			t.Errorf("selection = %q, want %q", got, tc.want)
		}
	}
}

func TestRegisterDataProvider(t *testing.T) {
	ResetDataProvider()
	defer ResetDataProvider()
	RegisterDataProvider(stubProvider{})

	ctx := &TestContext{}
	ctx.LoadTestDataFor("Login", "old-key", map[string][]string{"fixture": {"new-key"}})
	if got := ctx.TDString("name"); got != "Login" {
		t.Errorf("name = %q", got)
	}
	if got := ctx.TDString("dataKey"); got != "old-key" {
		t.Errorf("dataKey = %q", got)
	}
	if ctx.TD("labels") == nil {
		t.Error("labels were not passed to the provider")
	}
}

func TestResetDataProviderRestoresYAML(t *testing.T) {
	ResetDataProvider()
	defer ResetDataProvider()
	RegisterDataProvider(stubProvider{})
	ResetDataProvider()
	if _, ok := currentProvider().(YAMLProvider); !ok {
		t.Errorf("provider = %T, want YAMLProvider", currentProvider())
	}
}

func TestYAMLProviderPrefersFixtureLabel(t *testing.T) {
	ResetDataProvider()
	defer ResetDataProvider()
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("DATA_ENV", "sit")
	t.Setenv("GOKATA_DATA_SOURCE", "auto")
	body := "get-post:\n  post_id: \"1\"\ndisplay-name:\n  post_id: \"2\"\n"
	writeFixture(t, root+"/tests/data/sit.yaml", body)
	ResetData()
	defer ResetData()
	ctx := &TestContext{}
	ctx.LoadTestDataFor("display-name", "get-post", map[string][]string{"fixture": {"get-post"}})
	if got := ctx.TDString("post_id"); got != "1" {
		t.Errorf("fixture label did not select block: %q", got)
	}
}
