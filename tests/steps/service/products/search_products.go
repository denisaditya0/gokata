package products

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/state"
)

func RequestSearchProducts(query string) *httpx.HTTPResponse {
	req := httpx.BuildRequest("GET", "/products/search?q="+query, nil)
	return httpx.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteSearchProducts(condition string) {
	ctx := state.Ctx()

	switch condition {
	case "success":
		resp := RequestSearchProducts(ctx.TDString("search_query"))
		httpx.ValidateStatusCode(resp, 200)

		httpx.ValidateJMESPathExists(resp.Body, "products")
		httpx.ValidateJMESPathGreaterThan(resp.Body, "total", 0)
		total, _ := httpx.JMESPathQueryInt(resp.Body, "total")
		ctx.Set("search_total", total)

	case "no-results":
		resp := RequestSearchProducts(ctx.TDString("search_query"))
		httpx.ValidateStatusCode(resp, 200)
		httpx.ValidateJMESPathValue(resp.Body, "total", float64(0))
	}
}
