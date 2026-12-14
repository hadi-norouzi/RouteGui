# RouteGUI

A standalone, single-host web panel for Linux IPv4 static routes, source-based policy routing, and inbound firewall ports. The two projects share a same-origin JSON API.

- `frontend/` contains the browser app in plain HTML, CSS, and JavaScript. The deployable assets are in `frontend/public/`.
- `server/` is a Go module using the standard library. The server handles session authentication, reads Linux network state, validates change requests, and executes reviewed changes.

## Run locally

Install Go 1.22 or later and iproute2 (the `ip` command). From the repository root:

```sh
cd server
go run -buildvcs=false .
```

The server serves the frontend directly from its sibling project. Edits to the frontend take effect on browser refresh.

Open the private session URL printed in your terminal. The panel binds to `127.0.0.1:8787`. The session token grants access for the lifetime of the server. Keep the URL private. To manage a remote router, forward the port from your workstation with `ssh -L 8787:127.0.0.1:8787 admin@router`, then open the printed URL locally.

To enable writes, stop the inspection server and run:

```sh
go build -buildvcs=false -o routegui .
sudo ./routegui --apply
```

Use a trusted copy of the server and its web assets for a privileged session. Keep console access when changing remote routing. Preview shows the commands before applying them. This version has no automatic rollback.

## Configure a router

- **Interfaces** shows device type, operational state, kernel link mode, MTU, and link addresses. Select **Manage** to see settings for that device. **Preview** applies a setting for the current session. **Save** previews a supported NetworkManager profile update, then applies it and asks NetworkManager to reapply the active connection. Save availability depends on the interface type and active profile. Runtime settings without a supported profile equivalent remain previewable. Other device options include bridge, bond, VLAN, and tunnel controls, Wi-Fi controls with `iw`, Ethernet controls with `ethtool`, and WireGuard listen port and firewall mark with `wg`.
- **Routes** lists kernel routes across tables. Runtime mode adds an IPv4 route through iproute2. Profile mode requires an active NetworkManager connection on the selected interface and `nmcli`. It appends the route to that profile and reapplies the device.
- **Policy rules** selects a routing table by source prefix and priority. For a second uplink, first populate table 200 with the required connected routes and a default route via the second gateway. Then add a rule from your client subnet to table 200, using an unused priority such as 1000. In profile mode the interface identifies the profile that owns the rule.
- **Firewall** detects firewalld or UFW. On firewalld select a zone to open a runtime TCP or UDP port. On active UFW an inbound allowance is persistent. If ownership is ambiguous or detection fails, firewall changes are unavailable. UFW inspection may require root even in inspection mode.

Runtime routes and rules can disappear on reboot or network reconfiguration. Profile changes survive reboot. The panel supports adding entries. Use native administration tools to edit or remove them. Host forwarding, inter-zone policy, NAT, IPv6, and raw nftables configuration are outside this release.

## Domain-based policy routing

In **Policy rules**, choose **Destination domain**. Enter an exact hostname such as `updates.example.com`, the ID of a populated routing table, and an unused priority. For a second uplink, create a default route through that uplink in table 200, then select table 200 here. Preview displays the destination rules for the router’s current IPv4 DNS answers. Apply saves the policy. Use **Preview removal** to review and delete it.

With `--apply`, RouteGUI synchronizes saved policies on startup and every minute. It adds newly resolved addresses before removing stale ones. On a DNS failure or empty IPv4 answer it keeps the last installed rules and retries. The server logs synchronization errors. Policies are stored in `/var/lib/routegui/domains.json`; use `--state-dir` to choose another trusted directory. Reserve each policy’s priority for RouteGUI, which tags its rules with protocol 242.

Matching uses destination IP addresses. Domains sharing an address share its routing behavior, and clients receiving different DNS answers may use a different uplink. The feature supports exact IPv4 hostnames. A domain policy uses the routes already configured in its selected table.

## Development

From `frontend/`, run `npm test` to check the JavaScript syntax or `npm run build` to export the static app to `dist/`. Run `npm run test:browser` with Google Chrome installed to exercise the interface dialog against a mocked API. Set `CHROME_BIN` to use a different Chromium executable. These scripts use Node.js 18+ and require no npm package installation.

From `server/`, run `go test -buildvcs=false ./...` for the HTTP handler and command-planning tests. The tests simulate networking commands. Use `./routegui --frontend ../frontend/dist` to serve an exported build, or `./routegui --frontend=""` to run the authenticated API alone.

## Build Linux packages

Run `make deps` to install Go, GNU Make, tar, and RPM/DEB packaging tools through the detected DNF, APT, APK, or Pacman package manager. This target uses sudo. Run `make packages` from the repository root to produce x86_64 and aarch64 RPM and DEB packages in `dist/`. Use `make rpm` or `make deb` to build one format, or `make rpm-aarch64` and `make deb-x86_64` for one architecture. Go 1.22+ is required. DEB builds require `dpkg-deb` with `--root-owner-group` support.

The default version is `0.1.0-1`. Override the version and release with `make packages VERSION=0.2.0 RELEASE=1`. For distribution, set `MAINTAINER='Name <email>'` for the DEB metadata and update the placeholder license in `packaging/routegui.spec` once a project license is selected.

Both packages install `/usr/bin/routegui` and serve frontend assets from `/usr/share/routegui`. After installation, run `routegui` from any directory to open an inspection session.

## OpenWrt packages

`openwrt/routegui/Makefile` is an OpenWrt package definition. Copy or symlink `openwrt/routegui` into an OpenWrt SDK or buildroot package directory, then build with `make package/routegui/compile V=s`. Select x86_64 or aarch64 in the SDK configuration before building. The SDK emits its native `.ipk` or `.apk` format. A host Go compiler must be available to the SDK build environment.
