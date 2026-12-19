package report

import "github.com/denisaditya0/gokata/events"

// RedactResult masks free-text fields before a renderer sees them. Raw data
// stays in the Store; Normalize deliberately keeps it faithful (D12).
func RedactResult(result RunResult) RunResult {
	return redactResult(events.NewRedactor(), result)
}

func redactResult(redactor events.Redactor, result RunResult) RunResult {
	result.Suite = redactor.Text(result.Suite)
	specs := make([]Spec, len(result.Specs))
	copy(specs, result.Specs)
	for i := range specs {
		specs[i].Message = redactor.Text(specs[i].Message)
		specs[i].Output = redactor.Text(specs[i].Output)
	}
	result.Specs = specs
	return result
}
