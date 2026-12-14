package main

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

func TestInterfaceTypeAndMode(t *testing.T) {
	h := host{installed: func(name string) bool { return name == "iw" }, run: func(args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "ip -j -d link show":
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
