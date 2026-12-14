package main

import (
	"io/fs"
	"strings"
)

// Linux distributions can supply os-release in either location. The local
// override takes precedence over the vendor file.
func operatingSystem(files fs.FS) map[string]string {
	release, err := fs.ReadFile(files, "etc/os-release")
	if err != nil {
		release, _ = fs.ReadFile(files, "usr/lib/os-release")
	}
	values := make(map[string]string)
	for _, line := range strings.Split(string(release), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || (key != "PRETTY_NAME" && key != "NAME" && key != "VERSION") {
			continue
		}
		if len(value) >= 2 && value[0] == value[len(value)-1] {
			switch value[0] {
			case '\'':
				value = value[1 : len(value)-1]
			case '"':
				value = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\$`, "$", "\\`", "`").Replace(value[1 : len(value)-1])
			}
		}
		values[key] = value
	}
	name := values["PRETTY_NAME"]
	if name == "" {
		name = strings.TrimSpace(values["NAME"] + " " + values["VERSION"])
	}
	kernel, _ := fs.ReadFile(files, "proc/sys/kernel/osrelease")
	return map[string]string{"distribution": name, "kernel": strings.TrimSpace(string(kernel))}
}
