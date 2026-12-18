package products

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/httpx/validate"
	"github.com/denisaditya0/gokata/state"
)

func RequestSearchProducts(query string) *response.Response {
	req, err := request.New("GET", "/products/search").Query("q", query).Build()
	if err != nil {
		return &response.Response{Error: err}
	}
	return httpx.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteSearchProducts(condition string) {
	ctx := state.Ctx()

	switch condition {
	case "success":
		resp := RequestSearchProducts(ctx.TDString("search_query"))
		validate.StatusCode(resp, 200)

		validate.JMESPathExists(resp.Body, "products")
		validate.JMESPathGreaterThan(resp.Body, "total", 0)
		total, _ := resp.QueryInt("total")
		ctx.Set("search_total", total)

	case "no-results":
		resp := RequestSearchProducts(ctx.TDString("search_query"))
		validate.StatusCode(resp, 200)
		validate.JMESPathValue(resp.Body, "total", float64(0))
	}
}
