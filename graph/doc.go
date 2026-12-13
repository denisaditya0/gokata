// Package graph builds pure projections over the suite model: the journey
// graph (nodes/edges), later the mind map, dataflow edges and the coverage
// matrix. Every view is a function of the model — never of execution.
//
// Rendering formats (mermaid, markmap, OPML, dot, JSON) live in graph/render.
// Phase 2 moves the scanner here; the package exists now so the import path
// is frozen from day one (§2.3).
package graph
