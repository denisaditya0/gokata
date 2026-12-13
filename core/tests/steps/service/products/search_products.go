package products

import (
	"github.com/user/gokata/core/tests/support"
)

func RequestSearchProducts(query string) *support.HTTPResponse {
	req := support.BuildRequest("GET", "/products/search?q="+query, nil)
	return support.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteSearchProducts(condition string) {
	ctx := support.Ctx()

	switch condition {
	case "success":
		resp := RequestSearchProducts(ctx.TDString("search_query"))
		support.ValidateStatusCode(resp, 200)

		support.ValidateJMESPathExists(resp.Body, "products")
		support.ValidateJMESPathGreaterThan(resp.Body, "total", 0)
		total, _ := support.JMESPathQueryInt(resp.Body, "total")
		ctx.Set("search_total", total)

	case "no-results":
		resp := RequestSearchProducts(ctx.TDString("search_query"))
		support.ValidateStatusCode(resp, 200)
		support.ValidateJMESPathValue(resp.Body, "total", float64(0))
	}
}
