package model

import (
	"fmt"
	"net"
	"strings"
)

// IP is an address entity. The dedup key is the normalized address: both
// IPv4 and IPv6 are canonicalized through net.IP (compressed IPv6, dotted
// quad for v4-mapped forms), so spellings that denote the same address share
// one key. It has no parent.
type IP struct {
	addr string
}

// NewIP validates raw address input and builds an IP entity. The reference
// only trims the string and lets PostgreSQL normalize; this package must
// normalize on its own (the store is SQLite), so a non-address is an error
// naming the field, with the same remedy hint as the reference guard: a
// hostname belongs in a subdomain entity, not here.
func NewIP(ip string) (*IP, error) {
	s := strings.TrimSpace(ip)
	if s == "" {
		return nil, fmt.Errorf("ip 为空：IP 实体需要一个非空地址")
	}
	parsed := net.ParseIP(s)
	if parsed == nil {
		return nil, fmt.Errorf("ip %q：不是合法的 IPv4/IPv6 地址；若是主机名，请改用子域名实体并填 domain", ip)
	}
	return &IP{addr: parsed.String()}, nil
}

func (i *IP) Type() Type     { return TypeIP }
func (i *IP) Key() string    { return i.addr }
func (i *IP) Parent() Entity { return nil }
func (i *IP) Addr() string   { return i.addr }
