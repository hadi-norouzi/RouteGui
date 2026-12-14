const $ = id => document.getElementById(id);
if (location.hash.length > 1) {
  sessionStorage.setItem("routegui", location.hash.slice(1));
  history.replaceState(null, "", location.pathname);
}
let data, tab = "route", pending, generation = 0, busy = false;
let refreshId = 0;
let managedInterface = "";
const routeFilters = {};
const views = {
  route: ["Routes", "Inspect IPv4 routes and configure a destination, next hop, and routing table.", "Routing table", "Create route"],
  rule: ["Policy rules", "Select a routing table by source network or destination domain. Lower priority numbers run first.", "Active IPv4 rules", "Create policy rule"],
  port: ["Firewall", "Allow incoming traffic through the host’s active firewall manager.", "Current configuration", "Open inbound port"],
  interfaces: ["Interfaces", "Inspect devices and manage their live network settings.", "Network interfaces", "Manage interface"],
  dhcp: ["DHCP server", "Serve DHCP leases and DNS settings on a selected interface.", "DHCP and DNS", ""],
  system: ["System info", "Host details and current firewall configuration.", "Operating system", ""]
};
async function api(path, body) {
  const options = {headers: {Authorization: "Bearer " + sessionStorage.getItem("routegui")}};
  if (body) Object.assign(options, {method: "POST", body: JSON.stringify(body)});
  const res = await fetch("/api/" + path, options);
  const result = await res.json();
  if (!res.ok) throw Error(result.error);
  return result;
}
function el(tag, text) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
}
function field(key, label, options, value = "", placeholder = "", parent = $("fields")) {
  const wrap = el("label", label);
  const control = el(options ? "select" : "input");
  if (options) for (const [id, name] of options) {
    control.add(new Option(name, id));
  } else {
    control.value = value;
    control.placeholder = placeholder;
    control.required = key !== "gateway";
  }
  if (options && value) control.value = value;
  control.name = key;
  wrap.append(control);
  parent.append(wrap);
  return wrap;
}
function resetReview() {
  generation++;
  pending = null;
  $("review").hidden = true;
  $("feedback").textContent = "";
  $("interfaceReview").hidden = true;
  $("interfaceFeedback").textContent = "";
}
function addRouteFilters(table, keys, headings) {
  const filterRow = table.tHead.insertRow();
  const rows = Array.from(table.tBodies[0].rows);
  const emptyRow = table.tBodies[0].insertRow();
  const message = emptyRow.insertCell();
  message.colSpan = keys.length;
  message.textContent = rows.length ? "No routes match these filters." : "No entries available.";

  function update() {
    const terms = keys.map(key => (routeFilters[key] || "").trim().toLowerCase());
    let matches = 0;
    for (const row of rows) {
      row.hidden = !terms.every((term, i) => row.cells[i].textContent.toLowerCase().includes(term));
      if (!row.hidden) matches++;
    }
    emptyRow.hidden = matches > 0;
  }

  keys.forEach((key, i) => {
    const input = el("input");
    input.type = "search";
    input.placeholder = "Filter";
    input.setAttribute("aria-label", "Filter routes by " + headings[i].toLowerCase());
    input.value = routeFilters[key] || "";
    input.oninput = () => {
      routeFilters[key] = input.value;
      update();
    };
    filterRow.insertCell().append(input);
  });
  update();
}
function renderDomainPolicies() {
  const list = $("domainList");
  list.replaceChildren();
  if (!data.domains?.length) {
    list.append(el("p", "No saved domain policies."));
    return;
  }
  const table = el("table");
  const head = table.createTHead().insertRow();
  ["Domain", "Table", "Priority", "Action"].forEach(label => head.append(el("th", label)));
  const body = table.createTBody();
  for (const policy of data.domains) {
    const row = body.insertRow();
    [policy.domain, policy.table, policy.priority].forEach(value => row.append(el("td", value)));
    const remove = el("button", policy.removing ? "Retry removal" : "Preview removal");
    remove.onclick = () => previewChange({kind: "domain-remove", domain: policy.domain,
      table: policy.table, priority: policy.priority});
    row.insertCell().append(remove);
  }
  list.append(table);
}
const interfacePaths = new Map(Object.entries({
  "Wi-Fi": "M2 8a16 16 0 0 1 20 0 M5.5 12a10.5 10.5 0 0 1 13 0 M9 16a5 5 0 0 1 6 0 M12 20h.01",
  ether: "M3 4h18v12h-4v4H7v-4H3z M7 5v5 M10.5 5v5 M14 5v5 M17.5 5v5",
  loopback: "M4 10h11a5 5 0 0 1 0 10h-3 M9 5l-5 5 5 5",
  bridge: "M2 16h20 M5 20V5 M19 20V5 M5 7q7 12 14 0 M9 12v4 M15 12v4",
  vlan: "M3 4h9l9 9-9 9-9-9z M7.5 8h.01",
  bond: "M4 4v3q0 5 8 5t8-5V4 M12 12v8 M9 17l3 3 3-3",
  wireguard: "M12 2l8 3v6q0 7-8 11-8-4-8-11V5z M8 12l3 3 5-6",
  ovpn: "M5 10h14v11H5z M8 10V7a4 4 0 0 1 8 0v3 M12 14v3",
  veth: "M2 4h7v7H2z M15 13h7v7h-7z M9 7h6v9",
  tun: "M3 20v-7a9 9 0 0 1 18 0v7 M7 20v-7a5 5 0 0 1 10 0v7 M2 20h6 M16 20h6",
  ppp: "M2 9h6v6H2z M16 9h6v6h-6z M8 12h8",
  infiniband: "M2 12c0-6 5-7 10 0s10 6 10 0-5-7-10 0-10 6-10 0z"
}));

function interfaceIcon(type) {
  const ns = "http://www.w3.org/2000/svg";
  const icon = document.createElementNS(ns, "svg");
  icon.setAttribute("class", "interface-icon");
  icon.setAttribute("viewBox", "0 0 24 24");
  icon.setAttribute("aria-hidden", "true");
  const path = document.createElementNS(ns, "path");
  path.setAttribute("d", interfacePaths.get(type) || "M3 4h18v12H3z M12 16v4 M8 20h8");
  icon.append(path);
  return icon;
}
function renderInterfaces(interfaces) {
  if (!interfaces.length) {
    $("inventory").append(el("p", "No interfaces available."));
    return;
  }
  const types = new Map(Object.entries({
    ether: "Ethernet", loopback: "Loopback", bridge: "Bridge", vlan: "VLAN",
    bond: "Bond", wireguard: "WireGuard", veth: "Virtual Ethernet", ovpn: "OpenVPN",
    tun: "TUN/TAP", ppp: "PPP", infiniband: "InfiniBand"
  }));
  const table = el("table");
  const head = table.createTHead().insertRow();
  for (const label of ["Interface", "Type", "Admin state", "Link state", "Link mode", "Wi-Fi mode", "Wi-Fi channels", "MTU", "IPv4 / IPv6 addresses", "Link address", "Action"]) {
    head.append(el("th", label));
  }
  const body = table.createTBody();
  for (const device of interfaces) {
    const row = body.insertRow();
    const type = types.get(device.deviceType) || device.deviceType;
    const wifi = device.deviceType === "Wi-Fi" ? device.wirelessMode || "Unavailable" : "—";
    const name = row.insertCell();
    name.append(interfaceIcon(device.deviceType), device.ifname || "Unknown");
    const adminState = device.adminUp == null ? "Unknown" : device.adminUp ? "Up" : "Down";
    const addresses = device.ipv4 ? [...device.ipv4, ...(device.ipv6 || [])].join(", ") || "None" : "Unavailable";
    const channels = device.deviceType === "Wi-Fi" ? device.wifiChannels?.join(", ") || "Unavailable" : "—";
    for (const value of [type, adminState, device.operstate, device.linkmode, wifi, channels, device.mtu, addresses, device.address]) {
      row.append(el("td", value || "Unknown"));
    }
    const manage = el("button", "Manage");
    manage.setAttribute("aria-label", "Manage " + device.ifname);
    manage.onclick = () => {
      managedInterface = device.ifname;
      resetReview();
      renderInterfaceEditor(device);
      $("interfaceDialog").showModal();
    };
    row.insertCell().append(manage);
  }
  $("inventory").append(table);
}
const interfaceDisconnectActions = new Set([
  "down", "del", "del6", "master", "nomaster", "link.address", "wifi.type",
  "wifi.channel", "ether.speed", "ether.duplex", "ether.autoneg"
]);

function renderInterfaceEditor(device) {
  const fields = $("interfaceFields");
  fields.replaceChildren();
  $("interfaceTitle").textContent = "Manage " + device.ifname;

  function group(title) {
    const section = el("fieldset");
    const controls = el("div");
    controls.className = "interface-controls";
    section.append(el("legend", title), controls);
    fields.append(section);
    return controls;
  }

  function setting(parent, action, label, {key = "value", choices, value, placeholder, optional} = {}) {
    const form = el("form");
    if (key) {
      const wrap = field(key, label, choices, value, placeholder, form);
      wrap.querySelector("input, select").required = !optional;
    }
    const buttons = el("div");
    buttons.className = "setting-actions";
    const button = el("button", key ? "Preview" : "Preview " + label);
    button.setAttribute("aria-label", "Preview " + label);
    buttons.append(button);
    if (action && (action === "mtu" || action === "link.address" ||
      action === "wifi.power" || action === "ether.autoneg")) {
      const save = el("button", "Save");
      save.type = "button";
      save.setAttribute("aria-label", "Save " + label + " to profile");
      save.onclick = () => {
        const values = key ? Object.fromEntries(new FormData(form)) : {};
        const val = values.value ?? values[action] ?? values.mtu;
        previewChange({kind: "interface-save", interface: device.ifname, action, value: val ?? ""});
      };
      buttons.append(save);
    }
    form.append(buttons);
    form.oninput = resetReview;
    form.onsubmit = event => {
      event.preventDefault();
      const values = Object.fromEntries(new FormData(form));
      previewChange({kind: "interfaces", interface: device.ifname, action, ...values});
    };
    parent.append(form);
  }

  const link = group("Link");
  const states = [["up", "Up"], ["down", "Down"]];
  if (device.adminUp == null) states.unshift(["", "Choose a state"]);
  setting(link, "", "Administrative state", {
    key: "action", choices: states, value: device.adminUp == null ? "" : device.adminUp ? "up" : "down"
  });
  setting(link, "mtu", "MTU (bytes)", {key: "mtu", value: device.mtu ?? ""});

  const addresses = group("IP addresses");
  setting(addresses, "add", "Add IPv4 address / prefix", {key: "address", placeholder: "192.168.10.1/24"});
  setting(addresses, "add6", "Add IPv6 address / prefix", {key: "address", placeholder: "2001:db8::1/64"});
  if (device.ipv4?.length) setting(addresses, "del", "Remove IPv4 address", {
    key: "address", choices: device.ipv4.map(ip => [ip, ip])
  });
  if (device.ipv6?.length) setting(addresses, "del6", "Remove IPv6 address", {
    key: "address", choices: device.ipv6.map(ip => [ip, ip])
  });

  const masters = data.interfaces.filter(item =>
    item.ifname !== device.ifname && item.ifname !== device.master &&
    (item.deviceType === "bridge" || item.deviceType === "bond"));
  if (masters.length || device.master) {
    const membership = group("Bridge and bond membership");
    if (masters.length) setting(membership, "master", "Attach to bridge or bond", {
      choices: [["", "Choose an interface"], ...masters.map(item => [item.ifname, item.ifname])]
    });
    if (device.master) setting(membership, "nomaster", "detach from " + device.master, {key: null});
  }

  const status = el("p", "Loading device settings…");
  status.setAttribute("role", "status");
  fields.append(status);
  api("interface-settings?name=" + encodeURIComponent(device.ifname)).then(result => {
    if (!status.isConnected) return;
    status.remove();
    const headings = {
      type: "Device settings", wg: "WireGuard", wifi: "Wi-Fi",
      ether: "Ethernet", offload: "Ethernet offloads"
    };
    const groups = new Map([["link", link]]);
    for (const option of result.settings) {
      const [category] = option.id.split(".");
      if (!groups.has(category)) groups.set(category, group(headings[category] || "Device settings"));
      const choices = option.choices?.map(choice => [choice, choice]);
      const current = !choices || option.choices.includes(option.current) ? option.current : "";
      if (choices && !current) choices.unshift(["", "Choose a value"]);
      setting(groups.get(category), option.id, option.label, {
        choices, value: current, optional: option.id === "link.alias"
      });
    }
  }).catch(error => {
    if (status.isConnected) status.textContent = error.message;
  });
}
function render() {
  resetReview();
  ["title","intro","listTitle","formTitle"].forEach((id,i) => $(id).textContent = views[tab][i]);
  for (const btn of document.querySelectorAll("nav button")) {
    if (btn.dataset.tab === tab) btn.setAttribute("aria-current","page");
    else btn.removeAttribute("aria-current");
  }
  $("inventory").replaceChildren();
  $("fields").replaceChildren();
  const form = $("form");
  form.hidden = !data;
  $("firewallInfo").hidden = tab !== "system" || !data;
  $("domainPolicies").hidden = tab !== "rule" || !data;
  $("dhcpPanel").hidden = tab !== "dhcp" || !data;
  $("editor").hidden = tab === "system" || tab === "interfaces" || tab === "dhcp";
  if ((!data || tab !== "interfaces") && $("interfaceDialog").open) $("interfaceDialog").close();
  if (!data) return;
  if (tab === "interfaces") {
    renderInterfaces(data.interfaces);
    if ($("interfaceDialog").open) {
      const device = data.interfaces.find(item => item.ifname === managedInterface);
      if (device) renderInterfaceEditor(device);
      else $("interfaceDialog").close();
    }
    return;
  }
  if (tab === "rule") renderDomainPolicies();
  if (tab === "dhcp") {
    const installed = data.dhcp?.installed;
    $("dhcpStatus").textContent = installed
      ? "dnsmasq is installed. DHCP requires a static IPv4 address on the selected interface."
      : data.dhcp?.packageManager
        ? "dnsmasq is missing. Install it with " + data.dhcp.packageManager + " to enable DHCP."
        : "dnsmasq is missing and no supported package manager was detected.";
    $("installDnsmasq").hidden = installed || !data.dhcp?.packageManager;
    $("dhcpForm").hidden = !installed;
    $("dhcpFields").replaceChildren();
    if (installed) {
      const ipv4Interfaces = data.interfaces.filter(item => item.ipv4?.length);
      field("interface", "Interface", ipv4Interfaces.map(item => [item.ifname, item.ifname]), "", "", $("dhcpFields"));
      field("start", "Lease range start", null, "", "192.168.1.100", $("dhcpFields"));
      field("end", "Lease range end", null, "", "192.168.1.200", $("dhcpFields"));
      field("lease", "Lease duration", [["1h","1 hour"],["12h","12 hours"],["24h","24 hours"],["7d","7 days"]], "12h", "", $("dhcpFields"));
      field("dns", "DNS servers (comma separated)", null, "", "1.1.1.1, 8.8.8.8", $("dhcpFields"));
    }
    return;
  }
  if (tab === "system") {
    const details = el("dl");
    for (const [label, value] of [
      ["Hostname", data.host],
      ["Distribution", data.os?.distribution],
      ["Kernel release", data.os?.kernel]
    ]) {
      details.append(el("dt", label), el("dd", value || "Unavailable"));
    }
    $("inventory").append(details);
    $("manager").textContent = data.firewall === "unavailable"
      ? "An active firewalld or UFW manager could not be identified."
      : "Active manager: " + (data.firewall === "ufw" ? "UFW" : data.firewall);
    $("configuration").hidden = data.firewall === "unavailable";
    $("configuration").textContent = data.firewallRules || "Configuration details unavailable.";
    return;
  }
  if (tab === "port") {
    $("inventory").append(el("pre", data.firewallRules || "No supported active firewall detected."));
    form.hidden = data.firewall === "unavailable";
    if (form.hidden) return;
    field("action", "Action", data.firewall === "ufw"
      ? [["allow","Allow"],["deny","Deny"],["remove","Remove an allow rule"]]
      : [["allow","Allow"],["remove","Remove"]]);
    field("persistence", "When to apply", [["runtime","Runtime"],["permanent","Permanent"]]);
    if (data.firewall === "firewalld") {
      field("zone", "Zone", data.zones.map(z => [z,z]));
      field("targetType", "Rule type", [["port","Port"],["service","Named service"]]);
      field("service", "Service", (data.firewallServices || []).map(s => [s,s]));
      field("port","Port",null,"","443");
      field("protocol","Protocol",[["tcp","TCP"],["udp","UDP"]]);
      const target = () => {
        const service = form.elements.targetType.value === "service";
        form.elements.service.disabled = !service;
        form.elements.port.disabled = service;
        form.elements.protocol.disabled = service;
      };
      form.elements.targetType.onchange = target;
      target();
    } else {
      field("port","Port",null,"","443");
      field("protocol","Protocol",[["tcp","TCP"],["udp","UDP"]]);
      form.elements.persistence.disabled = true;
    }
    $("intro").textContent += data.firewall === "ufw" ? " UFW saves port allowances across reboots." : " firewalld changes apply to the runtime configuration.";
    return;
  }
  const route = tab === "route";
  const rows = route ? data.routes : data.rules;
  const keys = route ? ["type","dst","gateway","dev","table","metric"] : ["priority","src","dst","table","action"];
  const headings = route ? ["Type","Destination","Gateway","Interface","Table","Metric"] : ["Priority","From","To","Table","Action"];
  if (route || rows.length) {
    const table = el("table"), head = table.createTHead().insertRow();
    headings.forEach(h => head.append(el("th",h)));
    const tbody = table.createTBody();
    for (const row of rows) {
      const tr = tbody.insertRow();
      const defaults = route ? {type:"unicast",table:"main"} : {src:"all",dst:"all"};
      keys.forEach(k => tr.append(el("td",row[k] ?? defaults[k] ?? "—")));
    }
    if (route) addRouteFilters(table, keys, headings);
    $("inventory").append(table);
  } else $("inventory").append(el("p","No entries available."));
  const match = route ? null : field("match", "Match traffic by", [
    ["source", "Source network"], ["domain", "Destination domain"]
  ]);
  const mode = field("mode","Configuration",[["live","Runtime only"],["profile","NetworkManager profile"]]);
  const dev = field("interface","Interface",data.interfaces.map(i => [i.ifname,i.ifname]));
  dev.hidden = !route;
  mode.onchange = () => dev.hidden = !route && form.elements.mode.value === "live";
  const prefix = field("prefix",route ? "Destination CIDR" : "Source CIDR",null,"",route ? "10.40.0.0/16" : "192.168.20.0/24");
  if (route) {
    field("gateway","Gateway (optional)",null,"","192.168.1.1");
    field("metric","Metric",null,"100");
  } else {
    const domain = field("domain", "Exact hostname", null, "", "updates.example.com");
    const note = el("p", "RouteGUI refreshes IPv4 answers every minute while running with --apply. All traffic to a shared address follows the same rule.");
    domain.append(note);
    function setMatch() {
      const byDomain = form.elements.match.value === "domain";
      domain.hidden = !byDomain;
      form.elements.domain.disabled = !byDomain;
      prefix.hidden = byDomain;
      form.elements.prefix.disabled = byDomain;
      mode.hidden = byDomain;
      dev.hidden = byDomain || form.elements.mode.value === "live";
    }
    match.onchange = setMatch;
    setMatch();
    field("priority","Priority",null,"1000");
  }
  field("table","Routing table ID",null,route ? "254" : "200");
}
async function refresh(message = "") {
  const id = ++refreshId;
  $("listStatus").textContent = data ? "Refreshing…" : "Loading…";
  $("inventory").setAttribute("aria-busy", "true");
  $("refresh").disabled = true;
  try {
    const next = await api("state");
    if (id !== refreshId) return;
    data = next;
    $("host").textContent = data.host;
    $("mode").textContent = data.writable ? "Configuration enabled" : "Inspection mode";
    $("errors").textContent = data.errors.join("\n");
    render();
    if ($("interfaceDialog").open) {
      $("interfaceStatus").textContent = message;
      if (message) $("interfaceTitle").scrollIntoView({block: "nearest"});
    } else $("feedback").textContent = message;
  } catch (e) {
    if (id !== refreshId) return;
    data = null;
    render();
    $("mode").textContent = "Connection failed";
    $("errors").textContent = e.message;
  } finally {
    if (id === refreshId) {
      $("listStatus").textContent = "";
      $("inventory").setAttribute("aria-busy", "false");
      $("refresh").disabled = false;
    }
  }
}
$("closeInterface").onclick = () => $("interfaceDialog").close();
$("interfaceDialog").onclose = () => {
  resetReview();
  $("interfaceFields").replaceChildren();
  $("interfaceStatus").textContent = "";
  const opener = Array.from($("inventory").querySelectorAll("button"))
    .find(button => button.getAttribute("aria-label") === "Manage " + managedInterface);
  if (opener) opener.focus();
  managedInterface = "";
};
document.querySelectorAll("nav button").forEach(b => b.onclick = () => {tab = b.dataset.tab; render();});
$("refresh").onclick = () => refresh();
$("installDnsmasq").onclick = async () => {
  $("installDnsmasq").disabled = true;
  $("dhcpStatus").textContent = "Installing dnsmasq…";
  try {
    await api("dhcp/install", {fields: {}});
    await refresh("dnsmasq installed.");
  } catch (error) {
    $("dhcpStatus").textContent = error.message;
  } finally {
    $("installDnsmasq").disabled = false;
  }
};
$("dhcpForm").onsubmit = async event => {
  event.preventDefault();
  const fields = Object.fromEntries(new FormData(event.currentTarget));
  $("saveDhcp").disabled = true;
  $("dhcpStatus").textContent = "Saving DHCP configuration…";
  try {
    await api("dhcp/configure", {fields});
    $("dhcpStatus").textContent = "DHCP is enabled on " + fields.interface + ".";
  } catch (error) {
    $("dhcpStatus").textContent = error.message;
  } finally {
    $("saveDhcp").disabled = false;
  }
};
$("form").oninput = resetReview;
$("form").onsubmit = async e => {
  e.preventDefault();
  const fields = {...Object.fromEntries(new FormData(e.target)), kind: tab, manager: data.firewall};
  if (tab === "rule" && fields.match === "domain") fields.kind = "domain";
  await previewChange(fields);
};
async function previewChange(fields) {
  resetReview();
  const version = generation;
  const isInterface = fields.kind === "interfaces" || fields.kind === "interface-save";
  const review = $(isInterface ? "interfaceReview" : "review");
  const feedback = $(isInterface ? "interfaceFeedback" : "feedback");
  try {
    const plan = await api("preview",{fields});
    if (version !== generation || (isInterface && !$("interfaceDialog").open)) return;
    pending = {fields, commands: plan.commands};
    $(isInterface ? "interfacePreview" : "preview").textContent = plan.preview;
    $(isInterface ? "interfaceApply" : "apply").disabled = !data.writable || busy;
    const notes = [];
    if (fields.kind === "interfaces" && interfaceDisconnectActions.has(fields.action)) {
      notes.push("This change can disconnect management sessions using this interface.");
    }
    if (!data.writable) notes.push("Start RouteGUI with --apply to enable changes.");
    $(isInterface ? "interfaceReviewNote" : "feedback").textContent = notes.join(" ");
    review.hidden = false;
    if (isInterface) review.focus();
  } catch (e) {
    if (version !== generation || (isInterface && !$("interfaceDialog").open)) return;
    feedback.textContent = e.message;
    if (isInterface) feedback.scrollIntoView({block: "nearest"});
  }
}
async function applyChange(event) {
  if (busy || !pending) return;
  busy = true;
  const button = event.currentTarget;
  const version = generation;
  button.disabled = true;
  try {
    await api("apply",pending);
    await refresh("Change applied.");
  } catch (e) {
    if (version === generation) {
      resetReview();
      const feedback = $(button.id === "interfaceApply" ? "interfaceFeedback" : "feedback");
      feedback.textContent = e.message;
      if (button.id === "interfaceApply") feedback.scrollIntoView({block: "nearest"});
    }
  } finally {
    busy = false;
    if (pending) $(pending.fields.kind === "interfaces" || pending.fields.kind === "interface-save" ? "interfaceApply" : "apply").disabled = !data.writable;
  }
}
$("apply").onclick = applyChange;
$("interfaceApply").onclick = applyChange;
render();
refresh();
