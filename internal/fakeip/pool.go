package fakeip

import (
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"
)

// Decision labels how the chosen DNS path should be used by the VPN stack.
type Decision string

const (
	Direct Decision = "DIRECT_DNS"
	Proxy  Decision = "PROXY_DNS"
)

// Mapping stores fake address metadata for the control plane / tunnel.
type Mapping struct {
	Domain      string    `json:"domain"`
	RealIPs     []string  `json:"real_ips"`
	Decision    Decision  `json:"decision"`
	InGeositeCN bool      `json:"in_geosite_cn,omitempty"`
	Record      string    `json:"record"` // A or AAAA
	Expires     time.Time `json:"expires"`
	Fake        string    `json:"fake"`
}

type cacheEntry struct {
	fake    netip.Addr
	expires time.Time
}

// 198.18.0.2 .. 198.19.255.254 (198.18.0.0/15 usable range for fake-ip stacks)
const ipv4Min = 0xc6120002 // 198.18.0.2
const ipv4Max = 0xc613fffe // 198.19.255.254

// Pool hands out stable fake addresses per (name,qtype) until TTL expiry.
type Pool struct {
	mu       sync.Mutex
	byKey    map[string]cacheEntry // fqdn|A or fqdn|AAAA
	mappings map[netip.Addr]Mapping

	v4Seq    uint32
	v6Cursor uint64
	v6Base   [16]byte
}

func New() *Pool {
	return &Pool{
		byKey:    make(map[string]cacheEntry),
		mappings: make(map[netip.Addr]Mapping),
		v6Base:   [...]byte{0xfc, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02},
	}
}

func (p *Pool) key(fqdn, qtype string) string {
	return fqdn + "|" + qtype
}

func u32ToAddr(u uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{
		byte(u >> 24),
		byte(u >> 16),
		byte(u >> 8),
		byte(u),
	})
}

// nextIPv4Locked picks next unused IPv4 in range; must hold p.mu.
func (p *Pool) nextIPv4Locked() (netip.Addr, error) {
	span := uint32(ipv4Max-ipv4Min) + 1
	for i := uint32(0); i < span; i++ {
		u := ipv4Min + ((p.v4Seq + i) % span)
		addr := u32ToAddr(u)
		if _, used := p.mappings[addr]; !used {
			p.v4Seq = (p.v4Seq + i + 1) % span
			return addr, nil
		}
	}
	return netip.Addr{}, fmt.Errorf("fake-ip ipv4 pool exhausted")
}

func (p *Pool) nextIPv6Locked() netip.Addr {
	var b [16]byte
	copy(b[:], p.v6Base[:])
	p.v6Cursor++
	b[15] = byte(p.v6Cursor)
	b[14] = byte(p.v6Cursor >> 8)
	b[13] = byte(p.v6Cursor >> 16)
	b[12] = byte(p.v6Cursor >> 24)
	b[11] = byte(p.v6Cursor >> 32)
	b[10] = byte(p.v6Cursor >> 40)
	return netip.AddrFrom16(b)
}

// Assign returns a fake address for fqdn+qtype, reusing cache when valid.
func (p *Pool) Assign(fqdn, qtype string, ttl uint32, m Mapping) (netip.Addr, error) {
	now := time.Now()
	exp := now.Add(ttlToDuration(ttl))

	p.mu.Lock()
	defer p.mu.Unlock()

	k := p.key(fqdn, qtype)
	if e, ok := p.byKey[k]; ok {
		if e.expires.After(now) {
			if old, ok2 := p.mappings[e.fake]; ok2 {
				old.RealIPs = m.RealIPs
				old.Decision = m.Decision
				old.InGeositeCN = m.InGeositeCN
				old.Expires = exp
				old.Record = m.Record
				p.mappings[e.fake] = old
			}
			return e.fake, nil
		}
		delete(p.mappings, e.fake)
	}

	var fake netip.Addr
	var err error
	switch qtype {
	case "A":
		fake, err = p.nextIPv4Locked()
	case "AAAA":
		fake = p.nextIPv6Locked()
	default:
		return netip.Addr{}, fmt.Errorf("unsupported qtype %s", qtype)
	}
	if err != nil {
		return netip.Addr{}, err
	}
	m.Fake = fake.String()
	m.Expires = exp
	p.byKey[k] = cacheEntry{fake: fake, expires: exp}
	p.mappings[fake] = m
	return fake, nil
}

func ttlToDuration(ttl uint32) time.Duration {
	if ttl == 0 {
		return 120 * time.Second
	}
	if ttl > 3600 {
		return 3600 * time.Second
	}
	return time.Duration(ttl) * time.Second
}

// Snapshot returns a copy of current mappings.
func (p *Pool) Snapshot() []Mapping {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Mapping, 0, len(p.mappings))
	now := time.Now()
	for _, m := range p.mappings {
		if now.Before(m.Expires) {
			out = append(out, m)
		}
	}
	return out
}

// RemoveExpired drops expired mappings (call from a periodic GC).
func (p *Pool) RemoveExpired() {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for fa, m := range p.mappings {
		if !now.Before(m.Expires) {
			delete(p.mappings, fa)
			delete(p.byKey, p.key(m.Domain, m.Record))
		}
	}
}

// FakeToReals is a helper for tests / VPN: resolve fake to real IPs if known.
func (p *Pool) FakeToReals(fake net.IP) ([]net.IP, Decision, bool) {
	addr, ok := netip.AddrFromSlice(fake)
	if !ok {
		return nil, "", false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.mappings[addr]
	if !ok || !time.Now().Before(m.Expires) {
		return nil, "", false
	}
	reals := make([]net.IP, 0, len(m.RealIPs))
	for _, s := range m.RealIPs {
		ip := net.ParseIP(s)
		if ip != nil {
			reals = append(reals, ip)
		}
	}
	return reals, m.Decision, true
}
