// Package serve exposes the suite model and run lifecycle over REST.
// All run state lives in Store; the in-process Queue only deduplicates and
// limits concurrent submissions.
package serve
