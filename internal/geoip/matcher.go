package geoip

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"

	"go4.org/netipx"
	"google.golang.org/protobuf/proto"

	"github.com/v2fly/v2ray-core/v5/app/router/routercommon"
)

// Matcher answers whether an IP belongs to mainland China CIDRs from cn.dat.
type Matcher struct {
	ip4 *netipx.IPSet
	ip6 *netipx.IPSet
}

// LoadCNDat reads v2fly geoip cn.dat (GeoIPList protobuf) and builds a matcher
// from all entries whose country code is "cn" (merged). If no "cn" entry exists,
// all CIDRs from all entries are merged (compatible with single-list cn.dat).
func LoadCNDat(path string) (*Matcher, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cn.dat: %w", err)
	}
	var list routercommon.GeoIPList
	if err := proto.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse cn.dat GeoIPList: %w", err)
	}
	var cidrs []*routercommon.CIDR
	for _, e := range list.GetEntry() {
		if e == nil {
			continue
		}
		if strings.EqualFold(e.GetCountryCode(), "cn") {
			cidrs = append(cidrs, e.GetCidr()...)
		}
	}
	if len(cidrs) == 0 {
		for _, e := range list.GetEntry() {
			if e != nil {
				cidrs = append(cidrs, e.GetCidr()...)
			}
		}
	}
	if len(cidrs) == 0 {
		return nil, fmt.Errorf("cn.dat contains no CIDR entries")
	}
	m := &Matcher{}
	if err := m.initFromCIDRs(cidrs); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Matcher) initFromCIDRs(cidrs []*routercommon.CIDR) error {
	var b4, b6 netipx.IPSetBuilder
	for _, cidr := range cidrs {
		if cidr == nil {
			continue
		}
		netaddrIP, ok := netip.AddrFromSlice(cidr.GetIp())
		if !ok {
			return fmt.Errorf("invalid IP in cn.dat: %v", cidr.GetIp())
		}
		netaddrIP = netaddrIP.Unmap()
		pfx := netip.PrefixFrom(netaddrIP, int(cidr.GetPrefix()))
		switch {
		case netaddrIP.Is4():
			b4.AddPrefix(pfx)
		case netaddrIP.Is6():
			b6.AddPrefix(pfx)
		}
	}
	var err error
	m.ip4, err = b4.IPSet()
	if err != nil {
		return err
	}
	m.ip6, err = b6.IPSet()
	if err != nil {
		return err
	}
	return nil
}

// Contains reports whether ip is inside the loaded CN CIDR set.
func (m *Matcher) Contains(ip net.IP) bool {
	if m == nil {
		return false
	}
	nip, ok := netipx.FromStdIP(ip)
	if !ok {
		return false
	}
	if nip.Is4() {
		if m.ip4 == nil {
			return false
		}
		return m.ip4.Contains(nip)
	}
	if m.ip6 == nil {
		return false
	}
	return m.ip6.Contains(nip)
}
