package pine

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var filterLiteral = regexp.MustCompile(`'((?:[^']|'')*)'`)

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

// bodyWithoutFilterValues returns the body of an error response, or a note instead when the body repeats a quoted
// value of the request's $filter. Pine can echo the filter in an error, and a filter value can be a secret.
func bodyWithoutFilterValues(path, body string) string {
	_, rawQuery, _ := strings.Cut(path, "?")
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "(the response body is hidden, because the request query cannot be read)"
	}
	for _, m := range filterLiteral.FindAllStringSubmatch(query.Get("$filter"), -1) {
		if value := strings.ReplaceAll(m[1], "''", "'"); value != "" && (strings.Contains(body, value) || strings.Contains(body, m[1])) {
			return "(the response body is hidden, because it repeats a filter value)"
		}
	}
	return body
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
