package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type panel struct {
	domains  domainStore
	host     host
	assets   fs.FS
	port     int
	token    string
	writable bool
	changes  sync.Mutex
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func reject(w http.ResponseWriter, code int, message string) {
	reply(w, code, map[string]string{"error": message})
}

var plainArg = regexp.MustCompile("^[a-zA-Z0-9_@%+=:,./-]+$")

func preview(commands [][]string) string {
	var lines []string
	for _, cmd := range commands {
		var args []string
		for _, arg := range cmd {
			if !plainArg.MatchString(arg) {
				arg = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
			}
			args = append(args, arg)
		}
		lines = append(lines, strings.Join(args, " "))
	}
	return strings.Join(lines, "\n")
}

func (p *panel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	port := strconv.Itoa(p.port)
	if r.Host != "localhost:"+port && r.Host != "127.0.0.1:"+port {
		reject(w, 403, "Invalid host")
		return
	}
	if r.Method == "GET" && p.assets != nil {
		assets := map[string][2]string{"/": {"index.html", "text/html; charset=utf-8"}, "/app.js": {"app.js", "text/javascript"}, "/style.css": {"style.css", "text/css"}}
		if asset, ok := assets[r.URL.Path]; ok {
			body, err := fs.ReadFile(p.assets, asset[0])
			if err != nil {
				reject(w, 500, "Frontend asset unavailable")
				return
			}
			w.Header().Set("Content-Type", asset[1])
			w.Write(body)
			return
		}
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+p.token)) != 1 {
		reject(w, 401, "Open the session URL printed by RouteGUI.")
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/interface-settings" {
		link, err := p.host.inspectLink(r.URL.Query().Get("name"))
		if err != nil {
			reject(w, 400, err.Error())
			return
		}
		reply(w, 200, map[string]any{"settings": p.host.interfaceSettings(link)})
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/state" {
		state := p.host.state(p.writable)
		state["dhcp"] = p.dhcpState()
		policies, err := p.domains.load()
		if err != nil {
			state["errors"] = append(state["errors"].([]string), "Domain policies: "+err.Error())
		}
		state["domains"] = policies
		reply(w, 200, state)
		return
	}
	apply := r.URL.Path == "/api/apply"
	if r.Method != "POST" || (!apply && r.URL.Path != "/api/preview") {
		reject(w, 404, "Unknown endpoint")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		reject(w, 403, "Invalid origin")
		return
	}
	if apply && !p.writable {
		reject(w, 403, "Server is in inspection mode")
		return
	}
	var input struct {
		Fields   map[string]string
		Commands [][]string
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128*1024))
	if err != nil || json.Unmarshal(body, &input) != nil || input.Fields == nil {
		reject(w, 400, "Invalid change request")
		return
	}
	if apply {
		p.changes.Lock()
		defer p.changes.Unlock()
	}
	if strings.HasPrefix(r.URL.Path, "/api/dhcp/") {
		if !apply {
			reject(w, 404, "Use the DHCP configuration API")
			return
		}
		switch r.URL.Path {
		case "/api/dhcp/install":
			commands, err := p.dhcpInstallPlan()
			if err == nil {
				err = p.host.runCommands(commands)
			}
			if err != nil {
				reject(w, 400, err.Error())
				return
			}
			reply(w, 200, p.dhcpState())
		case "/api/dhcp/configure":
			config, err := p.dhcpPlan(input.Fields)
			if err == nil {
				err = p.saveDHCP(config)
			}
			if err != nil {
				reject(w, 400, err.Error())
				return
			}
			reply(w, 200, map[string]any{"saved": true, "interface": config.Interface})
		default:
			reject(w, 404, "Unknown DHCP operation")
		}
		return
	}
	if kind := input.Fields["kind"]; kind == "domain" || kind == "domain-remove" {
		var cmds [][]string
		change := func() error {
			var err error
			cmds, err = p.domainChange(input.Fields, input.Commands, apply)
			return err
		}
		if apply {
			err = p.domains.locked(change)
		} else {
			err = change()
		}
		if err != nil {
			reject(w, 400, err.Error())
			return
		}
		action := "Save domain policy and synchronize DNS every minute"
		if kind == "domain-remove" {
			action = "Remove saved domain policy"
		}
		reply(w, 200, map[string]any{"commands": cmds, "preview": fmt.Sprintf("%s: %s → table %s (priority %s)\n%s", action, input.Fields["domain"], input.Fields["table"], input.Fields["priority"], preview(cmds))})
		return
	}
	cmds, err := p.host.plan(input.Fields)
	if err != nil {
		reject(w, 400, err.Error())
		return
	}
	if apply {
		if !reflect.DeepEqual(cmds, input.Commands) {
			reject(w, 400, "Plan changed. Preview the change again.")
			return
		}
		for i, cmd := range cmds {
			if _, err := p.host.run(cmd...); err != nil {
				if i > 0 {
					err = fmt.Errorf("profile saved but live reapply failed: %w. Inspect the profile before retrying", err)
				}
				reject(w, 400, err.Error())
				return
			}
		}
	}
	reply(w, 200, map[string]any{"commands": cmds, "preview": preview(cmds)})
}
