package payment

type Steps struct{}

func (s Steps) ExecuteAuthorize(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("payment_method_id")
		_ = ctx.GetString("shipping_method_id")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "authId")
		ctx.Set("payment_id", "pay-1")
	case "declined":
		_ = ctx.GetString("payment_method_id")
		ValidateStatusCode(resp, 402)
	case "timeout":
		ValidateStatusCode(resp, 504)
	}
}
