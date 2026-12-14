const $ = id => document.getElementById(id);
if (location.hash.length > 1) {
  sessionStorage.setItem("routegui", location.hash.slice(1));
  history.replaceState(null, "", location.pathname);
}
let data, tab = "route", pending, generation = 0, busy = false;
let refreshId = 0;
const routeFilters = {};
const views = {
  route: ["Routes", "Inspect IPv4 routes and configure a destination, next hop, and routing table.", "Routing table", "Create route"],
  rule: ["Policy rules", "Select a routing table by source network or destination domain. Lower priority numbers run first.", "Active IPv4 rules", "Create policy rule"],
  port: ["Firewall", "Allow incoming traffic through the host’s active firewall manager.", "Current configuration", "Open inbound port"],
  interfaces: ["Interfaces", "Inspect device types, link states, and wireless roles.", "Network interfaces", ""],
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
function field(key, label, options, value = "", placeholder = "") {
  const wrap = el("label", label);
  const control = el(options ? "select" : "input");
  if (options) for (const [id, name] of options) {
    control.add(new Option(name, id));
  } else {
    control.value = value;
    control.placeholder = placeholder;
    control.required = key !== "gateway";
  }
  control.name = key;
  wrap.append(control);
  $("fields").append(wrap);
  return wrap;
}
function resetReview() {
  generation++;
  pending = null;
  $("review").hidden = true;
  $("feedback").textContent = "";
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
  for (const label of ["Interface", "Type", "State", "Link mode", "Wi-Fi mode", "MTU", "Link address"]) {
    head.append(el("th", label));
  }
  const body = table.createTBody();
  for (const device of interfaces) {
    const row = body.insertRow();
    const type = types.get(device.deviceType) || device.deviceType;
    const wifi = device.deviceType === "Wi-Fi" ? device.wirelessMode || "Unavailable" : "—";
    const name = row.insertCell();
    name.append(interfaceIcon(device.deviceType), device.ifname || "Unknown");
    for (const value of [type, device.operstate, device.linkmode, wifi, device.mtu, device.address]) {
      row.append(el("td", value || "Unknown"));
    }
  }
  $("inventory").append(table);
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
  $("editor").hidden = tab === "system" || tab === "interfaces";
  $("firewallInfo").hidden = tab !== "system" || !data;
  $("domainPolicies").hidden = tab !== "rule" || !data;
  if (!data) return;
  if (tab === "interfaces") {
    renderInterfaces(data.interfaces);
    return;
  }
  if (tab === "rule") renderDomainPolicies();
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
    if (data.firewall === "firewalld") field("zone", "Zone", data.zones.map(z => [z,z]));
    field("port","Port",null,"","443");
    field("protocol","Protocol",[["tcp","TCP"],["udp","UDP"]]);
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
    $("feedback").textContent = message;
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
document.querySelectorAll("nav button").forEach(b => b.onclick = () => {tab = b.dataset.tab; render();});
$("refresh").onclick = () => refresh();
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
  try {
    const plan = await api("preview",{fields});
    if (version !== generation) return;
    pending = {fields, commands: plan.commands};
    $("preview").textContent = plan.preview;
    $("apply").disabled = !data.writable || busy;
    $("review").hidden = false;
    if (!data.writable) $("feedback").textContent = "Start RouteGUI with --apply to enable changes.";
  } catch (e) {if (version === generation) $("feedback").textContent = e.message;}
}
$("apply").onclick = async () => {
  if (busy || !pending) return;
  busy = true; $("apply").disabled = true;
  try {
    await api("apply",pending);
    await refresh("Change applied.");
  } catch (e) {resetReview(); $("feedback").textContent = e.message;}
  finally {busy = false;}
};
render();
refresh();
