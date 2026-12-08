package main

// dashboardHTML is the single-page dashboard. Inline CSS/JS, no external
// dependencies. Style matches P01 devh-devicelab: light, clean, premium
// minimal, sticky glass header, rounded cards.
const dashboardHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>AndroLink — Web Console</title>
<style>
  :root { --bg:#f6f7f9; --card:#ffffff; --ink:#16181d; --muted:#6b7280; --line:#e8eaee;
    --accent:#2563eb; --green:#16a34a; --amber:#d97706; --red:#dc2626; --radius:16px; }
  * { box-sizing:border-box; }
  body { margin:0; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;
    background:var(--bg); color:var(--ink); }
  header { position:sticky; top:0; z-index:10; backdrop-filter:blur(14px); -webkit-backdrop-filter:blur(14px);
    background:rgba(255,255,255,.78); border-bottom:1px solid var(--line); }
  .head { max-width:1080px; margin:0 auto; padding:14px 20px; display:flex; align-items:center; gap:12px; flex-wrap:wrap; }
  .head h1 { font-size:19px; margin:0; letter-spacing:-.02em; }
  .head p { margin:0; color:var(--muted); font-size:13px; }
  .badge { font-size:11px; font-weight:700; letter-spacing:.06em; padding:4px 10px; border-radius:999px;
    background:#eef2ff; color:var(--accent); border:1px solid #dbe4ff; }
  .badge.ro { background:#f0fdf4; color:var(--green); border-color:#bbf7d0; }
  .spacer { flex:1; }
  #updated { font-size:12px; color:var(--muted); }
  main { max-width:1080px; margin:0 auto; padding:20px; display:grid; gap:16px; }
  .grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(180px,1fr)); gap:16px; }
  .card { background:var(--card); border:1px solid var(--line); border-radius:var(--radius);
    padding:18px 20px; box-shadow:0 1px 2px rgba(16,24,40,.04); }
  .card h2 { font-size:13px; text-transform:uppercase; letter-spacing:.06em; color:var(--muted); margin:0 0 8px; }
  .big { font-size:30px; font-weight:700; letter-spacing:-.02em; }
  .sub { color:var(--muted); font-size:13px; margin-top:4px; }
  table { width:100%; border-collapse:collapse; font-size:14px; }
  th, td { text-align:left; padding:9px 8px; border-bottom:1px solid var(--line); }
  th { color:var(--muted); font-size:12px; text-transform:uppercase; letter-spacing:.05em; }
  tr:last-child td { border-bottom:none; }
  tr.dev { cursor:pointer; }
  tr.dev:hover td { background:#f8fafc; }
  tr.dev.sel td { background:#eff6ff; }
  .pill { display:inline-block; font-size:12px; font-weight:600; padding:2px 9px; border-radius:999px; }
  .pill.ok { background:#dcfce7; color:#166534; }
  .pill.warn { background:#fef3c7; color:#92400e; }
  .pill.bad { background:#fee2e2; color:#991b1b; }
  .pill.grey { background:#f1f5f9; color:#475569; }
  .empty { color:var(--muted); padding:14px 4px; font-size:14px; }
  .mono { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:13px; }
  .detail { display:grid; grid-template-columns:repeat(auto-fit,minmax(150px,1fr)); gap:10px; margin-top:6px; }
  .detail div { background:#f8fafc; border:1px solid var(--line); border-radius:12px; padding:10px 12px; }
  .detail b { display:block; font-size:11px; text-transform:uppercase; letter-spacing:.05em; color:var(--muted); margin-bottom:3px; }
  .note { font-size:13px; color:var(--muted); }
  .err { color:var(--red); font-size:13px; }
  input[type=text] { font:inherit; padding:8px 10px; border:1px solid var(--line); border-radius:10px; width:220px; }
  button { font:inherit; padding:8px 14px; border-radius:10px; border:1px solid var(--line); background:#fff; cursor:pointer; }
  button:hover { background:#f8fafc; }
</style>
</head>
<body>
<header><div class="head">
  <h1>AndroLink</h1><span class="badge">WEB CONSOLE</span><span class="badge ro">READ-ONLY</span>
  <p>Devices, health, files &amp; audit — viewing only. Push/pull, exec, connect &amp; disconnect stay CLI-only.</p>
  <span class="spacer"></span><span id="updated"></span>
</div></header>
<main>
  <div class="grid">
    <div class="card"><h2>Devices</h2><div class="big" id="stat-devices">–</div><div class="sub" id="stat-online"></div></div>
    <div class="card"><h2>Healthy</h2><div class="big" id="stat-healthy">–</div><div class="sub">of known devices</div></div>
    <div class="card"><h2>Audit events</h2><div class="big" id="stat-audit">–</div><div class="sub">most recent shown below</div></div>
  </div>

  <div class="card"><h2>Devices</h2><div id="devices"><p class="empty">Loading…</p></div></div>

  <div class="card" id="detail-card" hidden><h2>Device detail</h2><div id="detail"></div>
    <h2 style="margin-top:18px">Files — <span class="mono" id="files-path">/sdcard</span></h2>
    <p><input type="text" id="path-input" value="/sdcard" aria-label="Remote path">
    <button id="browse">Browse</button></p>
    <div id="files"><p class="empty">Select a device above.</p></div>
  </div>

  <div class="card"><h2>Audit log</h2><div id="audit"><p class="empty">Loading…</p></div>
  <p class="note">Audit shows actions taken through the CLI (and past console views are not written to it — reads don’t mutate the trail).</p></div>
</main>
<script>
let selected = null;
let healthMap = {};
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const pill = (t, cls) => '<span class="pill ' + cls + '">' + esc(t) + '</span>';

async function jget(url) { const r = await fetch(url); if (!r.ok) throw new Error(await r.text()); return r.json(); }

async function refresh() {
  try {
    const [d, h, a] = await Promise.all([jget('/api/devices'), jget('/api/health'), jget('/api/audit?limit=20')]);
    healthMap = h.health || {};
    const devs = d.devices || [];
    const online = devs.filter(x => x.State === 'device').length;
    const healthy = Object.values(healthMap).filter(Boolean).length;
    document.getElementById('stat-devices').textContent = devs.length;
    document.getElementById('stat-online').textContent = online + ' online';
    document.getElementById('stat-healthy').textContent = healthy + ' / ' + devs.length;
    document.getElementById('stat-audit').textContent = (a.events || []).length;
    const box = document.getElementById('devices');
    if (!devs.length) {
      box.innerHTML = '<p class="empty">No devices found. Connect a phone over USB, or use wireless ADB (<span class="mono">androlink connect --wireless IP:PORT</span>). Showing zero devices is the correct result when nothing is attached.</p>';
    } else {
      box.innerHTML = '<table><thead><tr><th>Device</th><th>Via</th><th>State</th><th>Transport</th><th>Model</th><th>Health</th></tr></thead><tbody>' +
        devs.map(x => '<tr class="dev' + (selected === x.ID ? ' sel' : '') + '" data-id="' + esc(x.ID) + '"><td class="mono">' + esc(x.ID) + '</td><td>' + esc(x.Via) + '</td><td>' +
          (x.State === 'device' ? pill('online', 'ok') : x.State === 'unauthorized' ? pill('unauthorized', 'warn') : pill(x.State, 'grey')) + '</td><td>' + esc(x.Transport) + '</td><td>' + esc(x.Model || '—') + '</td><td>' +
          (healthMap[x.ID] ? pill('healthy', 'ok') : pill('unhealthy', 'bad')) + '</td></tr>').join('') + '</tbody></table>';
      box.querySelectorAll('tr.dev').forEach(tr => tr.onclick = () => selectDevice(tr.dataset.id));
    }
    const ab = document.getElementById('audit');
    const evs = a.events || [];
    ab.innerHTML = evs.length ? '<table><thead><tr><th>Time</th><th>Device</th><th>Action</th><th>Detail</th><th>Result</th></tr></thead><tbody>' +
      evs.map(e => '<tr><td class="mono">' + esc((e.time || '').replace('T', ' ').slice(0, 19)) + '</td><td class="mono">' + esc(e.device || '—') + '</td><td>' + esc(e.action) + '</td><td>' + esc(e.detail) + '</td><td>' + esc(e.result) + '</td></tr>').join('') + '</tbody></table>'
      : '<p class="empty">No audit events yet.</p>';
    document.getElementById('updated').textContent = 'Updated ' + new Date().toLocaleTimeString();
  } catch (e) { document.getElementById('updated').textContent = 'Refresh failed: ' + e.message; }
}

async function selectDevice(id) {
  selected = id;
  document.getElementById('detail-card').hidden = false;
  const det = document.getElementById('detail');
  det.innerHTML = '<p class="empty">Loading info for ' + esc(id) + '…</p>';
  try {
    const info = await jget('/api/devices/' + encodeURIComponent(id) + '/info');
    const kv = [['Serial', info.serial], ['Manufacturer', info.manufacturer], ['Model', info.model],
      ['Android', info.android_version], ['API level', info.api_level], ['Build', info.build_id],
      ['Battery', info.battery_level >= 0 ? info.battery_level + '%' : 'unknown'],
      ['Health', healthMap[id] ? 'healthy' : 'unhealthy']];
    det.innerHTML = '<div class="detail">' + kv.map(([k, v]) => '<div><b>' + esc(k) + '</b>' + esc(v ?? '—') + '</div>').join('') + '</div>';
  } catch (e) { det.innerHTML = '<p class="err">Could not load info: ' + esc(e.message) + '</p>'; }
  loadFiles();
  refresh();
}

async function loadFiles() {
  if (!selected) return;
  const path = document.getElementById('path-input').value || '/sdcard';
  document.getElementById('files-path').textContent = path;
  const box = document.getElementById('files');
  box.innerHTML = '<p class="empty">Loading…</p>';
  try {
    const f = await jget('/api/files?device=' + encodeURIComponent(selected) + '&path=' + encodeURIComponent(path));
    const es = f.entries || [];
    box.innerHTML = es.length ? '<table><thead><tr><th>Name</th><th>Size</th><th>Type</th></tr></thead><tbody>' +
      es.map(e => '<tr><td class="mono">' + esc(e.name) + '</td><td>' + (e.is_dir ? '—' : e.size) + '</td><td>' + (e.is_dir ? 'directory' : 'file') + '</td></tr>').join('') + '</tbody></table>'
      : '<p class="empty">Empty directory.</p>';
  } catch (e) { box.innerHTML = '<p class="err">Could not list files: ' + esc(e.message) + '</p>'; }
}
document.getElementById('browse').onclick = loadFiles;
refresh();
setInterval(refresh, 10000);
</script>
</body>
</html>
`
