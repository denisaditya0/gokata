package checkout

type Steps struct{}

func (s Steps) ExecuteSetShipping(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("cart_id")
		_ = ctx.TDString("shipping_method")
		ValidateStatusCode(resp, 200)
		ctx.Set("shipping_method_id", "ship-1")
	}
}

func (s Steps) ExecuteSetPayment(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("cart_id")
		_ = ctx.TDString("payment_method")
		ValidateStatusCode(resp, 200)
		ctx.Set("payment_method_id", "pm-1")
	}
}

func (s Steps) ExecutePlaceOrder(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("cart_id")
		ValidateStatusCode(resp, 201)
		ValidateJMESPathNotEmpty(resp, "orderId")
		ctx.Set("order_id", "order-1")
	}
}

func (s Steps) ExecuteApplyCoupon(condition string) {
	switch condition {
	case "success":
		ValidateStatusCode(resp, 200)
	}
}
