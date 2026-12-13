package products

import (
	"github.com/user/gokata/core/tests/support"
)

func RequestGetProduct(id string, token string) *support.HTTPResponse {
	req := support.BuildRequest("GET", "/products/"+id, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return support.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteGetProduct(condition string) {
	ctx := support.Ctx()

	switch condition {
	case "success":
		resp := RequestGetProduct(ctx.TDString("product_id"), ctx.GetString("token"))
		support.ValidateStatusCode(resp, 200)

		support.ValidateJMESPathNotEmpty(resp.Body, "title")
		title, _ := support.JMESPathQueryString(resp.Body, "title")
		ctx.Set("product_title", title)

	case "not-found":
		resp := RequestGetProduct(ctx.TDString("product_id"), ctx.GetString("token"))
		support.ValidateStatusCode(resp, 404)
	}
}
