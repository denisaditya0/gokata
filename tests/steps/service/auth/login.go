package auth

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/httpx/validate"
	"github.com/denisaditya0/gokata/state"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func RequestLogin(username, password string) *response.Response {
	payload := LoginRequest{Username: username, Password: password}
	req, err := request.New("POST", "/auth/login").JSON(payload).Build()
	if err != nil {
		return &response.Response{Error: err}
	}
	return httpx.ExecuteHTTPRequest(req)
}

func (s Steps) ExecuteLogin(condition string) {
	ctx := state.Ctx()

	switch condition {
	case "success":
		resp := RequestLogin(ctx.TDString("username"), ctx.TDString("password"))
		validate.StatusCode(resp, 200)

		// Record/assert the token without leaking Gomega into the step.
		validate.JMESPathNotEmpty(resp.Body, "accessToken")
		token, _ := resp.QueryString("accessToken")
		ctx.Set("token", token)

	case "invalid-credentials":
		resp := RequestLogin(ctx.TDString("username"), ctx.TDString("password"))
		validate.StatusCode(resp, 400)
	}
}
