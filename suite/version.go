package suite

// ModelVersion is the wire-format version of the suite model JSON — the
// `suiteVersion` field. Bump only on a breaking schema change; readers must
// accept older versions and never rewrite stored history (D13).
//
// This constant ships before anything persists data on purpose: retrofitting
// a version into stored bytes is the classic impossible task.
const ModelVersion = 1
