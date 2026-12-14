package main

import (
	"testing"
	"testing/fstest"
)

func TestOperatingSystem(t *testing.T) {
	files := fstest.MapFS{
		"etc/os-release":            {Data: []byte("PRETTY_NAME=\"Router Linux 3\"\n")},
		"usr/lib/os-release":        {Data: []byte("NAME='Vendor Linux'\nVERSION=2\n")},
		"proc/sys/kernel/osrelease": {Data: []byte("6.8-router\n")},
	}
	got := operatingSystem(files)
	if got["distribution"] != "Router Linux 3" || got["kernel"] != "6.8-router" {
		t.Fatal(got)
	}
	delete(files, "etc/os-release")
	if got := operatingSystem(files)["distribution"]; got != "Vendor Linux 2" {
		t.Fatal(got)
	}
}
