package main

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var dhcpInterface = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,15}$`)

type dhcpConfig struct {
	Interface string   `json:"interface"`
	Subnet    string   `json:"subnet"`
	Start     string   `json:"start"`
	End       string   `json:"end"`
	Lease     string   `json:"lease"`
	DNS       []string `json:"dns"`
	Enabled   bool     `json:"enabled"`
}

func dnsmasqConfigPath(name string) string {
	return filepath.Join("/etc/dnsmasq.d", "routegui-"+name+".conf")
}

func (p *panel) dhcpState() map[string]any {
	present := p.host.installed("dnsmasq")
	packageManager := ""
	for _, tool := range []string{"opkg", "apk", "apt-get", "dnf", "yum", "pacman"} {
		if p.host.installed(tool) {
			packageManager = tool
			break
		}
	}
	return map[string]any{"installed": present, "packageManager": packageManager}
}

func (p *panel) dhcpInstallPlan() ([][]string, error) {
	for _, args := range [][]string{{"opkg", "update"}, {"opkg", "install", "dnsmasq-full"}} {
		if p.host.installed(args[0]) {
			return [][]string{args}, nil
		}
	}
	for _, args := range [][]string{{"apk", "add", "dnsmasq"}, {"apt-get", "install", "-y", "dnsmasq"}, {"dnf", "install", "-y", "dnsmasq"}, {"yum", "install", "-y", "dnsmasq"}, {"pacman", "-S", "--noconfirm", "dnsmasq"}} {
		if p.host.installed(args[0]) {
			return [][]string{args}, nil
		}
	}
	return nil, errors.New("no supported package manager found")
}

func (p *panel) dhcpPlan(f map[string]string) (dhcpConfig, error) {
	name := f["interface"]
	if !dhcpInterface.MatchString(name) {
		return dhcpConfig{}, errors.New("select a valid interface")
	}
	link, err := p.host.inspectLink(name)
	if err != nil {
		return dhcpConfig{}, err
	}
	addresses := interfaceAddresses(link, "inet")
	if len(addresses) == 0 {
		return dhcpConfig{}, errors.New("assign a static IPv4 address to the interface before enabling DHCP")
	}
	server, err := netip.ParsePrefix(strings.SplitN(addresses[0], " ", 2)[0])
	if err != nil || !server.Addr().Is4() {
		return dhcpConfig{}, errors.New("interface address must be IPv4")
	}
	subnet := server.Masked().String()
	if f["subnet"] != "" {
		prefix, parseErr := netip.ParsePrefix(f["subnet"])
		if parseErr != nil || !prefix.Addr().Is4() || prefix.Masked() != server.Masked() {
			return dhcpConfig{}, errors.New("DHCP subnet must match the selected interface address")
		}
	}
	start, err := netip.ParseAddr(f["start"])
	if err != nil || !start.Is4() || !server.Contains(start) || start == server.Addr() {
		return dhcpConfig{}, errors.New("DHCP start must be an IPv4 address in the interface subnet")
	}
	end, err := netip.ParseAddr(f["end"])
	if err != nil || !end.Is4() || !server.Contains(end) || end == server.Addr() || end.Less(start) {
		return dhcpConfig{}, errors.New("DHCP end must be in the interface subnet and at or after the start")
	}
	lease := f["lease"]
	if lease != "1h" && lease != "12h" && lease != "24h" && lease != "7d" {
		return dhcpConfig{}, errors.New("choose a supported lease duration")
	}
	dns := []string{}
	for _, item := range strings.Split(f["dns"], ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		addr, parseErr := netip.ParseAddr(item)
		if parseErr != nil || !addr.IsValid() {
			return dhcpConfig{}, errors.New("enter valid DNS server addresses separated by commas")
		}
		dns = append(dns, addr.String())
	}
	if len(dns) > 3 {
		return dhcpConfig{}, errors.New("enter up to three DNS servers")
	}
	return dhcpConfig{Interface: name, Subnet: subnet, Start: start.String(), End: end.String(), Lease: lease, DNS: dns, Enabled: true}, nil
}

func dhcpContents(c dhcpConfig) []byte {
	lines := []string{"interface=" + c.Interface, "bind-dynamic", "dhcp-authoritative",
		fmt.Sprintf("dhcp-range=%s,%s,%s,%s", c.Start, c.End, strings.Split(c.Subnet, "/")[1], c.Lease)}
	if len(c.DNS) > 0 {
		lines = append(lines, "dhcp-option=option:dns-server,"+strings.Join(c.DNS, ","))
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

func (p *panel) saveDHCP(c dhcpConfig) error {
	if !p.host.installed("dnsmasq") {
		return errors.New("install dnsmasq before enabling DHCP")
	}
	dir := "/etc/dnsmasq.d"
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".routegui-dhcp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(dhcpContents(c)); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Chmod(0644); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), dnsmasqConfigPath(c.Interface)); err != nil {
		return err
	}
	for _, command := range [][]string{{"systemctl", "restart", "dnsmasq"}, {"service", "dnsmasq", "restart"}, {"/etc/init.d/dnsmasq", "restart"}} {
		if p.host.installed(command[0]) {
			_, err = p.host.run(command...)
			return err
		}
	}
	return errors.New("DHCP configuration saved but no supported service manager was found")
}

func validInterfaceForDHCP(name string, links []row) bool {
	return slices.ContainsFunc(links, func(link row) bool { return link["ifname"] == name })
}
