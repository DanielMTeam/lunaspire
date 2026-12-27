import { renderTimeSeries, renderBarChart, renderBreakdownBars, renderSparkline } from './charts.js';

const UI_HEADER = { 'X-Requested-With': 'LunaSpire-UI' };

const state = {
  view: 'overview',
  apiPort: '8080',
  pollSec: 5,
  pollTimer: null,
  isDev: false,
  authRequired: false,
  authenticated: false,
  ovChartMode: 'requests',
  lastOverview: null,
  lastTraffic: null,
  cdn: { page: 1, limit: 25, search: '', visibility: '', status: 'active', sort: 'newest', cacheBytes: 0, cacheFiles: 0 },
  notif: { page: 1, limit: 25, search: '', userId: '', status: 'all' },
  traffic: { search: '', statusClass: '' },
  jwtTTL: 3600,
};

function debounce(fn, ms = 240) {
  let timer = null;
  return (...args) => {
    clearTimeout(timer);
    timer = setTimeout(() => fn(...args), ms);
  };
}

function bindSegmented(selector, onSelect) {
  const buttons = document.querySelectorAll(selector);
  buttons.forEach((btn) => {
    btn.addEventListener('click', () => {
      buttons.forEach((b) => b.classList.remove('active'));
      btn.classList.add('active');
      onSelect(btn);
    });
  });
}

const JWT_PRESETS = {
  'cdn-upload': () => ({
    type: 'cdn-upload',
    user: '1',
    object: '100',
    guard: `ui-${Math.random().toString(36).slice(2, 10)}`,
    mode: 'public',
    accept: 'image/*;!image/svg+xml',
  }),
  'cdn-download': () => ({ type: 'cdn-download', file_id: 1 }),
  'cdn-info': () => ({
    type: 'cdn-info',
    search_field: 'object_id',
    search_values: ['100'],
    send: 'id;object_id;mimetype;size;path',
  }),
  'cdn-delete': () => ({ type: 'cdn-delete', file_ids: [1], reason: 'Local test' }),
  'notify-send': () => ({
    type: 'notify-send',
    user_id: 1,
    title: 'Test notification',
    content: 'Sent from LunaSpire local console',
    meta: { icon: 'info', source: 'admin-ui' },
  }),
  'notify-get': () => ({ type: 'notify-get', user_id: 1 }),
  'notify-service': () => ({ type: 'notify-service', user_id: 1 }),
};

// Helpers
const $ = (id) => document.getElementById(id);

function formatBytes(bytes) {
  const n = Number(bytes) || 0;
  if (n < 1024) return `${n} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let val = n / 1024;
  let i = 0;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i++;
  }
  return `${val >= 100 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
}

function formatNum(n) {
  return (Number(n) || 0).toLocaleString();
}

function formatUptime(sec) {
  const s = Math.max(0, Math.floor(Number(sec) || 0));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s % 60}s`;
  return `${s}s`;
}

function formatMs(ms) {
  const n = Number(ms) || 0;
  if (n === 0) return '0 ms';
  if (n < 1) return `${n.toFixed(2)} ms`;
  if (n < 100) return `${n.toFixed(1)} ms`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)} s`;
  return `${Math.round(n)} ms`;
}

function formatDate(val) {
  if (!val) return '-';
  const d = typeof val === 'number' ? new Date(val * 1000) : new Date(val);
  if (Number.isNaN(d.getTime())) return '-';
  return d.toLocaleString([], { month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit' });
}

function statusBadge(label, kind) {
  const span = document.createElement('span');
  span.className = `ls-status ls-status-${kind}`;
  span.textContent = label;
  return span;
}

function httpStatusKind(code) {
  if (code >= 200 && code < 300) return 'ok';
  if (code >= 300 && code < 400) return 'info';
  if (code === 429 || (code >= 400 && code < 500)) return 'warn';
  if (code >= 500) return 'err';
  return 'muted';
}

function td(text, cls = '') {
  const cell = document.createElement('td');
  if (cls) cell.className = cls;
  cell.textContent = text;
  return cell;
}

function kvRow(key, valueNodeOrText) {
  const li = document.createElement('li');
  li.className = 'ls-kv-row';
  const k = document.createElement('span');
  k.className = 'ls-kv-key';
  k.textContent = key;
  const v = document.createElement('span');
  v.className = 'ls-kv-val';
  if (valueNodeOrText instanceof Node) {
    v.appendChild(valueNodeOrText);
  } else {
    v.textContent = String(valueNodeOrText);
  }
  li.appendChild(k);
  li.appendChild(v);
  return li;
}

let toastTimer = null;
function showToast(msg, isErr = false) {
  const t = $('ls-toast');
  t.textContent = msg;
  t.classList.toggle('is-err', isErr);
  t.classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove('show'), 2600);
}

async function copyText(text, label = 'Copied') {
  try {
    await navigator.clipboard.writeText(text);
    showToast(label);
  } catch {
    showToast('Clipboard unavailable', true);
  }
}

async function apiFetch(url, opts = {}) {
  const res = await fetch(url, {
    credentials: 'same-origin',
    ...opts,
    headers: {
      ...(opts.headers || {}),
    },
  });
  if (res.status === 401 && state.authRequired) {
    state.authenticated = false;
    $('auth-gate').hidden = false;
    throw new Error('Unauthorized');
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.message || data.error || `Request failed (${res.status})`);
  }
  return data;
}

// Theme
function applyTheme(theme) {
  document.documentElement.setAttribute('data-theme', theme);
  localStorage.setItem('lunaspire-ui-theme', theme);
  $('icon-moon').hidden = theme === 'dark';
  $('icon-sun').hidden = theme !== 'dark';
}

function initTheme() {
  const saved = localStorage.getItem('lunaspire-ui-theme');
  if (saved === 'light' || saved === 'dark') {
    applyTheme(saved);
  } else {
    const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    applyTheme(prefersDark ? 'dark' : 'light');
  }
}

// Drawer
function openDrawer(title, buildFn) {
  $('drawer-title').textContent = title;
  const body = $('drawer-body');
  body.innerHTML = '';
  buildFn(body);
  $('drawer-backdrop').classList.add('open');
  $('detail-drawer').classList.add('open');
  $('detail-drawer').setAttribute('aria-hidden', 'false');
}

function closeDrawer() {
  $('drawer-backdrop').classList.remove('open');
  $('detail-drawer').classList.remove('open');
  $('detail-drawer').setAttribute('aria-hidden', 'true');
}

// View Routing
function switchView(name) {
  const allowed = ['overview', 'cdn', 'notifications', 'traffic', 'system', ...(state.isDev ? ['dev-jwt'] : [])];
  if (!allowed.includes(name)) name = 'overview';
  state.view = name;
  document.querySelectorAll('.ls-view').forEach((sec) => {
    sec.hidden = sec.id !== `view-${name}`;
  });
  document.querySelectorAll('.ls-nav-link').forEach((link) => {
    link.classList.toggle('active', link.dataset.view === name);
  });
  if (location.hash !== `#${name}`) {
    history.replaceState(null, '', `#${name}`);
  }
  refreshActiveView();
}

// Polling
function schedulePoll() {
  clearInterval(state.pollTimer);
  state.pollTimer = null;
  if (state.pollSec > 0) {
    state.pollTimer = setInterval(() => {
      if (document.visibilityState === 'visible' && state.authenticated && state.view !== 'dev-jwt') {
        refreshActiveView();
      }
    }, state.pollSec * 1000);
  }
}

// Renderers
function renderOverviewChart(ov) {
  if (!ov || !ov.metrics) return;
  const series = ov.metrics.series || [];
  const el = $('ov-traffic-chart');
  if (state.ovChartMode === 'requests') {
    renderTimeSeries(el, series, {
      label: 'Requests per minute',
      getValue: (p) => p.requests,
      formatValue: (v) => `${v} req/min`,
    });
  } else if (state.ovChartMode === 'p95') {
    renderTimeSeries(el, series, {
      label: 'p95 latency',
      getValue: (p) => p.p95_ms,
      formatValue: (v) => formatMs(v),
      color: 'var(--ls-info)',
    });
  } else {
    renderTimeSeries(el, series, {
      label: 'Errors per minute',
      getValue: (p) => (p.err_4xx || 0) + (p.err_5xx || 0),
      formatValue: (v) => `${v} errors`,
      color: 'var(--ls-err)',
    });
  }
}

async function loadOverview() {
  const ov = await apiFetch('/api/overview');
  state.lastOverview = ov;
  const m = ov.metrics;
  const db = ov.db || {};
  const rd = ov.redis || {};
  const rl = ov.rate_limit || {};
  const rs = ov.resizer || {};
  const disk = ov.disk || {};
  const cdn = ov.cdn || {};
  const notif = ov.notifications || {};
  const rtCur = ov.runtime_current || ov.runtime?.current || {};

  $('ov-updated').textContent = `Updated ${new Date().toLocaleTimeString()} · uptime ${formatUptime(m.uptime_seconds)}`;
  $('ov-kpi-rpm').textContent = formatNum(m.requests_last_min);
  $('ov-kpi-req-sub').textContent = `${formatNum(m.total_requests)} total, ${m.error_rate_pct}% errors`;

  const totalCAS = (disk.public_cas_bytes || 0) + (disk.private_cas_bytes || 0);
  $('ov-kpi-storage').textContent = formatBytes(totalCAS);
  $('ov-kpi-storage-sub').textContent = `${formatNum(cdn.total_active)} active, ${cdn.dedup_ratio || 0}% dedup saved`;

  $('ov-kpi-unread').textContent = formatNum(notif.unread);
  $('ov-kpi-notif-sub').textContent = `${formatNum(notif.total)} total, ${formatNum(m.active_streams)} live streams`;

  $('ov-kpi-heap').textContent = formatBytes(rtCur.heap_alloc || 0);
  $('ov-kpi-rt-sub').textContent = `${rtCur.goroutines || 0} goroutines, GC ${rtCur.num_gc || 0}`;

  renderOverviewChart(ov);

  const health = $('ov-health-list');
  health.innerHTML = '';
  health.appendChild(kvRow('PostgreSQL', db.connected
    ? statusBadge(`Connected · ${formatMs(db.latency_ms)}`, 'ok')
    : statusBadge('Unavailable', 'err')));
  health.appendChild(kvRow('PG pool', `${db.in_use || 0} in use / ${db.open_connections || 0} open`));
  health.appendChild(kvRow('PG database size', formatBytes(db.database_size_bytes || 0)));
  health.appendChild(kvRow('Redis', rd.connected
    ? statusBadge(`Connected · ${formatMs(rd.latency_ms)}`, 'ok')
    : statusBadge('Unavailable', 'err')));
  health.appendChild(kvRow('Redis memory / ops', `${rd.used_memory_human || '0B'} · ${rd.ops_per_sec || 0} ops/s`));

  const totalImg = (rs.cache_hits || 0) + (rs.cache_misses || 0);
  const hitRate = totalImg > 0 ? Math.round((rs.cache_hits / totalImg) * 100) : 0;
  health.appendChild(kvRow('Image cache hit rate', `${hitRate}% (${rs.active_workers || 0}/${rs.max_concurrency || 0} busy)`));

  const rlRow = document.createElement('li');
  rlRow.className = 'ls-kv-row';
  rlRow.style.display = 'block';
  const rlTop = document.createElement('div');
  rlTop.className = 'd-flex justify-content-between align-items-center';
  const rlKey = document.createElement('span');
  rlKey.className = 'ls-kv-key';
  rlKey.textContent = 'Rate limit clients';
  const rlVal = document.createElement('span');
  rlVal.className = 'ls-kv-val';
  rlVal.textContent = `${rl.tracked_clients || 0} / ${rl.max_clients || 0} (${rl.total_rejected || 0} 429s)`;
  rlTop.appendChild(rlKey);
  rlTop.appendChild(rlVal);
  const meter = document.createElement('div');
  meter.className = 'ls-meter';
  const fill = document.createElement('div');
  fill.className = 'ls-meter-fill';
  const pct = rl.max_clients > 0 ? Math.min(100, (rl.tracked_clients / rl.max_clients) * 100) : 0;
  fill.style.width = `${pct.toFixed(1)}%`;
  meter.appendChild(fill);
  rlRow.appendChild(rlTop);
  rlRow.appendChild(meter);
  health.appendChild(rlRow);

  const tbody = $('ov-routes-body');
  tbody.innerHTML = '';
  const routes = m.top_routes || [];
  if (routes.length === 0) {
    tbody.innerHTML = '<tr><td colspan="6" class="ls-empty">No HTTP requests recorded yet</td></tr>';
    return;
  }
  for (const rtItem of routes) {
    const tr = document.createElement('tr');
    tr.appendChild(td(rtItem.route, 'mono'));
    tr.appendChild(td(formatNum(rtItem.count), 'text-end num'));
    const errCell = td(formatNum(rtItem.error_count), 'text-end num');
    if (rtItem.error_count > 0) errCell.style.color = 'var(--ls-err)';
    tr.appendChild(errCell);
    tr.appendChild(td(formatMs(rtItem.avg_ms), 'text-end num'));
    tr.appendChild(td(formatMs(rtItem.p95_ms), 'text-end num'));
    tr.appendChild(td(formatBytes(rtItem.bytes_out), 'text-end num'));
    tbody.appendChild(tr);
  }
}

async function loadCDNStats() {
  const data = await apiFetch('/api/cdn/stats');
  const s = data.stats || {};
  const d = data.disk || {};
  state.cdn.cacheBytes = d.cache_bytes || 0;
  state.cdn.cacheFiles = d.cache_files || 0;

  $('cdn-kpi-active').textContent = formatNum(s.total_active);
  $('cdn-kpi-vis').textContent = `${formatNum(s.public_active)} public, ${formatNum(s.private_active)} private`;
  $('cdn-kpi-dedup').textContent = formatBytes(s.dedup_saved_bytes || 0);
  $('cdn-kpi-dedup-sub').textContent = `${s.dedup_ratio || 0}% saved (${formatNum(s.unique_active_blobs)} unique blobs)`;
  $('cdn-kpi-cache').textContent = formatBytes(d.cache_bytes || 0);
  $('cdn-kpi-cache-sub').textContent = `${formatNum(d.cache_files)} variants on disk`;
  $('cdn-kpi-dl').textContent = formatNum(s.total_downloads);
  $('cdn-kpi-del-sub').textContent = `${formatNum(s.total_deleted)} soft-deleted records`;

  renderBarChart($('cdn-daily-chart'), s.daily_uploads || [], {
    label: 'Daily uploads',
    getValue: (x) => x.count,
    formatValue: (v, raw) => `${v} uploads (${formatBytes(raw.bytes || 0)})`,
  });

  renderBreakdownBars($('cdn-mime-bars'), (s.top_mimetypes || []).map((m) => ({
    label: m.mimetype,
    value: m.count,
    display: `${formatNum(m.count)} · ${formatBytes(m.size)}`,
    mono: true,
  })), { emptyText: 'No active files stored yet' });
}

async function loadCDNFiles() {
  const params = new URLSearchParams({
    page: String(state.cdn.page),
    limit: String(state.cdn.limit),
    status: state.cdn.status,
    sort: state.cdn.sort,
  });
  if (state.cdn.visibility) params.set('visibility', state.cdn.visibility);
  if (state.cdn.search) params.set('search', state.cdn.search);

  const data = await apiFetch(`/api/cdn/files?${params.toString()}`);
  const tbody = $('cdn-files-body');
  tbody.innerHTML = '';

  const items = data.items || [];
  if (items.length === 0) {
    tbody.innerHTML = '<tr><td colspan="8" class="ls-empty">No matching files</td></tr>';
  } else {
    for (const f of items) {
      const tr = document.createElement('tr');
      tr.className = 'is-clickable';
      tr.addEventListener('click', () => openCDNFileDrawer(f.id));

      tr.appendChild(td(String(f.id), 'num text-muted-ls'));
      const nameCell = td(f.original_name || '(unnamed)', 'ls-cell-truncate');
      nameCell.title = f.original_name || '';
      tr.appendChild(nameCell);
      tr.appendChild(td(f.mimetype || '-', 'mono text-sm'));

      const visCell = document.createElement('td');
      if (f.deleted_at) {
        visCell.appendChild(statusBadge('Deleted', 'err'));
      } else {
        visCell.appendChild(statusBadge(f.visibility, f.visibility === 'public' ? 'ok' : 'muted'));
      }
      tr.appendChild(visCell);

      tr.appendChild(td(formatBytes(f.size), 'text-end num'));
      tr.appendChild(td(formatNum(f.downloads), 'text-end num'));
      tr.appendChild(td(`${f.object_id || '-'} / ${f.user_id || '-'}`, 'text-sm text-muted-ls'));
      tr.appendChild(td(formatDate(f.created_at), 'text-sm text-muted-ls'));
      tbody.appendChild(tr);
    }
  }

  const totalPages = Math.max(1, Math.ceil((data.total || 0) / state.cdn.limit));
  $('cdn-page-info').textContent = `${formatNum(data.total || 0)} files · page ${state.cdn.page} of ${totalPages}`;
  $('cdn-prev').disabled = state.cdn.page <= 1;
  $('cdn-next').disabled = state.cdn.page >= totalPages;
}

async function openCDNFileDrawer(id) {
  try {
    const detail = await apiFetch(`/api/cdn/files/${id}`);
    const f = detail.file;
    openDrawer(f.original_name || `File #${f.id}`, (body) => {
      if (!f.deleted_at && f.visibility === 'public' && (f.mimetype || '').startsWith('image/')) {
        const frame = document.createElement('div');
        frame.className = 'ls-preview-frame';
        const img = document.createElement('img');
        img.src = `/api/cdn/preview/${f.id}`;
        img.alt = f.original_name || 'Image preview';
        frame.appendChild(img);
        body.appendChild(frame);
      }

      const list = document.createElement('ul');
      list.className = 'ls-kv-list mb-3';
      list.appendChild(kvRow('ID', String(f.id)));
      list.appendChild(kvRow('Status', f.deleted_at ? statusBadge('Deleted', 'err') : statusBadge('Active', 'ok')));
      list.appendChild(kvRow('Visibility', f.visibility));
      list.appendChild(kvRow('MIME type', f.mimetype || '-'));
      list.appendChild(kvRow('Size', formatBytes(f.size)));
      list.appendChild(kvRow('Downloads', formatNum(f.downloads)));
      list.appendChild(kvRow('Live CAS refs', `${detail.live_refs} row(s)`));
      list.appendChild(kvRow('Object / User', `${f.object_id || '-'} / ${f.user_id || '-'}`));
      list.appendChild(kvRow('Created', formatDate(f.created_at)));
      if (f.deleted_at) {
        list.appendChild(kvRow('Deleted', formatDate(f.deleted_at)));
        list.appendChild(kvRow('Delete reason', f.delete_reason || '-'));
      }
      body.appendChild(list);

      const hashHead = document.createElement('div');
      hashHead.className = 'd-flex justify-content-between align-items-center mb-1';
      const hashLbl = document.createElement('span');
      hashLbl.className = 'text-sm text-muted-ls';
      hashLbl.textContent = 'SHA-256 hash';
      const copyBtn = document.createElement('button');
      copyBtn.type = 'button';
      copyBtn.className = 'ls-btn';
      copyBtn.textContent = 'Copy';
      copyBtn.addEventListener('click', () => copyText(f.filehash || '', 'Hash copied'));
      hashHead.appendChild(hashLbl);
      hashHead.appendChild(copyBtn);
      body.appendChild(hashHead);

      const hashPre = document.createElement('pre');
      hashPre.className = 'ls-code mb-3';
      hashPre.textContent = f.filehash || '-';
      body.appendChild(hashPre);

      const pathLbl = document.createElement('div');
      pathLbl.className = 'text-sm text-muted-ls mb-1';
      pathLbl.textContent = 'Storage path';
      body.appendChild(pathLbl);
      const pathPre = document.createElement('pre');
      pathPre.className = 'ls-code mb-3';
      pathPre.textContent = f.storage_path || '-';
      body.appendChild(pathPre);

      const variants = detail.cache_variants || [];
      const varLbl = document.createElement('div');
      varLbl.className = 'text-sm text-muted-ls mb-1';
      varLbl.textContent = `Cached resize variants (${variants.length})`;
      body.appendChild(varLbl);

      if (variants.length === 0) {
        const none = document.createElement('div');
        none.className = 'text-sm text-muted-ls';
        none.textContent = 'No cached variants on disk.';
        body.appendChild(none);
      } else {
        const vList = document.createElement('ul');
        vList.className = 'ls-kv-list';
        for (const v of variants) {
          vList.appendChild(kvRow(v.filename.replace(f.filehash + '_', ''), formatBytes(v.size)));
        }
        body.appendChild(vList);
      }
    });
  } catch (err) {
    showToast(err.message, true);
  }
}

async function loadNotifications() {
  const stats = await apiFetch('/api/notifications/stats');
  const s = stats.stats || {};
  const rd = stats.redis || {};

  $('notif-stream-meta').textContent = `${formatNum(stats.active_streams)} active long-poll streams`;
  $('notif-kpi-total').textContent = formatNum(s.total);
  $('notif-kpi-users').textContent = `${formatNum(s.unique_users)} unique recipients`;
  $('notif-kpi-unread').textContent = formatNum(s.unread);
  $('notif-kpi-read-sub').textContent = `${formatNum(s.read)} read`;
  $('notif-kpi-queues').textContent = formatNum(rd.active_notify_queues);
  $('notif-kpi-queued-sub').textContent = `${formatNum(rd.total_queued_messages)} pending messages`;
  $('notif-kpi-streams').textContent = formatNum(stats.active_streams);
  $('notif-kpi-redis-sub').textContent = `Redis memory ${rd.used_memory_human || '0B'}`;

  renderBarChart($('notif-daily-chart'), s.daily_volume || [], {
    label: 'Daily notifications',
    getValue: (x) => x.count,
    formatValue: (v) => `${v} notifications`,
  });

  $('notif-queue-note').textContent = rd.queues_truncated ? 'Top 25 (scan capped at 500)' : 'notify:*';
  const qtbody = $('notif-queues-body');
  qtbody.innerHTML = '';
  const queues = rd.queues || [];
  if (queues.length === 0) {
    qtbody.innerHTML = '<tr><td colspan="3" class="ls-empty">No pending queues</td></tr>';
  } else {
    for (const q of queues) {
      const tr = document.createElement('tr');
      tr.appendChild(td(q.key, 'mono text-sm'));
      tr.appendChild(td(formatNum(q.length), 'text-end num'));
      tr.appendChild(td(q.ttl_seconds >= 0 ? `${q.ttl_seconds}s` : 'none', 'text-end num text-muted-ls'));
      qtbody.appendChild(tr);
    }
  }

  await loadNotificationsList();
}

async function loadNotificationsList() {
  const params = new URLSearchParams({
    page: String(state.notif.page),
    limit: String(state.notif.limit),
    status: state.notif.status,
  });
  if (state.notif.search) params.set('search', state.notif.search);
  if (state.notif.userId) params.set('user_id', state.notif.userId);

  const data = await apiFetch(`/api/notifications/list?${params.toString()}`);
  const tbody = $('notif-list-body');
  tbody.innerHTML = '';
  const items = data.items || [];
  if (items.length === 0) {
    tbody.innerHTML = '<tr><td colspan="5" class="ls-empty">No matching notifications</td></tr>';
  } else {
    for (const n of items) {
      const tr = document.createElement('tr');
      tr.className = 'is-clickable';
      tr.addEventListener('click', () => {
        openDrawer(n.title || `Notification #${n.id}`, (body) => {
          const list = document.createElement('ul');
          list.className = 'ls-kv-list mb-3';
          list.appendChild(kvRow('ID', String(n.id)));
          list.appendChild(kvRow('User ID', String(n.user_id)));
          list.appendChild(kvRow('Status', n.viewed_at ? statusBadge('Read', 'muted') : statusBadge('Unread', 'info')));
          list.appendChild(kvRow('Created', formatDate(n.created_at)));
          if (n.viewed_at) list.appendChild(kvRow('Viewed', formatDate(n.viewed_at)));
          body.appendChild(list);

          const cLbl = document.createElement('div');
          cLbl.className = 'text-sm text-muted-ls mb-1';
          cLbl.textContent = 'Content';
          body.appendChild(cLbl);
          const cPre = document.createElement('pre');
          cPre.className = 'ls-code mb-3';
          cPre.style.fontFamily = 'var(--ls-font-sans)';
          cPre.textContent = n.content || '';
          body.appendChild(cPre);

          const mLbl = document.createElement('div');
          mLbl.className = 'text-sm text-muted-ls mb-1';
          mLbl.textContent = 'Meta (JSONB)';
          body.appendChild(mLbl);
          const mPre = document.createElement('pre');
          mPre.className = 'ls-code';
          mPre.textContent = n.meta ? JSON.stringify(n.meta, null, 2) : 'null';
          body.appendChild(mPre);
        });
      });

      tr.appendChild(td(String(n.id), 'num text-muted-ls'));
      tr.appendChild(td(String(n.user_id), 'num'));
      tr.appendChild(td(n.title || '(untitled)', 'ls-cell-truncate'));
      const sc = document.createElement('td');
      sc.appendChild(n.viewed_at ? statusBadge('Read', 'muted') : statusBadge('Unread', 'info'));
      tr.appendChild(sc);
      tr.appendChild(td(formatDate(n.created_at), 'text-sm text-muted-ls'));
      tbody.appendChild(tr);
    }
  }

  const totalPages = Math.max(1, Math.ceil((data.total || 0) / state.notif.limit));
  $('notif-page-info').textContent = `${formatNum(data.total || 0)} notifications · page ${state.notif.page} of ${totalPages}`;
  $('notif-prev').disabled = state.notif.page <= 1;
  $('notif-next').disabled = state.notif.page >= totalPages;
}

function renderRecentTraffic(recent) {
  const tbody = $('tr-recent-body');
  tbody.innerHTML = '';
  const search = state.traffic.search.toLowerCase();
  const sClass = state.traffic.statusClass;

  const filtered = (recent || []).filter((r) => {
    if (sClass && String(Math.floor(r.status / 100)) !== sClass) return false;
    if (search) {
      const hay = `${r.method} ${r.path} ${r.client_ip}`.toLowerCase();
      if (!hay.includes(search)) return false;
    }
    return true;
  });

  if (filtered.length === 0) {
    tbody.innerHTML = '<tr><td colspan="6" class="ls-empty">No matching requests</td></tr>';
    return;
  }

  for (const r of filtered) {
    const tr = document.createElement('tr');
    const tStr = new Date(r.timestamp * 1000).toLocaleTimeString([], { hour12: false });
    tr.appendChild(td(tStr, 'text-sm text-muted-ls num'));
    const stCell = document.createElement('td');
    stCell.appendChild(statusBadge(String(r.status), httpStatusKind(r.status)));
    tr.appendChild(stCell);
    const pCell = td(`${r.method} ${r.path}`, 'mono text-sm ls-cell-truncate');
    pCell.title = `${r.method} ${r.path}`;
    tr.appendChild(pCell);
    tr.appendChild(td(r.client_ip || '-', 'mono text-sm text-muted-ls'));
    tr.appendChild(td(formatMs(r.duration_ms), 'text-end num'));
    tr.appendChild(td(formatBytes(r.bytes), 'text-end num'));
    tbody.appendChild(tr);
  }
}

async function loadTraffic() {
  const data = await apiFetch('/api/traffic');
  state.lastTraffic = data;
  const t = data.traffic || {};

  $('tr-bytes-meta').textContent = `${formatBytes(t.bytes_out || 0)} transferred`;
  $('tr-2xx').textContent = formatNum(t.status_2xx);
  $('tr-total-sub').textContent = `${formatNum(t.total_requests)} total requests`;
  $('tr-3xx').textContent = formatNum(t.status_3xx);
  $('tr-4xx').textContent = formatNum(t.status_4xx);
  $('tr-429-sub').textContent = `${formatNum(t.rate_limit_rejected)} rate-limited (429)`;
  $('tr-5xx').textContent = formatNum(t.status_5xx);
  $('tr-out-sub').textContent = `${formatBytes(t.bytes_out || 0)} out`;

  const tbody = $('tr-routes-body');
  tbody.innerHTML = '';
  const routes = t.routes || [];
  if (routes.length === 0) {
    tbody.innerHTML = '<tr><td colspan="10" class="ls-empty">No traffic recorded yet</td></tr>';
  } else {
    for (const rt of routes) {
      const tr = document.createElement('tr');
      tr.appendChild(td(rt.route, 'mono'));
      tr.appendChild(td(formatNum(rt.count), 'text-end num'));
      tr.appendChild(td(formatNum(rt.status_2xx), 'text-end num'));
      tr.appendChild(td(formatNum(rt.status_4xx), 'text-end num'));
      tr.appendChild(td(formatNum(rt.status_5xx), 'text-end num'));
      tr.appendChild(td(formatMs(rt.avg_ms), 'text-end num'));
      tr.appendChild(td(formatMs(rt.p50_ms), 'text-end num'));
      tr.appendChild(td(formatMs(rt.p95_ms), 'text-end num'));
      tr.appendChild(td(formatMs(rt.p99_ms), 'text-end num'));
      tr.appendChild(td(formatBytes(rt.bytes_out), 'text-end num'));
      tbody.appendChild(tr);
    }
  }

  renderRecentTraffic(t.recent || []);
}

async function loadSystem() {
  const sys = await apiFetch('/api/system');
  const rt = sys.runtime || {};
  $('sys-go-meta').textContent = `${rt.go_version || 'Go'} · ${rt.num_cpu || 0} CPU · uptime ${formatUptime(rt.uptime_seconds)}`;
  $('sys-heap-val').textContent = formatBytes(rt.current?.heap_alloc || 0);
  $('sys-goroutines-val').textContent = formatNum(rt.current?.goroutines || 0);

  const hist = rt.history || [];
  renderSparkline($('sys-heap-chart'), hist.map((h) => h.heap_alloc || 0), { label: 'Heap bytes' });
  renderSparkline($('sys-goroutines-chart'), hist.map((h) => h.goroutines || 0), { label: 'Goroutines', color: 'var(--ls-info)' });

  const cfgBody = $('sys-config-body');
  cfgBody.innerHTML = '';
  for (const c of sys.config || []) {
    const tr = document.createElement('tr');
    tr.appendChild(td(c.key, 'mono text-sm'));
    const valCell = document.createElement('td');
    if (c.secret) {
      valCell.appendChild(statusBadge(c.value, c.value === 'Configured' ? 'ok' : 'muted'));
    } else {
      valCell.className = 'mono text-sm';
      valCell.textContent = c.value || '(empty)';
    }
    tr.appendChild(valCell);
    cfgBody.appendChild(tr);
  }

  const rBody = $('sys-routes-body');
  rBody.innerHTML = '';
  for (const r of sys.routes || []) {
    const tr = document.createElement('tr');
    const mCell = document.createElement('td');
    mCell.appendChild(statusBadge(r.method, r.method === 'DELETE' ? 'err' : r.method === 'POST' || r.method === 'PUT' ? 'info' : 'ok'));
    tr.appendChild(mCell);
    tr.appendChild(td(r.path, 'mono text-sm'));
    tr.appendChild(td(r.custom_rate_limit ? 'Custom' : 'Global', 'text-sm text-muted-ls'));
    rBody.appendChild(tr);
  }
}

function loadJWTPreset(name) {
  const fn = JWT_PRESETS[name] || JWT_PRESETS['cdn-upload'];
  $('jwt-claims-input').value = JSON.stringify(fn(), null, 2);
}

function buildCurlSample(type, token) {
  const base = `http://localhost:${state.apiPort}`;
  if (type === 'cdn-upload') return `curl -X POST "${base}/cdn/upload" -H "Authorization: Bearer ${token}" -F "file=@sample.png"`;
  if (type === 'cdn-download') return `curl -L "${base}/cdn/download?token=${token}" -o out.bin`;
  if (type === 'cdn-info') return `curl "${base}/cdn/info?token=${token}"`;
  if (type === 'cdn-delete') return `curl -X DELETE "${base}/cdn/delete?token=${token}"`;
  if (type === 'notify-send') return `curl -X PUT "${base}/notifications/send?token=${token}"`;
  if (type === 'notify-get') return `curl "${base}/notifications/list?token=${token}&page=1&limit=20"`;
  return `curl "${base}/notifications/list" -H "Authorization: Bearer ${token}"`;
}

async function refreshActiveView() {
  if (!state.authenticated) return;
  try {
    if (state.view === 'overview') await loadOverview();
    else if (state.view === 'cdn') await Promise.all([loadCDNStats(), loadCDNFiles()]);
    else if (state.view === 'notifications') await loadNotifications();
    else if (state.view === 'traffic') await loadTraffic();
    else if (state.view === 'system') await loadSystem();
  } catch (err) {
    if (err.message !== 'Unauthorized') {
      showToast(err.message, true);
    }
  }
}

// Event bindings
function bindEvents() {
  window.addEventListener('hashchange', () => {
    const h = location.hash.replace('#', '');
    if (h && h !== state.view) switchView(h);
  });

  document.querySelectorAll('.ls-nav-link').forEach((link) => {
    link.addEventListener('click', (e) => {
      e.preventDefault();
      switchView(link.dataset.view);
    });
  });

  bindSegmented('[data-poll]', (btn) => {
    state.pollSec = Number(btn.dataset.poll) || 0;
    schedulePoll();
  });

  bindSegmented('[data-ov-chart]', (btn) => {
    state.ovChartMode = btn.dataset.ovChart;
    renderOverviewChart(state.lastOverview);
  });

  $('btn-refresh').addEventListener('click', () => refreshActiveView());
  $('btn-theme').addEventListener('click', () => {
    const cur = document.documentElement.getAttribute('data-theme');
    applyTheme(cur === 'dark' ? 'light' : 'dark');
  });

  $('btn-close-drawer').addEventListener('click', closeDrawer);
  $('drawer-backdrop').addEventListener('click', closeDrawer);
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeDrawer();
  });

  // Auth
  $('auth-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = $('auth-error');
    errEl.hidden = true;
    try {
      await apiFetch('/api/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: $('auth-token-input').value }),
      });
      $('auth-token-input').value = '';
      state.authenticated = true;
      $('auth-gate').hidden = true;
      $('btn-logout').hidden = false;
      switchView(location.hash.replace('#', '') || 'overview');
    } catch (err) {
      errEl.textContent = err.message;
      errEl.hidden = false;
    }
  });

  $('btn-logout').addEventListener('click', async () => {
    await fetch('/api/auth/logout', { method: 'POST', credentials: 'same-origin' });
    state.authenticated = false;
    $('btn-logout').hidden = true;
    $('auth-gate').hidden = false;
  });

  // CDN controls
  $('cdn-search').addEventListener('input', debounce((e) => {
    state.cdn.search = e.target.value.trim();
    state.cdn.page = 1;
    loadCDNFiles().catch((err) => showToast(err.message, true));
  }));

  bindSegmented('#cdn-vis-seg .ls-seg-btn', (btn) => {
    state.cdn.visibility = btn.dataset.val;
    state.cdn.page = 1;
    loadCDNFiles().catch((err) => showToast(err.message, true));
  });

  $('cdn-status-select').addEventListener('change', (e) => {
    state.cdn.status = e.target.value;
    state.cdn.page = 1;
    loadCDNFiles().catch((err) => showToast(err.message, true));
  });

  $('cdn-sort-select').addEventListener('change', (e) => {
    state.cdn.sort = e.target.value;
    state.cdn.page = 1;
    loadCDNFiles().catch((err) => showToast(err.message, true));
  });

  $('cdn-prev').addEventListener('click', () => {
    if (state.cdn.page > 1) {
      state.cdn.page--;
      loadCDNFiles().catch((err) => showToast(err.message, true));
    }
  });
  $('cdn-next').addEventListener('click', () => {
    state.cdn.page++;
    loadCDNFiles().catch((err) => showToast(err.message, true));
  });

  // Clear image cache dialog
  const dialog = $('dialog-clear-cache');
  $('btn-open-clear-cache').addEventListener('click', () => {
    $('dialog-clear-desc').textContent = `This removes ${formatNum(state.cdn.cacheFiles)} cached variant(s) (${formatBytes(state.cdn.cacheBytes)}) under public/cache. Original uploads remain untouched and variants regenerate on demand.`;
    dialog.showModal();
  });
  $('btn-cancel-clear').addEventListener('click', () => dialog.close());
  $('btn-confirm-clear').addEventListener('click', async () => {
    dialog.close();
    try {
      const res = await apiFetch('/api/cache/clear', { method: 'POST', headers: UI_HEADER });
      showToast(`Removed ${formatNum(res.removed_files)} file(s), freed ${formatBytes(res.freed_bytes)}`);
      await loadCDNStats();
    } catch (err) {
      showToast(err.message, true);
    }
  });

  // Notifications controls (independent debouncers)
  $('notif-search').addEventListener('input', debounce((e) => {
    state.notif.search = e.target.value.trim();
    state.notif.page = 1;
    loadNotificationsList().catch((err) => showToast(err.message, true));
  }));

  $('notif-user-filter').addEventListener('input', debounce((e) => {
    state.notif.userId = e.target.value.trim();
    state.notif.page = 1;
    loadNotificationsList().catch((err) => showToast(err.message, true));
  }));

  bindSegmented('#notif-status-seg .ls-seg-btn', (btn) => {
    state.notif.status = btn.dataset.val;
    state.notif.page = 1;
    loadNotificationsList().catch((err) => showToast(err.message, true));
  });

  $('notif-prev').addEventListener('click', () => {
    if (state.notif.page > 1) {
      state.notif.page--;
      loadNotificationsList().catch((err) => showToast(err.message, true));
    }
  });
  $('notif-next').addEventListener('click', () => {
    state.notif.page++;
    loadNotificationsList().catch((err) => showToast(err.message, true));
  });

  // Traffic filters
  $('tr-search').addEventListener('input', (e) => {
    state.traffic.search = e.target.value.trim();
    renderRecentTraffic(state.lastTraffic?.traffic?.recent || []);
  });
  bindSegmented('#tr-status-seg .ls-seg-btn', (btn) => {
    state.traffic.statusClass = btn.dataset.val;
    renderRecentTraffic(state.lastTraffic?.traffic?.recent || []);
  });

  // Dev JWT controls
  $('jwt-preset-select').addEventListener('change', (e) => loadJWTPreset(e.target.value));
  bindSegmented('#jwt-ttl-seg .ls-seg-btn', (btn) => {
    state.jwtTTL = Number(btn.dataset.ttl) || 3600;
  });

  $('btn-sign-jwt').addEventListener('click', async () => {
    try {
      const claims = JSON.parse($('jwt-claims-input').value);
      const now = Math.floor(Date.now() / 1000);
      if (claims.iat === undefined) claims.iat = now;
      if (claims.exp === undefined) claims.exp = now + state.jwtTTL;
      const res = await apiFetch('/api/dev/jwt/sign', {
        method: 'POST',
        headers: { ...UI_HEADER, 'Content-Type': 'application/json' },
        body: JSON.stringify(claims),
      });
      $('jwt-signed-token').textContent = res.token;
      $('jwt-curl-sample').textContent = buildCurlSample(claims.type, res.token);
      $('jwt-inspect-input').value = res.token;
      $('jwt-sign-output').hidden = false;
      showToast('Token signed');
    } catch (err) {
      showToast(err.message, true);
    }
  });

  $('btn-copy-jwt').addEventListener('click', () => copyText($('jwt-signed-token').textContent, 'Token copied'));
  $('btn-copy-curl').addEventListener('click', () => copyText($('jwt-curl-sample').textContent, 'curl copied'));

  $('btn-inspect-jwt').addEventListener('click', async () => {
    try {
      const res = await apiFetch('/api/dev/jwt/inspect', {
        method: 'POST',
        headers: { ...UI_HEADER, 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: $('jwt-inspect-input').value.trim() }),
      });
      const st = $('jwt-inspect-status');
      st.innerHTML = '';
      if (res.valid) {
        st.appendChild(statusBadge('Valid signature', 'ok'));
      } else {
        st.appendChild(statusBadge(res.expired ? 'Expired' : 'Invalid signature', 'err'));
        if (res.error) {
          const msg = document.createElement('span');
          msg.className = 'text-sm text-muted-ls ms-2';
          msg.textContent = res.error;
          st.appendChild(msg);
        }
      }
      $('jwt-inspect-header').textContent = JSON.stringify(res.header || {}, null, 2);
      $('jwt-inspect-claims').textContent = JSON.stringify(res.claims || {}, null, 2);
      $('jwt-inspect-output').hidden = false;
    } catch (err) {
      showToast(err.message, true);
    }
  });
}

async function boot() {
  initTheme();
  bindEvents();
  loadJWTPreset('cdn-upload');

  try {
    const status = await apiFetch('/api/auth/status');
    state.authRequired = Boolean(status.auth_required);
    state.authenticated = Boolean(status.authenticated);
    state.isDev = status.env === 'development';
    if (status.api_port) state.apiPort = String(status.api_port);

    const envLbl = $('env-label');
    envLbl.textContent = state.isDev ? 'Development' : 'Production';
    envLbl.classList.toggle('is-dev', state.isDev);
    $('nav-dev-jwt').hidden = !state.isDev;
    $('btn-logout').hidden = !(state.authRequired && state.authenticated);
    $('auth-gate').hidden = state.authenticated;

    const initialHash = location.hash.replace('#', '') || 'overview';
    if (state.authenticated) {
      switchView(initialHash);
    }
    schedulePoll();
  } catch (err) {
    showToast(`Failed to initialize console: ${err.message}`, true);
  }
}

boot();
