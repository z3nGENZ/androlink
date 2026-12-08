package main

// dashboardHTML is the single-page dashboard. Inline CSS/JS, no external
// dependencies. Style matches P01 devh-devicelab: light, clean, premium
// minimal, sticky glass header, rounded cards. The console is
// full-control: connect/pair/disconnect, exec, push/pull, log
// collection and tasks are all wired to the POST action routes.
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
  .badge.fc { background:#fef3c7; color:#92400e; border-color:#fde68a; }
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
  .row { display:flex; gap:8px; flex-wrap:wrap; align-items:center; margin:8px 0; }
  input[type=text], input[type=number], select { font:inherit; padding:8px 10px; border:1px solid var(--line); border-radius:10px; }
  input[type=text] { width:220px; }
  input.grow { flex:1; min-width:200px; width:auto; }
  input[type=number] { width:110px; }
  input[type=file] { font:inherit; }
  button { font:inherit; padding:8px 14px; border-radius:10px; border:1px solid var(--line); background:#fff; cursor:pointer; }
  button:hover { background:#f8fafc; }
  button.primary { background:var(--accent); border-color:var(--accent); color:#fff; }
  button.primary:hover { background:#1d4ed8; }
  button.small { padding:4px 10px; font-size:13px; }
  button.danger { color:var(--red); }
  pre.out { background:#0f172a; color:#e2e8f0; border-radius:12px; padding:14px; font-size:13px;
    white-space:pre-wrap; word-break:break-word; max-height:320px; overflow:auto; margin:10px 0 0; }
  #toast { position:fixed; left:50%; bottom:22px; transform:translateX(-50%); z-index:50; max-width:90vw;
    background:#16181d; color:#fff; padding:10px 16px; border-radius:10px; font-size:14px;
    box-shadow:0 8px 24px rgba(16,24,40,.25); opacity:0; pointer-events:none; transition:opacity .2s; }
  #toast.show { opacity:1; }
  #toast.err { background:var(--red); }
  a.dl { color:var(--accent); text-decoration:none; font-size:13px; font-weight:600; }
</style>
</head>
<body>
<header><div class="head">
  <h1>AndroLink</h1><span class="badge">WEB CONSOLE</span><span class="badge fc">FULL CONTROL</span>
  <p>Devices, exec, files, logs &amp; tasks — every action is written to the audit log.</p>
  <span class="spacer"></span><span id="updated"></span>
</div></header>
<main>
  <div class="grid">
    <div class="card"><h2>Devices</h2><div class="big" id="stat-devices">–</div><div class="sub" id="stat-online"></div></div>
    <div class="card"><h2>Healthy</h2><div class="big" id="stat-healthy">–</div><div class="sub">of known devices</div></div>
    <div class="card"><h2>Audit events</h2><div class="big" id="stat-audit">–</div><div class="sub">most recent shown below</div></div>
  </div>

  <div class="card"><h2>Connect a device</h2>
    <div class="row">
      <input type="text" id="conn-addr" placeholder="Wireless address, e.g. 192.168.1.5:5555" aria-label="Wireless address">
      <button class="primary" id="conn-btn">Connect</button>
    </div>
    <div class="row">
      <input type="text" id="pair-addr" placeholder="Pairing address, e.g. 192.168.1.5:37123" aria-label="Pairing address">
      <input type="text" id="pair-code" placeholder="Pairing code" aria-label="Pairing code" style="width:140px">
      <button id="pair-btn">Pair</button>
    </div>
    <p class="note">Pairing is for Android 11+ wireless debugging: on the phone open Developer options → Wireless debugging → Pair device with pairing code.</p>
  </div>

  <div class="card"><h2>Devices</h2><div id="devices"><p class="empty">Loading…</p></div></div>

  <div class="card"><h2>Exec console</h2>
    <div class="row">
      <select id="exec-device" aria-label="Exec device"></select>
      <input type="text" id="exec-cmd" class="grow" placeholder="Command, e.g. getprop ro.product.model" aria-label="Command">
      <button class="primary" id="exec-btn">Run</button>
    </div>
    <pre class="out" id="exec-out" hidden></pre>
  </div>

  <div class="card" id="detail-card" hidden><h2>Device detail</h2><div id="detail"></div>
    <div class="row"><button id="logs-btn">Collect logs</button>
    <span class="note">Downloads this device's logcat dump (also saved on the server).</span></div>
    <h2 style="margin-top:18px">Files — <span class="mono" id="files-path">/sdcard</span></h2>
    <div class="row"><input type="text" id="path-input" value="/sdcard" aria-label="Remote path">
    <button id="browse">Browse</button></div>
    <div id="files"><p class="empty">Select a device above.</p></div>
    <h2 style="margin-top:18px">Upload (push)</h2>
    <div class="row">
      <input type="file" id="up-file" aria-label="File to upload">
      <input type="text" id="up-remote" placeholder="Remote path, e.g. /sdcard/Download/file.txt" aria-label="Remote path" style="width:300px">
      <button class="primary" id="up-btn">Push</button>
    </div>
  </div>

  <div class="card"><h2>Scheduled tasks</h2><div id="tasks"><p class="empty">Loading…</p></div>
    <div class="row">
      <select id="task-device" aria-label="Task device"></select>
      <input type="text" id="task-cmd" class="grow" placeholder="Command, e.g. dumpsys battery" aria-label="Task command">
      <input type="number" id="task-every" placeholder="Seconds" min="1" aria-label="Every seconds">
      <button class="primary" id="task-add">Add task</button>
      <button id="task-rundue">Run due now</button>
    </div>
  </div>

  <div class="card"><h2>Audit log</h2><div id="audit"><p class="empty">Loading…</p></div>
  <p class="note">Audit shows actions taken through the CLI and this console — exec, connect, transfers, log collection and task runs are all recorded.</p></div>
</main>
<div id="toast"></div>
<script>
let selected = null;
let healthMap = {};
let deviceList = [];
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const pill = (t, cls) => '<span class="pill ' + cls + '">' + esc(t) + '</span>';

function toast(msg, isErr) {
  const t = document.getElementById('toast');
  t.textContent = msg;
  t.className = isErr ? 'show err' : 'show';
  setTimeout(() => { t.className = ''; }, 4000);
}

async function jget(url) { const r = await fetch(url); if (!r.ok) throw new Error(await r.text()); return r.json(); }

async function jpost(url, obj) {
  const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(obj || {}) });
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || ('HTTP ' + r.status));
  return data;
}

function fillDeviceSelects() {
  for (const id of ['exec-device', 'task-device']) {
    const sel = document.getElementById(id);
    const cur = sel.value;
    sel.innerHTML = deviceList.map(x => '<option value="' + esc(x.ID) + '">' + esc(x.ID) + '</option>').join('');
    if (cur && deviceList.some(x => x.ID === cur)) sel.value = cur;
    else if (selected) sel.value = selected;
  }
}

async function refresh() {
  try {
    const [d, h, a] = await Promise.all([jget('/api/devices'), jget('/api/health'), jget('/api/audit?limit=20')]);
    healthMap = h.health || {};
    deviceList = d.devices || [];
    const devs = deviceList;
    const online = devs.filter(x => x.State === 'device').length;
    const healthy = Object.values(healthMap).filter(Boolean).length;
    document.getElementById('stat-devices').textContent = devs.length;
    document.getElementById('stat-online').textContent = online + ' online';
    document.getElementById('stat-healthy').textContent = healthy + ' / ' + devs.length;
    document.getElementById('stat-audit').textContent = (a.events || []).length;
    fillDeviceSelects();
    const box = document.getElementById('devices');
    if (!devs.length) {
      box.innerHTML = '<p class="empty">No devices found. Connect a phone over USB, pair it above, or connect a wireless address.</p>';
    } else {
      box.innerHTML = '<table><thead><tr><th>Device</th><th>Via</th><th>State</th><th>Transport</th><th>Model</th><th>Health</th><th></th></tr></thead><tbody>' +
        devs.map(x => '<tr class="dev' + (selected === x.ID ? ' sel' : '') + '" data-id="' + esc(x.ID) + '"><td class="mono">' + esc(x.ID) + '</td><td>' + esc(x.Via) + '</td><td>' +
          (x.State === 'device' ? pill('online', 'ok') : x.State === 'unauthorized' ? pill('unauthorized', 'warn') : pill(x.State, 'grey')) + '</td><td>' + esc(x.Transport) + '</td><td>' + esc(x.Model || '—') + '</td><td>' +
          (healthMap[x.ID] ? pill('healthy', 'ok') : pill('unhealthy', 'bad')) + '</td>' +
          '<td><button class="small danger" data-disc="' + esc(x.ID) + '">Disconnect</button></td></tr>').join('') + '</tbody></table>';
      box.querySelectorAll('tr.dev').forEach(tr => tr.onclick = () => selectDevice(tr.dataset.id));
      box.querySelectorAll('button[data-disc]').forEach(b => b.onclick = ev => { ev.stopPropagation(); disconnectDevice(b.dataset.disc); });
    }
    const ab = document.getElementById('audit');
    const evs = a.events || [];
    ab.innerHTML = evs.length ? '<table><thead><tr><th>Time</th><th>Device</th><th>Action</th><th>Detail</th><th>Result</th></tr></thead><tbody>' +
      evs.map(e => '<tr><td class="mono">' + esc((e.time || '').replace('T', ' ').slice(0, 19)) + '</td><td class="mono">' + esc(e.device || '—') + '</td><td>' + esc(e.action) + '</td><td>' + esc(e.detail) + '</td><td>' + esc(e.result) + '</td></tr>').join('') + '</tbody></table>'
      : '<p class="empty">No audit events yet.</p>';
    document.getElementById('updated').textContent = 'Updated ' + new Date().toLocaleTimeString();
    loadTasks();
  } catch (e) { document.getElementById('updated').textContent = 'Refresh failed: ' + e.message; }
}

async function selectDevice(id) {
  selected = id;
  document.getElementById('detail-card').hidden = false;
  fillDeviceSelects();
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

function joinRemote(dir, name) { return (dir.endsWith('/') ? dir : dir + '/') + name; }

async function loadFiles() {
  if (!selected) return;
  const path = document.getElementById('path-input').value || '/sdcard';
  document.getElementById('files-path').textContent = path;
  const box = document.getElementById('files');
  box.innerHTML = '<p class="empty">Loading…</p>';
  try {
    const f = await jget('/api/files?device=' + encodeURIComponent(selected) + '&path=' + encodeURIComponent(path));
    const es = f.entries || [];
    box.innerHTML = es.length ? '<table><thead><tr><th>Name</th><th>Size</th><th>Type</th><th></th></tr></thead><tbody>' +
      es.map(e => {
        const full = joinRemote(path, e.name);
        const action = e.is_dir
          ? '<button class="small" data-open="' + esc(full) + '">Open</button>'
          : '<a class="dl" href="/api/files/pull?device=' + encodeURIComponent(selected) + '&amp;path=' + encodeURIComponent(full) + '">Download</a>';
        return '<tr><td class="mono">' + esc(e.name) + '</td><td>' + (e.is_dir ? '—' : e.size) + '</td><td>' + (e.is_dir ? 'directory' : 'file') + '</td><td>' + action + '</td></tr>';
      }).join('') + '</tbody></table>'
      : '<p class="empty">Empty directory.</p>';
    box.querySelectorAll('button[data-open]').forEach(b => b.onclick = () => {
      document.getElementById('path-input').value = b.dataset.open;
      loadFiles();
    });
  } catch (e) { box.innerHTML = '<p class="err">Could not list files: ' + esc(e.message) + '</p>'; }
}

async function disconnectDevice(id) {
  try { await jpost('/api/disconnect', { device: id }); toast('Disconnected ' + id); }
  catch (e) { toast('Disconnect failed: ' + e.message, true); }
  refresh();
}

async function downloadPost(url, obj, fallbackName) {
  const r = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(obj || {}) });
  if (!r.ok) { const d = await r.json().catch(() => ({})); throw new Error(d.error || ('HTTP ' + r.status)); }
  const cd = r.headers.get('Content-Disposition') || '';
  let name = fallbackName;
  const i = cd.indexOf('filename="');
  if (i >= 0) name = cd.slice(i + 10, cd.indexOf('"', i + 10));
  const blob = await r.blob();
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 5000);
}

async function loadTasks() {
  const box = document.getElementById('tasks');
  try {
    const d = await jget('/api/tasks');
    const ts = d.tasks || [];
    box.innerHTML = ts.length ? '<table><thead><tr><th>ID</th><th>Device</th><th>Command</th><th>Every</th><th>Runs</th><th>Enabled</th><th></th></tr></thead><tbody>' +
      ts.map(t => '<tr><td class="mono">' + esc(t.id) + '</td><td class="mono">' + esc(t.device_id) + '</td><td class="mono">' + esc((t.argv || []).join(' ')) + '</td><td>' + esc(t.every_secs) + 's</td><td>' + esc(t.run_count) + '</td><td>' + (t.enabled ? pill('yes', 'ok') : pill('no', 'grey')) + '</td>' +
        '<td><button class="small danger" data-rm="' + esc(t.id) + '">Remove</button></td></tr>').join('') + '</tbody></table>'
      : '<p class="empty">No scheduled tasks.</p>';
    box.querySelectorAll('button[data-rm]').forEach(b => b.onclick = async () => {
      try { await jpost('/api/tasks/remove', { id: b.dataset.rm }); toast('Task removed'); }
      catch (e) { toast('Remove failed: ' + e.message, true); }
      loadTasks();
    });
  } catch (e) { box.innerHTML = '<p class="err">Could not load tasks: ' + esc(e.message) + '</p>'; }
}

document.getElementById('browse').onclick = loadFiles;

document.getElementById('conn-btn').onclick = async () => {
  const addr = document.getElementById('conn-addr').value.trim();
  if (!addr) { toast('Enter a wireless address first', true); return; }
  try { await jpost('/api/connect', { address: addr }); toast('Connected ' + addr); }
  catch (e) { toast('Connect failed: ' + e.message, true); }
  refresh();
};

document.getElementById('pair-btn').onclick = async () => {
  const addr = document.getElementById('pair-addr').value.trim();
  const code = document.getElementById('pair-code').value.trim();
  if (!addr || !code) { toast('Enter pairing address and code', true); return; }
  try { await jpost('/api/pair', { address: addr, code: code }); toast('Paired ' + addr + ' — now Connect with its connect address'); }
  catch (e) { toast('Pair failed: ' + e.message, true); }
  refresh();
};

document.getElementById('exec-btn').onclick = async () => {
  const dev = document.getElementById('exec-device').value;
  const cmd = document.getElementById('exec-cmd').value.trim();
  const out = document.getElementById('exec-out');
  if (!dev) { toast('No device selected', true); return; }
  if (!cmd) { toast('Enter a command', true); return; }
  out.hidden = false;
  out.textContent = 'Running…';
  try {
    const d = await jpost('/api/exec', { device: dev, command: cmd });
    out.textContent = d.output || '(no output)';
  } catch (e) { out.textContent = 'Error: ' + e.message; }
  refresh();
};
document.getElementById('exec-cmd').addEventListener('keydown', e => { if (e.key === 'Enter') document.getElementById('exec-btn').click(); });

document.getElementById('up-btn').onclick = async () => {
  if (!selected) { toast('Select a device first', true); return; }
  const fi = document.getElementById('up-file');
  const remote = document.getElementById('up-remote').value.trim();
  if (!fi.files.length) { toast('Choose a file first', true); return; }
  if (!remote) { toast('Enter the remote path', true); return; }
  const fd = new FormData();
  fd.append('device', selected);
  fd.append('remote', remote);
  fd.append('file', fi.files[0]);
  try {
    const r = await fetch('/api/files/push', { method: 'POST', body: fd });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(d.error || ('HTTP ' + r.status));
    toast('Pushed to ' + remote);
    loadFiles();
  } catch (e) { toast('Push failed: ' + e.message, true); }
};

document.getElementById('logs-btn').onclick = async () => {
  if (!selected) { toast('Select a device first', true); return; }
  try { await downloadPost('/api/logs/collect', { device: selected }, 'logcat.txt'); toast('Logs downloaded'); }
  catch (e) { toast('Log collection failed: ' + e.message, true); }
  refresh();
};

document.getElementById('task-add').onclick = async () => {
  const dev = document.getElementById('task-device').value;
  const cmd = document.getElementById('task-cmd').value.trim();
  const every = parseInt(document.getElementById('task-every').value, 10);
  if (!dev) { toast('No device selected', true); return; }
  if (!cmd) { toast('Enter a task command', true); return; }
  if (!every || every <= 0) { toast('Enter a positive interval in seconds', true); return; }
  try { await jpost('/api/tasks', { device: dev, command: cmd, every_secs: every }); toast('Task added'); }
  catch (e) { toast('Add task failed: ' + e.message, true); }
  loadTasks();
};

document.getElementById('task-rundue').onclick = async () => {
  try {
    const d = await jpost('/api/tasks/run-due', {});
    const errs = Object.keys(d.errors || {}).length;
    toast('Ran ' + (d.ran || []).length + ' task(s)' + (errs ? ', ' + errs + ' error(s)' : ''), errs > 0);
  } catch (e) { toast('Run due failed: ' + e.message, true); }
  loadTasks();
  refresh();
};

refresh();
setInterval(refresh, 10000);
</script>
</body>
</html>
`
