package products

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/state"
)

func RequestGetProduct(id string, token string) *httpx.HTTPResponse {
	req, err := request.New("GET", "/products/"+id).Bearer(token).Build()
	if err != nil {
		return &httpx.HTTPResponse{Error: err}
	}
	return httpx.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteGetProduct(condition string) {
	ctx := state.Ctx()

	switch condition {
	case "success":
		resp := RequestGetProduct(ctx.TDString("product_id"), ctx.GetString("token"))
		httpx.ValidateStatusCode(resp, 200)

		httpx.ValidateJMESPathNotEmpty(resp.Body, "title")
		title, _ := httpx.JMESPathQueryString(resp.Body, "title")
		ctx.Set("product_title", title)

	case "not-found":
		resp := RequestGetProduct(ctx.TDString("product_id"), ctx.GetString("token"))
		httpx.ValidateStatusCode(resp, 404)
	}
}
