package products

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/httpx/validate"
	"github.com/denisaditya0/gokata/state"
)

func RequestGetProduct(id string, token string) *response.Response {
	req, err := request.New("GET", "/products/"+id).Bearer(token).Build()
	if err != nil {
		return &response.Response{Error: err}
	}
	return httpx.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteGetProduct(condition string) {
	ctx := state.Ctx()

	switch condition {
	case "success":
		resp := RequestGetProduct(ctx.TDString("product_id"), ctx.GetString("token"))
		validate.StatusCode(resp, 200)

		validate.JMESPathNotEmpty(resp.Body, "title")
		title, _ := resp.QueryString("title")
		ctx.Set("product_title", title)

	case "not-found":
		resp := RequestGetProduct(ctx.TDString("product_id"), ctx.GetString("token"))
		validate.StatusCode(resp, 404)
	}
}
