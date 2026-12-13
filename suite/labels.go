package suite

// Label constants used by the reference suite. NOTE (D9): these are company
// vocabulary leaking into the framework — they move to client config
// (gokata.yml) when the label registry lands; the keyword-derived labels
// already come from the registry instead.
const (
	Auth     = "auth"
	Products = "products"
)

const (
	SIT     = "sit"
	Staging = "staging"
	Sanity  = "sanity"
)
