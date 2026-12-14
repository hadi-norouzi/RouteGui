package main

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Only return form metadata. The server constructs each argv prefix from a
// freshly inspected device (including on apply), never from browser arguments.
type interfaceSetting struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Choices []string `json:"choices,omitempty"`
	Current string   `json:"current,omitempty"`
	command []string
	format  string
	max     uint64
}

func (s interfaceSetting) plan(value string) ([][]string, error) {
	switch s.format {
	case "text":
		if len(value) > 255 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, errors.New("invalid interface alias")
		}
	case "mac":
		addr, err := net.ParseMAC(value)
		if err != nil || len(addr) != 6 || addr[0]&1 != 0 {
			return nil, errors.New("enter a unicast Ethernet address")
		}
		value = addr.String()
	case "number":
		n, err := number(value, s.Label, 0, s.max)
		if err != nil {
			return nil, err
		}
		value = n
	default:
		if !slices.Contains(s.Choices, value) {
			return nil, errors.New("choose one of the listed values")
		}
	}
	return [][]string{append(s.command, value)}, nil
}

var featureName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func (h host) interfaceSettings(link row) []interfaceSetting {
	name, _ := link["ifname"].(string)
	info, _ := link["linkinfo"].(map[string]any)
	kind, _ := info["info_kind"].(string)
	config, _ := info["info_data"].(map[string]any)
	settings := []interfaceSetting{}
	add := func(id, label string, current any, options string, cmd ...string) {
		s := interfaceSetting{ID: id, Label: label, command: cmd}
		if current != nil {
			if state, ok := current.(bool); ok && options == "0 1" {
				s.Current = "0"
				if state {
					s.Current = "1"
				}
			} else {
				s.Current = fmt.Sprint(current)
			}
		}
		switch {
		case strings.HasPrefix(options, "uint:"):
			s.format = "number"
			s.max, _ = strconv.ParseUint(strings.TrimPrefix(options, "uint:"), 10, 64)
		case options == "mac" || options == "text":
			s.format = options
		default:
			s.Choices = strings.Fields(options)
		}
		settings = append(settings, s)
	}
	linkSet := func(key, label string, current any, options string) {
		add("link."+key, label, current, options, "ip", "link", "set", "dev", name, key)
	}
	linkSet("alias", "Interface alias", link["ifalias"], "text")
	linkSet("txqueuelen", "Transmit queue length", link["txqlen"], "uint:4294967295")
	if link["link_type"] == "ether" {
		linkSet("address", "MAC address", link["address"], "mac")
	}
	flags, _ := link["flags"].([]any)
	for _, f := range []struct{ key, flag, label string }{{"multicast", "MULTICAST", "Multicast"}, {"promisc", "PROMISC", "Promiscuous mode"}, {"allmulticast", "ALLMULTI", "All-multicast mode"}} {
		current := "off"
		if slices.Contains(flags, any(f.flag)) {
			current = "on"
		}
		linkSet(f.key, f.label, current, "on off")
	}
	typeSet := func(key, label, options string) {
		current := config[key]
		add("type."+key, label, current, options, "ip", "link", "set", "dev", name, "type", kind, key)
	}
	switch kind {
	case "bridge":
		typeSet("stp_state", "Spanning tree (0 off, 1 on)", "0 1")
		typeSet("priority", "Bridge priority", "uint:65535")
		for _, key := range []string{"vlan_filtering", "vlan_stats_enabled", "mcast_snooping", "mcast_querier"} {
			typeSet(key, "Bridge "+strings.ReplaceAll(key, "_", " "), "0 1")
		}
		for _, key := range []string{"forward_delay", "hello_time", "max_age", "ageing_time"} {
			typeSet(key, "Bridge "+strings.ReplaceAll(key, "_", " ")+" (centiseconds)", "uint:4294967295")
		}
	case "bond":
		typeSet("mode", "Bond mode", "balance-rr active-backup balance-xor broadcast 802.3ad balance-tlb balance-alb")
		for _, key := range []string{"miimon", "updelay", "downdelay", "min_links", "resend_igmp"} {
			typeSet(key, "Bond "+strings.ReplaceAll(key, "_", " "), "uint:4294967295")
		}
		typeSet("lacp_rate", "LACP rate", "slow fast")
		typeSet("xmit_hash_policy", "Transmit hash policy", "layer2 layer2+3 layer3+4 encap2+3 encap3+4 vlan+srcmac")
	case "vlan":
		flags, _ := config["flags"].([]any)
		for _, key := range []string{"reorder_hdr", "gvrp", "mvrp", "loose_binding", "bridge_binding"} {
			current := "off"
			if slices.Contains(flags, any(strings.ToUpper(key))) {
				current = "on"
			}
			add("type."+key, "VLAN "+strings.ReplaceAll(key, "_", " "), current, "on off", "ip", "link", "set", "dev", name, "type", kind, key)
		}
	case "macvlan", "macvtap":
		typeSet("mode", "MAC VLAN mode", "private vepa bridge passthru source")
	case "ipvlan", "ipvtap":
		typeSet("mode", "IP VLAN mode", "l2 l3 l3s")
	case "vxlan", "geneve", "gre", "gretap", "ipip", "sit":
		typeSet("ttl", "Tunnel TTL", "uint:255")
		typeSet("tos", "Tunnel type of service", "uint:255")
	case "wireguard":
		if h.installed("wg") {
			port, _ := h.run("wg", "show", name, "listen-port")
			mark, _ := h.run("wg", "show", name, "fwmark")
			if mark == "off" {
				mark = "0"
			} else if n, err := strconv.ParseUint(mark, 0, 32); err == nil {
				mark = strconv.FormatUint(n, 10)
			}
			add("wg.port", "WireGuard listen port", port, "uint:65535", "wg", "set", name, "listen-port")
			add("wg.mark", "WireGuard firewall mark", mark, "uint:4294967295", "wg", "set", name, "fwmark")
		}
	}
	if h.installed("iw") {
		if out, err := h.run("iw", "dev", name, "info"); err == nil {
			mode := wirelessModes(out)[name]
			if mode != "" {
				add("wifi.type", "Wi-Fi operating mode", mode, "managed ibss monitor mesh wds", "iw", "dev", name, "set", "type")
				add("wifi.channel", "Wi-Fi channel", nil, "uint:255", "iw", "dev", name, "set", "channel")
				add("wifi.power", "Wi-Fi power saving", nil, "on off", "iw", "dev", name, "set", "power_save")
				add("wifi.4addr", "Four-address Wi-Fi mode", nil, "on off", "iw", "dev", name, "set", "4addr")
			}
		}
	}
	if h.installed("ethtool") {
		if out, err := h.run("ethtool", name); err == nil {
			for _, line := range strings.Split(out, "\n") {
				key, value, ok := strings.Cut(strings.TrimSpace(line), ": ")
				if !ok {
					continue
				}
				switch key {
				case "Auto-negotiation":
					if value == "on" || value == "off" {
						add("ether.autoneg", "Ethernet autonegotiation", value, "on off", "ethtool", "-s", name, "autoneg")
					}
				case "Speed":
					if speed, ok := strings.CutSuffix(value, "Mb/s"); ok {
						add("ether.speed", "Ethernet speed (Mb/s)", speed, "uint:4294967295", "ethtool", "-s", name, "speed")
					}
				case "Duplex":
					duplex := strings.ToLower(value)
					if duplex == "half" || duplex == "full" {
						add("ether.duplex", "Ethernet duplex", duplex, "half full", "ethtool", "-s", name, "duplex")
					}
				}
			}
		}
		if out, err := h.run("ethtool", "-k", name); err == nil {
			for _, line := range strings.Split(out, "\n") {
				key, state, ok := strings.Cut(strings.TrimSpace(line), ": ")
				if !ok || !featureName.MatchString(key) || strings.Contains(state, "[fixed]") {
					continue
				}
				fields := strings.Fields(state)
				if len(fields) > 0 && (fields[0] == "on" || fields[0] == "off") {
					add("offload."+key, "Offload: "+key, fields[0], "on off", "ethtool", "-K", name, key)
				}
			}
		}
	}
	return settings
}

func (h host) inspectLink(name string) (row, error) {
	links, err := h.inventory("-d", "address", "show")
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		if name != "" && link["ifname"] == name {
			return link, nil
		}
	}
	return nil, errors.New("select an existing interface")
}

// interfaceSavePlan maps supported live settings to NetworkManager profile
// properties. The interface kind is re-read when the plan is created.
func (h host) interfaceSavePlan(f map[string]string) ([][]string, error) {
	link, err := h.inspectLink(f["interface"])
	if err != nil {
		return nil, err
	}
	name, _ := link["ifname"].(string)
	if !h.installed("nmcli") {
		return nil, errors.New("NetworkManager is required to save interface settings")
	}
	uuid, err := h.run("nmcli", "-g", "GENERAL.CON-UUID", "device", "show", name)
	if err != nil || !profileID.MatchString(uuid) {
		return nil, errors.New("this interface has no active NetworkManager profile")
	}
	info, _ := link["linkinfo"].(map[string]any)
	kind, _ := info["info_kind"].(string)
	if kind == "" {
		kind, _ = link["link_type"].(string)
	}
	isWiFi := false
	if h.installed("iw") {
		if output, runErr := h.run("iw", "dev", name, "info"); runErr == nil {
			isWiFi = strings.Contains(output, "Interface "+name+"\n")
		}
	}
	property := ""
	switch f["action"] {
	case "mtu":
		property = "802-3-ethernet.mtu"
	case "link.alias":
		property = "connection.id"
	case "link.address":
		if isWiFi {
			property = "802-11-wireless.cloned-mac-address"
		} else if kind == "ether" {
			property = "802-3-ethernet.cloned-mac-address"
		}
	case "wifi.power":
		if isWiFi {
			property = "802-11-wireless.powersave"
		}
	case "ether.autoneg":
		if kind == "ether" {
			property = "802-3-ethernet.auto-negotiate"
		}
	}
	if property == "" {
		return nil, errors.New("this setting cannot be saved to a NetworkManager profile")
	}
	value := f["value"]
	switch property {
	case "802-3-ethernet.mtu":
		value, err = number(value, "MTU", 1, 2147483647)
	case "802-11-wireless.powersave":
		switch value {
		case "on":
			value = "2"
		case "off":
			value = "1"
		default:
			err = errors.New("choose on or off")
		}
	case "bridge.stp":
		if value != "0" && value != "1" {
			err = errors.New("choose 0 or 1")
		} else if value == "0" {
			value = "no"
		} else {
			value = "yes"
		}
	case "802-3-ethernet.auto-negotiate":
		if value != "on" && value != "off" {
			err = errors.New("choose on or off")
		} else {
			value = map[string]string{"on": "yes", "off": "no"}[value]
		}
	}
	if err != nil {
		return nil, err
	}
	return [][]string{
		{"nmcli", "connection", "modify", "uuid", uuid, property, value},
		{"nmcli", "device", "reapply", name},
	}, nil
}
