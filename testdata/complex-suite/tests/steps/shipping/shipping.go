package shipping

type Steps struct{}

func (s Steps) ExecuteSetAddress(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("cart_id")
		_ = ctx.TDString("postal_code")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "addressId")
	}
}

func (s Steps) ExecuteTrackParcel(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.TDString("tracking_number")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "status")
	case "lost":
		_ = ctx.TDString("tracking_number")
		ValidateStatusCode(resp, 404)
	}
}
