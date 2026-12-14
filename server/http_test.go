package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const uuid = "11111111-2222-3333-4444-555555555555"

func fixture(t *testing.T) (*panel, *[]string) {
	t.Helper()
	var writes []string
	h := host{installed: func(string) bool { return false }, run: func(args ...string) (string, error) {
		key := strings.Join(args, " ")
		switch key {
		case "ip -j link show", "ip -j -d address show":
			return `[{"ifname":"wan1"}]`, nil
		case "ip -j -4 rule show":
			return `[{"priority":100}]`, nil
		case "ip -j -4 route show table all":
			return "[]", nil
		case "nmcli -g GENERAL.CON-UUID device show wan1":
			return uuid, nil
		case "firewall-cmd --state":
			return "running", nil
		case "ufw status":
			return "Status: active", nil
		case "firewall-cmd --get-zones":
			return "public internal", nil
		default:
			writes = append(writes, key)
			return "", nil
		}
	}}
	return &panel{domains: domainStore{dir: t.TempDir()}, token: "test", port: 8787, writable: true, assets: fstest.MapFS{"index.html": {Data: []byte("HTML")}, "style.css": {Data: []byte("CSS")}, "app.js": {Data: []byte("JS")}}, host: h}, &writes
}

func request(p *panel, path string, body any, token, origin string) *httptest.ResponseRecorder {
	method := "GET"
	var raw []byte
	if body != nil {
		method = "POST"
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", origin)
	res := httptest.NewRecorder()
	p.ServeHTTP(res, req)
	return res
}

func TestPanel(t *testing.T) {
	p, writes := fixture(t)
	for _, path := range []string{"/", "/app.js", "/style.css", "/api/state"} {
		res := request(p, path, nil, "test", "")
		if res.Code != 200 || res.Body.Len() == 0 {
			t.Fatal(path, res)
		}
	}
	fields := map[string]string{"kind": "route", "prefix": "0.0.0.0/0", "mode": "live", "table": "200", "interface": "wan1", "gateway": "192.0.2.1", "metric": "10"}
	body := map[string]any{"fields": fields}
	res := request(p, "/api/preview", body, "test", "")
	var plan struct {
		Commands [][]string
		Preview  string
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &plan) != nil {
		t.Fatal(res)
	}
	expected := "ip -4 route add 0.0.0.0/0 via 192.0.2.1 dev wan1 metric 10 table 200"
	if plan.Preview != expected || len(*writes) != 0 {
		t.Fatal(plan, *writes)
	}
	if res = request(p, "/api/apply", body, "test", ""); res.Code != 400 {
		t.Fatal(res)
	}
	body["commands"] = plan.Commands
	if res = request(p, "/api/apply", body, "test", "http://example.org"); res.Code != 403 {
		t.Fatal(res)
	}
	if res = request(p, "/api/apply", body, "", ""); res.Code != 401 {
		t.Fatal(res)
	}
	p.writable = false
	if res = request(p, "/api/apply", body, "test", ""); res.Code != 403 {
		t.Fatal(res)
	}
	p.writable = true
	if res = request(p, "/api/apply", body, "test", ""); res.Code != 200 || !slices.Equal(*writes, []string{expected}) {
		t.Fatal(res, *writes)
	}
}

func TestProfileRule(t *testing.T) {
	p, _ := fixture(t)
	f := map[string]string{"kind": "rule", "mode": "profile", "prefix": "10.0.0.0/24", "interface": "wan1", "priority": "1000", "table": "200"}
	cmds, err := p.host.plan(f)
	want := [][]string{{"nmcli", "connection", "modify", "uuid", uuid, "+ipv4.routing-rules", "priority 1000 from 10.0.0.0/24 table 200"}, {"nmcli", "device", "reapply", "wan1"}}
	if err != nil || !reflect.DeepEqual(cmds, want) {
		t.Fatal(cmds, err)
	}
	run := p.host.run
	p.host.run = func(args ...string) (string, error) {
		if slices.Equal(args, want[1]) {
			return "", errors.New("disconnected")
		}
		return run(args...)
	}
	res := request(p, "/api/apply", map[string]any{"fields": f, "commands": cmds}, "test", "")
	if res.Code != 400 || !strings.Contains(res.Body.String(), "profile saved") {
		t.Fatal(res)
	}
	f["priority"] = "100"
	if _, err := p.host.plan(f); err == nil {
		t.Fatal("accepted duplicate priority")
	}
}

func TestFirewallPlans(t *testing.T) {
	p, _ := fixture(t)
	for _, tc := range []struct {
		tool, manager string
		cmd           []string
	}{
		{"ufw", "ufw", []string{"ufw", "allow", "443/tcp"}},
		{"firewall-cmd", "firewalld", []string{"firewall-cmd", "--zone=public", "--add-port=443/tcp"}},
	} {
		p.host.installed = func(tool string) bool { return tool == tc.tool }
		f := map[string]string{"kind": "port", "manager": tc.manager, "port": "443", "protocol": "tcp", "zone": "public"}
		cmds, err := p.host.plan(f)
		if err != nil || !reflect.DeepEqual(cmds, [][]string{tc.cmd}) {
			t.Fatal(cmds, err)
		}
		f["port"] = "70000"
		if _, err = p.host.plan(f); err == nil {
			t.Fatal("accepted invalid port")
		}
	}
	p.host.installed = func(string) bool { return true }
	if manager, _ := p.host.firewall(); manager != "unavailable" {
		t.Fatal(manager)
	}
}
