package types

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// parseHTTPURL parses and validates an HTTP(S) URL according to the requested guarantees.
func parseHTTPURL(raw string, requireHTTPS, allowQueryAndFragment bool) (url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return url.URL{}, errors.New("URL is empty")
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return url.URL{}, fmt.Errorf("invalid URL %q: %w", raw, err)
	}

	u.Scheme = strings.ToLower(u.Scheme)
	if requireHTTPS {
		if u.Scheme != "https" {
			return url.URL{}, fmt.Errorf("URL %q must use https scheme", raw)
		}
	} else if u.Scheme != "http" && u.Scheme != "https" {
		return url.URL{}, fmt.Errorf("URL %q must use http or https scheme", raw)
	}

	if u.Opaque != "" {
		return url.URL{}, fmt.Errorf("URL %q must not be opaque", raw)
	}

	if u.Hostname() == "" {
		return url.URL{}, fmt.Errorf("URL %q is missing a host", raw)
	}

	if strings.HasSuffix(u.Host, ":") {
		return url.URL{}, fmt.Errorf("URL %q has empty port", raw)
	}

	if portStr := u.Port(); portStr != "" {
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return url.URL{}, fmt.Errorf("URL %q has invalid port %q", raw, portStr)
		}
	}

	if u.User != nil {
		return url.URL{}, fmt.Errorf("URL %q must not contain userinfo", raw)
	}

	if !allowQueryAndFragment {
		if u.RawQuery != "" || u.ForceQuery {
			return url.URL{}, fmt.Errorf("URL %q must not contain a query", raw)
		}
		if u.Fragment != "" || u.RawFragment != "" || strings.Contains(trimmed, "#") {
			return url.URL{}, fmt.Errorf("URL %q must not contain a fragment", raw)
		}
		trimTrailingSlashes(u)
	}

	return *u, nil
}

func trimTrailingSlashes(u *url.URL) {
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	if u.RawPath == u.Path {
		u.RawPath = ""
	}
}

func appendSegment(u url.URL, segment string) url.URL {
	escaped := url.PathEscape(segment)
	baseEscaped := strings.TrimRight(u.EscapedPath(), "/")
	u.Path = strings.TrimRight(u.Path, "/") + "/" + segment
	wantEscaped := baseEscaped + "/" + escaped
	u.RawPath = ""
	if u.EscapedPath() != wantEscaped {
		u.RawPath = wantEscaped
	}
	return u
}

// BaseURL is an immutable, validated HTTP(S) base URL without userinfo, query, or fragment.
// Its path is normalized without trailing slashes.
type BaseURL struct {
	u url.URL
}

// ParseBaseURL parses and validates an http or https base URL.
func ParseBaseURL(raw string) (BaseURL, error) {
	u, err := parseHTTPURL(raw, false, false)
	if err != nil {
		return BaseURL{}, err
	}
	return BaseURL{u: u}, nil
}

// ParseHTTPSBaseURL parses and validates an https base URL.
func ParseHTTPSBaseURL(raw string) (BaseURL, error) {
	u, err := parseHTTPURL(raw, true, false)
	if err != nil {
		return BaseURL{}, err
	}
	return BaseURL{u: u}, nil
}

// MustParseBaseURL parses an http or https base URL and panics on error.
func MustParseBaseURL(raw string) BaseURL {
	b, err := ParseBaseURL(raw)
	if err != nil {
		panic(err)
	}
	return b
}

// MustParseHTTPSBaseURL parses an https base URL and panics on error.
func MustParseHTTPSBaseURL(raw string) BaseURL {
	b, err := ParseHTTPSBaseURL(raw)
	if err != nil {
		panic(err)
	}
	return b
}

// IsZero reports whether b is the zero value.
func (b BaseURL) IsZero() bool { return b.u.Scheme == "" && b.u.Host == "" }

// IsHTTPS reports whether b uses the https scheme.
func (b BaseURL) IsHTTPS() bool { return b.u.Scheme == "https" }

// Scheme returns the URL scheme (lowercase "http" or "https").
func (b BaseURL) Scheme() string { return b.u.Scheme }

// Host returns the host or host:port.
func (b BaseURL) Host() string { return b.u.Host }

// Hostname returns the host without any port number.
func (b BaseURL) Hostname() string { return b.u.Hostname() }

// Port returns the port number, or empty string if unspecified.
func (b BaseURL) Port() string { return b.u.Port() }

// Path returns the normalized path without trailing slashes.
func (b BaseURL) Path() string { return b.u.Path }

// String returns the formatted URL string, or empty string for the zero value.
func (b BaseURL) String() string {
	if b.IsZero() {
		return ""
	}
	return b.u.String()
}

// URL returns a fresh *url.URL copy safe for callers to mutate.
func (b BaseURL) URL() *url.URL {
	cp := b.u
	return &cp
}

// RequestURL converts b into a RequestURL with the same scheme, host, and path.
func (b BaseURL) RequestURL() RequestURL {
	return RequestURL{u: b.u}
}

// JoinPath returns a new BaseURL with elem joined onto the path and trailing slashes trimmed.
func (b BaseURL) JoinPath(elem ...string) BaseURL {
	if b.IsZero() {
		return BaseURL{}
	}
	if len(elem) == 0 {
		return b
	}
	joined := b.u.JoinPath(elem...)
	trimTrailingSlashes(joined)
	return BaseURL{u: *joined}
}

// JoinSegment returns a new BaseURL with a single escaped path segment appended.
func (b BaseURL) JoinSegment(segment string) BaseURL {
	if b.IsZero() {
		return BaseURL{}
	}
	if segment == "" {
		return b
	}
	return BaseURL{u: appendSegment(b.u, segment)}
}

// WithQuery returns a RequestURL with its query replaced by q.
func (b BaseURL) WithQuery(q url.Values) RequestURL {
	return b.RequestURL().WithQuery(q)
}

// AddQuery returns a RequestURL with key=value appended to its query parameters.
func (b BaseURL) AddQuery(key, value string) RequestURL {
	return b.RequestURL().AddQuery(key, value)
}

// SetQuery returns a RequestURL with query parameter key set to value.
func (b BaseURL) SetQuery(key, value string) RequestURL {
	return b.RequestURL().SetQuery(key, value)
}

// MarshalText implements encoding.TextMarshaler.
func (b BaseURL) MarshalText() ([]byte, error) {
	return []byte(b.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
// Empty or whitespace-only text decodes to the zero BaseURL.
func (b *BaseURL) UnmarshalText(text []byte) error {
	if strings.TrimSpace(string(text)) == "" {
		*b = BaseURL{}
		return nil
	}
	parsed, err := ParseBaseURL(string(text))
	if err != nil {
		return err
	}
	*b = parsed
	return nil
}

// RequestURL is an immutable, validated HTTP(S) URL without userinfo.
// Unlike BaseURL, it may carry query parameters and a fragment.
type RequestURL struct {
	u url.URL
}

// ParseRequestURL parses and validates an http or https URL that may include a query or fragment.
func ParseRequestURL(raw string) (RequestURL, error) {
	u, err := parseHTTPURL(raw, false, true)
	if err != nil {
		return RequestURL{}, err
	}
	return RequestURL{u: u}, nil
}

// ParseHTTPSRequestURL parses and validates an https URL that may include a query or fragment.
func ParseHTTPSRequestURL(raw string) (RequestURL, error) {
	u, err := parseHTTPURL(raw, true, true)
	if err != nil {
		return RequestURL{}, err
	}
	return RequestURL{u: u}, nil
}

// MustParseRequestURL parses an http or https RequestURL and panics on error.
func MustParseRequestURL(raw string) RequestURL {
	r, err := ParseRequestURL(raw)
	if err != nil {
		panic(err)
	}
	return r
}

// MustParseHTTPSRequestURL parses an https RequestURL and panics on error.
func MustParseHTTPSRequestURL(raw string) RequestURL {
	r, err := ParseHTTPSRequestURL(raw)
	if err != nil {
		panic(err)
	}
	return r
}

// IsZero reports whether r is the zero value.
func (r RequestURL) IsZero() bool { return r.u.Scheme == "" && r.u.Host == "" }

// IsHTTPS reports whether r uses the https scheme.
func (r RequestURL) IsHTTPS() bool { return r.u.Scheme == "https" }

// Scheme returns the URL scheme (lowercase "http" or "https").
func (r RequestURL) Scheme() string { return r.u.Scheme }

// Host returns the host or host:port.
func (r RequestURL) Host() string { return r.u.Host }

// Hostname returns the host without any port number.
func (r RequestURL) Hostname() string { return r.u.Hostname() }

// Port returns the port number, or empty string if unspecified.
func (r RequestURL) Port() string { return r.u.Port() }

// Path returns the URL path.
func (r RequestURL) Path() string { return r.u.Path }

// RawQuery returns the encoded query string without '?'.
func (r RequestURL) RawQuery() string { return r.u.RawQuery }

// Fragment returns the URL fragment without '#'.
func (r RequestURL) Fragment() string { return r.u.Fragment }

// Query parses RawQuery and returns the corresponding values.
func (r RequestURL) Query() url.Values { return r.u.Query() }

// String returns the formatted URL string, or empty string for the zero value.
func (r RequestURL) String() string {
	if r.IsZero() {
		return ""
	}
	return r.u.String()
}

// URL returns a fresh *url.URL copy safe for callers to mutate.
func (r RequestURL) URL() *url.URL {
	cp := r.u
	return &cp
}

// BaseURL returns a BaseURL with any query, fragment, and trailing slashes removed.
func (r RequestURL) BaseURL() BaseURL {
	if r.IsZero() {
		return BaseURL{}
	}
	cp := r.u
	cp.RawQuery = ""
	cp.ForceQuery = false
	cp.Fragment = ""
	cp.RawFragment = ""
	trimTrailingSlashes(&cp)
	return BaseURL{u: cp}
}

// JoinPath returns a new RequestURL with elem joined onto the path.
func (r RequestURL) JoinPath(elem ...string) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	if len(elem) == 0 {
		return r
	}
	joined := r.u.JoinPath(elem...)
	return RequestURL{u: *joined}
}

// JoinSegment returns a new RequestURL with a single escaped path segment appended.
func (r RequestURL) JoinSegment(segment string) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	if segment == "" {
		return r
	}
	return RequestURL{u: appendSegment(r.u, segment)}
}

// WithQuery returns a new RequestURL with its query replaced by q.
func (r RequestURL) WithQuery(q url.Values) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	cp := r.u
	cp.RawQuery = q.Encode()
	cp.ForceQuery = false
	return RequestURL{u: cp}
}

// AddQuery returns a new RequestURL with key=value appended to its query parameters.
func (r RequestURL) AddQuery(key, value string) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	q := r.u.Query()
	q.Add(key, value)
	return r.WithQuery(q)
}

// SetQuery returns a new RequestURL with query parameter key set to value.
func (r RequestURL) SetQuery(key, value string) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	q := r.u.Query()
	q.Set(key, value)
	return r.WithQuery(q)
}

// DelQuery returns a new RequestURL with query parameter key removed.
func (r RequestURL) DelQuery(key string) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	q := r.u.Query()
	q.Del(key)
	return r.WithQuery(q)
}

// WithFragment returns a new RequestURL with its fragment set to fragment.
func (r RequestURL) WithFragment(fragment string) RequestURL {
	if r.IsZero() {
		return RequestURL{}
	}
	cp := r.u
	cp.Fragment = fragment
	cp.RawFragment = ""
	return RequestURL{u: cp}
}

// MarshalText implements encoding.TextMarshaler.
func (r RequestURL) MarshalText() ([]byte, error) {
	return []byte(r.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
// Empty or whitespace-only text decodes to the zero RequestURL.
func (r *RequestURL) UnmarshalText(text []byte) error {
	if strings.TrimSpace(string(text)) == "" {
		*r = RequestURL{}
		return nil
	}
	parsed, err := ParseRequestURL(string(text))
	if err != nil {
		return err
	}
	*r = parsed
	return nil
}
