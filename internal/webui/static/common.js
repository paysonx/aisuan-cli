// 公共前端工具：纯原生 JS，无框架、无 CDN。
function esc(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}
function qs(name) {
  return new URLSearchParams(window.location.search).get(name) || '';
}
function fmtTime(s) {
  if (!s) return '—';
  var d = new Date(s);
  if (isNaN(d.getTime())) return String(s);
  return d.toLocaleString('zh-CN', { hour12: false });
}
function fmtSize(n) {
  n = Number(n) || 0;
  if (n < 1024) return n + ' B';
  if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
  if (n < 1024 * 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + ' MB';
  return (n / 1024 / 1024 / 1024).toFixed(2) + ' GB';
}
async function api(path, opts) {
  var resp = await fetch(path, opts);
  var ct = resp.headers.get('content-type') || '';
  var body = ct.indexOf('json') >= 0 ? await resp.json() : await resp.text();
  if (!resp.ok) {
    var msg = body && body.error ? body.error : ('请求失败（HTTP ' + resp.status + '）');
    throw new Error(msg);
  }
  return body;
}
function setMsg(el, text, kind) {
  if (!el) return;
  el.textContent = text || '';
  el.className = 'msg' + (kind ? ' ' + kind : '');
}
function debounce(fn, wait) {
  var timer = null;
  return function () {
    var args = arguments, self = this;
    clearTimeout(timer);
    timer = setTimeout(function () { fn.apply(self, args); }, wait);
  };
}
function joinRel(base, name) {
  if (!base || base === '.') return name;
  return base.replace(/\/+$/, '') + '/' + name;
}
function parentRel(p) {
  if (!p || p === '.' || p === '/') return '.';
  var parts = p.replace(/\/+$/, '').split('/').filter(Boolean);
  parts.pop();
  return parts.length ? parts.join('/') : '.';
}
