const $ = (id) => document.getElementById(id);
const state = { cfg: null };

async function api(path, opts) {
  const r = await fetch(path, opts);
  if (r.ok) return r.status === 204 ? null : r.json();
  const text = await r.text();
  let msg = text || r.status + " " + r.statusText;
  let issues;
  try {
    const j = JSON.parse(text);
    if (Array.isArray(j)) {
      issues = j;
      if (j[0] && j[0].message) msg = j[0].message;
    } else if (j && j.message) {
      msg = j.message;
    } else if (j && j.error) {
      msg = j.error;
    }
  } catch (e) { /* keep raw text */ }
  throw Object.assign(new Error(msg), { issues });
}

function postJSON(path, body) {
  return api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}
function putJSON(path, body) {
  return api(path, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

let toastTimer;
function toast(msg, isErr, sticky) {
  const el = $("toast");
  el.textContent = msg;
  el.classList.toggle("err", !!isErr);
  el.classList.add("show");
  clearTimeout(toastTimer);
  if (!sticky) {
    toastTimer = setTimeout(() => el.classList.remove("show"), 3200);
  }
}
function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
function isNetworkError(e) {
  return e instanceof TypeError || /load failed|failed to fetch|network/i.test(e.message);
}
async function waitForServer(timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      await api("/api/status");
      return true;
    } catch (e) {
      await sleep(700);
    }
  }
  return false;
}

function el(tag, cls, text) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text != null) n.textContent = text;
  return n;
}
function cell(label, text, cls) {
  const td = el("td", cls || null, text);
  if (label) td.dataset.label = label;
  return td;
}
function rowHeader(text) {
  const th = el("th", "mono", text);
  th.scope = "row";
  return th;
}
function actionButton(label, cls, onClick) {
  const b = el("button", cls || "btn btn-sm");
  b.type = "button";
  b.textContent = label;
  b.onclick = onClick;
  return b;
}

function renderRecords(records) {
  const tbody = $("records");
  tbody.textContent = "";
  const list = records || [];
  $("records-empty").hidden = list.length > 0;
  for (const r of list) {
    const tr = el("tr");
    tr.append(rowHeader(r.name), cell("Target", r.target, "mono"), cell("Port", r.port ? String(r.port) : "—", "mono"));
    const actions = el("td", "actions");
    actions.append(
      actionButton("Edit", "btn btn-sm", () => openRecordDialog(r)),
      actionButton("Delete", "btn btn-sm btn-danger", () => deleteRecord(r))
    );
    tr.append(actions);
    tbody.append(tr);
  }
}

function fmtDate(iso) {
  return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

function renderOverrides(overrides) {
  const tbody = $("overrides");
  tbody.textContent = "";
  const list = overrides || [];
  $("overrides-empty").hidden = list.length > 0;
  for (const o of list) {
    const tr = el("tr");
    const stateTd = el("td");
    stateTd.dataset.label = "State";
    stateTd.append(el("span", "badge " + (o.state === "active" ? "active" : "expired"), o.state));
    const actions = el("td", "actions");
    actions.append(
      actionButton("Extend", "btn btn-sm", () => openOverrideDialog(o)),
      actionButton("Delete", "btn btn-sm btn-danger", () => deleteOverride(o))
    );
    tr.append(rowHeader(o.name), cell("Target", o.target, "mono"), cell("Expires", fmtDate(o.expires_at)), stateTd, actions);
    tbody.append(tr);
  }
}

function renderSettings(cfg) {
  state.cfg = cfg;
  const zones = $("zones");
  zones.textContent = "";
  for (const z of cfg.zones || []) {
    const chip = el("span", "chip", "." + z.tld);
    const x = el("button", "chip-x", "×");
    x.type = "button";
    x.title = "Remove zone";
    x.onclick = () => {
      cfg.zones = cfg.zones.filter((o) => o.tld !== z.tld);
      if (!cfg.zones.some((o) => o.tld === cfg.default_tld)) {
        cfg.default_tld = cfg.zones.length ? cfg.zones[0].tld : "";
      }
      renderSettings(cfg);
    };
    chip.append(x);
    zones.append(chip);
  }
  const sel = $("default-zone");
  sel.textContent = "";
  for (const z of cfg.zones || []) {
    const o = el("option", null, z.tld);
    o.value = z.tld;
    if (z.tld === cfg.default_tld) o.selected = true;
    sel.append(o);
  }
  $("single-word").checked = !!(cfg.single_word_names && cfg.single_word_names.enabled);
  const tls = cfg.proxy && cfg.proxy.tls ? cfg.proxy.tls : {};
  $("tls-enabled").checked = !!tls.enabled;
  $("tls-redirect").checked = !!tls.redirect;
  $("tls-redirect").disabled = !tls.enabled;
}

function addZone() {
  if (!state.cfg) return;
  const v = $("new-zone").value.trim().toLowerCase().replace(/^\./, "");
  if (!v) return;
  if (!state.cfg.zones.some((z) => z.tld === v)) state.cfg.zones.push({ tld: v });
  $("new-zone").value = "";
  renderSettings(state.cfg);
}

async function saveSettings() {
  if (!state.cfg) return;
  const cfg = JSON.parse(JSON.stringify(state.cfg));
  cfg.default_tld = $("default-zone").value;
  cfg.single_word_names = { enabled: $("single-word").checked };
  cfg.proxy = cfg.proxy || {};
  cfg.proxy.tls = cfg.proxy.tls || {};
  cfg.proxy.tls.enabled = $("tls-enabled").checked;
  cfg.proxy.tls.redirect = $("tls-redirect").checked;
  try {
    await putJSON("/api/config", cfg);
    toast("Settings saved — run `sudo ./bin/localdns install` to apply");
    load();
  } catch (err) {
    toast(err.message, true);
  }
}

function renderConfig(cfg) {
  const zones = $("zones");
  zones.textContent = "";
  for (const z of cfg.zones || []) zones.append(el("span", "chip", "." + z.tld));
  $("dns-port").textContent = String(cfg.dns.port);
  $("webui").textContent = cfg.webui.listen + ":" + cfg.webui.port;
}

async function load() {
  try {
    const [status, cfg, lan] = await Promise.all([api("/api/status"), api("/api/config"), api("/api/local-ip")]);
    $("status-line").textContent = "DNS :" + status.dns_port + " · Web UI " + cfg.webui.listen + ":" + cfg.webui.port;
    $("status-pill").textContent = "Running";
    $("status-pill").classList.remove("err");
    $("lan-ip").textContent = lan.ip || "—";
    state.cfg = cfg;
    renderConfig(cfg);
    renderSettings(cfg);
    renderRecords(cfg.records);
    renderOverrides(cfg.overrides);
  } catch (e) {
    $("status-line").textContent = "Error: " + e.message;
    $("status-pill").textContent = "Error";
    $("status-pill").classList.add("err");
  }
}

function markInvalid(form, issues) {
  for (const input of form.querySelectorAll("input")) input.removeAttribute("aria-invalid");
  if (!issues) return;
  let first = null;
  for (const issue of issues) {
    const field = String(issue.field || "").split(".").pop();
    const input = form.querySelector('[name="' + field + '"]');
    if (!input) continue;
    input.setAttribute("aria-invalid", "true");
    if (!first) first = input;
  }
  if (first) first.focus();
}

function openRecordDialog(record) {
  $("record-dialog-title").textContent = record ? "Edit record" : "Add record";
  $("record-id").value = record ? record.id : "";
  $("record-name").value = record ? record.name : "";
  $("record-target").value = record ? record.target : "127.0.0.1";
  $("record-port").value = record && record.port ? String(record.port) : "";
  $("record-dialog").showModal();
  $("record-name").focus();
}

$("record-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const id = $("record-id").value;
  const body = {
    name: $("record-name").value.trim(),
    target: $("record-target").value.trim(),
    port: +$("record-port").value || undefined,
  };
  try {
    if (id) await putJSON("/api/records/" + encodeURIComponent(id), body);
    else await postJSON("/api/records", body);
    $("record-dialog").close();
    toast(id ? "Record updated" : "Record added");
    if (body.name && body.name.indexOf(".") === -1) {
      toast("Single-word name saved — click Apply to write /etc/hosts", false);
    }
    load();
  } catch (err) {
    markInvalid($("record-form"), err.issues);
    toast(err.message, true);
  }
});

async function deleteRecord(r) {
  if (!(await confirmDialog("Delete record “" + r.name + "”?"))) return;
  try {
    await api("/api/records/" + encodeURIComponent(r.id), { method: "DELETE" });
    toast("Record deleted");
    load();
  } catch (e) {
    toast(e.message, true);
  }
}

function openOverrideDialog(override) {
  const isExtend = !!override;
  $("override-dialog-title").textContent = isExtend ? "Extend override" : "Add override";
  $("override-id").value = override ? override.id : "";
  $("override-name").value = override ? override.name : "";
  $("override-target").value = override ? override.target : "127.0.0.1";
  $("override-name").disabled = isExtend;
  $("override-target").disabled = isExtend;
  $("override-ttl").value = "2";
  $("override-risk").checked = false;
  $("override-dialog").showModal();
  if (!isExtend) $("override-name").focus();
}

$("override-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const id = $("override-id").value;
  const body = {
    name: $("override-name").value.trim(),
    target: $("override-target").value.trim(),
    ttl_hours: +$("override-ttl").value,
    acknowledge_risk: $("override-risk").checked,
  };
  try {
    if (id) await postJSON("/api/overrides/" + encodeURIComponent(id) + "/extend", body);
    else await postJSON("/api/overrides", body);
    $("override-dialog").close();
    toast(id ? "Override extended" : "Override added");
    load();
  } catch (err) {
    markInvalid($("override-form"), err.issues);
    toast(err.message, true);
  }
});

async function deleteOverride(o) {
  if (!(await confirmDialog("Delete override for “" + o.name + "”?"))) return;
  try {
    await api("/api/overrides/" + encodeURIComponent(o.id), { method: "DELETE" });
    toast("Override deleted");
    load();
  } catch (e) {
    toast(e.message, true);
  }
}

function confirmDialog(text) {
  return new Promise((resolve) => {
    const d = $("confirm-dialog");
    $("confirm-text").textContent = text;
    d.returnValue = "";
    d.showModal();
    d.addEventListener("close", () => resolve(d.returnValue === "ok"), { once: true });
  });
}

async function applyChanges() {
  const btn = $("apply-settings");
  const prev = btn.textContent;
  btn.disabled = true;
  btn.textContent = "Applying…";
  toast("Waiting for administrator approval…", false, true);
  try {
    const r = await api("/api/apply", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-LocalDNS": "1" },
      body: "{}",
    });
    if (r && r.output) console.log(r.output);
    if (r && r.ok) {
      toast("Applied — services are ready", false);
    } else {
      toast("Apply failed: " + ((r && r.error) || "unknown error"), true, true);
    }
    load();
  } catch (e) {
    if (isNetworkError(e)) {
      toast("Server restarted — waiting for it to come back…", false, true);
      const back = await waitForServer(30000);
      if (back) {
        toast("Server is back — applied", false);
        load();
      } else {
        toast("Server did not come back — run `localdns doctor`", true, true);
      }
    } else {
      toast(e.message, true, true);
    }
  } finally {
    btn.disabled = false;
    btn.textContent = prev;
  }
}

$("tls-enabled").addEventListener("change", () => {
  $("tls-redirect").disabled = !$("tls-enabled").checked;
  if (!$("tls-enabled").checked) $("tls-redirect").checked = false;
});
$("save-settings").onclick = saveSettings;
$("add-zone").onclick = addZone;
$("new-zone").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); addZone(); } });
$("apply-settings").onclick = applyChanges;
$("add-record").onclick = () => openRecordDialog(null);
$("add-override").onclick = () => openOverrideDialog(null);

for (const b of document.querySelectorAll("[data-close]")) {
  b.addEventListener("click", () => b.closest("dialog").close());
}
for (const form of document.querySelectorAll("form")) {
  form.addEventListener("input", (e) => {
    if (e.target && e.target.removeAttribute) e.target.removeAttribute("aria-invalid");
  });
}

load();
