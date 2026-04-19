package geosite

import (
	"fmt"
	"os"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/v2fly/v2ray-core/v5/app/router/routercommon"
	"github.com/v2fly/v2ray-core/v5/common/strmatcher"
)

// Matcher matches domains against a geosite list (e.g. "cn" from dlc.dat).
type Matcher struct {
	m strmatcher.IndexMatcher
}

func domainToMatcher(domain *routercommon.Domain) (strmatcher.Matcher, error) {
	var t strmatcher.Type
	switch domain.GetType() {
	case routercommon.Domain_Plain:
		t = strmatcher.Substr
	case routercommon.Domain_Regex:
		t = strmatcher.Regex
	case routercommon.Domain_RootDomain:
		t = strmatcher.Domain
	case routercommon.Domain_Full:
		t = strmatcher.Full
	default:
		return nil, fmt.Errorf("unsupported domain type %v", domain.GetType())
	}
	return t.New(domain.GetValue())
}

// LoadList loads dlc.dat (GeoSiteList) and builds a matcher for listName (e.g. "cn").
func LoadList(path, listName string) (*Matcher, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read geosite: %w", err)
	}
	var siteList routercommon.GeoSiteList
	if err := proto.Unmarshal(raw, &siteList); err != nil {
		return nil, fmt.Errorf("parse dlc.dat GeoSiteList: %w", err)
	}
	var domains []*routercommon.Domain
	for _, e := range siteList.GetEntry() {
		if e == nil {
			continue
		}
		if strings.EqualFold(e.GetCountryCode(), listName) {
			domains = append(domains, e.GetDomain()...)
			break
		}
	}
	if len(domains) == 0 {
		return nil, fmt.Errorf("geosite list %q not found in %s", listName, path)
	}
	idx := strmatcher.NewMphIndexMatcher()
	for _, d := range domains {
		m, err := domainToMatcher(d)
		if err != nil {
			continue
		}
		idx.Add(m)
	}
	if idx.Size() == 0 {
		return nil, fmt.Errorf("geosite list %q produced zero matchers", listName)
	}
	if err := idx.Build(); err != nil {
		return nil, err
	}
	return &Matcher{m: idx}, nil
}

// Match reports whether fqdn (with trailing dot) matches the loaded list.
func (g *Matcher) Match(fqdn string) bool {
	if g == nil || g.m == nil {
		return false
	}
	return g.m.MatchAny(fqdn)
}
