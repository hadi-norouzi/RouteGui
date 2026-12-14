package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestDomainPolicyLifecycle(t *testing.T) {
	p, _ := fixture(t)
	records := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")}
	var lookupErr error
	p.domains = domainStore{dir: t.TempDir(), lookup: func(name string) ([]netip.Addr, error) {
		if name != "example.test" {
			t.Fatal(name)
		}
		return records, lookupErr
	}}
	installed := map[string]bool{}
	failOnce := true
	p.host.run = func(cmd ...string) (string, error) {
		switch strings.Join(cmd, " ") {
		case "ip -j -4 route show table 200":
			return `[{"dst":"default","dev":"wan2"}]`, nil
		case "ip -j -4 -N -details rule show priority 1000":
			rows := []row{}
			for ip := range installed {
				rows = append(rows, row{"priority": 1000, "protocol": "242", "src": "all", "dst": ip, "table": "200"})
			}
			raw, _ := json.Marshal(rows)
			return string(raw), nil
		}
		if len(cmd) != 12 || !slices.Equal(cmd[:3], []string{"ip", "-4", "rule"}) || !slices.Equal(cmd[4:7], []string{"priority", "1000", "to"}) || !slices.Equal(cmd[8:], []string{"table", "200", "protocol", "242"}) {
			return "", fmt.Errorf("unexpected command %v", cmd)
		}
		ip := strings.TrimSuffix(cmd[7], "/32")
		switch cmd[3] {
		case "add":
			if ip == "192.0.2.2" && failOnce {
				failOnce = false
				return "", errors.New("temporary failure")
			}
			if installed[ip] {
				t.Fatalf("duplicate add %s", ip)
			}
			installed[ip] = true
		case "del":
			delete(installed, ip)
		default:
			t.Fatal(cmd)
		}
		return "", nil
	}
	fields := map[string]string{"kind": "domain", "domain": "Example.Test.", "table": "200", "priority": "1000"}
	payload := map[string]any{"fields": fields}
	preview := func() {
		res := request(p, "/api/preview", payload, "test", "")
		var plan struct{ Commands [][]string }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &plan) != nil {
			t.Fatal(res)
		}
		payload["commands"] = plan.Commands
	}
	preview()
	if len(payload["commands"].([][]string)) != 2 || len(installed) != 0 {
		t.Fatal(payload)
	}
	p.writable = false
	if res := request(p, "/api/apply", payload, "test", ""); res.Code != 403 {
		t.Fatal(res)
	}
	p.writable = true
	original := records
	records = []netip.Addr{netip.MustParseAddr("192.0.2.3")}
	if res := request(p, "/api/apply", payload, "test", ""); res.Code != 400 || len(installed) != 0 {
		t.Fatal(res)
	}
	records = original
	if res := request(p, "/api/apply", payload, "test", ""); res.Code != 400 || !strings.Contains(res.Body.String(), "policy saved") || len(installed) != 1 {
		t.Fatal(res)
	}
	if err := p.reconcileDomains(); err != nil || len(installed) != 2 {
		t.Fatal(err, installed)
	}
	lookupErr = errors.New("DNS temporarily unavailable")
	if err := p.reconcileDomains(); err == nil || len(installed) != 2 {
		t.Fatal(err, installed)
	}
	lookupErr = nil
	records = []netip.Addr{netip.MustParseAddr("192.0.2.3")}
	if err := p.reconcileDomains(); err != nil || len(installed) != 1 || !installed["192.0.2.3"] {
		t.Fatal(err, installed)
	}
	fields["kind"] = "domain-remove"
	preview()
	if res := request(p, "/api/apply", payload, "test", ""); res.Code != 200 || len(installed) != 0 {
		t.Fatal(res, installed)
	}
	if policies, err := p.domains.load(); err != nil || len(policies) != 0 {
		t.Fatal(err, policies)
	}
}

func TestRejectInvalidDomainAndPriorityConflict(t *testing.T) {
	fields := map[string]string{"priority": "1000", "table": "200"}
	for _, name := range []string{"*.example.test", "https://example.test", "example..test", "192.0.2.1"} {
		fields["domain"] = name
		if _, err := parseDomain(fields); err == nil {
			t.Fatal(name)
		}
	}
	p, _ := fixture(t)
	p.host.run = func(...string) (string, error) {
		return `[{"priority":1000,"protocol":"static","table":"200","dst":"192.0.2.1"}]`, nil
	}
	if _, err := p.domainCommands(domainPolicy{Domain: "example.test", Priority: "1000", Table: "200", Removing: true}, false); err == nil {
		t.Fatal("adopted foreign rule")
	}
}
