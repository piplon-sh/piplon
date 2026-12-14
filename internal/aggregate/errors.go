package aggregate

import "errors"

// ErrInvalid means a report breaks the contract. Every error Decode and
// Validate return for a bad report wraps it.
var ErrInvalid = errors.New("invalid aggregate report")

var errNotTime = errors.New("not an RFC 3339 time")
