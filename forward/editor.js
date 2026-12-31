'use strict';
const $ = (id) => document.getElementById(id);
const canvas = $('canvas');
const W = 188,
  H = 108,
  gap = 150;
const icons = {
  plus: 'M12 5v14M5 12h14',
  minus: 'M5 12h14',
  close: 'M6 6l12 12M18 6 6 18',
  test: 'M8 3h8M10 3v7L4 19q-1 2 2 2h12q3 0 2-2l-6-9V3M8 14h8',
  save: 'M4 3h13l4 4v14H3V3h1M7 3v6h9V3M7 21v-8h10v8',
  power: 'M12 3v9M6.5 6a8.6 8.6 0 1 0 11 0',
  trash: 'M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7',
  fit: 'M3 9V4h5m8 0h5v5m0 6v5h-5M8 20H3v-5M8 9h8v6H8z',
  layout: 'M3 9h6v6H3zM15 3h6v6h-6zM15 15h6v6h-6zM9 12h3V6h3m-3 6v6h3',
  tcp: 'M5 5h14v6H5zM12 11v5M3 18h6m6 0h6m-12-2h6v4H9z',
  http: 'M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20M2 12h20M12 2q-9 10 0 20 9-10 0-20',
  socks5: 'M9 6h8V3l5 5-5 5v-3H8M15 18H7v3l-5-5 5-5v3h9',
  mixed: 'M3 6h5l8 12h5m-3-3 3 3-3 3M3 18h5l2-3m4-6 2-3h5m-3-3 3 3-3 3',
  source: 'M4 4h16v12H4zM8 20h8m-4-4v4M8 9h1m3 0h1m3 0h1',
  dest: 'M12 4a8 8 0 1 1 0 16 8 8 0 1 1 0-16M12 2v5m10 5h-5M12 22v-5M2 12h5',
  data: 'M8 4H4v16h4m8 0h4V4h-4M10 9 7 12l3 3m4-6 3 3-3 3',
  domain: 'M10 14a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-2 2m2 12-2 2a5 5 0 0 1-7-7l3-3a5 5 0 0 1 7 0',
  region: 'M12 22S4 15 4 10a8 8 0 0 1 16 0c0 5-8 12-8 12zM9 10a3 3 0 1 0 6 0 3 3 0 1 0-6 0',
  script: 'M7 6 1 12l6 6m10-12 6 6-6 6M14 3l-4 18',
  forward: 'M3 12h16m-6-6 6 6-6 6M3 6h4M3 18h4',
  dynamic: 'M6 7 1 12l5 5M13 4 8 20M14 12h9m-5-5 5 5-5 5',
  direct: 'M5 19 19 5M7 5h12v12',
  proxy: 'M2 9h6v6H2zM16 9h6v6h-6zM8 12h8M6 5h12M6 19h12',
  reject: 'M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20M5 5l14 14',
};
const labels = {
  tcp: 'TCP 监听',
  http: 'HTTP 代理',
  socks5: 'SOCKS5',
  mixed: '混合代理',
  source: '来源 IP',
  dest: '目标 IP',
  data: '数据匹配',
  domain: '域名匹配',
  region: '地区判断',
  script: 'JS 脚本',
  forward: '转发地址',
  dynamic: 'JS 动态转发',
  direct: '直接连接',
  proxy: '上游代理',
  reject: '断开连接',
};
const entries = ['tcp', 'http', 'socks5', 'mixed'];
const checks = ['source', 'dest', 'data', 'domain', 'region', 'script'];
const actions = ['forward', 'dynamic', 'direct', 'proxy', 'reject'];
const hints = {
  source: 'IP 或 CIDR，例如 192.168.1.0/24',
  dest: '目标 IP 或 CIDR，例如 10.0.0.0/8',
  data: '文本前缀或 hex:AA55',
  domain: '域名及子域名，例如 example.com',
  region: 'CN 命中地区集，其他走默认',
  script: '区分大小写，填写 JS 返回的分支名',
};
const defaultJS = 'if (hex(2) === "AA55") {\n  return "温度";\n}\nreturn "其他";';
const uid = () => Math.random().toString(36).slice(2, 11);
let graph,
  savedLinks,
  statuses = {},
  problem = null,
  dirty = false,
  selected = null,
  wire = null,
  preview = null,
  stats = {},
  pending = false;
let scale = 1,
  panX = 0,
  panY = 0,
  drag = null,
  toastTimer;
const node = (id) => graph.nodes.find((n) => n.id === id);
const from = (id, part = graph) => part.edges.filter((e) => e.from === id);
const isRule = (n) => checks.includes(n.kind);
// null 是尚未填写的条件，空字符串专用于默认出口。未连接的默认出口只显示在画布上。
function outlets(n, part = graph) {
  const edges = from(n.id, part);
  return [...edges.filter((e) => e.match !== ''), edges.find((e) => e.match === '')];
}
const outletLabel = (e) => (!e || e.match === '' ? '默认' : e.match || '填写条件');
function checkOutlets(roots) {
  const reachable = connected(roots.map((n) => n.id));
  const e = graph.edges.find((e) => reachable.has(e.from) && (!e.to || e.match === null));
  if (e) {
    const error = new Error(e.match === null ? '请填写分支条件' : '请为「' + outletLabel(e) + '」连接下游节点');
    error.edge = e;
    throw error;
  }
}
const isEntry = (n) => entries.includes(n.kind);
const listeners = () => graph.nodes.filter(isEntry);
const listenerName = (n) => (n.name || labels[n.kind]) + ' · ' + summary(n);
function connected(ids, reverse = false, edges = graph.edges) {
  const result = new Set(ids);
  const links = new Map();
  for (const e of edges) {
    if (!e.to) continue;
    const a = reverse ? e.to : e.from, b = reverse ? e.from : e.to;
    if (!links.has(a)) links.set(a, []);
    links.get(a).push(b);
  }
  for (const id of result) {
    for (const next of links.get(id) || []) result.add(next);
  }
  return result;
}
function sources(id) {
  const upstream = connected([id], true);
  return listeners().filter((n) => upstream.has(n.id));
}
function nextPort(kind) {
  let port = kind === 'tcp' ? 9000 : 1080;
  const used = new Set(listeners().map((n) => n.port));
  while (used.has(port)) port++;
  return port;
}
const title = (n) => n.name || labels[n.kind];
const group = (k) =>
  entries.includes(k)
    ? 'entry'
    : k === 'script'
      ? 'script'
      : checks.includes(k)
        ? 'rule'
        : k === 'reject'
          ? 'reject'
          : 'action';
function el(tag, cls = '', text = '') {
  const e = document.createElement(tag);
  e.className = cls;
  e.textContent = text;
  return e;
}
function svg(tag, attrs) {
  const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  return e;
}
function icon(k) {
  const e = svg('svg', { class: 'ico', viewBox: '0 0 24 24', 'aria-hidden': true });
  e.append(svg('path', { d: icons[k] }));
  return e;
}
function symbol(kind) {
  const e = el('span', 'symbol');
  e.append(icon(kind));
  return e;
}
function button(text, fn, cls = '') {
  const b = el('button', cls, text);
  b.onclick = fn;
  return b;
}
document.querySelectorAll('[data-icon]').forEach((b) => b.prepend(icon(b.dataset.icon)));
function notify(msg, error = false) {
  const t = $('toast');
  t.textContent = msg;
  t.hidden = false;
  t.className = error ? 'bad' : '';
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (t.hidden = true), error ? 5200 : 2200);
}
async function api(path = '', method = 'GET', body) {
  const response = await fetch('/api/forward' + path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  const reply = await response.json();
  if (!response.ok || reply.code !== 200) {
    throw Object.assign(new Error(reply.msg || response.statusText), { node: reply.node });
  }
  return reply.data;
}
function template(type) {
  const nodes = [],
    edges = [];
  const add = (kind, name = '', address = '') => {
    const n = { kind, id: uid(), name, address, x: 0, y: 0 };
    nodes.push(n);
    return n;
  };
  const link = (a, b, match = '') => edges.push({ id: uid(), from: a.id, to: b.id, match });
  const root = type === 'proxy' ? add('mixed', '', '127.0.0.1') : add('tcp');
  if (type === 'fixed') link(root, add('forward', '', '127.0.0.1:8080'));
  else if (type === 'proxy') {
    const d = add('domain');
    link(root, d);
    link(d, add('direct'), 'example.cn');
    link(d, add('proxy', '', 'http://127.0.0.1:7890'));
  } else {
    const js = type === 'js',
      d = add(js ? 'script' : 'data');
    if (js) d.code = defaultJS;
    link(root, d);
    link(d, add('forward', '温度设备', '127.0.0.1:9101'), js ? '温度' : 'hex:AA55');
    link(d, add('forward', '其他设备', '127.0.0.1:9102'));
  }
  const names = { fixed: '固定转发', js: '脚本分流', device: '设备分流', proxy: '代理分流' };
  Object.assign(root, { name: names[type], port: nextPort(root.kind), timeout: 5 });
  return { nodes, edges };
}
function updateHeader() {
  const roots = listeners();
  const running = roots.filter((n) => statuses[n.id]?.running).length;
  const failed = roots.filter((n) => statuses[n.id]?.error);
  const state = $('state');
  state.className = failed.length ? 'bad' : running ? 'on' : '';
  state.textContent = '运行中 ' + running + ' / ' + roots.length +
    (failed.length ? ' · ' + failed.length + ' 异常' : '') + (dirty ? ' · 未保存' : '');
  state.title = failed.map((n) => listenerName(n) + ' ' + statuses[n.id].error).join('\n');
  $('test').disabled = !roots.length;
  $('save').disabled = !dirty;
  $('new').disabled = false;
}
function clearTrace() {
  preview = null;
  $('result').hidden = true;
}
function changed() {
  dirty = true;
  problem = null;
  clearTrace();
  updateHeader();
}
function addTemplate(type) {
  cancelWire();
  closePanel();
  const part = template(type);
  layout(part);
  const offset = graph.nodes.length
    ? Math.max(...graph.nodes.map((n) => n.y + spacing(n) / 2)) + 82 -
      Math.min(...part.nodes.map((n) => n.y - spacing(n, part) / 2))
    : 0;
  for (const n of part.nodes) n.y += offset;
  graph.nodes.push(...part.nodes);
  graph.edges.push(...part.edges);
  changed();
  fit();
  draw();
}
function loadGraph(saved) {
  graph = { nodes: saved.nodes || [], edges: saved.edges || [] };
  // 草稿可以改接连线，运行状态仍按上次保存的路径显示。
  savedLinks = graph.edges.filter((e) => !e.disabled).map(({ from, to }) => ({ from, to }));
}
async function load() {
  const saved = await api('/canvas');
  loadGraph(saved);
  if (!saved.nodes) addTemplate('device');
  else {
    fit();
    draw();
    updateHeader();
  }
  await poll();
}
$('new').onclick = () => $('create').showModal();
$('cancel').onclick = () => $('create').close();
for (const b of document.querySelectorAll('[data-template]')) {
  b.onclick = () => {
    $('create').close();
    transition(() => addTemplate(b.dataset.template));
  };
}
window.onbeforeunload = (e) => {
  if (dirty) {
    e.preventDefault();
    e.returnValue = '';
  }
};
async function save(start = '') {
  checkOutlets(listeners().filter((n) => n.enable || n.id === start));
  const saved = await api('/canvas', 'PUT', { flow: graph, start });
  cancelWire();
  clearTrace();
  closePanel();
  loadGraph(saved);
  dirty = false;
  problem = null;
  draw();
  updateHeader();
}
function reportError(e) {
  if (e.edge) {
    problem = { node: e.edge.from, message: e.message };
    cancelWire();
    showEdge(e.edge);
  } else if (e.node && node(e.node)) {
    problem = e;
    cancelWire();
    showNode(node(e.node));
  }
  notify(e.message, true);
}
async function perform(fn) {
  if (pending) return;
  pending = true;
  document.querySelector('main').inert = document.querySelector('header').inert = true;
  try {
    await fn();
  } catch (e) {
    reportError(e);
  } finally {
    pending = false;
    document.querySelector('main').inert = document.querySelector('header').inert = false;
  }
  await poll();
}
$('save').onclick = () => perform(async () => {
  await save();
  notify('画布已保存');
});
function toggle(n) {
  const stop = n.enable;
  if (!stop && dirty && !confirm('保存整张画布并启动「' + listenerName(n) + '」？\n其他运行中的监听也会应用本次修改。')) return;
  perform(async () => {
    if (!stop && dirty) await save(n.id);
    else {
      if (!stop) checkOutlets([n]);
      await api(stop ? '/disable' : '/enable', 'PUT', { id: n.listenerId });
      n.enable = !stop;
      if (problem?.node === n.id) {
        problem = null;
        if (selected === n) showNode(n);
      }
    }
    notify(stop ? '已停止监听' : '已启动监听');
  });
}
function transform(x = panX, y = panY, ratio = scale) {
  $('world').style.transform = 'translate(' + x + 'px,' + y + 'px) scale(' + ratio + ')';
  $('zoom').textContent = Math.round(ratio * 100) + '%';
}
function position(x, y) {
  const r = canvas.getBoundingClientRect();
  return { x: (x - r.left - panX) / scale, y: (y - r.top - panY) / scale };
}
// 手机按列纵向阅读，节点坐标持久化时统一使用桌面坐标。
const narrow = matchMedia('(max-width:620px)');
const rowHeight = 32;
const columnScale = 1.32;
function dimensions(n, part = graph) {
  const count = isRule(n) ? outlets(n, part).length : 0;
  return {
    desktopHeight: count ? 96 + rowHeight * count : H,
    mobileWidth: Math.max(W, count * 92),
  };
}
function spacing(n, part = graph) {
  const { desktopHeight, mobileWidth } = dimensions(n, part);
  return Math.max(desktopHeight, H + (mobileWidth - W) / columnScale);
}
// 保留旧坐标的中心。桌面出口逐行向右，手机出口并排向下。
function screenPos(n) {
  const { desktopHeight: h, mobileWidth: w } = dimensions(n);
  if (narrow.matches) {
    return { x: n.y * columnScale - (w - W) / 2, y: n.x * 0.61, w, h: isRule(n) ? 138 : H };
  }
  return { x: n.x, y: n.y + (H - h) / 2, w: W, h };
}
const flowPos = ({ x, y }) => (narrow.matches ? { x: y / 0.61, y: x / columnScale } : { x, y });
function socket(n, out, edge) {
  const { x, y, w, h } = screenPos(n);
  if (out && isRule(n)) {
    const list = outlets(n);
    const index = list.indexOf(edge);
    return narrow.matches
      ? [x + w * (index + 0.5) / list.length, y + h]
      : [x + w, y + 64 + rowHeight * (index + 0.5)];
  }
  return narrow.matches ? [x + w / 2, y + (out ? h : 0)] : [x + (out ? w : 0), y + h / 2];
}
function zoom(value, x = canvas.clientWidth / 2, y = canvas.clientHeight / 2) {
  const next = Math.min(2, Math.max(0.18, value));
  panX = x - ((x - panX) * next) / scale;
  panY = y - ((y - panY) * next) / scale;
  scale = next;
  transform();
}
function fit() {
  if (!graph.nodes.length) {
    panX = panY = 0;
    scale = 1;
    transform();
    return;
  }
  const coords = graph.nodes.map(screenPos),
    xs = coords.map((n) => n.x),
    ys = coords.map((n) => n.y);
  const left = Math.min(...xs),
    top = Math.min(...ys);
  const width = Math.max(...coords.map((p) => p.x + p.w)) - left,
    height = Math.max(...coords.map((p) => p.y + p.h)) - top;
  const cw = canvas.clientWidth,
    ch = canvas.clientHeight;
  scale = Math.max(0.18, Math.min(1.15, (cw - (narrow.matches ? 28 : 72)) / width, (ch - 140) / height));
  panX = (cw - width * scale) / 2 - left * scale;
  panY = (ch - height * scale) / 2 - top * scale - 12;
  transform();
}
function layout(part) {
  const outgoing = new Map(part.nodes.map((n) => [n.id, []]));
  const nodes = new Map(part.nodes.map((n) => [n.id, n]));
  const connectedEdges = part.edges.filter((e) => e.to);
  for (const e of connectedEdges) outgoing.get(e.from).push(e);
  for (const list of outgoing.values()) list.sort((a, b) => Number(!a.match) - Number(!b.match));
  // 以最长上游路径决定列号，共享下游只布置一次。
  const ranks = new Map(part.nodes.map((n) => [n.id, 0]));
  const indegree = new Map(part.nodes.map((n) => [n.id, 0]));
  connectedEdges.forEach((e) => indegree.set(e.to, indegree.get(e.to) + 1));
  const queue = part.nodes.filter((n) => !indegree.get(n.id));
  const ordered = [];
  while (queue.length) {
    const n = queue.shift();
    ordered.push(n);
    for (const e of outgoing.get(n.id)) {
      ranks.set(e.to, Math.max(ranks.get(e.to), ranks.get(n.id) + 1));
      indegree.set(e.to, indegree.get(e.to) - 1);
      if (!indegree.get(e.to)) queue.push(nodes.get(e.to));
    }
  }
  const cols = [];
  for (const n of [...ordered, ...part.nodes.filter((n) => !ordered.includes(n))]) {
    (cols[ranks.get(n.id)] ??= []).push(n);
  }
  cols.forEach((col, i) => {
    const sizes = col.map((n) => spacing(n, part));
    let y = -sizes.reduce((sum, size) => sum + size + 62, -62) / 2;
    col.forEach((n, j) => {
      n.x = i * (W + gap);
      n.y = y + (sizes[j] - H) / 2;
      y += sizes[j] + 62;
    });
  });
}
const reduceMotion = matchMedia('(prefers-reduced-motion: reduce)');
let finishMotion;
function settle() {
  finishMotion?.();
}
// 只插值显示位置，保存和测试始终读取最终坐标。节点与连线使用同一帧的偏移。
function transition(update) {
  settle();
  if (reduceMotion.matches) return update();
  const x = panX, y = panY, ratio = scale;
  const before = new Map(graph.nodes.map((n) => [n.id, screenPos(n)]));
  update();
  const moves = new Map();
  for (const card of $('nodes').children) {
    const id = card.dataset.id, p = before.get(id);
    if (!p) continue;
    const dx = p.x - parseFloat(card.style.left), dy = p.y - parseFloat(card.style.top);
    if (dx || dy) moves.set(id, { card, dx, dy });
  }
  if (moves.size || x !== panX || y !== panY || ratio !== scale) animate(moves, 240, x, y, ratio);
}
function animate(moves, duration, x = panX, y = panY, ratio = scale) {
  const start = performance.now();
  let frame;
  function render(now) {
    const left = Math.max(0, 1 - Math.max(0, now - start) / duration) ** 3;
    transform(panX + (x - panX) * left, panY + (y - panY) * left, scale + (ratio - scale) * left);
    if (moves.size) moveCards(moves, left);
    if (left) frame = requestAnimationFrame(render);
    else finishMotion = null;
  }
  finishMotion = () => {
    cancelAnimationFrame(frame);
    render(start + duration);
  };
  render(start);
}
for (const event of ['pointerdown', 'wheel', 'keydown', 'resize']) window.addEventListener(event, settle, true);
$('fit').onclick = () => transition(fit);
$('layout').onclick = () => transition(() => {
  layout(graph);
  fit();
  changed();
  draw();
});
$('minus').onclick = () => transition(() => zoom(scale / 1.15));
$('plus').onclick = () => transition(() => zoom(scale * 1.15));
$('zoom').onclick = () => transition(() => zoom(1));
canvas.onwheel = (e) => {
  e.preventDefault();
  const r = canvas.getBoundingClientRect();
  zoom(scale * Math.exp(-e.deltaY * 0.0015), e.clientX - r.left, e.clientY - r.top);
};
function rejectText(delay) {
  return delay > 0 ? '延迟 ' + delay + ' 秒断开' : '立即断开';
}
function summary(n) {
  if (isEntry(n)) return (n.address || '*') + ':' + (n.port ?? 0);
  if (n.kind === 'dynamic') return '按脚本返回的地址转发';
  if (n.kind === 'reject') return rejectText(n.delay);
  if (n.address) return n.address;
  if (checks.includes(n.kind))
    return (
      (n.kind === 'script'
        ? 'JavaScript'
        : n.kind === 'data'
          ? '偏移 ' + (n.offset || 0) + ' 字节'
          : '条件判断') +
      ' · ' +
      from(n.id).length +
      ' 路'
    );
  return n.kind === 'direct' ? '连接原始目标' : '未配置目标';
}
function portButton(n, side, edge) {
  const b = el('button', 'socket ' + side);
  const input = side === 'input';
  const label = !input && isRule(n) ? ' · ' + outletLabel(edge) : '';
  b.title = input ? '连接到这里' : (edge?.to ? '拖动改连，或点击后选择新目标' : '拖到目标节点，或点击后选择目标');
  b.setAttribute('aria-label', title(n) + (input ? '输入' : '输出') + label);
  if (!input) b.onpointerdown = (ev) => {
    if (ev.button !== 0) return;
    ev.stopPropagation();
    startWire(n, edge);
  };
  b.onclick = (ev) => {
    if (ev.detail === 0) input ? finishWire(n) : startWire(n, edge);
  };
  return b;
}
function drawOutlets(card, n, pos) {
  card.classList.add('decision');
  const rows = el('div', 'outlets');
  for (const e of outlets(n)) {
    const caption = outletLabel(e);
    const row = button('', () => e ? showEdge(e) : startWire(n), 'outlet');
    row.append(el('span', '', caption));
    row.title = caption + ' → ' + (e?.to ? title(node(e.to)) : '未连接');
    if (e) row.dataset.edge = e.id;
    if (e?.disabled) row.classList.add('inactive');
    if (!e?.to) row.classList.add('unlinked');
    if (e && e.match === null) row.classList.add('empty');
    const port = portButton(n, 'output', e);
    const [x, y] = socket(n, true, e);
    if (narrow.matches) port.style.left = x - pos.x - 1 + 'px';
    else port.style.top = y - pos.y - 1 + 'px';
    if (!e?.to) port.classList.add('unlinked');
    card.append(port);
    rows.append(row);
  }
  card.append(rows);
  const add = button('添加条件', () => addCondition(n), 'add-condition');
  add.prepend(icon('plus'));
  card.append(add);
}
function nodeCard(n) {
  const card = el('div', 'node ' + group(n.kind));
  card.dataset.id = n.id;
  card.tabIndex = 0;
  const pos = screenPos(n);
  Object.assign(card.style, { left: pos.x + 'px', top: pos.y + 'px', width: pos.w + 'px', height: pos.h + 'px' });
  const top = el('div', 'row');
  top.append(symbol(n.kind), el('strong', '', title(n)));
  const detail = el('div', 'detail', summary(n));
  if (isEntry(n)) {
    const power = button('', () => toggle(n), 'power');
    power.append(icon('power'));
    power.setAttribute('role', 'switch');
    power.setAttribute('aria-label', listenerName(n) + ' 监听开关');
    top.append(power);
    detail.replaceChildren(el('span', '', n.address || '*'), ':' + (n.port ?? 0));
    if (n.name) detail.append(el('span', 'protocol', n.kind === 'mixed' ? '混合' : n.kind.toUpperCase()));
  }
  detail.title = summary(n);
  top.title = detail.title;
  card.append(top);
  if (!isRule(n)) card.append(detail);
  card.append(el('small'));
  if (!isEntry(n)) card.append(portButton(n, 'input'));
  if (isEntry(n)) card.append(portButton(n, 'output', from(n.id)[0]));
  if (isRule(n)) drawOutlets(card, n, pos);
  card.onkeydown = (e) => {
    if (e.key === 'Enter' && e.target === card) wire ? finishWire(n) : showNode(n);
  };
  return card;
}
function drawNodes() {
  $('nodes').replaceChildren(...graph.nodes.map(nodeCard));
  paintStatus();
}
function nodeError(id) {
  return (problem?.node === id && problem.message) || stats.nodes?.[id]?.error ||
    (preview?.nodes.at(-1) === id && preview.error) || statuses[id]?.error || '';
}
function counts(m, reject) {
  const active = m?.active || 0;
  return (reject ? '等待断开 ' + active : active + ' 连接') + ' · ' + (m?.hits || 0) + ' 次命中';
}
function paintStatus() {
  const roots = listeners();
  const attached = connected(roots.map((n) => n.id));
  const active = roots.filter((n) => statuses[n.id]?.running).map((n) => n.id);
  const running = connected(active, false, savedLinks);
  const planned = dirty ? connected(active, false, graph.edges.filter((e) => !e.disabled)) : running;
  for (const card of $('nodes').children) {
    const id = card.dataset.id, state = statuses[id];
    const error = nodeError(id);
    const note = card.querySelector('small');
    const power = card.querySelector('.power');
    if (power) {
      power.setAttribute('aria-checked', String(!!state?.enable));
      power.title = state?.enable ? '停止监听' : dirty ? '保存并启动' : '启动监听';
    }
    const detached = !attached.has(id);
    const live = running.has(id) && planned.has(id);
    const unsaved = (power && !state) || running.has(id) !== planned.has(id);
    const status = live ? '运行中' : unsaved ? '待保存' : '已停止';
    const metric = counts(stats.nodes?.[id], card.classList.contains('reject'));
    note.textContent = error || (detached ? '未接入' : status + ' · ' + metric);
    note.title = note.textContent;
    note.className = error ? 'bad' : live ? 'on' : '';
    card.classList.toggle('detached', detached);
    card.classList.toggle('failed', !!error);
    card.classList.toggle('selected', !!selected?.kind && selected.id === id);
    card.classList.toggle('path', !!preview?.nodes.includes(id));
    for (const row of card.querySelectorAll('.outlet')) {
      const edge = row.dataset.edge;
      row.classList.toggle('selected', !!edge && selected?.from === id && selected.id === edge);
      row.classList.toggle('path', !!edge && !!preview?.edges?.includes(edge));
      row.classList.toggle('linking', wire?.source.id === id && wire.edge?.id === edge);
    }
  }
  if ($('sources')) {
    for (const row of $('sources').children) {
      row.lastChild.textContent = counts(statuses[row.dataset.id]?.nodes?.[selected.id], selected.kind === 'reject');
    }
  }
}
function curve(x, y, x2, y2, offset = 0) {
  // 同起点、同终点的多条分支错开，贝塞尔曲线中点与标签保持对齐。
  const bend = (offset * 4) / 3;
  const dx = narrow.matches ? 0 : Math.max(52, Math.abs(x2 - x) * 0.5);
  const dy = narrow.matches ? Math.max(40, Math.abs(y2 - y) * 0.5) : 0;
  const first = [x + dx, y + dy + bend];
  const last = [x2 - dx, y2 - dy + bend];
  return `M${x},${y} C${first} ${last} ${x2},${y2}`;
}
const links = new Map();
function placeLink(view, start, end, amount) {
  const { line, target, label, offset, a, b } = view;
  const x = a[0] + (start?.dx || 0) * amount, y = a[1] + (start?.dy || 0) * amount;
  const x2 = b[0] + (end?.dx || 0) * amount, y2 = b[1] + (end?.dy || 0) * amount;
  const d = curve(x, y, x2, y2, offset);
  line.setAttribute('d', d);
  target.setAttribute('d', d);
  label.setAttribute('transform', 'translate(' + (x + x2) / 2 + ' ' + ((y + y2) / 2 + offset) + ')');
}
function moveCards(moves, amount) {
  for (const { card, dx, dy } of moves.values()) {
    card.style.transform = amount ? 'translate3d(' + dx * amount + 'px,' + dy * amount + 'px,0)' : '';
  }
  for (const [edge, view] of links) {
    const a = moves.get(edge.from), b = moves.get(edge.to);
    if (a || b) placeLink(view, a, b, amount);
  }
}
function drawLines(flash = []) {
  const box = $('lines');
  links.clear();
  box.replaceChildren();
  for (const e of graph.edges) {
    if (!e.to) continue;
    const a = node(e.from),
      b = node(e.to);
    const parallel = isRule(a) ? outlets(a).filter((other) => other?.to === e.to) : [e];
    const offset = narrow.matches ? 0 : (parallel.indexOf(e) - (parallel.length - 1) / 2) * 16;
    const state =
      selected === e
        ? ' selected'
        : preview?.edges?.includes(e.id)
          ? ' path'
          : flash.includes(e.id)
            ? ' flash'
            : '';
    const line = svg('path', { class: 'wire' + state, 'stroke-dasharray': e.disabled ? '3 4' : 'none' });
    const target = svg('path', { class: 'wire target' });
    const label = svg('g', { class: 'badge' + state });
    const view = { line, target, label, offset, a: socket(a, true, e), b: socket(b, false) };
    links.set(e, view);
    placeLink(view, null, null, 0);
    const value = e.disabled ? '停用' : (stats.edges?.[e.id] || 0) + ' 次';
    const text = svg('text', { y: 4 });
    text.textContent = value;
    label.append(text);
    target.onpointerdown = label.onpointerdown = (ev) => {
      ev.stopPropagation();
      showEdge(e);
    };
    box.append(line, target, label);
    const width = text.getComputedTextLength() + 18;
    label.prepend(svg('rect', { x: -width / 2, y: -12, width, height: 24, rx: 7 }));
  }
  if (wire) box.append(svg('path', { id: 'pending', class: 'wire', 'stroke-dasharray': '5 4' }));
}
function draw() {
  drawNodes();
  drawLines();
}

function cancelWire() {
  wire = null;
  canvas.classList.remove('linking');
  $('tip').hidden = true;
  $('pending')?.remove();
  document.querySelector('.outlet.linking')?.classList.remove('linking');
}
function startWire(n, edge) {
  closePanel();
  clearTrace();
  wire = { source: n, edge };
  canvas.classList.add('linking');
  $('tip').textContent = (isRule(n) ? outletLabel(edge) + ' · ' : '') + '选择目标节点，按 Esc 取消';
  $('tip').hidden = false;
  paintStatus();
  drawLines();
}
function finishWire(n) {
  if (!wire) return;
  const { source, edge } = wire;
  cancelWire();
  if (!n || isEntry(n) || source === n) {
    notify('请选择一个下游节点', true);
    return;
  }
  const e = edge || { id: uid(), from: source.id, match: '' };
  if (!edge) graph.edges.push(e);
  if (e.to !== n.id) {
    e.to = n.id;
    changed();
    draw();
  }
  showEdge(e);
}
function addCondition(n) {
  const e = { id: uid(), from: n.id, to: '', match: n.kind === 'region' ? 'CN' : null };
  graph.edges.push(e);
  changed();
  draw();
  showEdge(e);
}
canvas.onpointerdown = (e) => {
  if (e.button !== 0 || !e.isPrimary || e.target.closest('.tools,#tip,#shelf,#result,.power')) return;
  const card = e.target.closest('.node'),
    n = card && node(card.dataset.id);
  if (wire && n) {
    finishWire(n);
    return;
  }
  if (e.target.closest('.input,.outlet,.add-condition')) return;
  cancelWire();
  if (!n) closePanel();
  drag = { n, card, x: e.clientX, y: e.clientY, x0: panX, y0: panY, pointer: e.pointerId };
  canvas.setPointerCapture(e.pointerId);
};
function previewDrag() {
  const { n, card, dx, dy, ghost } = drag;
  drag.frame = null;
  if (ghost) {
    const at = position(drag.x + dx, drag.y + dy);
    ghost.style.transform = 'translate3d(' + at.x + 'px,' + at.y + 'px,0) translate(-50%,-50%)';
  } else if (n) {
    drag.shown = { card, dx: dx / scale, dy: dy / scale };
    moveCards(new Map([[n.id, drag.shown]]), 1);
  } else {
    panX = drag.x0 + dx;
    panY = drag.y0 + dy;
    transform();
  }
}
window.addEventListener('pointermove', (e) => {
  if (wire && !drag) {
    const at = position(e.clientX, e.clientY);
    $('pending')?.setAttribute('d', curve(...socket(wire.source, true, wire.edge), at.x, at.y));
    return;
  }
  if (!drag || drag.pointer !== e.pointerId) return;
  drag.dx = e.clientX - drag.x;
  drag.dy = e.clientY - drag.y;
  if (!drag.moved) {
    if (Math.hypot(drag.dx, drag.dy) < 4) return;
    drag.moved = true;
    canvas.classList.add('moving');
    if (drag.kind) {
      canvas.setPointerCapture(e.pointerId);
      $('library').classList.remove('open');
      const ghost = nodeCard(newNode(drag.kind));
      ghost.classList.add('placing');
      ghost.inert = true;
      ghost.style.left = ghost.style.top = '0';
      ghost.querySelector('small').textContent = '松开添加';
      $('world').append(ghost);
      drag.ghost = ghost;
    } else drag.card?.classList.add('dragging');
  }
  if (!drag.frame) drag.frame = requestAnimationFrame(previewDrag);
});
function endDrag(e) {
  const d = drag;
  if (!d) return;
  drag = null;
  cancelAnimationFrame(d.frame);
  canvas.classList.remove('moving');
  if (!d.moved) {
    if (e && d.n) showNode(d.n);
    return;
  }
  if (d.ghost) {
    d.ghost.remove();
    if (e && canvas.contains(document.elementFromPoint(e.clientX, e.clientY))) {
      addNode(d.kind, position(e.clientX, e.clientY));
    }
    return;
  }
  if (!d.n) {
    panX = d.x0 + (e ? e.clientX - d.x : 0);
    panY = d.y0 + (e ? e.clientY - d.y : 0);
    transform();
    return;
  }
  const { n, card } = d;
  card.classList.remove('dragging');
  const offset = d.shown || { card, dx: 0, dy: 0 };
  const moves = new Map([[n.id, offset]]);
  if (e) {
    // 移动期间不改草稿，松手只提交一次，避免缩放后的重复取整。
    const before = screenPos(n);
    const delta = flowPos({ x: e.clientX - d.x, y: e.clientY - d.y });
    n.x = Math.round(n.x + delta.x / scale);
    n.y = Math.round(n.y + delta.y / scale);
    const pos = screenPos(n);
    offset.dx += before.x - pos.x;
    offset.dy += before.y - pos.y;
    card.style.left = pos.x + 'px';
    card.style.top = pos.y + 'px';
    for (const [edge, view] of links) {
      if (edge.from === n.id) view.a = socket(n, true, edge);
      if (edge.to === n.id) view.b = socket(n, false);
    }
    const traced = !!preview;
    changed();
    paintStatus();
    if (traced) drawLines();
  }
  // 快速松手时，最后一次移动可能还没有显示。只补齐这一小段。
  if (!reduceMotion.matches && d.frame && e) animate(moves, 100);
  else moveCards(moves, 0);
}
window.addEventListener('pointerup', (e) => {
  if (drag) {
    if (drag.pointer === e.pointerId) endDrag(e);
  } else if (wire && !e.target.closest('.power')) {
    const card = document.elementFromPoint(e.clientX, e.clientY)?.closest('.node');
    if (card && card.dataset.id !== wire.source.id) finishWire(node(card.dataset.id));
  }
});
window.addEventListener('pointercancel', () => {
  endDrag();
  cancelWire();
});
window.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') {
    endDrag();
    cancelWire();
    closePanel();
    $('library').classList.remove('open');
  }
  if (e.key === 'Delete' && selected && !e.target.matches('input,textarea,select')) removeSelected();
});
function newNode(kind, insert) {
  const n = { id: uid(), kind, x: 0, y: 0 };
  if (isEntry(n)) {
    n.port = nextPort(kind);
    n.timeout = 5;
    if (kind !== 'tcp') n.address = '127.0.0.1';
  }
  if (kind === 'script') {
    const roots = insert || wire ? sources(insert?.from || wire.source.id) : listeners();
    n.code = roots.every((v) => v.kind === 'tcp') ? defaultJS : 'return host;';
  }
  if (kind === 'dynamic') {
    n.code = 'if (sourceIP === "192.168.1.10") {\n  return "127.0.0.1:9101";\n}\nreturn "127.0.0.1:9102";';
  }
  if (kind === 'proxy') n.address = 'http://127.0.0.1:7890';
  if (kind === 'forward') n.address = '127.0.0.1:8080';
  return n;
}
function addNode(kind, at, insert) {
  $('library').classList.remove('open');
  const automatic = !at;
  if (entries.includes(kind)) cancelWire();
  if (!at) {
    const r = canvas.getBoundingClientRect();
    at = position(r.left + r.width * 0.5, r.top + r.height * 0.5);
  }
  const n = newNode(kind, insert);
  const p = screenPos(n);
  const pos = flowPos({ x: at.x - p.x - p.w / 2, y: at.y - p.y - p.h / 2 });
  n.x = Math.round(pos.x);
  n.y = Math.round(pos.y);
  if (isEntry(n) && automatic && listeners().length) {
    n.x = Math.min(...listeners().map((v) => v.x));
    n.y = Math.max(...listeners().map((v) => v.y)) + H + 62;
  }
  graph.nodes.push(n);
  transition(() => {
    const size = spacing(n);
    while (graph.nodes.some((v) => v !== n && Math.abs(v.x - n.x) < W && Math.abs(v.y - n.y) < (spacing(v) + size) / 2)) {
      n.y += size + 24;
    }
    if (insert) {
      graph.edges.push({ id: uid(), from: n.id, to: insert.to, match: '' });
      insert.to = n.id;
      layout(graph);
      fit();
    } else if (automatic && !wire) {
      const p = screenPos(n);
      if (p.x * scale + panX < 0 || (p.x + p.w) * scale + panX > canvas.clientWidth ||
          p.y * scale + panY < 0 || (p.y + p.h) * scale + panY > canvas.clientHeight) fit();
    }
    changed();
    draw();
    if (wire) finishWire(n);
    else showNode(n);
    $('nodes').lastElementChild.classList.add('arriving');
  });
}
for (const [name, kinds] of [
  ['入口', entries],
  ['判断', checks],
  ['动作', actions],
]) {
  $('library').append(el('h2', '', name));
  for (const kind of kinds) {
    const b = button(labels[kind], () => addNode(kind), group(kind));
    b.prepend(symbol(kind));
    b.title = entries.includes(kind) ? '拖动或点击新增监听' : '拖动或点击添加节点';
    b.onpointerdown = (e) => {
      if (e.button !== 0 || !e.isPrimary) return;
      b.setPointerCapture(e.pointerId);
      drag = { kind, x: e.clientX, y: e.clientY, pointer: e.pointerId };
    };
    $('library').append(b);
  }
}
$('shelf').onclick = () => $('library').classList.toggle('open');
const fields = $('fields');
function closePanel() {
  selected = null;
  $('panel').hidden = true;
  fields.replaceChildren();
  if (graph) {
    paintStatus();
    drawLines();
  }
}
$('close').onclick = closePanel;
function panel(obj, name) {
  if (wire) cancelWire();
  selected = obj;
  $('heading').textContent = name;
  fields.replaceChildren();
  $('panel').hidden = false;
  $('panel').scrollTop = 0;
  $('library').classList.remove('open');
  paintStatus();
  drawLines();
}
function field(name, value, change, options = {}) {
  const l = el('label', '', name);
  const e = el(options.select ? 'select' : options.rows ? 'textarea' : 'input');
  if (options.select) for (const [k, v] of options.select) e.add(new Option(v, k));
  else if (options.rows) {
    e.rows = options.rows;
    e.spellcheck = false;
  } else e.type = options.type || 'text';
  e.id = 'field-' + fields.childElementCount;
  l.htmlFor = e.id;
  if (options.hint) e.placeholder = options.hint;
  e.value = value ?? '';
  e.oninput = () => {
    change(e.type === 'number' ? Number(e.value) : e.value);
    if (!options.test) {
      changed();
      draw();
    }
  };
  fields.append(l, e);
  return e;
}
function note(text, error = false) {
  fields.append(el('p', error ? 'bad' : '', text));
}
function removeSelected() {
  const obj = selected;
  if (!obj) return;
  if (obj.kind) {
    const remove = new Set([obj.id]);
    if (isEntry(obj)) {
      const related = connected([obj.id]);
      const keep = connected(graph.nodes.filter((n) => !related.has(n.id)).map((n) => n.id));
      for (const id of related) if (!keep.has(id)) remove.add(id);
      if (!confirm('删除“' + listenerName(obj) + '”及其独占的 ' + (remove.size - 1) +
          ' 个下游节点？共享节点保留，保存后生效。')) return;
    }
    graph.nodes = graph.nodes.filter((n) => !remove.has(n.id));
    graph.edges = graph.edges.filter((e) => !remove.has(e.from) && !remove.has(e.to));
  } else graph.edges = graph.edges.filter((e) => e !== obj);
  changed();
  closePanel();
  draw();
}
function showNode(n) {
  panel(n, isEntry(n) ? '监听配置' : title(n));
  const error = nodeError(n.id);
  if (error) note(error, true);
  if (isEntry(n)) {
    field('监听名称', n.name, (v) => (n.name = v), { hint: labels[n.kind] });
    field('入口协议', n.kind, (k) => {
      n.kind = k;
      if (k !== 'tcp' && !n.address) n.address = '127.0.0.1';
      showNode(n);
    }, { select: entries.map((k) => [k, labels[k]]) });
    field('监听地址', n.address, (v) => (n.address = v.trim()), { hint: '留空监听所有网卡' });
    field('监听端口', n.port, (v) => (n.port = v), { type: 'number' });
    field('判断超时（秒）', n.timeout || 5, (v) => (n.timeout = v), { type: 'number' });
    note('默认 5 秒，仅用于协议握手与选路。固定 TCP 转发不计时。');
    if (n.kind !== 'tcp') note('代理入口无需认证，请按使用范围设置监听地址。');
  } else {
    field('节点名称', n.name, (v) => (n.name = v), { hint: labels[n.kind] });
    const roots = sources(n.id);
    if (roots.length > 1) {
      const list = el('div');
      list.id = 'sources';
      fields.append(el('h3', '', '共享监听 · ' + roots.length), list);
      for (const root of roots) {
        const row = el('div');
        row.dataset.id = root.id;
        row.title = listenerName(root);
        row.append(el('span', '', listenerName(root)), el('small', '', counts(statuses[root.id]?.nodes?.[n.id], n.kind === 'reject')));
        list.append(row);
      }
    }
  }
  if (n.kind === 'forward' || n.kind === 'proxy') {
    field(n.kind === 'forward' ? '目标地址' : '代理地址', n.address, (v) => (n.address = v.trim()));
    if (n.kind === 'proxy') note('支持 http://主机:端口 和 socks5://主机:端口。');
  }
  if (n.kind === 'reject') {
    field('延迟时间（秒）', n.delay ?? 0, (v) => (n.delay = v), { type: 'number' }).min = 0;
    note('填 0 立即断开。等待期间不连接目标，客户端提前断开时结束等待。');
  }
  if (n.kind === 'data') {
    field('起始偏移（字节）', n.offset || 0, (v) => (n.offset = v), { type: 'number' });
    note('从 0 开始，按连线中的文本或十六进制前缀依次判断。');
  }
  if (n.kind === 'region') {
    const set = field('国内 IP 网段及域名', n.regions, (v) => (n.regions = v), {
      rows: 6,
      hint: '每行一条 CIDR 或域名',
    });
    note('导入本地文本，空白分隔。先匹配域名，再解析 IP 匹配网段。');
    const file = el('input');
    file.type = 'file';
    file.accept = '.txt,.list';
    file.setAttribute('aria-label', '导入地区集');
    file.onchange = async () => {
      if (file.files[0]) {
        set.value = await file.files[0].text();
        set.oninput();
      }
    };
    fields.append(file);
  }
  if (n.kind === 'script' || n.kind === 'dynamic') {
    field('JavaScript', n.code, (v) => (n.code = v), { rows: 9 });
    note(n.kind === 'dynamic'
      ? '用 return 返回「IP:端口」或「域名:端口」字符串。点「模拟分流」可预览转发地址。'
      : '用 return 返回分支名，未匹配走默认。');
    note('可用 sourceIP、listenPort。代理入口还提供 target 和 host。' +
      'TCP 入口可用 peek(n) 读取前 n 字节文本，hex(n) 返回大写十六进制。');
  }
  if (!actions.includes(n.kind)) {
    fields.append(el('h3', '', '出口连线'));
    if (hints[n.kind]) note(hints[n.kind] + '。按顺序匹配，默认出口最后执行。');
    for (const e of isRule(n) ? outlets(n) : from(n.id)) {
      if (!e) {
        fields.append(button('默认 → 连接下游节点', () => startWire(n), 'branch'));
        continue;
      }
      const b = button('', () => showEdge(e), 'branch');
      b.append(
        el('span', '', (e.disabled ? '停用 · ' : '') + outletLabel(e)),
        icon('forward'),
        el('span', '', e.to ? title(node(e.to)) : '未连接'),
      );
      fields.append(b);
    }
    if (isEntry(n)) fields.append(button('连接下游节点', () => startWire(n, from(n.id)[0]), 'full'));
    else fields.append(button('添加条件', () => addCondition(n), 'full'));
  }
  fields.append(button(isEntry(n) ? '删除监听' : '删除节点', removeSelected, 'danger full'));
}
function showEdge(e) {
  const a = node(e.from);
  const condition = isRule(a) && e.match !== '';
  panel(e, condition ? '编辑条件' : '编辑连线');
  note('来自 ' + title(a) + (isRule(a) && !condition ? ' · 默认出口' : ''));
  if (condition) {
    const toggle = button(
      e.disabled ? '启用分支' : '停用分支',
      () => {
        e.disabled = !e.disabled;
        changed();
        draw();
        showEdge(e);
      },
      'full',
    );
    toggle.hidden = !e.match;
    const match = field(
      a.kind === 'script' ? 'JS 返回值' : '匹配条件',
      e.match,
      (v) => {
        e.match = v || null;
        toggle.hidden = !v;
        if (!v) e.disabled = false;
        toggle.textContent = e.disabled ? '启用分支' : '停用分支';
      },
      { hint: hints[a.kind] },
    );
    if (e.match === null) match.focus();
    note(hints[a.kind] + '。条件按顺序匹配，未命中走默认出口。');
    fields.append(toggle);
    const siblings = from(e.from).filter((other) => other.match !== '');
    if (siblings.length > 1) {
      const row = el('div', 'row');
      for (const [name, dir] of [
        ['提前', -1],
        ['延后', 1],
      ]) {
        const other = siblings[siblings.indexOf(e) + dir];
        const b = button(name, () => {
          const edges = graph.edges,
            i = edges.indexOf(e),
            j = edges.indexOf(other);
          [edges[i], edges[j]] = [edges[j], edges[i]];
          changed();
          draw();
          showEdge(e);
        });
        b.disabled = !other;
        row.append(b);
      }
      fields.append(row);
    }
  }
  const targets = graph.nodes.filter((n) => n !== a && !isEntry(n))
    .map((n) => [n.id, title(n) + ' · ' + summary(n)]);
  if (!e.to) targets.unshift(['', '选择目标节点…']);
  field('去向', e.to, (v) => {
    e.to = v;
    showEdge(e);
  }, { select: targets });
  fields.append(button(e.to ? '重新连线' : '连接下游节点', () => startWire(a, e), 'full'));
  if (e.to) {
    const roots = sources(a.id);
    const options = checks.filter((k) => roots.every((n) => (n.kind === 'tcp' ? k !== 'dest' : k !== 'data')));
    field('插入判断节点', '', (kind) => addNode(kind, null, e), {
      select: [['', '选择判断类型…'], ...options.map((k) => [k, labels[k]])],
      test: true,
    });
  }
  fields.append(button('返回上游节点', () => showNode(a), 'full'));
  fields.append(button(condition ? '删除条件' : '删除连线', removeSelected, 'danger full'));
}
function showTest(root) {
  cancelWire();
  clearTrace();
  panel(null, '模拟分流');
  field('监听入口', root.id, (id) => showTest(node(id)), {
    test: true,
    select: listeners().map((n) => [n.id, listenerName(n)]),
  });
  note('模拟所选入口的草稿，不连接目标，不计入运行统计。IP 判断可能查询 DNS。');
  const test = { test: true },
    noop = () => {};
  const source = field('来源 IP', '192.168.1.10', noop, test);
  let target, data, encoding;
  if (root.kind === 'tcp') {
    encoding = field('数据格式', 'hex', noop, {
      ...test,
      select: [
        ['hex', '十六进制'],
        ['text', '文本'],
      ],
    });
    data = field('客户端数据', 'AA 55 01 02', noop, { ...test, rows: 4 });
  } else target = field('原始目标', 'example.cn:443', noop, test);
  const run = button(
    '开始模拟',
    async () => {
      run.disabled = true;
      try {
        checkOutlets([root]);
        const result = await api('/test', 'POST', {
          flow: graph,
          entry: root.id,
          source: source.value,
          target: target?.value,
          data: data?.value,
          hex: encoding?.value === 'hex',
        });
        if (!run.isConnected) return;
        preview = result;
        const action = result.action === 'reject' ? rejectText(result.delay) : labels[result.action];
        const msg = result.error || [action, result.address].filter(Boolean).join(' · ');
        $('result').textContent = msg + '  ×';
        $('result').className = result.error ? 'bad' : '';
        $('result').hidden = false;
        if (window.innerWidth <= 1080) closePanel();
        draw();
        fit();
      } catch (e) {
        clearTrace();
        draw();
        if (run.isConnected) reportError(e);
      } finally {
        run.disabled = false;
      }
    },
    'primary full',
  );
  fields.append(run);
}
$('test').onclick = () => showTest(selected && isEntry(selected) ? selected : listeners()[0]);
$('result').onclick = () => {
  clearTrace();
  draw();
};
let polling = 0;
async function poll() {
  if (pending || document.hidden) return;
  const request = ++polling;
  try {
    const next = await api('/status/all');
    if (request !== polling || pending) return;
    statuses = next;
    const nodes = Object.create(null), edges = Object.create(null);
    for (const n of listeners()) {
      const info = next[n.id];
      if (!info) continue;
      n.enable = info.enable;
      for (const [id, m] of Object.entries(info.nodes || {})) {
        const total = nodes[id] ??= { active: 0, hits: 0 };
        total.active += m.active;
        total.hits += m.hits;
        if (m.error) total.error = m.error;
      }
      for (const [id, hits] of Object.entries(info.edges || {})) edges[id] = (edges[id] || 0) + hits;
    }
    const flash = Object.keys(edges).filter((id) => edges[id] > (stats.edges?.[id] || 0));
    stats = { nodes, edges };
    updateHeader();
    paintStatus();
    if (!drag && !wire && !finishMotion) drawLines(flash);
  } catch (e) {
    if (request !== polling || pending) return;
    $('state').className = 'bad';
    $('state').textContent = '状态获取失败';
    $('state').title = e.message;
  }
}
window.addEventListener('resize', () => {
  if (graph) {
    endDrag();
    fit();
    draw();
  }
});
load()
  .then(() => setInterval(poll, 1500))
  .catch((e) => notify('读取画布失败：' + e.message, true));
