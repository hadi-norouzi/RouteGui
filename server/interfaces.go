package main

import (
	"fmt"
	"io/fs"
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

func netAttribute(files fs.FS, name, attr string) string {
	value, _ := fs.ReadFile(files, name+"/"+attr)
	return strings.TrimSpace(string(value))
}

func (h host) interfaces(files fs.FS) ([]row, error) {
	links, err := h.inventory("-d", "link", "show")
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
			links = append(links, row{"ifname": name, "operstate": strings.ToUpper(netAttribute(files, name, "operstate")),
				"address": netAttribute(files, name, "address"), "mtu": netAttribute(files, name, "mtu")})
		}
	}

	var wifi map[string]string
	if h.installed("iw") {
		if output, err := h.run("iw", "dev"); err == nil {
			wifi = wirelessModes(output)
		}
	}
	for _, link := range links {
		name, _ := link["ifname"].(string)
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
