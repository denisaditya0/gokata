package lsp

import (
	"encoding/json"
	"strings"
)

func completionResult(idx *Index, ctx stepContext) json.RawMessage {
	var values []string
	kind := completionValue
	switch ctx.key {
	case "service":
		values = idx.services
	case "endpoint":
		service := ctx.pairs["service"]
		if service != "" && idx.hasService(service) {
			values = idx.endpointsFor(service)
		} else {
			values = idx.endpoints
		}
	case "condition":
		values = idx.conditionsFor(ctx.pairs["service"], ctx.pairs["endpoint"])
		kind = completionEnumMember
	default:
		return nullResult
	}
	items := []completionItem{}
	for _, value := range values {
		if strings.HasPrefix(value, ctx.partial) {
			items = append(items, completionItem{Label: value, Kind: kind})
		}
	}
	data, err := json.Marshal(completionList{IsIncomplete: false, Items: items})
	if err != nil {
		return nullResult
	}
	return data
}
