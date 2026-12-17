package cart

type Steps struct{}

func (s Steps) ExecuteAddItem(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("product_id")
		ValidateStatusCode(resp, 201)
		ValidateJMESPathNotEmpty(resp, "cartId")
		ctx.Set("cart_id", "cart-1")
	case "out-of-stock":
		// Intentionally has no static assertion: shows a yellow step gap.
		_ = ctx.GetString("product_id")
	}
}

func (s Steps) ExecuteViewCart(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("cart_id")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "items")
	}
}

func (s Steps) ExecuteUpdateQuantity(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.GetString("cart_id")
		_ = ctx.TDInt("quantity")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "items")
	}
}
