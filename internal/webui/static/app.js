async function api(path, opts) {
  const r = await fetch(path, opts);
  if (!r.ok) throw new Error(await r.text());
  return r.status === 204 ? null : r.json();
}

function el(html) {
  const t = document.createElement("template");
  t.innerHTML = html.trim();
  return t.content.firstChild;
}

async function load() {
  try {
    const status = await api("/api/status");
    document.getElementById("status").textContent =
      `DNS port ${status.dns_port} · zones: ${status.zones.map(z => "." + z.tld).join(", ")}`;

    const cfg = await api("/api/config");
    document.getElementById("zones").textContent = cfg.zones.map(z => z.tld).join(", ") || "—";
    document.getElementById("overrides").textContent = (cfg.overrides || []).length
      ? cfg.overrides.map(o => `${o.name} → ${o.target} (${o.state})`).join("\n")
      : "none";

    const tbody = document.getElementById("records");
    tbody.innerHTML = "";
    for (const r of cfg.records || []) {
      const row = el(`<tr><td>${r.name}</td><td>${r.target}</td><td></td></tr>`);
      const del = el(`<button>Delete</button>`);
      del.onclick = async () => { await api("/api/records/" + r.id, { method: "DELETE" }); load(); };
      row.lastElementChild.appendChild(del);
      tbody.appendChild(row);
    }
  } catch (e) {
    document.getElementById("status").textContent = "Error: " + e.message;
  }
}

document.getElementById("add").onclick = async () => {
  const name = document.getElementById("name").value.trim();
  const target = document.getElementById("target").value.trim() || "127.0.0.1";
  if (!name) return;
  try {
    await api("/api/records", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name, target }),
    });
    document.getElementById("name").value = "";
    load();
  } catch (e) { alert(e.message); }
};

load();
