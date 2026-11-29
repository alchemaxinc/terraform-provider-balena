package pine

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Error is a non-2xx response from Pine. Path has no query, because a $filter in the query can hold secret values.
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

func withoutQuery(path string) string {
	p, _, _ := strings.Cut(path, "?")
	return p
}

// redactURL removes the query from the URL of the *url.Error in err. The HTTP client puts the full request URL in
// its errors, and a $filter in the query can hold secret values.
func redactURL(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		uerr.URL = withoutQuery(uerr.URL)
	}
	return err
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
