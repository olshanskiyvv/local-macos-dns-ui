async function api(path, opts) {
  const r = await fetch(path, opts);
  if (!r.ok) throw new Error(await r.text());
  return r.status === 204 ? null : r.json();
}

function cell(text) {
  const td = document.createElement("td");
  td.textContent = text; // never innerHTML for API data
  return td;
}

async function load() {
  try {
    const status = await api("/api/status");
    document.getElementById("status").textContent =
      `DNS port ${status.dns_port} · zones: ${status.zones.map(z => "." + z.tld).join(", ")}`;

    const cfg = await api("/api/config");
    document.getElementById("zones").textContent = cfg.zones.map(z => z.tld).join(", ") || "—";

    const overrides = cfg.overrides || [];
    document.getElementById("overrides").textContent = overrides.length
      ? overrides.map(o => `${o.name} → ${o.target} (${o.state})`).join(" · ")
      : "none";

    const tbody = document.getElementById("records");
    tbody.textContent = "";
    for (const r of cfg.records || []) {
      const row = document.createElement("tr");
      row.appendChild(cell(r.name));
      row.appendChild(cell(r.target));
      const actions = document.createElement("td");
      const del = document.createElement("button");
      del.textContent = "Delete";
      del.onclick = async () => {
        await api("/api/records/" + encodeURIComponent(r.id), { method: "DELETE" });
        load();
      };
      actions.appendChild(del);
      row.appendChild(actions);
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
  } catch (e) {
    alert(e.message);
  }
};

load();
