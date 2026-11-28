package pine

import (
	"errors"
	"fmt"
	"net/http"
)

// Error is a non-2xx response from Pine.
type Error struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.StatusCode, e.Body)
}

func hasStatus(err error, status int) bool {
	var perr *Error
	return errors.As(err, &perr) && perr.StatusCode == status
}

// IsNotFound reports whether err is a Pine response with status 404.
func IsNotFound(err error) bool {
	return hasStatus(err, http.StatusNotFound)
}

// IsUnauthorized reports whether err is a Pine response with status 401.
func IsUnauthorized(err error) bool {
	return hasStatus(err, http.StatusUnauthorized)
}
