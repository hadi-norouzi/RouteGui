import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {closeSync, mkdtempSync, openSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {join} from "node:path";
import test from "node:test";
import {pathToFileURL} from "node:url";

test("Manage shows settings together and previews only the submitted setting", () => {
  const tmp = mkdtempSync(join(tmpdir(), "routegui-test-"));
  try {
    const markup = readFileSync(new URL("../public/index.html", import.meta.url), "utf8");
    const app = readFileSync(new URL("../public/app.js", import.meta.url), "utf8");
    const html = markup.replace(/<script[^>]*><\/script>/, "");
    const page = join(tmp, "index.html");
    writeFileSync(page, html.replace("</body>", () => `<script>
      const previews = [];
      window.fetch = async (path, options) => {
        let payload;
        if (path === "/api/state") payload = {
          host: "test", writable: true, errors: [], routes: [],
          interfaces: [{ifname: "eth0", deviceType: "ether", adminUp: true, mtu: 1500,
            ipv4: ["192.0.2.1/24"]}]
        };
        else if (path === "/api/interface-settings?name=eth0") payload = {settings: [
          {id: "link.alias", label: "Interface alias", current: "LAN"},
          {id: "ether.duplex", label: "Ethernet duplex", choices: ["half", "full"], current: "full"}
        ]};
        else if (path === "/api/preview") {
          previews.push(JSON.parse(options.body).fields);
          payload = {preview: "Example command", commands: []};
        } else throw Error("Unexpected request " + path);
        return {ok: true, json: async () => payload};
      };
      ${app}
      function check(condition, message) {
        if (!condition) throw Error(message);
      }
      async function settleRequests() {
        for (let step = 0; step < 8; step++) await Promise.resolve();
      }
      (async () => {
        await settleRequests();
        document.querySelector('[data-tab="interfaces"]').click();
        document.querySelector('[aria-label="Manage eth0"]').click();
        await settleRequests();
        const dialog = document.querySelector("dialog");
        const mtu = dialog.querySelector('input[name="mtu"]');
        const alias = dialog.querySelector('input[name="value"]');
        const duplex = dialog.querySelector('.interface-controls select[name="value"]');
        check(dialog.open && mtu.value === "1500" && alias.value === "LAN", "Missing visible text settings");
        check([...duplex.options].map(option => option.value).join(",") === "half,full"
          && duplex.value === "full", "Expected duplex values and the current value");
        check(dialog.querySelector('select[name="address"]').value === "192.0.2.1/24", "Missing assigned address");
        duplex.value = "half";
        duplex.closest("form").querySelector("button").click();
        await settleRequests();
        check(JSON.stringify(previews) ===
          '[{"kind":"interfaces","interface":"eth0","action":"ether.duplex","value":"half"}]',
          "Preview submitted unexpected fields");
        check(!document.querySelector("#interfaceReview").hidden, "Missing command preview");
        document.body.dataset.result = "passed";
      })().catch(error => document.body.dataset.result = error.message);
    </script></body>`));
    const output = join(tmp, "result.html");
    const stdout = openSync(output, "w");
    try {
      execFileSync(process.env.CHROME_BIN || "google-chrome", [
        "--headless", "--no-first-run", "--disable-gpu", "--virtual-time-budget=2000",
        "--user-data-dir=" + join(tmp, "profile"), "--dump-dom", pathToFileURL(page).href
      ], {timeout: 15000, stdio: ["ignore", stdout, "ignore"]});
    } finally {
      closeSync(stdout);
    }
    const result = readFileSync(output, "utf8");
    const outcome = result.match(/<body[^>]*data-result="([^"]*)"/)?.[1];
    assert.ok(outcome, "The browser did not report a test result");
    assert.equal(outcome, "passed");
  } finally {
    rmSync(tmp, {recursive: true, force: true});
  }
});
