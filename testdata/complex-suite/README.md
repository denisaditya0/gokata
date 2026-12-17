# Complex suite fixture

A storefront-shaped suite used to exercise the web console journey map: six
services, twelve flows over shared multi-step paths, label namespaces, and
deliberate coverage gaps.

Run the console against it from this directory:

```bash
go run ../../../cmd/gokata serve --addr 127.0.0.1:18082 \
  --store "$TMP/store" --scenarios scenarios --steps tests/steps
go run ../../../cmd/gokata-web --addr 127.0.0.1:18083 --api http://127.0.0.1:18082
```

Gaps included: unreferenced conditions (`payment/authorize: timeout`,
`shipping/track-parcel: lost`), an unused keyword (`checkout/apply-coupon`),
unconsumed context keys (`categories_cache`, `payment_id`), and a step branch
without static assertions (`cart/add-item: out-of-stock`).
