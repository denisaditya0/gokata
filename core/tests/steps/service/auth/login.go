package auth

import (
	"github.com/user/gokata/core/tests/support"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func RequestLogin(username, password string) *support.HTTPResponse {
	payload := LoginRequest{Username: username, Password: password}
	req := support.BuildRequest("POST", "/auth/login", payload)
	return support.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteLogin(condition string) {
	ctx := support.Ctx()

	switch condition {
	case "success":
		resp := RequestLogin(ctx.TDString("username"), ctx.TDString("password"))
		support.ValidateStatusCode(resp, 200)

		// Record/assert the token without leaking Gomega into the step.
		support.ValidateJMESPathNotEmpty(resp.Body, "accessToken")
		token, _ := support.JMESPathQueryString(resp.Body, "accessToken")
		ctx.Set("token", token)

	case "invalid-credentials":
		resp := RequestLogin(ctx.TDString("username"), ctx.TDString("password"))
		support.ValidateStatusCode(resp, 400)
	}
}
