package catalog

type Steps struct{}

func (s Steps) ExecuteListCategories(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "categories")
		ctx.Set("categories_cache", "cached")
	}
}

func (s Steps) ExecuteListProducts(condition string) {
	switch condition {
	case "success":
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "products")
	}
}

func (s Steps) ExecuteSearchProducts(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.TDString("search_query")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "products")
	case "no-results":
		_ = ctx.TDString("search_query")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathValue(resp, "total", 0)
	}
}

func (s Steps) ExecuteGetProduct(condition string) {
	ctx := Ctx()
	switch condition {
	case "success":
		_ = ctx.TDString("product_id")
		_ = ctx.GetString("token")
		ValidateStatusCode(resp, 200)
		ValidateJMESPathNotEmpty(resp, "title")
		ctx.Set("product_id", "1")
	case "not-found":
		_ = ctx.TDString("product_id")
		ValidateStatusCode(resp, 404)
	}
}
