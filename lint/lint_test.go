package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/codegen"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/suite"
)

func TestDataKeyWarning(t *testing.T) {
	root := t.TempDir()
	scenariosDir := filepath.Join(root, "scenarios")
	dataDir := filepath.Join(root, "tests", "data")
	stepsDir := filepath.Join(root, "tests", "steps")
	for _, dir := range []string{scenariosDir, dataDir, stepsDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	yaml := "scenarios:\n  - scenario: Login\n    service: auth\n    data: missing-key\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(filepath.Join(scenariosDir, "login.yml"), []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "sit.yaml"), []byte("known-key:\n  user: emily\n"), 0644); err != nil {
		t.Fatal(err)
	}
	report, err := RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "W103" {
			found = true
		}
	}
	if !found {
		t.Errorf("missing data key not reported as W103: %s", report.Text())
	}
	if hasCode(report, "W106") {
		t.Errorf("explicit data key must be W103, not W106: %s", report.Text())
	}
}

func TestFixtureReadWithoutSelectorWarnsW104(t *testing.T) {
	files := map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.TDString("id")
	}
}`,
		"scenarios/a.yml": `scenarios:
  - scenario: reads data
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	}
	r := lintTempCfg(t, files, &config.Config{})
	f := mustFind(t, r, "W104")
	if !strings.Contains(f.Message, "selects no fixture") {
		t.Errorf("W104 message = %q", f.Message)
	}
}

func TestFixtureReadSelectorAndNameFallbackSilenceW104(t *testing.T) {
	steps := map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.TDString("id")
	}
}`,
		"tests/data/sit.yaml": "reads data:\n  id: 1\n",
	}
	for name, yaml := range map[string]string{
		"data key":      "scenarios:\n  - scenario: reads data\n    data: reads data\n    labels: {stage: [sit]}\n    steps:\n      - {endpoint: x, service: a, condition: ok}\n",
		"fixture label": "scenarios:\n  - scenario: reads data\n    labels: {stage: [sit], fixture: [reads data]}\n    steps:\n      - {endpoint: x, service: a, condition: ok}\n",
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"scenarios/a.yml": yaml}
			for k, v := range steps {
				files[k] = v
			}
			r := lintTempCfg(t, files, &config.Config{})
			if hasCode(r, "W104") {
				t.Errorf("%s should silence W104: %s", name, r.Text())
			}
			if hasCode(r, "W103") || hasCode(r, "W106") {
				t.Errorf("%s should reference an existing block: %s", name, r.Text())
			}
		})
	}
}

func TestFixtureReadScenarioNameFallbackSilencesW104(t *testing.T) {
	r := lintTempCfg(t, map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.TDString("id")
	}
}`,
		"scenarios/a.yml": `scenarios:
  - scenario: reads data
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
		"tests/data/sit.yaml": "reads data:\n  id: 1\n",
	}, &config.Config{})
	if hasCode(r, "W104") {
		t.Errorf("scenario-name block should silence W104: %s", r.Text())
	}
}

func TestFixtureReadSkippedWhenHooksOwnData(t *testing.T) {
	cfg := &config.Config{Data: config.DataConfig{Source: "hooks"}}
	r := lintTempCfg(t, map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.TDString("id")
	}
}`,
		"scenarios/a.yml": `scenarios:
  - scenario: reads data
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	}, cfg)
	if hasCode(r, "W104") || hasCode(r, "W103") || hasCode(r, "W106") {
		t.Errorf("hooks-owned data should skip fixture key checks: %s", r.Text())
	}
}

func TestRegistrationDriftWarning(t *testing.T) {
	root := t.TempDir()
	scenariosDir := filepath.Join(root, "scenarios")
	goDir := filepath.Join(root, "tests", "scenarios")
	stepsDir := filepath.Join(root, "tests", "steps")
	for _, dir := range []string{scenariosDir, goDir, stepsDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	yaml := "scenarios:\n  - scenario: Login\n    service: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(filepath.Join(scenariosDir, "login.yml"), []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	golang := "package scenarios\n\nimport (\"github.com/denisaditya0/gokata/suite\"; . \"github.com/onsi/ginkgo/v2\")\n\nvar _ = Describe(\"Auth\", func() {\n\tsuite.RunScenarios(\"auth\", []suite.Scenario{{Name: \"Logout\"}})\n})\n"
	if err := os.WriteFile(filepath.Join(goDir, "auth_test.go"), []byte(golang), 0644); err != nil {
		t.Fatal(err)
	}
	report, err := RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, finding := range report.Findings {
		if finding.Code == "W107" {
			count++
		}
	}
	if count != 2 {
		t.Errorf("W107 findings = %d, want 2: %s", count, report.Text())
	}
	if err := os.Remove(filepath.Join(goDir, "auth_test.go")); err != nil {
		t.Fatal(err)
	}
	report, err = RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	count = 0
	for _, finding := range report.Findings {
		if finding.Code == "W107" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("W107 with no registrations = %d, want 1: %s", count, report.Text())
	}
}

func TestGeneratedFileDriftWarning(t *testing.T) {
	root := t.TempDir()
	scenariosDir := filepath.Join(root, "scenarios")
	goDir := filepath.Join(root, "tests", "scenarios")
	stepsDir := filepath.Join(root, "tests", "steps")
	for _, dir := range []string{scenariosDir, goDir, stepsDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	yamlPath := filepath.Join(scenariosDir, "login.yml")
	body := "scenarios:\n  - scenario: Login\n    service: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(yamlPath, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	scenarios, err := suite.LoadScenarioDir(scenariosDir)
	if err != nil {
		t.Fatal(err)
	}
	source, err := codegen.Scenarios(scenarios)
	if err != nil {
		t.Fatal(err)
	}
	genPath := filepath.Join(goDir, "generated_test.go")
	if err := os.WriteFile(genPath, source, 0644); err != nil {
		t.Fatal(err)
	}
	report, err := RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range report.Findings {
		if finding.Code == "W107" {
			t.Fatalf("fresh generated file flagged: %s", report.Text())
		}
	}
	edited := "scenarios:\n  - scenario: Login\n    service: auth\n    data: login\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(yamlPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	report, err = RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "W107" {
			found = true
		}
	}
	if !found {
		t.Errorf("edited YAML did not flag generated drift: %s", report.Text())
	}
}

func TestGeneratedCustomPackageHasNoDrift(t *testing.T) {
	root := t.TempDir()
	scenariosDir := filepath.Join(root, "scenarios")
	goDir := filepath.Join(root, "tests", "scenarios")
	stepsDir := filepath.Join(root, "tests", "steps")
	for _, dir := range []string{scenariosDir, goDir, stepsDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	yaml := "scenarios:\n  - scenario: Login\n    service: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(filepath.Join(scenariosDir, "login.yml"), []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	scenarios, err := suite.LoadScenarioDir(scenariosDir)
	if err != nil {
		t.Fatal(err)
	}
	source, err := codegen.ScenariosWithPackage(scenarios, "custom_test")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "generated_test.go"), source, 0644); err != nil {
		t.Fatal(err)
	}
	report, err := RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range report.Findings {
		if finding.Code == "W107" {
			t.Errorf("custom package flagged as drift: %s", report.Text())
		}
	}
}

func TestFixtureLabelKeyWarning(t *testing.T) {
	root := t.TempDir()
	scenariosDir := filepath.Join(root, "scenarios")
	goDir := filepath.Join(root, "tests", "scenarios")
	stepsDir := filepath.Join(root, "tests", "steps")
	dataDir := filepath.Join(root, "tests", "data")
	for _, dir := range []string{scenariosDir, goDir, stepsDir, dataDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	yaml := "scenarios:\n  - scenario: Login\n    service: auth\n    labels:\n      fixture: [missing-fixture]\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(filepath.Join(scenariosDir, "login.yml"), []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "sit.yaml"), []byte("known:\n  id: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	report, err := RunPathsWithConfig(scenariosDir, stepsDir, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "W106" {
			found = true
		}
	}
	if !found {
		t.Errorf("fixture label key not checked: %s", report.Text())
	}
}

func TestReferenceSuiteHasNoErrors(t *testing.T) {
	r, err := RunPaths("../scenarios", "../tests/steps")
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	if r.Errors != 0 {
		t.Fatalf("errors = %d, want 0:\n%s", r.Errors, r.Text())
	}

	want := []string{"K003", "K003", "W105", "W105"}
	if len(r.Findings) != len(want) {
		t.Fatalf("findings = %d, want %d:\n%s", len(r.Findings), len(want), r.Text())
	}
	for _, code := range want {
		if !hasCode(r, code) {
			t.Errorf("missing %s:\n%s", code, r.Text())
		}
	}
}

func TestLintCoversHookSteps(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: Hooks
    labels: {stage: [sit]}
    before:
      - {endpoint: x, service: a, condition: ok}
    steps:
      - {endpoint: x, service: a, condition: ok}
    after:
      - {endpoint: missing, service: a, condition: ok}
    defer:
      - {endpoint: x, service: ghost, condition: ok}
`,
	})
	if f := mustFindMessage(t, r, "E002", "after step 1"); f.Where != "Hooks" {
		t.Errorf("E002 finding = %+v", f)
	}
	if f := mustFindMessage(t, r, "E001", "defer step 1"); !strings.Contains(f.Message, "ghost") {
		t.Errorf("E001 finding = %+v", f)
	}
	if hasCode(r, "K002") {
		t.Errorf("keyword used by hooks was marked dead:\n%s", r.Text())
	}
}

func TestUnknownConditionListsSupported(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: typo
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: okt}
`,
	})
	f := mustFind(t, r, "E003")
	if !strings.Contains(f.Message, `supported: ok`) {
		t.Errorf("message = %q, want it to list supported conditions", f.Message)
	}
}

func TestUnknownService(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: ghost
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: ghost, condition: ok}
`,
	})
	if f := mustFind(t, r, "E001"); !strings.Contains(f.Message, "ghost") {
		t.Errorf("message = %q, want the service name", f.Message)
	}
}

func TestUnknownEndpointIsE002(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: bad endpoint
    labels: {stage: [sit]}
    steps:
      - {endpoint: missing, service: a, condition: ok}
`,
	})
	f := mustFind(t, r, "E002")
	if !strings.Contains(f.Message, `no endpoint "missing"`) {
		t.Errorf("message = %q, want the endpoint name", f.Message)
	}
	if hasCode(r, "E001") {
		t.Errorf("E001 must not fire when the service exists:\n%s", r.Text())
	}
}

func TestRequiredKeyProducedNowhereIsError(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.GetString("ghost")
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: reads ghost
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	})
	if f := mustFind(t, r, "E004"); !strings.Contains(f.Message, "ghost") {
		t.Errorf("message = %q, want the key name", f.Message)
	}
	if r.Errors == 0 {
		t.Error("E004 must count as an error")
	}
}

func TestKeyProducedElsewhereIsWarning(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/producer.go": `
package a
func (s Steps) ExecuteLogin(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		ctx.Set("token", "x")
	}
}`,
		"steps/b/consumer.go": `
package b
func (s Steps) ExecuteUse(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.GetString("token")
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: uses token without login
    labels: {stage: [sit]}
    steps:
      - {endpoint: use, service: b, condition: ok}
`,
	})
	if r.Errors != 0 {
		t.Fatalf("errors = %d, want 0:\n%s", r.Errors, r.Text())
	}
	if f := mustFind(t, r, "W105"); !strings.Contains(f.Message, "token") {
		t.Errorf("message = %q, want the key name", f.Message)
	}
}

func TestDeadKeywordAndCondition(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok", "dead":
	}
}
func (s Steps) ExecuteOrphan(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: uses one condition
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	})
	if f := mustFindMessage(t, r, "K008", "dead"); !strings.Contains(f.Message, "dead") {
		t.Errorf("K008 message = %q, want the condition name", f.Message)
	}
	if f := mustFind(t, r, "K002"); !strings.Contains(f.Message, "not referenced") {
		t.Errorf("K002 message = %q", f.Message)
	}
}

func TestRawGomegaBecomesError(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
import . "github.com/onsi/gomega"
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
		Expect(1).To(Equal(1))
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: uses x
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	})
	f := mustFind(t, r, "K006")
	if f.Severity != Error {
		t.Errorf("K006 severity = %s, want error", f.Severity)
	}
}

func TestDuplicateScenarioName(t *testing.T) {
	model := suite.BuildModel([]suite.Scenario{
		{Name: "dup", Labels: map[string][]string{"stage": {"sit"}}, Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
		{Name: "dup", Labels: map[string][]string{"stage": {"sit"}}, Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
	})
	scan := &astx.Scan{Keywords: []astx.Keyword{{
		Service: "a", Endpoint: "x", Conditions: []string{"ok"},
		Branches: []astx.Branch{{Condition: "ok"}},
	}}}
	r := Run(model, scan, &config.Config{})
	mustFind(t, r, "E005")
}

func TestNoLabelsWarns(t *testing.T) {
	model := suite.BuildModel([]suite.Scenario{
		{Name: "bare", Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
	})
	scan := &astx.Scan{Keywords: []astx.Keyword{{
		Service: "a", Endpoint: "x", Conditions: []string{"ok"},
		Branches: []astx.Branch{{Condition: "ok"}},
	}}}
	r := Run(model, scan, &config.Config{})
	if f := mustFind(t, r, "W101"); f.Severity != Warning {
		t.Errorf("W101 severity = %s, want warning", f.Severity)
	}
}

func TestCrossNamespaceLabelCollisionWarns(t *testing.T) {
	model := suite.BuildModel([]suite.Scenario{
		{Name: "one", Labels: map[string][]string{"tier": {"smoke"}},
			Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
		{Name: "two", Labels: map[string][]string{"team": {"smoke"}},
			Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
		{Name: "clean", Labels: map[string][]string{"tier": {"regression"}},
			Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
	})
	scan := &astx.Scan{Keywords: []astx.Keyword{{
		Service: "a", Endpoint: "x", Conditions: []string{"ok"},
		Branches: []astx.Branch{{Condition: "ok"}},
	}}}
	r := Run(model, scan, &config.Config{})
	f := mustFind(t, r, "W110")
	if f.Where != "one" && f.Where != "two" {
		t.Errorf("W110 where = %q, want a colliding scenario", f.Where)
	}
	if !strings.Contains(f.Message, "(team, tier)") {
		t.Errorf("W110 message missing namespace list: %s", f.Message)
	}
}

func TestDistinctLabelValuesDoNotCollide(t *testing.T) {
	model := suite.BuildModel([]suite.Scenario{
		{Name: "one", Labels: map[string][]string{"tier": {"smoke"}},
			Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
		{Name: "two", Labels: map[string][]string{"team": {"platform"}},
			Steps: []suite.Step{{Endpoint: "x", Service: "a", Condition: "ok"}}},
	})
	scan := &astx.Scan{Keywords: []astx.Keyword{{
		Service: "a", Endpoint: "x", Conditions: []string{"ok"},
		Branches: []astx.Branch{{Condition: "ok"}},
	}}}
	r := Run(model, scan, &config.Config{})
	if hasCode(r, "W110") {
		t.Errorf("distinct values must not collide: %s", r.Text())
	}
}

func TestDeclaredConditionWithoutBranchIsK001(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `
package a
import "github.com/denisaditya0/gokata/registry"
func init() { registry.RegisterConditions("x", "ok", "ghost") }
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: uses x
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	})
	f := mustFind(t, r, "K001")
	if f.Severity != Error || !strings.Contains(f.Message, "ghost") {
		t.Errorf("K001 = %+v, want error mentioning ghost", f)
	}
}

func TestUnknownLabelNamespaceIsE006(t *testing.T) {
	cfg := &config.Config{Labels: map[string]config.LabelRule{
		"stage": {Enum: []string{"sit", "uat"}},
	}}
	r := lintTempCfg(t, map[string]string{
		"steps/a/kw.go": `
package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"scenarios/a.yml": `
scenarios:
  - scenario: bad labels
    labels: {stage: [prod], team: [checkout]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	}, cfg)
	joined := r.Text()
	for _, want := range []string{`"prod" is not one of [sit uat]`, `unknown label namespace "team"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if got := countCode(r, "E006"); got != 2 {
		t.Errorf("E006 findings = %d, want 2:\n%s", got, joined)
	}
}

func TestKeywordFixtureKeyNoScenarioProvidesIsK004(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.TDString("ghost")
	}
}`,
		"scenarios/a.yml": `scenarios:
  - scenario: uses fixture
    labels: {stage: [sit]}
    data: known
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
		"tests/data/sit.yaml": `known:
  id: 1
`,
	})
	f := mustFind(t, r, "K004")
	if f.Severity != Error || !strings.Contains(f.Message, "ghost") {
		t.Errorf("K004 = %+v, want error mentioning ghost", f)
	}
}

func TestFixturelessSuiteSkipsK004(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	ctx := Ctx()
	switch condition {
	case "ok":
		_ = ctx.TDString("ghost")
	}
}`,
		"scenarios/a.yml": `scenarios:
  - scenario: reads data
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	})
	if hasCode(r, "K004") {
		t.Errorf("fixture-less suite must not report K004:\n%s", r.Text())
	}
	if !hasCode(r, "W104") {
		t.Errorf("fixture-less suite should report W104:\n%s", r.Text())
	}
}

func TestServiceWithoutKeywordsIsK005(t *testing.T) {
	r := lintTemp(t, map[string]string{
		"steps/a/kw.go": `package a
func (s Steps) ExecuteX(condition string) {
	switch condition {
	case "ok":
	}
}`,
		"steps/empty/init.go": `package empty

func init() {}
`,
		"scenarios/a.yml": `scenarios:
  - scenario: uses x
    labels: {stage: [sit]}
    steps:
      - {endpoint: x, service: a, condition: ok}
`,
	})
	f := mustFind(t, r, "K005")
	if f.Where != "empty" || !strings.Contains(f.Message, "empty") {
		t.Errorf("K005 = %+v, want the service name", f)
	}
}

// --- helpers ---

func lintTempCfg(t *testing.T, files map[string]string, cfg *config.Config) *Report {
	t.Helper()
	base := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := RunPathsWithConfig(filepath.Join(base, "scenarios"), filepath.Join(base, "steps"), cfg)
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	return r
}

func countCode(r *Report, code string) int {
	n := 0
	for _, f := range r.Findings {
		if f.Code == code {
			n++
		}
	}
	return n
}

func lintTemp(t *testing.T, files map[string]string) *Report {
	t.Helper()
	base := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := RunPaths(filepath.Join(base, "scenarios"), filepath.Join(base, "steps"))
	if err != nil {
		t.Fatalf("lint: %v", err)
	}
	return r
}

func hasCode(r *Report, code string) bool {
	for _, f := range r.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func mustFind(t *testing.T, r *Report, code string) Finding {
	t.Helper()
	for _, f := range r.Findings {
		if f.Code == code {
			return f
		}
	}
	t.Fatalf("no %s finding:\n%s", code, r.Text())
	return Finding{}
}

func mustFindMessage(t *testing.T, r *Report, code, substr string) Finding {
	t.Helper()
	for _, f := range r.Findings {
		if f.Code == code && strings.Contains(f.Message, substr) {
			return f
		}
	}
	t.Fatalf("no %s finding mentioning %q:\n%s", code, substr, r.Text())
	return Finding{}
}
