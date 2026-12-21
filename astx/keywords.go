package astx

import "github.com/denisaditya0/gokata/suite"

// ModelKeywords converts static extraction into the suite-model shape. The
// static result is the declared conditions; fall back to the literals found in
// the source (D11).
func ModelKeywords(in []Keyword) []suite.Keyword {
	out := make([]suite.Keyword, 0, len(in))
	for _, k := range in {
		out = append(out, suite.Keyword{
			Service:    k.Service,
			Endpoint:   k.Endpoint,
			Conditions: k.EffectiveConditions(),
			Requires:   k.Requires,
			Produces:   k.Produces,
			Fixtures:   k.Fixtures,
			Asserts:    modelAsserts(k.Asserts),
			Branches:   modelBranches(k.Branches),
			Source:     k.Source,
		})
	}
	return out
}

func modelAsserts(in []Assert) []suite.Assert {
	if len(in) == 0 {
		return nil
	}
	out := make([]suite.Assert, len(in))
	for i, assert := range in {
		out[i] = suite.Assert{Kind: assert.Kind, Path: assert.Path, Expected: assert.Expected}
	}
	return out
}

func modelBranches(in []Branch) []suite.Branch {
	if len(in) == 0 {
		return nil
	}
	out := make([]suite.Branch, len(in))
	for i, branch := range in {
		out[i] = suite.Branch{
			Condition: branch.Condition,
			Requires:  branch.Requires,
			Produces:  branch.Produces,
			Fixtures:  branch.Fixtures,
			Asserts:   modelAsserts(branch.Asserts),
		}
	}
	return out
}
