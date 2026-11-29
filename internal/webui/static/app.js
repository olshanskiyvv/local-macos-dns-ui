async function api(path, opts) {
  const r = await fetch(path, opts);
  if (!r.ok) throw new Error(await r.text());
  return r.status === 204 ? null : r.json();
}
function cell(text) { const td = document.createElement("td"); td.textContent = text; return td; }
function action(label, fn) {
  const td = document.createElement("td");
  const b = document.createElement("button");
  b.textContent = label; b.onclick = fn; td.appendChild(b); return td;
}
function postJSON(path, body) {
  return api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

async function load() {
  try {
    const [status, cfg, lan] = await Promise.all([api("/api/status"), api("/api/config"), api("/api/local-ip")]);
    document.getElementById("status").textContent =
      `DNS port ${status.dns_port} · zones: ${status.zones.map(z => "." + z.tld).join(", ")}`;
    document.getElementById("lanip").textContent = lan.ip || "—";
    document.getElementById("zones").textContent = cfg.zones.map(z => z.tld).join(", ") || "—";

    const rt = document.getElementById("records"); rt.textContent = "";
    for (const r of cfg.records || []) {
      const row = document.createElement("tr");
      row.appendChild(cell(r.name)); row.appendChild(cell(r.target));
      row.appendChild(cell(r.port ? String(r.port) : "—"));
      const actions = document.createElement("td");
      const edit = document.createElement("button"); edit.textContent = "Edit";
      edit.onclick = async () => {
        const target = prompt("Target IP for " + r.name, r.target); if (!target) return;
        const portStr = prompt("Port (optional) for " + r.name, r.port ? String(r.port) : "");
        if (portStr === null) return;
        const port = +portStr || undefined;
        await api("/api/records/" + encodeURIComponent(r.id), { method: "PUT",
          headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: r.name, target, port }) });
        load();
      };
      const del = document.createElement("button"); del.textContent = "Delete";
      del.onclick = async () => { await api("/api/records/" + encodeURIComponent(r.id), { method: "DELETE" }); load(); };
      actions.append(edit, del); row.appendChild(actions); rt.appendChild(row);
    }

    const ot = document.getElementById("overrides"); ot.textContent = "";
    for (const o of cfg.overrides || []) {
      const row = document.createElement("tr");
      if (o.state === "expired") row.className = "expired";
      row.appendChild(cell(o.name)); row.appendChild(cell(o.target));
      row.appendChild(cell(new Date(o.expires_at).toLocaleString()));
      const actions = document.createElement("td");
      const ext = document.createElement("button"); ext.textContent = "Extend";
      ext.onclick = async () => {
        const h = prompt("Extend for how many hours (1-24)?", "2"); if (!h) return;
        if (!confirm("Acknowledge the risk of overriding a public domain?")) return;
        await postJSON("/api/overrides/" + encodeURIComponent(o.id) + "/extend", { ttl_hours: +h, acknowledge_risk: true });
        load();
      };
      const del = document.createElement("button"); del.textContent = "Delete";
      del.onclick = async () => { await api("/api/overrides/" + encodeURIComponent(o.id), { method: "DELETE" }); load(); };
      actions.append(ext, del); row.appendChild(actions); ot.appendChild(row);
    }
  } catch (e) { document.getElementById("status").textContent = "Error: " + e.message; }
}

document.getElementById("r-add").onclick = async () => {
  const name = document.getElementById("r-name").value.trim();
  const target = document.getElementById("r-target").value.trim() || "127.0.0.1";
  if (!name) return;
  const port = +document.getElementById("r-port").value || undefined;
  try { await postJSON("/api/records", { name, target, port }); document.getElementById("r-name").value = ""; load(); }
  catch (e) { alert(e.message); }
};

document.getElementById("o-add").onclick = async () => {
  const name = document.getElementById("o-name").value.trim();
  const target = document.getElementById("o-target").value.trim() || "127.0.0.1";
  const ttl_hours = +document.getElementById("o-ttl").value;
  const acknowledge_risk = document.getElementById("o-risk").checked;
  if (!name) return;
  try { await postJSON("/api/overrides", { name, target, ttl_hours, acknowledge_risk }); load(); }
  catch (e) { alert(e.message); }
};

load();
