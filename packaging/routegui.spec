Name:           routegui
Version:        %{pkg_version}
Release:        %{pkg_release}
Summary:        Web panel for Linux routes, policy rules and firewall ports
License:        LicenseRef-Unspecified
Source0:        routegui.tar.gz
Requires:       (iproute or iproute2)

%global debug_package %{nil}

%description
RouteGUI provides a local web interface for inspecting and configuring IPv4
routes, source-based policy rules, and firewall ports on Linux.

%install
mkdir -p "%{buildroot}"
tar -xzf "%{SOURCE0}" -C "%{buildroot}"

%files
%defattr(-,root,root,-)
/usr/bin/routegui
/usr/share/routegui/
