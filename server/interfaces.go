package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// iw reports wireless roles independently of the link-layer type, which is
// commonly "ether" for both wired and wireless interfaces.
func wirelessModes(output string) map[string]string {
	modes := make(map[string]string)
	var name string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Interface "):
			name = strings.TrimPrefix(line, "Interface ")
		case strings.HasPrefix(line, "phy#"), line == "Unnamed/non-netdev interface":
			name = ""
		case name != "" && strings.HasPrefix(line, "type "):
			modes[name] = strings.TrimPrefix(line, "type ")
			name = ""
		}
	}
	return modes
}

func wirelessWiphy(output string) string {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 2 && fields[0] == "wiphy" {
			return fields[1]
		}
	}
	return ""
}

func wirelessChannels(output string) []string {
	channels := []string{}
	band := ""
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "* 2.4 GHz"):
			band = "2.4 GHz"
		case strings.HasPrefix(line, "* 5 GHz"):
			band = "5 GHz"
		case strings.HasPrefix(line, "* 6 GHz"):
			band = "6 GHz"
		case strings.HasPrefix(line, "* 60 GHz"):
			band = "60 GHz"
		case strings.HasPrefix(line, "* "):
			if band != "" {
				fields := strings.Fields(strings.TrimPrefix(line, "* "))
				if len(fields) > 0 && strings.HasPrefix(fields[0], "(") {
					freq := strings.Trim(fields[0], "()")
					if strings.HasSuffix(freq, "MHz") && len(fields) > 1 {
						channel := strings.Trim(fields[1], "()")
						if freq != "" && channel != "" && !strings.Contains(line, "disabled") && !slices.Contains(channels, band+": "+channel) {
							channels = append(channels, band+": "+channel)
						}
					}
				}
			}
		}
	}
	return channels
}

func netAttribute(files fs.FS, name, attr string) string {
	value, _ := fs.ReadFile(files, name+"/"+attr)
	return strings.TrimSpace(string(value))
}

func (h host) interfaces(files fs.FS) ([]row, error) {
	links, err := h.inventory("-d", "address", "show")
	if err != nil {
		// Containers and restricted services can have readable sysfs even
		// when netlink access is unavailable.
		entries, readErr := fs.ReadDir(files, ".")
		if readErr != nil {
			return nil, fmt.Errorf("%w (sysfs: %v)", err, readErr)
		}
		links = make([]row, 0, len(entries))
		for _, entry := range entries {
			name := entry.Name()
			link := row{"ifname": name, "operstate": strings.ToUpper(netAttribute(files, name, "operstate")),
				"address": netAttribute(files, name, "address"), "mtu": netAttribute(files, name, "mtu")}
			if flags, err := strconv.ParseUint(netAttribute(files, name, "flags"), 0, 32); err == nil {
				link["adminUp"] = flags&1 != 0
			}
			links = append(links, link)
		}
	}

	var wifi map[string]string
	wiphyByInterface := map[string]string{}
	if h.installed("iw") {
		if output, err := h.run("iw", "dev"); err == nil {
			wifi = wirelessModes(output)
		}
		for name := range wifi {
			if output, err := h.run("iw", "dev", name, "info"); err == nil {
				wiphyByInterface[name] = wirelessWiphy(output)
			}
		}
	}
	for _, link := range links {
		name, _ := link["ifname"].(string)
		if flags, ok := link["flags"].([]any); ok {
			link["adminUp"] = slices.Contains(flags, any("UP"))
		}
		if _, ok := link["addr_info"]; ok {
			link["ipv4"] = interfaceAddresses(link, "inet")
			link["ipv6"] = interfaceAddresses(link, "inet6")
			delete(link, "addr_info")
		}
		info, _ := link["linkinfo"].(map[string]any)
		kind, _ := info["info_kind"].(string)
		delete(link, "linkinfo")
		if kind == "" {
			for _, line := range strings.Split(netAttribute(files, name, "uevent"), "\n") {
				if value, ok := strings.CutPrefix(line, "DEVTYPE="); ok {
					kind = value
					break
				}
			}
		}
		_, phyErr := fs.Stat(files, name+"/phy80211")
		_, wirelessErr := fs.Stat(files, name+"/wireless")
		linkType, _ := link["link_type"].(string)
		switch {
		case wifi[name] != "" || kind == "wlan" || phyErr == nil || wirelessErr == nil:
			link["deviceType"] = "Wi-Fi"
			link["wirelessMode"] = wifi[name]
			if phy := wiphyByInterface[name]; phy != "" {
				if output, err := h.run("iw", "phy", "phy"+phy, "info"); err == nil {
					link["wifiChannels"] = wirelessChannels(output)
				}
			}
		case kind != "":
			link["deviceType"] = kind
		case linkType != "":
			link["deviceType"] = linkType
		default:
			link["deviceType"] = map[string]string{"1": "ether", "772": "loopback", "512": "ppp", "32": "infiniband"}[netAttribute(files, name, "type")]
		}
		if link["linkmode"] == nil {
			link["linkmode"] = map[string]string{"0": "DEFAULT", "1": "DORMANT", "2": "TESTING"}[netAttribute(files, name, "link_mode")]
		}
	}
	return links, nil
}

// Return configured local addresses with their host bits intact.
func interfaceAddresses(link row, family string) []string {
	addresses := []string{}
	entries, _ := link["addr_info"].([]any)
	for _, entry := range entries {
		addr, _ := entry.(map[string]any)
		if addr["family"] == family {
			address := fmt.Sprintf("%v/%v", addr["local"], addr["prefixlen"])
			if peer, ok := addr["address"].(string); ok {
				address = fmt.Sprintf("%v peer %s/%v", addr["local"], peer, addr["prefixlen"])
			}
			addresses = append(addresses, address)
		}
	}
	return addresses
}

func (h host) interfacePlan(f map[string]string) ([][]string, error) {
	name := f["interface"]
	link, err := h.inspectLink(name)
	if err != nil {
		return nil, err
	}
	cmd := []string{"ip", "link", "set", "dev", name}
	action := f["action"]
	switch action {
	case "up", "down":
		if flags, ok := link["flags"].([]any); ok && slices.Contains(flags, any("UP")) == (action == "up") {
			return nil, fmt.Errorf("%s is already administratively %s", name, action)
		}
		cmd = append(cmd, action)
	case "master":
		master := f["value"]
		target, err := h.inspectLink(master)
		if err != nil {
			return nil, err
		}
		info, _ := target["linkinfo"].(map[string]any)
		if master == name || (info["info_kind"] != "bridge" && info["info_kind"] != "bond") {
			return nil, errors.New("select a different bridge or bond")
		}
		if link["master"] == master {
			return nil, errors.New("interface is already attached to this device")
		}
		cmd = append(cmd, "master", master)
	case "nomaster":
		if link["master"] == nil || link["master"] == "" {
			return nil, errors.New("interface has no master device")
		}
		cmd = append(cmd, "nomaster")
	case "mtu":
		mtu, err := number(f["mtu"], "MTU", 1, 2147483647)
		if err != nil {
			return nil, err
		}
		n, _ := strconv.Atoi(mtu)
		for _, limit := range []string{"min_mtu", "max_mtu"} {
			bound, _ := link[limit].(float64)
			if bound > 0 && ((limit == "min_mtu" && n < int(bound)) || (limit == "max_mtu" && n > int(bound))) {
				return nil, fmt.Errorf("requested MTU exceeds interface limits (%s: %d)", limit, int(bound))
			}
		}
		if fmt.Sprint(link["mtu"]) == mtu {
			return nil, errors.New("MTU is already set to this value")
		}
		cmd = append(cmd, "mtu", mtu)
	case "add", "add6", "del", "del6":
		family, version := "inet", "-4"
		if strings.HasSuffix(action, "6") {
			family, version = "inet6", "-6"
		}
		addresses := interfaceAddresses(link, family)
		operation := strings.TrimSuffix(action, "6")
		address := f["address"]
		if operation == "add" {
			prefix, err := netip.ParsePrefix(f["address"])
			if err != nil || prefix.Addr().Is4() != (family == "inet") || prefix.Addr().Is4In6() {
				return nil, fmt.Errorf("enter an IPv%s address and prefix length", version[1:])
			}
			address = prefix.String()
			if slices.Contains(addresses, address) {
				return nil, errors.New("address already assigned")
			}
		} else if !slices.Contains(addresses, address) {
			return nil, errors.New("address no longer assigned; refresh the list")
		}
		cmd = append([]string{"ip", version, "address", operation}, strings.Fields(address)...)
		cmd = append(cmd, "dev", name)
	default:
		for _, setting := range h.interfaceSettings(link) {
			if setting.ID == action {
				return setting.plan(f["value"])
			}
		}
		return nil, errors.New("setting unavailable for this interface; reopen the dialog")
	}
	return [][]string{cmd}, nil
}
