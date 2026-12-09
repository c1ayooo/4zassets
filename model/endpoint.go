package model

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var (
	reNumeric = regexp.MustCompile(`^\d+$`)
	reUUID    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	reHex     = regexp.MustCompile(`^[0-9a-fA-F]{16,}$`)
	reLong    = regexp.MustCompile(`^[A-Za-z0-9_-]{24,}$`)
)

// TemplatePath collapses high-cardinality path segments into placeholders so
// the endpoint set is not flooded by instances: /user/123 -> /user/{id}.
// Ported unchanged from the reference (same regexes, same precedence).
func TemplatePath(path string) string {
	if path == "" {
		return "/"
	}
	segs := strings.Split(path, "/")
	for i, s := range segs {
		switch {
		case s == "":
			continue
		case reNumeric.MatchString(s):
			segs[i] = "{id}"
		case reUUID.MatchString(s):
			segs[i] = "{uuid}"
		case reHex.MatchString(s):
			segs[i] = "{hex}"
		case reLong.MatchString(s):
			segs[i] = "{token}"
		}
	}
	return strings.Join(segs, "/")
}

// Endpoint is an endpoint entity. The dedup key is the URL origin plus the
// templated path and the uppercased method; the query string is excluded so
// parameterized calls collapse onto one endpoint. The origin renders the
// scheme's default port away — the same spelling as Service.URL() — so the
// two spellings of a default-port URL are one endpoint under one service.
type Endpoint struct {
	method   string
	origin   string // normalized base URL: scheme://host[:port], default port omitted
	rawPath  string // escaped path as parsed
	template string // path with high-cardinality segments folded
	parent   *Service
}

// NewEndpoint validates a raw URL plus method and builds an endpoint entity.
// The method is uppercased; the path keeps its escaping as parsed, and the
// query string is dropped from the identity — the reference's older graph
// keys also identified endpoints by templated path only.
func NewEndpoint(rawURL, method string) (*Endpoint, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, fmt.Errorf("url 为空：端点需要一个 URL")
	}
	if strings.TrimSpace(method) == "" {
		return nil, fmt.Errorf("method 为空：端点需要一个 HTTP 方法")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("url %q：无法解析（%v）", rawURL, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("url %q：缺少协议或主机名", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	origin := baseURL(scheme, strings.ToLower(u.Hostname()), defaultPort(scheme, u.Port()))
	path := u.EscapedPath()
	svc, err := NewHTTPService(origin)
	if err != nil {
		return nil, err // unreachable: origin passed the checks above
	}
	return &Endpoint{
		method:   strings.ToUpper(method),
		origin:   origin,
		rawPath:  path,
		template: TemplatePath(path),
		parent:   svc,
	}, nil
}

func (e *Endpoint) Type() Type     { return TypeEndpoint }
func (e *Endpoint) Parent() Entity { return e.parent }

// Key returns "<origin><templated path>|<METHOD>". A missing path counts as
// "/", so "https://x.com" and "https://x.com/" share a key; a trailing
// slash on a deeper path still distinguishes the two spellings.
func (e *Endpoint) Key() string {
	return e.origin + e.template + "|" + e.method
}

func (e *Endpoint) Method() string { return e.method }
func (e *Endpoint) Origin() string { return e.origin }

// Path returns the escaped path as parsed, "" when the URL had none.
func (e *Endpoint) Path() string { return e.rawPath }

// Template returns the templated path with high-cardinality segments folded.
func (e *Endpoint) Template() string { return e.template }
