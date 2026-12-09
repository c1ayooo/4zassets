package model

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ServiceKind splits the service entity into the two shapes the reference
// distinguishes with the service_type column: an HTTP service identified by
// scheme, host and effective port, and any other service identified by host,
// port and service name.
type ServiceKind string

const (
	ServiceHTTP  ServiceKind = "http"
	ServiceOther ServiceKind = "other"
)

// Service is a service entity. An HTTP service dedups on
// "scheme|host|effective port": the scheme's default port is filled in, so
// an explicit ":80" and an omitted port are the same service, and the path
// and query string do not participate in the identity at all — endpoints
// carry those. Another service dedups on domain-or-IP, port and lowercased
// service name, mirroring the reference partial unique indexes. The parent
// is the corresponding subdomain or IP entity — a domain host hangs under
// its subdomain (or root domain when the host is the apex), an IP host hangs
// under the IP entity.
type Service struct {
	kind   ServiceKind
	scheme string // http only, lowercased
	host   string // http only, lowercased
	domain string // other only
	ip     string // other only
	port   int    // effective port (scheme default filled in); 0 = unknown scheme without an explicit port
	name   string // HTTP/HTTPS/upper(scheme) for http; lowercased name for other
	parent Entity
}

// NewHTTPService validates a raw URL and builds an HTTP service entity. Only
// scheme, host and port are kept: the path and query string of the raw URL
// are not part of a service's identity. The port defaults to the scheme's
// well-known port (443/80); schemes without one keep 0 unless the URL writes
// a port explicitly.
func NewHTTPService(rawURL string) (*Service, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, fmt.Errorf("url 为空：HTTP 服务需要一个 URL")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("url %q：无法解析（%v）", rawURL, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("url %q：缺少协议或主机名", rawURL)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := defaultPort(scheme, u.Port())
	parent := hostParentEntity(host)
	return &Service{
		kind:   ServiceHTTP,
		scheme: scheme,
		host:   host,
		port:   port,
		name:   serviceNameFor(scheme),
		parent: parent,
	}, nil
}

// serviceNameFor maps a scheme to the reference service name: HTTPS/HTTP
// verbatim, otherwise the uppercased scheme.
func serviceNameFor(scheme string) string {
	switch scheme {
	case "https":
		return "HTTPS"
	case "http":
		return "HTTP"
	}
	return strings.ToUpper(scheme)
}

// NewOtherService builds a non-HTTP service entity from raw host, port and
// service name. Exactly the way the reference dedups, at least one of domain
// and ip must be present (both may be given), the port must be in 1-65535,
// and the service name is trimmed and lowercased so "SSH" and "ssh" share a
// key. When both host forms are given the domain side decides the parent.
func NewOtherService(domain, ip string, port int, serviceName string) (*Service, error) {
	d, err := DomainKey(domain)
	if err != nil {
		return nil, fmt.Errorf("domain %q：%v", domain, err)
	}
	addr := strings.TrimSpace(ip)
	if d == "" && addr == "" {
		return nil, fmt.Errorf("domain 与 ip 都为空：非 HTTP 服务需要域名或 IP")
	}
	if addr != "" {
		parsed := net.ParseIP(addr)
		if parsed == nil {
			return nil, fmt.Errorf("ip %q：不是合法的 IPv4/IPv6 地址；若是主机名，请改填 domain 字段", ip)
		}
		addr = parsed.String()
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("port %d：非 HTTP 服务需要 1-65535 范围内的端口号", port)
	}
	// An open port with no identified service is a real state, not an error:
	// the scan facts this library mirrors carry only host:port. The empty
	// name keeps its empty key segment (so a later identified service on the
	// same host:port is a distinct asset by design) and the display label
	// falls back to host:port.
	name := strings.ToLower(strings.TrimSpace(serviceName))
	var parent Entity
	switch {
	case d != "":
		parent = hostParentEntity(d)
	case addr != "":
		parent = &IP{addr: addr}
	}
	return &Service{
		kind:   ServiceOther,
		domain: d,
		ip:     addr,
		port:   port,
		name:   name,
		parent: parent,
	}, nil
}

func (s *Service) Type() Type        { return TypeService }
func (s *Service) Kind() ServiceKind { return s.kind }

// Key returns the dedup key: "scheme|host|effective port" for HTTP services,
// and "domain|ip|port|service_name" (empty fields kept as empty segments)
// for other services, in the same column order as the reference conflict
// clause.
func (s *Service) Key() string {
	if s.kind == ServiceHTTP {
		return s.scheme + "|" + s.host + "|" + strconv.Itoa(s.port)
	}
	return s.domain + "|" + s.ip + "|" + strconv.Itoa(s.port) + "|" + s.name
}
func (s *Service) Parent() Entity { return s.parent }

// URL returns the normalized base URL of an HTTP service — scheme, host and
// an explicitly written port that differs from the scheme default — without
// path or query string. "" for other services.
func (s *Service) URL() string {
	if s.kind != ServiceHTTP {
		return ""
	}
	return baseURL(s.scheme, s.host, s.port)
}

// baseURL renders "scheme://host[:port]" with the scheme's default port
// omitted, so both spellings render identically.
func baseURL(scheme, host string, port int) string {
	base := scheme + "://" + host
	if port != 0 && port != defaultPort(scheme, "") {
		base += ":" + strconv.Itoa(port)
	}
	return base
}

// Scheme returns the lowercased scheme of an HTTP service, "" for others.
func (s *Service) Scheme() string { return s.scheme }

// Host returns the host name of an HTTP service, "" for others.
func (s *Service) Host() string { return s.host }

// Domain returns the normalized domain of a non-HTTP service, "" for HTTP.
func (s *Service) Domain() string { return s.domain }

// IPAddr returns the normalized address of a non-HTTP service, "" for HTTP.
func (s *Service) IPAddr() string { return s.ip }

// Port returns the effective port: for HTTP services the scheme default
// (443/80) when the URL omits it, 0 for schemes without a well-known port
// and no explicit port; for other services the given port.
func (s *Service) Port() int { return s.port }

// ServiceName returns the service name: HTTP/HTTPS (or the uppercased
// scheme) for HTTP services, the lowercased name for other services.
func (s *Service) ServiceName() string { return s.name }

// defaultPort fills in the scheme's well-known port, same as the reference.
func defaultPort(scheme, p string) int {
	if p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	switch scheme {
	case "https":
		return 443
	case "http":
		return 80
	default:
		return 0
	}
}
