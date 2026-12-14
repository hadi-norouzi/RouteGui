package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Tag RouteGUI's destination rules so reconciliation leaves other rules alone.
const domainProtocol = "242"

type domainPolicy struct {
	Domain   string `json:"domain"`
	Table    string `json:"table"`
	Priority string `json:"priority"`
	Removing bool   `json:"removing,omitempty"`
}

var dnsLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func parseDomain(f map[string]string) (domainPolicy, error) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(f["domain"])), ".")
	if len(name) > 253 || !strings.Contains(name, ".") || net.ParseIP(name) != nil {
		return domainPolicy{}, errors.New("enter an exact, fully qualified hostname")
	}
	for _, label := range strings.Split(name, ".") {
		if !dnsLabel.MatchString(label) {
			return domainPolicy{}, errors.New("invalid domain label (use ASCII or punycode)")
		}
	}
	table, err := number(f["table"], "table", 1, 4294967295)
	if err != nil {
		return domainPolicy{}, err
	}
	if table == "253" || table == "255" {
		return domainPolicy{}, errors.New("the local and default tables are reserved")
	}
	priority, err := number(f["priority"], "priority", 1, 32765)
	return domainPolicy{Domain: name, Table: table, Priority: priority}, err
}

func lookupDomain(name string) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return net.DefaultResolver.LookupNetIP(ctx, "ip4", name+".")
}

type domainStore struct {
	dir    string
	lookup func(string) ([]netip.Addr, error)
}

func (s domainStore) load() ([]domainPolicy, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, "domains.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []domainPolicy{}, nil
	}
	if err != nil {
		return nil, err
	}
	var policies []domainPolicy
	if err := json.Unmarshal(raw, &policies); err != nil {
		return nil, err
	}
	names, priorities := map[string]bool{}, map[string]bool{}
	for _, policy := range policies {
		clean, err := parseDomain(map[string]string{"domain": policy.Domain, "table": policy.Table, "priority": policy.Priority})
		clean.Removing = policy.Removing
		if err != nil || clean != policy || names[policy.Domain] || priorities[policy.Priority] {
			return nil, errors.New("invalid or duplicate policy in domains.json")
		}
		names[policy.Domain] = true
		priorities[policy.Priority] = true
	}
	return policies, nil
}

func (s domainStore) save(policies []domainPolicy) error {
	raw, err := json.MarshalIndent(policies, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(s.dir, ".domains-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(raw); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(s.dir, "domains.json"))
}

// Serialize persistent changes and reconciliation across server processes.
func (s domainStore) locked(fn func() error) error {
	if err := os.MkdirAll(s.dir, 0755); err != nil {
		return err
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return fn()
}

func (p *panel) domainCommands(d domainPolicy, creating bool) ([][]string, error) {
	rules, err := p.host.inventory("-4", "-N", "-details", "rule", "show", "priority", d.Priority)
	if err != nil {
		return nil, err
	}
	current := map[string]bool{}
	for _, r := range rules {
		if fmt.Sprint(r["priority"]) != d.Priority {
			continue
		}
		addr, err := netip.ParseAddr(strings.TrimSuffix(fmt.Sprint(r["dst"]), "/32"))
		// Only adopt the plain destination rules that RouteGUI generates.
		for key := range r {
			switch key {
			case "priority", "protocol", "table", "src", "dst":
			default:
				return nil, fmt.Errorf("priority %s contains a rule with extra selectors", d.Priority)
			}
		}
		if creating || (r["src"] != nil && r["src"] != "all") || fmt.Sprint(r["protocol"]) != domainProtocol || fmt.Sprint(r["table"]) != d.Table || err != nil || !addr.Is4() {
			return nil, fmt.Errorf("priority %s is occupied by another rule", d.Priority)
		}
		current[addr.String()] = true
	}
	wanted := map[string]bool{}
	if !d.Removing {
		if creating {
			routes, err := p.host.inventory("-4", "route", "show", "table", d.Table)
			if err != nil {
				return nil, err
			}
			if len(routes) == 0 {
				return nil, errors.New("add a route to the selected table first")
			}
		}
		ips, err := p.domains.lookup(d.Domain)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if ip = ip.Unmap(); ip.Is4() {
				wanted[ip.String()] = true
			}
		}
		if len(wanted) == 0 {
			return nil, errors.New("domain has no IPv4 addresses")
		}
	}
	var add, del []string
	for ip := range wanted {
		if !current[ip] {
			add = append(add, ip)
		}
	}
	for ip := range current {
		if !wanted[ip] {
			del = append(del, ip)
		}
	}
	slices.Sort(add)
	slices.Sort(del)
	cmds := [][]string{}
	for _, group := range []struct {
		op  string
		ips []string
	}{{"add", add}, {"del", del}} {
		for _, ip := range group.ips {
			cmds = append(cmds, []string{"ip", "-4", "rule", group.op, "priority", d.Priority, "to", ip + "/32", "table", d.Table, "protocol", domainProtocol})
		}
	}
	return cmds, nil
}

func (p *panel) runDomain(cmds [][]string) error {
	for _, cmd := range cmds {
		if _, err := p.host.run(cmd...); err != nil {
			return err
		}
	}
	return nil
}

func (p *panel) domainChange(f map[string]string, reviewed [][]string, apply bool) ([][]string, error) {
	d, err := parseDomain(f)
	if err != nil {
		return nil, err
	}
	policies, err := p.domains.load()
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(policies, func(existing domainPolicy) bool { return existing.Domain == d.Domain })
	d.Removing = f["kind"] == "domain-remove"
	if d.Removing {
		if index < 0 || policies[index].Table != d.Table || policies[index].Priority != d.Priority {
			return nil, errors.New("domain policy changed; refresh the list")
		}
	} else {
		if index >= 0 {
			return nil, errors.New("this domain already has a policy")
		}
		if slices.ContainsFunc(policies, func(existing domainPolicy) bool { return existing.Priority == d.Priority }) {
			return nil, errors.New("priority reserved by another domain policy")
		}
	}
	cmds, err := p.domainCommands(d, !d.Removing)
	if err != nil || !apply {
		return cmds, err
	}
	if !reflect.DeepEqual(cmds, reviewed) {
		return nil, errors.New("DNS or routing changed; preview the policy again")
	}
	// Persist intent first so a partial operation can be completed on restart.
	if d.Removing {
		policies[index] = d
	} else {
		policies = append(policies, d)
	}
	if err = p.domains.save(policies); err != nil {
		return nil, err
	}
	if err = p.runDomain(cmds); err != nil {
		return nil, fmt.Errorf("policy saved; synchronization will retry: %w", err)
	}
	if d.Removing {
		err = p.domains.save(slices.Delete(policies, index, index+1))
	}
	return cmds, err
}

func (p *panel) reconcileDomains() error {
	policies, err := p.domains.load()
	if err != nil || len(policies) == 0 {
		return err
	}
	p.changes.Lock()
	defer p.changes.Unlock()
	return p.domains.locked(func() error {
		policies, err := p.domains.load()
		if err != nil {
			return err
		}
		var failures []error
		remaining := make([]domainPolicy, 0, len(policies))
		for _, policy := range policies {
			cmds, err := p.domainCommands(policy, false)
			if err == nil {
				err = p.runDomain(cmds)
			}
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", policy.Domain, err))
			}
			if err != nil || !policy.Removing {
				remaining = append(remaining, policy)
			}
		}
		if len(remaining) != len(policies) {
			failures = append(failures, p.domains.save(remaining))
		}
		return errors.Join(failures...)
	})
}
