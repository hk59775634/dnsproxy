package resolver

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"

	"dnsproxy/internal/fakeip"
	"dnsproxy/internal/geoip"
	"dnsproxy/internal/geosite"
)

// Engine performs dual-upstream resolution and optional fake-ip wrapping.
type Engine struct {
	CN             string
	OS             string
	Timeout        time.Duration
	Matcher        *geoip.Matcher
	Geosite        *geosite.Matcher
	GeositeBoost   bool // if true and geosite matches cn list, trust CN upstream when it returns any A/AAAA
	Fake           *fakeip.Pool
	FakeMode       bool
}

// Resolve builds a response for req (UDP/TCP server sets response Id).
func (e *Engine) Resolve(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	if len(req.Question) == 0 {
		m := new(dns.Msg)
		m.SetReply(req)
		m.Rcode = dns.RcodeFormatError
		return m, nil
	}
	qn := req.Question[0]
	fqdn := qn.Name
	qtype := qn.Qtype

	if qtype != dns.TypeA && qtype != dns.TypeAAAA {
		return e.forward(ctx, e.OS, fqdn, qtype, req)
	}

	cnMsg, osMsg, err := e.parallel(ctx, fqdn, qtype)
	if err != nil {
		return nil, err
	}

	var chosen *dns.Msg
	var decision fakeip.Decision

	hasCN := cnMsg != nil && cnMsg.Rcode == dns.RcodeSuccess
	hasOS := osMsg != nil && osMsg.Rcode == dns.RcodeSuccess

	var cnIPs []net.IP
	if hasCN {
		cnIPs = collectIPs(cnMsg, qtype)
	}
	cnMainlandIP := false
	for _, ip := range cnIPs {
		if e.Matcher.Contains(ip) {
			cnMainlandIP = true
			break
		}
	}
	qNorm := strings.TrimSuffix(strings.ToLower(fqdn), ".")
	inGeo := e.Geosite != nil && e.Geosite.Match(qNorm)
	cnMainland := cnMainlandIP
	if e.GeositeBoost && inGeo && len(cnIPs) > 0 {
		cnMainland = true
	}

	switch {
	case hasCN && cnMainland:
		chosen = cnMsg
		decision = fakeip.Direct
	case hasOS:
		chosen = osMsg
		decision = fakeip.Proxy
	case hasCN:
		chosen = cnMsg
		decision = fakeip.Proxy
	default:
		m := new(dns.Msg)
		m.SetReply(req)
		m.Rcode = dns.RcodeServerFailure
		return m, nil
	}

	if !e.FakeMode || e.Fake == nil {
		out := chosen.Copy()
		out.SetReply(req)
		return out, nil
	}

	return e.wrapFake(req, fqdn, qtype, chosen, decision, inGeo)
}

func (e *Engine) parallel(ctx context.Context, fqdn string, qtype uint16) (cnMsg, osMsg *dns.Msg, err error) {
	ctx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()

	type tagged struct {
		msg *dns.Msg
		err error
		tag string
	}
	ch := make(chan tagged, 2)
	client := &dns.Client{Net: "udp", Timeout: e.Timeout}

	send := func(server, tag string) {
		q := new(dns.Msg)
		q.SetQuestion(fqdn, qtype)
		q.RecursionDesired = true
		r, _, err := client.ExchangeContext(ctx, q, server)
		ch <- tagged{r, err, tag}
	}

	go send(e.CN, "cn")
	go send(e.OS, "os")

	var gotCN, gotOS *dns.Msg
	for i := 0; i < 2; i++ {
		t := <-ch
		if t.err != nil {
			if t.tag == "cn" {
				gotCN = nil
			} else {
				gotOS = nil
			}
			continue
		}
		if t.tag == "cn" {
			gotCN = t.msg
		} else {
			gotOS = t.msg
		}
	}
	return gotCN, gotOS, nil
}

func (e *Engine) forward(ctx context.Context, server, fqdn string, qtype uint16, req *dns.Msg) (*dns.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()
	client := &dns.Client{Net: "udp", Timeout: e.Timeout}
	q := req.Copy()
	q.Question = []dns.Question{{Name: fqdn, Qtype: qtype, Qclass: dns.ClassINET}}
	q.RecursionDesired = true
	r, _, err := client.ExchangeContext(ctx, q, server)
	if err != nil {
		m := new(dns.Msg)
		m.SetReply(req)
		m.Rcode = dns.RcodeServerFailure
		return m, nil
	}
	r.SetReply(req)
	return r, nil
}

func collectIPs(m *dns.Msg, qtype uint16) []net.IP {
	var ips []net.IP
	if m == nil {
		return ips
	}
	for _, a := range m.Answer {
		switch qtype {
		case dns.TypeA:
			if ar, ok := a.(*dns.A); ok {
				ips = append(ips, ar.A)
			}
		case dns.TypeAAAA:
			if ar, ok := a.(*dns.AAAA); ok {
				ips = append(ips, ar.AAAA)
			}
		}
	}
	return ips
}

func collectIPsStr(m *dns.Msg, qtype uint16) []string {
	ips := collectIPs(m, qtype)
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, ip.String())
	}
	return out
}

func minTTL(m *dns.Msg, def uint32) uint32 {
	if m == nil {
		return def
	}
	var ttl uint32 = 0xffffffff
	for _, a := range m.Answer {
		h := a.Header()
		if h.Ttl < ttl {
			ttl = h.Ttl
		}
	}
	if ttl == 0xffffffff || ttl == 0 {
		return def
	}
	return ttl
}

func (e *Engine) wrapFake(req *dns.Msg, fqdn string, qtype uint16, chosen *dns.Msg, decision fakeip.Decision, inGeo bool) (*dns.Msg, error) {
	out := new(dns.Msg)
	out.SetReply(req)
	out.Authoritative = false
	out.RecursionAvailable = true
	out.Rcode = chosen.Rcode

	qt := "A"
	if qtype == dns.TypeAAAA {
		qt = "AAAA"
	}
	reals := collectIPsStr(chosen, qtype)

	ttl := minTTL(chosen, 60)
	fake, err := e.Fake.Assign(fqdn, qt, ttl, fakeip.Mapping{
		Domain:      fqdn,
		RealIPs:     reals,
		Decision:    decision,
		InGeositeCN: inGeo,
		Record:      qt,
	})
	if err != nil {
		return nil, fmt.Errorf("fake-ip assign: %w", err)
	}

	ipb := fake.AsSlice()
	switch qtype {
	case dns.TypeA:
		rr := &dns.A{
			Hdr: dns.RR_Header{
				Name:   fqdn,
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
				Ttl:    ttl,
			},
			A: net.IPv4(ipb[0], ipb[1], ipb[2], ipb[3]),
		}
		out.Answer = append(out.Answer, rr)
	case dns.TypeAAAA:
		ip := make(net.IP, 16)
		copy(ip, ipb)
		rr := &dns.AAAA{
			Hdr: dns.RR_Header{
				Name:   fqdn,
				Rrtype: dns.TypeAAAA,
				Class:  dns.ClassINET,
				Ttl:    ttl,
			},
			AAAA: ip,
		}
		out.Answer = append(out.Answer, rr)
	}
	return out, nil
}
