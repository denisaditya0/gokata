// Package workspace prepares a client suite checkout at a full commit SHA and
// caches the compiled suite binary per SHA and package, so repeated runs reuse
// the same build. One workspace root is bound to one repository.
package workspace
