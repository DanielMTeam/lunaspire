// Zero-dependency inline SVG chart renderers for LunaSpire Admin UI

const SVG_NS = 'http://www.w3.org/2000/svg';

function el(tag, attrs = {}) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    node.setAttribute(k, String(v));
  }
  return node;
}

function niceMax(raw) {
  if (!Number.isFinite(raw) || raw <= 0) return 4;
  const exp = Math.floor(Math.log10(raw));
  const frac = raw / Math.pow(10, exp);
  let nice;
  if (frac <= 1) nice = 1;
  else if (frac <= 2) nice = 2;
  else if (frac <= 5) nice = 5;
  else nice = 10;
  return nice * Math.pow(10, exp);
}

function ensureTooltip(container) {
  let tip = container.querySelector('.ls-chart-tooltip');
  if (!tip) {
    tip = document.createElement('div');
    tip.className = 'ls-chart-tooltip';
    container.appendChild(tip);
  }
  return tip;
}

function formatShortTime(unixMinute) {
  const d = new Date(unixMinute * 60 * 1000);
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

function formatShortDate(isoDate) {
  if (!isoDate || isoDate.length < 10) return isoDate || '';
  return isoDate.slice(5);
}

function addLinearGradient(svg, prefix, color, topOpacity = '0.24') {
  const gradId = `${prefix}-${Math.random().toString(36).slice(2, 8)}`;
  const defs = el('defs');
  const grad = el('linearGradient', { id: gradId, x1: '0', y1: '0', x2: '0', y2: '1' });
  grad.appendChild(el('stop', { offset: '0%', 'stop-color': color, 'stop-opacity': topOpacity }));
  grad.appendChild(el('stop', { offset: '100%', 'stop-color': color, 'stop-opacity': '0.01' }));
  defs.appendChild(grad);
  svg.appendChild(defs);
  return gradId;
}

function drawYGrid(svg, { width, padL, padR, padT, plotH, maxVal, steps = 4, tickOffset = 8 }) {
  for (let i = 0; i <= steps; i++) {
    const ratio = i / steps;
    const y = padT + plotH * (1 - ratio);
    svg.appendChild(el('line', {
      x1: padL, y1: y, x2: width - padR, y2: y,
      stroke: 'var(--ls-chart-grid)', 'stroke-width': 1,
    }));
    const lbl = el('text', {
      x: padL - tickOffset, y: y + 4,
      'text-anchor': 'end',
      fill: 'var(--ls-chart-axis)',
      'font-size': 11,
      'font-variant-numeric': 'tabular-nums',
    });
    const tv = maxVal * ratio;
    lbl.textContent = Number.isInteger(tv) ? String(tv) : tv.toFixed(1);
    svg.appendChild(lbl);
  }
}

export function renderTimeSeries(container, points, opts = {}) {
  if (!container) return;
  const data = Array.isArray(points) ? points : [];
  const getValue = opts.getValue || ((p) => p.requests || 0);
  const formatVal = opts.formatValue || ((v) => String(v));
  const color = opts.color || 'var(--ls-accent)';
  const emptyText = opts.emptyText || 'No traffic recorded yet';

  container.innerHTML = '';
  if (data.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'ls-empty';
    empty.textContent = emptyText;
    container.appendChild(empty);
    return;
  }

  const width = 760;
  const height = 220;
  const padL = 44;
  const padR = 14;
  const padT = 16;
  const padB = 28;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const vals = data.map((p) => Number(getValue(p)) || 0);
  const maxVal = niceMax(Math.max(...vals, 0));

  const svg = el('svg', {
    viewBox: `0 0 ${width} ${height}`,
    class: 'ls-chart-svg',
    role: 'img',
    'aria-label': opts.label || 'Time series chart',
  });

  const gradId = addLinearGradient(svg, 'ls-grad', color, '0.24');
  drawYGrid(svg, { width, padL, padR, padT, plotH, maxVal, steps: 4, tickOffset: 8 });

  // X ticks
  const xTickIdxs = [0, Math.floor((data.length - 1) / 3), Math.floor((data.length - 1) * 2 / 3), data.length - 1];
  const seenIdx = new Set();
  for (const idx of xTickIdxs) {
    if (idx < 0 || idx >= data.length || seenIdx.has(idx)) continue;
    seenIdx.add(idx);
    const x = padL + (data.length === 1 ? plotW / 2 : (idx / (data.length - 1)) * plotW);
    const lbl = el('text', {
      x, y: height - 6,
      'text-anchor': idx === 0 ? 'start' : idx === data.length - 1 ? 'end' : 'middle',
      fill: 'var(--ls-chart-axis)',
      'font-size': 11,
      'font-variant-numeric': 'tabular-nums',
    });
    lbl.textContent = formatShortTime(data[idx].unix_minute);
    svg.appendChild(lbl);
  }

  const coords = data.map((p, i) => {
    const x = padL + (data.length === 1 ? plotW / 2 : (i / (data.length - 1)) * plotW);
    const y = padT + plotH * (1 - vals[i] / maxVal);
    return { x, y, val: vals[i], point: p };
  });

  const lineD = coords.map((c, i) => `${i === 0 ? 'M' : 'L'}${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ');
  const areaD = `${lineD} L${coords[coords.length - 1].x.toFixed(1)},${(padT + plotH).toFixed(1)} L${coords[0].x.toFixed(1)},${(padT + plotH).toFixed(1)} Z`;

  svg.appendChild(el('path', { d: areaD, fill: `url(#${gradId})` }));
  svg.appendChild(el('path', {
    d: lineD, fill: 'none', stroke: color,
    'stroke-width': 2, 'stroke-linejoin': 'round', 'stroke-linecap': 'round',
  }));

  const hoverLine = el('line', {
    x1: 0, y1: padT, x2: 0, y2: padT + plotH,
    stroke: 'var(--ls-border-strong)', 'stroke-width': 1, 'stroke-dasharray': '3,3',
    opacity: 0,
  });
  const hoverDot = el('circle', {
    cx: 0, cy: 0, r: 4,
    fill: color, stroke: 'var(--ls-surface)', 'stroke-width': 2,
    opacity: 0,
  });
  svg.appendChild(hoverLine);
  svg.appendChild(hoverDot);

  const hitRect = el('rect', {
    x: padL, y: padT, width: plotW, height: plotH,
    fill: 'transparent', style: 'cursor:crosshair',
  });
  svg.appendChild(hitRect);

  container.appendChild(svg);
  const tip = ensureTooltip(container);

  hitRect.addEventListener('pointermove', (ev) => {
    const rect = svg.getBoundingClientRect();
    const relX = ((ev.clientX - rect.left) / rect.width) * width;
    const t = Math.max(0, Math.min(1, (relX - padL) / plotW));
    const idx = Math.round(t * (coords.length - 1));
    const c = coords[idx];
    hoverLine.setAttribute('x1', c.x);
    hoverLine.setAttribute('x2', c.x);
    hoverLine.setAttribute('opacity', '1');
    hoverDot.setAttribute('cx', c.x);
    hoverDot.setAttribute('cy', c.y);
    hoverDot.setAttribute('opacity', '1');

    tip.textContent = `${formatShortTime(c.point.unix_minute)} · ${formatVal(c.val)}`;
    const pctX = (c.x / width) * 100;
    const pctY = (c.y / height) * 100;
    tip.style.left = `${Math.max(12, Math.min(88, pctX))}%`;
    tip.style.top = `${Math.max(16, pctY)}%`;
    tip.classList.add('visible');
  });

  hitRect.addEventListener('pointerleave', () => {
    hoverLine.setAttribute('opacity', '0');
    hoverDot.setAttribute('opacity', '0');
    tip.classList.remove('visible');
  });
}

export function renderBarChart(container, items, opts = {}) {
  if (!container) return;
  const data = Array.isArray(items) ? items : [];
  const getValue = opts.getValue || ((d) => d.count || 0);
  const formatVal = opts.formatValue || ((v) => String(v));
  const color = opts.color || 'var(--ls-accent)';

  container.innerHTML = '';
  if (data.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'ls-empty';
    empty.textContent = opts.emptyText || 'No data in window';
    container.appendChild(empty);
    return;
  }

  const width = 560;
  const height = 210;
  const padL = 38;
  const padR = 10;
  const padT = 16;
  const padB = 28;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const vals = data.map((d) => Number(getValue(d)) || 0);
  const maxVal = niceMax(Math.max(...vals, 0));

  const svg = el('svg', {
    viewBox: `0 0 ${width} ${height}`,
    class: 'ls-chart-svg',
    role: 'img',
    'aria-label': opts.label || 'Daily activity chart',
  });

  drawYGrid(svg, { width, padL, padR, padT, plotH, maxVal, steps: 4, tickOffset: 6 });

  container.appendChild(svg);
  const tip = ensureTooltip(container);

  const slotW = plotW / data.length;
  const barW = Math.max(6, slotW * 0.62);

  data.forEach((d, i) => {
    const v = vals[i];
    const h = v > 0 ? Math.max(2, (v / maxVal) * plotH) : 0;
    const x = padL + i * slotW + (slotW - barW) / 2;
    const y = padT + plotH - h;

    const bar = el('rect', {
      x, y, width: barW, height: h,
      rx: 2, fill: color, opacity: v > 0 ? '0.88' : '0.18',
    });
    svg.appendChild(bar);

    if (i % 2 === 0 || i === data.length - 1) {
      const lbl = el('text', {
        x: padL + i * slotW + slotW / 2, y: height - 6,
        'text-anchor': 'middle', fill: 'var(--ls-chart-axis)',
        'font-size': 10.5, 'font-variant-numeric': 'tabular-nums',
      });
      lbl.textContent = formatShortDate(d.date);
      svg.appendChild(lbl);
    }

    const hit = el('rect', {
      x: padL + i * slotW, y: padT, width: slotW, height: plotH,
      fill: 'transparent', style: 'cursor:pointer',
    });
    hit.addEventListener('pointerenter', () => {
      bar.setAttribute('opacity', '1');
      tip.textContent = `${d.date} · ${formatVal(v, d)}`;
      const pctX = ((padL + i * slotW + slotW / 2) / width) * 100;
      const pctY = (Math.min(y, padT + plotH - 12) / height) * 100;
      tip.style.left = `${Math.max(14, Math.min(86, pctX))}%`;
      tip.style.top = `${Math.max(16, pctY)}%`;
      tip.classList.add('visible');
    });
    hit.addEventListener('pointerleave', () => {
      bar.setAttribute('opacity', v > 0 ? '0.88' : '0.18');
      tip.classList.remove('visible');
    });
    svg.appendChild(hit);
  });
}

export function renderBreakdownBars(container, items, opts = {}) {
  if (!container) return;
  const data = Array.isArray(items) ? items : [];
  container.innerHTML = '';
  if (data.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'ls-empty';
    empty.textContent = opts.emptyText || 'No records yet';
    container.appendChild(empty);
    return;
  }

  const maxVal = Math.max(...data.map((it) => Number(it.value) || 0), 1);
  const list = document.createElement('div');
  list.className = 'ls-bar-list';

  for (const item of data) {
    const row = document.createElement('div');
    const meta = document.createElement('div');
    meta.className = 'ls-bar-meta';

    const name = document.createElement('span');
    name.className = item.mono ? 'mono' : '';
    name.textContent = item.label;

    const val = document.createElement('span');
    val.className = 'text-muted-ls num';
    val.textContent = item.display;

    meta.appendChild(name);
    meta.appendChild(val);

    const track = document.createElement('div');
    track.className = 'ls-bar-track';

    const fill = document.createElement('div');
    fill.className = 'ls-bar-fill';
    const pct = Math.max(0, Math.min(100, ((Number(item.value) || 0) / maxVal) * 100));
    fill.style.width = `${pct.toFixed(1)}%`;
    if (item.color) fill.style.backgroundColor = item.color;

    track.appendChild(fill);
    row.appendChild(meta);
    row.appendChild(track);
    list.appendChild(row);
  }
  container.appendChild(list);
}

export function renderSparkline(container, values, opts = {}) {
  if (!container) return;
  const data = Array.isArray(values) ? values : [];
  const color = opts.color || 'var(--ls-accent)';
  container.innerHTML = '';
  if (data.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'ls-empty';
    empty.textContent = 'Waiting for samples';
    container.appendChild(empty);
    return;
  }

  const width = 420;
  const height = 104;
  const padX = 8;
  const padY = 12;
  const plotW = width - padX * 2;
  const plotH = height - padY * 2;

  const minV = Math.min(...data);
  const maxV = Math.max(...data, minV + 1);
  const span = maxV - minV;

  const svg = el('svg', {
    viewBox: `0 0 ${width} ${height}`,
    class: 'ls-chart-svg',
    role: 'img',
    'aria-label': opts.label || 'Sparkline',
  });

  const coords = data.map((v, i) => {
    const x = padX + (data.length === 1 ? plotW / 2 : (i / (data.length - 1)) * plotW);
    const y = padY + plotH * (1 - (v - minV) / span);
    return { x, y };
  });

  const gradId = addLinearGradient(svg, 'ls-spark', color, '0.20');

  if (coords.length === 1) {
    svg.appendChild(el('circle', { cx: coords[0].x, cy: coords[0].y, r: 3.5, fill: color }));
  } else {
    const lineD = coords.map((c, i) => `${i === 0 ? 'M' : 'L'}${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ');
    const areaD = `${lineD} L${coords[coords.length - 1].x.toFixed(1)},${(padY + plotH).toFixed(1)} L${coords[0].x.toFixed(1)},${(padY + plotH).toFixed(1)} Z`;
    svg.appendChild(el('path', { d: areaD, fill: `url(#${gradId})` }));
    svg.appendChild(el('path', {
      d: lineD, fill: 'none', stroke: color,
      'stroke-width': 2, 'stroke-linejoin': 'round', 'stroke-linecap': 'round',
    }));
  }

  container.appendChild(svg);
}
