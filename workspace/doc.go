// Package workspace prepares a client suite checkout at a full commit SHA and
// caches the compiled suite binary per repository, SHA and package, so repeated
// runs reuse the same build. One workspace root serves any number of
// repositories; each gets its own mirror and checkout tree.
package workspace
