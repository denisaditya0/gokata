package auth

type Steps struct{}

func (s Steps) ExecuteLogin(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.TDString("username")
		_ = ctx.TDString("password")
		ValidateStatusCode(resp, 200)
		ctx.Set("token", "demo-token")
	case "invalid-credentials":
		_ = ctx.TDString("username")
		_ = ctx.TDString("password")
		ValidateStatusCode(resp, 400)
	}
}
