// Package request builds HTTP requests with no network access, config or
// globals. Callers pick the method, target and body kind; Build reports every
// error so callers never get a half-built request.
package request
