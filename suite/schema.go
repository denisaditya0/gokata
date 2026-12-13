package suite

import "github.com/invopop/jsonschema"

// SchemaID is the $id of the generated schema; scenario files point at it via
// their `$schema` comment (linter layer 1, DESIGN.md §7).
const SchemaID = "https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json"

// ScenarioSchema generates the schema from the model, so parser and editor
// schema cannot drift apart.
func ScenarioSchema() ([]byte, error) {
	s := jsonschema.Reflect(&ScenarioFile{})
	s.ID = jsonschema.ID(SchemaID)
	return s.MarshalJSON()
}
