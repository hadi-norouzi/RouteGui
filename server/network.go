package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type host struct {
	run       func(...string) (string, error)
	installed func(string) bool
}

const systemPath = "/usr/sbin:/usr/bin:/sbin:/bin"

func executable(name string) string {
	for _, dir := range filepath.SplitList(systemPath) {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return path
		}
	}
	return ""
}

func systemHost() host {
	return host{installed: func(name string) bool { return executable(name) != "" }, run: func(args ...string) (string, error) {
		path := executable(args[0])
		if path == "" {
			return "", fmt.Errorf("%s is unavailable", args[0])
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, args[1:]...)
		cmd.Env = []string{"PATH=" + systemPath, "LC_ALL=C", "HOME=/"}
		output, err := cmd.Output()
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s: %w", args[0], ctx.Err())
		}
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && len(exit.Stderr) > 0 {
				return "", fmt.Errorf("%s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
			}
			return "", fmt.Errorf("%s: %w (%s)", args[0], err, strings.TrimSpace(string(output)))
		}
		return strings.TrimSpace(string(output)), nil
	}}
}

func (h host) firewall() (string, error) {
	manager := "unavailable"
	if h.installed("firewall-cmd") {
		if out, err := h.run("firewall-cmd", "--state"); err == nil && out == "running" {
			manager = "firewalld"
		}
	}
	if h.installed("ufw") {
		status, err := h.run("ufw", "status")
		if err != nil {
			return "unavailable", err
		}
		if slices.Contains(strings.Split(status, "\n"), "Status: active") {
			if manager == "firewalld" {
				return "unavailable", nil
			}
			manager = "ufw"
		}
	}
	return manager, nil
}

type row map[string]any

func (h host) inventory(args ...string) ([]row, error) {
	out, err := h.run(append([]string{"ip", "-j"}, args...)...)
	if err != nil {
		return nil, err
	}
	var rows []row
	if err = json.Unmarshal([]byte(out), &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("expected an array from iproute2")
	}
	return rows, nil
}

func (h host) runCommands(commands [][]string) error {
	for _, command := range commands {
		if _, err := h.run(command...); err != nil {
			return err
		}
	}
	return nil
}

func (h host) state(writable bool) map[string]any {
	name, _ := os.Hostname()
	result := map[string]any{"host": name, "os": operatingSystem(os.DirFS("/")), "writable": writable, "firewallRules": "", "zones": []string{}}
	issues := []string{}
	links, err := h.interfaces(os.DirFS("/sys/class/net"))
	if err != nil {
		issues = append(issues, "interfaces: "+err.Error())
		links = []row{}
	}
	result["interfaces"] = links
	for key, args := range map[string][]string{"routes": {"-4", "route", "show", "table", "all"}, "rules": {"-4", "rule", "show"}} {
		rows, err := h.inventory(args...)
		if err != nil {
			issues = append(issues, key+": "+err.Error())
			rows = []row{}
		}
		result[key] = rows
	}
	manager, err := h.firewall()
	result["firewall"] = manager
	switch manager {
	case "firewalld":
		var zones string
		zones, err = h.run("firewall-cmd", "--get-zones")
		if err == nil {
			result["zones"] = strings.Fields(zones)
			if services, serviceErr := h.run("firewall-cmd", "--get-services"); serviceErr == nil {
				result["firewallServices"] = strings.Fields(services)
			}
			result["firewallRules"], err = h.run("firewall-cmd", "--list-all-zones")
		}
	case "ufw":
		result["firewallServices"] = []string{}
		result["firewallRules"], err = h.run("ufw", "status", "verbose")
	}
	if err != nil {
		issues = append(issues, err.Error())
	}
	result["errors"] = issues
	return result
}

func number(s, label string, low, high uint64) (string, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	if len(s) > 10 || err != nil || n < low || n > high {
		return "", fmt.Errorf("%s must be between %d and %d", label, low, high)
	}
	return strconv.FormatUint(n, 10), nil
}

func prefix4(s string) (string, error) {
	address, mask, hasMask := strings.Cut(s, "/")
	ip, err := netip.ParseAddr(address)
	if err != nil || !ip.Is4() {
		return "", errors.New("enter an IPv4 network or address")
	}
	bits := 32
	if hasMask {
		if dotted, err := netip.ParseAddr(mask); err == nil && dotted.Is4() {
			octets := dotted.As4()
			if octets[0] == 0 && octets != [4]byte{} {
				for i := range octets {
					octets[i] = ^octets[i]
				}
			}
			var size int
			bits, size = net.IPMask(octets[:]).Size()
			if size != 32 {
				return "", errors.New("invalid IPv4 mask")
			}
		} else {
			bits, err = strconv.Atoi(mask)
			if err != nil || bits < 0 || bits > 32 {
				return "", errors.New("invalid IPv4 prefix length")
			}
		}
	}
	p := netip.PrefixFrom(ip, bits)
	if p != p.Masked() {
		return "", fmt.Errorf("use the network prefix %s", p.Masked())
	}
	return p.String(), nil
}

func (h host) portPlan(f map[string]string) ([][]string, error) {
	manager, err := h.firewall()
	if err != nil {
		return nil, err
	}
	if manager == "unavailable" || manager != f["manager"] {
		return nil, errors.New("refresh and select an active firewall manager")
	}
	action := f["action"]
	if action == "" {
		action = "allow"
	}
	if action != "allow" && action != "deny" && action != "remove" {
		return nil, errors.New("select allow, deny, or remove")
	}
	permanent := f["persistence"] == "permanent"
	if f["persistence"] != "runtime" && !permanent {
		return nil, errors.New("select runtime or permanent rules")
	}
	target, err := firewallTarget(h, manager, f)
	if err != nil {
		return nil, err
	}
	if manager == "ufw" {
		if action == "remove" {
			return [][]string{{"ufw", "--force", "delete", "allow", target}}, nil
		}
		return [][]string{{"ufw", action, target}}, nil
	}
	zones, err := h.run("firewall-cmd", "--get-zones")
	if err != nil {
		return nil, err
	}
	if !slices.Contains(strings.Fields(zones), f["zone"]) {
		return nil, errors.New("select an existing firewall zone")
	}
	if !slices.Contains(strings.Fields(zones), f["zone"]) {
		return nil, errors.New("select an existing firewall zone")
	}
	if action == "deny" {
		return nil, errors.New("firewalld deny rules require a rich-rule editor and are not supported here")
	}
	option := "--add-port="
	if f["targetType"] == "service" {
		option = "--add-service="
	}
	if action == "remove" {
		if f["targetType"] == "service" {
			option = "--remove-service="
		} else {
			option = "--remove-port="
		}
	}
	cmd := []string{"firewall-cmd"}
	if permanent {
		cmd = append(cmd, "--permanent")
	}
	cmd = append(cmd, "--zone="+f["zone"], option+target)
	return [][]string{cmd}, nil
}

func firewallTarget(h host, manager string, f map[string]string) (string, error) {
	if f["targetType"] == "service" {
		service := f["service"]
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(service) {
			return "", errors.New("select a valid firewall service")
		}
		if manager == "firewalld" {
			services, err := h.run("firewall-cmd", "--get-services")
			if err != nil || !slices.Contains(strings.Fields(services), service) {
				return "", errors.New("select an available firewalld service")
			}
			return service, nil
		}
		return "", errors.New("named services are available only with firewalld")
	}
	port, err := number(f["port"], "port", 1, 65535)
	if err != nil || (f["protocol"] != "tcp" && f["protocol"] != "udp") {
		return "", errors.New("enter a valid port and select TCP or UDP")
	}
	return port + "/" + f["protocol"], nil
}

var profileID = regexp.MustCompile("(?i)^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$")

func (h host) plan(f map[string]string) ([][]string, error) {
	kind := f["kind"]
	if kind == "interface-save" {
		return h.interfaceSavePlan(f)
	}
	if kind == "interfaces" {
		return h.interfacePlan(f)
	}
	if kind == "port" {
		return h.portPlan(f)
	}
	if kind != "route" && kind != "rule" {
		return nil, errors.New("unknown operation")
	}
	table, err := number(f["table"], "table", 1, 4294967295)
	if err != nil {
		return nil, err
	}
	if table == "253" || table == "255" {
		return nil, errors.New("the default and local tables are reserved")
	}
	prefix, err := prefix4(f["prefix"])
	if err != nil {
		return nil, err
	}
	dev, mode := f["interface"], f["mode"]
	if mode != "live" && mode != "profile" {
		return nil, errors.New("select a configuration mode")
	}
	if kind == "route" || mode == "profile" {
		links, err := h.inventory("link", "show")
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(links, func(r row) bool { return r["ifname"] == dev }) {
			return nil, errors.New("select an existing interface")
		}
	}
	var live []string
	var prop, spec string
	if kind == "route" {
		metric, ok := f["metric"]
		if !ok {
			metric = "100"
		}
		metric, err = number(metric, "metric", 0, 4294967295)
		if err != nil {
			return nil, err
		}
		live = []string{"ip", "-4", "route", "add", prefix}
		gateway := f["gateway"]
		if gateway != "" {
			addr, err := netip.ParseAddr(gateway)
			if err != nil || !addr.Is4() {
				return nil, errors.New("enter an IPv4 gateway")
			}
			live = append(live, "via", gateway)
		} else {
			gateway = "0.0.0.0"
		}
		live = append(live, "dev", dev, "metric", metric, "table", table)
		prop = "+ipv4.routes"
		spec = fmt.Sprintf("%s %s %s table=%s", prefix, gateway, metric, table)
	} else {
		priority, err := number(f["priority"], "rule priority", 1, 32765)
		if err != nil {
			return nil, err
		}
		rules, err := h.inventory("-4", "rule", "show")
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(rules, func(r row) bool { return fmt.Sprint(r["priority"]) == priority }) {
			return nil, errors.New("this rule priority is already in use")
		}
		live = []string{"ip", "-4", "rule", "add", "priority", priority, "from", prefix, "table", table}
		prop = "+ipv4.routing-rules"
		spec = strings.Join(live[4:], " ")
	}
	if mode == "live" {
		return [][]string{live}, nil
	}
	uuid, err := h.run("nmcli", "-g", "GENERAL.CON-UUID", "device", "show", dev)
	if err != nil {
		return nil, err
	}
	if !profileID.MatchString(uuid) {
		return nil, errors.New("select an interface with an active NetworkManager profile")
	}
	return [][]string{{"nmcli", "connection", "modify", "uuid", uuid, prop, spec}, {"nmcli", "device", "reapply", dev}}, nil
}
