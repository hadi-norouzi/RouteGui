package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

func TestInterfaceTypeAndMode(t *testing.T) {
	h := host{installed: func(name string) bool { return name == "iw" }, run: func(args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "ip -j -d address show":
			return `[{"ifname":"east","link_type":"ether","linkmode":"DEFAULT"},{"ifname":"west","link_type":"ether"},{"ifname":"uplink","link_type":"ether","linkinfo":{"info_kind":"vlan"}}]`, nil
		case "iw dev":
			return "phy#0\n\tInterface west\n\t\tifindex 4\n\t\ttype AP\n", nil
		default:
			t.Fatalf("unexpected command %v", args)
			return "", nil
		}
	}}
	rows, err := h.interfaces(fstest.MapFS{"west/link_mode": {Data: []byte("1\n")}})
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	if rows[0]["deviceType"] != "ether" || rows[0]["linkmode"] != "DEFAULT" ||
		rows[1]["deviceType"] != "Wi-Fi" || rows[1]["wirelessMode"] != "AP" || rows[1]["linkmode"] != "DORMANT" ||
		rows[2]["deviceType"] != "vlan" {
		t.Fatal(rows)
	}
}

func TestInterfacesFromSysfsWithoutIW(t *testing.T) {
	h := host{installed: func(string) bool { return false }, run: func(...string) (string, error) { return "", errors.New("netlink unavailable") }}
	files := fstest.MapFS{"radio/uevent": {Data: []byte("DEVTYPE=wlan\n")}, "radio/type": {Data: []byte("1")}, "radio/operstate": {Data: []byte("down\n")}}
	rows, err := h.interfaces(files)
	if err != nil || len(rows) != 1 || rows[0]["ifname"] != "radio" || rows[0]["deviceType"] != "Wi-Fi" || rows[0]["operstate"] != "DOWN" || rows[0]["wirelessMode"] != "" {
		t.Fatal(rows, err)
	}
}

func TestInterfaceManagement(t *testing.T) {
	p, writes := fixture(t)
	const inventory = `[{"ifname":"wan1","flags":["UP"],"mtu":1500,"min_mtu":68,"max_mtu":9000,"addr_info":[{"family":"inet","local":"192.0.2.9","prefixlen":24},{"family":"inet","local":"10.0.0.1","address":"10.0.0.2","prefixlen":32}]}]`
	run := p.host.run
	p.host.run = func(args ...string) (string, error) {
		if strings.Join(args, " ") == "ip -j -d address show" {
			return inventory, nil
		}
		return run(args...)
	}
	for _, tc := range []struct{ action, value, expected string }{
		{"down", "", "ip link set dev wan1 down"},
		{"mtu", "1400", "ip link set dev wan1 mtu 1400"},
		{"add", "198.51.100.40/24", "ip -4 address add 198.51.100.40/24 dev wan1"},
		{"del", "192.0.2.9/24", "ip -4 address del 192.0.2.9/24 dev wan1"},
		{"del", "10.0.0.1 peer 10.0.0.2/32", "ip -4 address del 10.0.0.1 peer 10.0.0.2/32 dev wan1"},
	} {
		fields := map[string]string{"kind": "interfaces", "interface": "wan1", "action": tc.action, "mtu": tc.value, "address": tc.value}
		body := map[string]any{"fields": fields}
		*writes = nil
		res := request(p, "/api/preview", body, "test", "")
		var plan struct {
			Commands [][]string
			Preview  string
		}
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &plan) != nil || plan.Preview != tc.expected || len(*writes) != 0 {
			t.Fatal(res, plan)
		}
		body["commands"] = plan.Commands
		p.writable = false
		if res = request(p, "/api/apply", body, "test", ""); res.Code != 403 {
			t.Fatal(res)
		}
		p.writable = true
		if res = request(p, "/api/apply", body, "test", ""); res.Code != 200 || len(*writes) != 1 || (*writes)[0] != tc.expected {
			t.Fatal(res, *writes)
		}
	}
	for _, tc := range []struct{ name, action, value string }{
		{"missing", "down", ""}, {"wan1", "up", ""}, {"wan1", "mtu", "9001"}, {"wan1", "add", "2001:db8::1/64"},
		{"wan1", "add", "192.0.2.9/24"}, {"wan1", "del", "192.0.2.8/24"}, {"wan1", "flush", ""},
	} {
		_, err := p.host.interfacePlan(map[string]string{"interface": tc.name, "action": tc.action, "mtu": tc.value, "address": tc.value})
		if err == nil {
			t.Fatal(tc)
		}
	}
}
