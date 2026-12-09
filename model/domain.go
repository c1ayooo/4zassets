package model

import (
	"fmt"
	"net"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
)

// DomainKey normalizes a domain name: trim surrounding spaces, lowercase,
// strip one trailing dot, convert labels containing non-ASCII to punycode,
// then check every label (non-empty, at most 63 characters, only ASCII
// letters, digits, hyphens and underscores). IDN names therefore share one
// key with their xn-- spelling. The checks run after conversion, so a
// unicode label that punycodes past the length limit is caught too. An empty
// input normalizes to "" — constructors turn that into their own error.
func DomainKey(fqdn string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(fqdn)), ".")
	if d == "" {
		return "", nil
	}
	if strings.ContainsFunc(d, func(r rune) bool { return r > unicode.MaxASCII }) {
		labels := strings.Split(d, ".")
		for i, label := range labels {
			if strings.ContainsFunc(label, func(r rune) bool { return r > unicode.MaxASCII }) {
				ace, err := ToPunycodeLabel(label)
				if err != nil {
					return "", fmt.Errorf("含非 ASCII 字符，转 punycode 失败：%v", err)
				}
				labels[i] = ace
			}
		}
		d = strings.Join(labels, ".")
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" {
			return "", fmt.Errorf("存在空标签")
		}
		if len(label) > 63 {
			return "", fmt.Errorf("标签 %q 超过 63 个字符", label)
		}
		for _, r := range label {
			if !isDomainLabelChar(r) {
				return "", fmt.Errorf("标签 %q 含非法字符 %q", label, string(r))
			}
		}
	}
	return d, nil
}

func isDomainLabelChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}

// RootDomain is a registrable domain entity. The dedup key is the normalized
// domain; it has no parent.
type RootDomain struct {
	domain string
}

// NewRootDomain validates raw domain input and builds a root domain entity.
// The constructor does not reduce a subdomain to its registrable domain and
// does not check eTLD+1 status: whatever non-empty domain comes in is kept,
// so callers must pass the registrable domain themselves. An IP literal is
// rejected — addresses belong to the IP entity.
func NewRootDomain(domain string) (*RootDomain, error) {
	d, err := DomainKey(domain)
	if err != nil {
		return nil, fmt.Errorf("domain %q：%v", domain, err)
	}
	if d == "" {
		return nil, fmt.Errorf("domain 为空：根域名需要一个非空域名")
	}
	if net.ParseIP(d) != nil {
		return nil, fmt.Errorf("domain %q：是 IP 地址，应登记为 IP 实体而不是根域名", d)
	}
	return &RootDomain{domain: d}, nil
}

func (r *RootDomain) Type() Type     { return TypeRootDomain }
func (r *RootDomain) Key() string    { return r.domain }
func (r *RootDomain) Parent() Entity { return nil }
func (r *RootDomain) Domain() string { return r.domain }

// Subdomain is a domain strictly below its registrable domain. The dedup key
// is the normalized domain plus the record type; the parent is the root
// domain computed from the public suffix list.
type Subdomain struct {
	domain       string
	recordType   string
	recordValues []string
	parent       *RootDomain
}

// NewSubdomain validates raw subdomain input and builds a subdomain entity.
// The record type participates in the dedup key exactly as given (uppercase
// "A" and lowercase "a" are different keys, matching the reference storage);
// it may be empty. Record values are descriptive and kept as given.
//
// A name that is itself a public suffix ("com", "localhost") is not a
// subdomain; a name that already is its own registrable domain
// ("example.com", "myserver.local") is not a subdomain either — both come
// back as errors so the caller picks the right constructor instead of the
// model guessing.
func NewSubdomain(domain, recordType string, recordValues []string) (*Subdomain, error) {
	d, err := DomainKey(domain)
	if err != nil {
		return nil, fmt.Errorf("domain %q：%v", domain, err)
	}
	if d == "" {
		return nil, fmt.Errorf("domain 为空：子域名需要一个非空域名")
	}
	if net.ParseIP(d) != nil {
		return nil, fmt.Errorf("domain %q：是 IP 地址，不是子域名", d)
	}
	ps, _ := publicsuffix.PublicSuffix(d)
	if ps == d {
		return nil, fmt.Errorf("domain %q：本身是一个公共后缀，不是子域名", d)
	}
	root, err := publicsuffix.EffectiveTLDPlusOne(d)
	if err != nil || root == "" {
		return nil, fmt.Errorf("domain %q：无法按公共后缀列表判定上级域名", d)
	}
	if root == d {
		return nil, fmt.Errorf("domain %q：已经是根域名（%s），不是子域名", d, root)
	}
	return &Subdomain{
		domain:       d,
		recordType:   recordType,
		recordValues: recordValues,
		parent:       &RootDomain{domain: root},
	}, nil
}

func (s *Subdomain) Type() Type             { return TypeSubdomain }
func (s *Subdomain) Key() string            { return s.domain + "|" + s.recordType }
func (s *Subdomain) Parent() Entity         { return s.parent }
func (s *Subdomain) Domain() string         { return s.domain }
func (s *Subdomain) RecordType() string     { return s.recordType }
func (s *Subdomain) RecordValues() []string { return s.recordValues }

// hostParentEntity classifies a normalized host name for the parent of a
// service or endpoint: an IP literal hangs under its IP entity, a real
// subdomain hangs under its Subdomain entity, and everything else (apex,
// public suffix, unclassifiable name) hangs under its RootDomain entity —
// the same best-effort fallback the reference uses in RootDomain() and
// linkHostAssets().
func hostParentEntity(host string) Entity {
	if ip := net.ParseIP(host); ip != nil {
		return &IP{addr: ip.String()}
	}
	ps, _ := publicsuffix.PublicSuffix(host)
	if ps != host {
		if root, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && root != "" && root != host {
			return &Subdomain{domain: host, parent: &RootDomain{domain: root}}
		}
	}
	return &RootDomain{domain: host}
}
