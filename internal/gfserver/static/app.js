/* AISUAN 交付管理前端（GoFrame 演示） */
(function () {
  'use strict';

  const TITLES = {
    overview: '首页',
    nodes: '服务器管理',
    exec: '任务管理',
    reports: '报告中心',
    logs: '采集日志',
    config: '系统设置',
  };

  // ---------- 工具 ----------

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function fmtTime(s) {
    if (!s) return '—';
    const d = new Date(s);
    if (isNaN(d)) return String(s);
    const p = (n) => String(n).padStart(2, '0');
    return p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
  }

  function fmtBytes(n) {
    if (n == null) return '—';
    if (n < 1024) return n + ' B';
    const u = ['KB', 'MB', 'GB', 'TB'];
    let v = n, i = -1;
    do { v /= 1024; i++; } while (v >= 1024 && i < u.length - 1);
    return v.toFixed(1) + ' ' + u[i];
  }

  function trunc(s, n) {
    const t = String(s == null ? '' : s);
    return t.length > n ? t.slice(0, n) + '…' : t;
  }

  async function api(path) {
    const res = await fetch(path);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || 'HTTP ' + res.status);
    return data;
  }

  let toastTimer;
  function toast(msg) {
    const el = document.getElementById('toast');
    el.textContent = msg;
    el.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.remove('show'), 2200);
  }

  function showEmpty(id, msg) {
    document.getElementById(id).innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  }

  function emptyRow(cols, msg) {
    return '<tbody><tr><td colspan="' + cols + '" class="empty">' + esc(msg) + '</td></tr></tbody>';
  }

  function statusBadge(online) {
    return online
      ? '<span class="badge online"><span class="dot"></span>在线</span>'
      : '<span class="badge offline"><span class="dot"></span>离线</span>';
  }

  function exitBadge(code) {
    return code === 0
      ? '<span class="badge ok">成功</span>'
      : '<span class="badge fail">失败 (' + code + ')</span>';
  }

  // ---------- 各区块渲染 ----------

  async function loadOverview() {
    let nodes = [], reports = [], logs = [];
    try {
      const [n, r, l] = await Promise.all([
        api('/api/v1/nodes'), api('/api/v1/reports'), api('/api/v1/logs'),
      ]);
      nodes = n.nodes || [];
      reports = r.reports || [];
      logs = l.logs || [];
    } catch (e) {
      toast('加载总览失败：' + e.message);
    }
    const online = nodes.filter((x) => x.online).length;
    const rate = nodes.length ? Math.round((online / nodes.length) * 100) : 0;
    document.getElementById('stat-grid').innerHTML =
      '<div class="stat-card"><div class="label">被测机器</div><div class="value">' + nodes.length + '</div><div class="hint">已上报节点</div></div>' +
      '<div class="stat-card accent"><div class="label">在线节点</div><div class="value">' + online + '</div><div class="hint">' + rate + '% 在线率</div></div>' +
      '<div class="stat-card"><div class="label">采集报告</div><div class="value">' + reports.length + '</div><div class="hint">归档文件</div></div>' +
      '<div class="stat-card warn"><div class="label">日志事件</div><div class="value">' + logs.length + '</div><div class="hint">内存事件日志</div></div>';

    if (!nodes.length) {
      document.getElementById('overview-nodes').innerHTML = emptyRow(6, '暂无节点，等待心跳上报或使用 --seed 写入演示数据');
      return;
    }
    const rows = nodes.slice(0, 8).map((n) =>
      '<tr><td class="mono">' + esc(n.machine_id) + '</td>' +
      '<td>' + esc(n.hostname || '—') + '</td>' +
      '<td class="mono">' + esc((n.ips || []).join(', ') || '—') + '</td>' +
      '<td>' + esc(n.os || '—') + '</td>' +
      '<td>' + statusBadge(n.online) + '</td>' +
      '<td class="muted">' + fmtTime(n.last_seen) + '</td></tr>'
    ).join('');
    document.getElementById('overview-nodes').innerHTML =
      '<thead><tr><th>机器</th><th>主机名</th><th>IP</th><th>操作系统</th><th>状态</th><th>最近心跳</th></tr></thead><tbody>' + rows + '</tbody>';
  }

  async function loadNodes() {
    try {
      const d = await api('/api/v1/nodes');
      const nodes = d.nodes || [];
      if (!nodes.length) {
        document.getElementById('nodes-table').innerHTML = emptyRow(6, '暂无节点，等待心跳上报');
        return;
      }
      const rows = nodes.map((n) =>
        '<tr><td class="mono">' + esc(n.machine_id) + '</td>' +
        '<td>' + esc(n.hostname || '—') + '</td>' +
        '<td class="mono">' + esc((n.ips || []).join(', ') || '—') + '</td>' +
        '<td>' + esc(n.os || '—') + '</td>' +
        '<td>' + statusBadge(n.online) + '</td>' +
        '<td class="muted">' + fmtTime(n.last_seen) + '</td></tr>'
      ).join('');
      document.getElementById('nodes-table').innerHTML =
        '<thead><tr><th>机器</th><th>主机名</th><th>IP</th><th>操作系统</th><th>状态</th><th>最近心跳</th></tr></thead><tbody>' + rows + '</tbody>';
    } catch (e) {
      showEmpty('nodes-table', '加载失败：' + e.message);
    }
  }

  async function loadExec() {
    try {
      const d = await api('/api/v1/exec');
      const rs = d.results || [];
      if (!rs.length) {
        document.getElementById('exec-table').innerHTML = emptyRow(6, '暂无执行记录');
        return;
      }
      const rows = rs.map((r) => {
        const out = r.stdout || r.stderr || '';
        return '<tr><td class="mono">' + esc(r.machine_id) + '</td>' +
          '<td class="mono" title="' + esc(r.cmd) + '">' + esc(trunc(r.cmd, 46)) + '</td>' +
          '<td>' + exitBadge(r.exit_code) + '</td>' +
          '<td class="mono">' + (r.duration_ms != null ? r.duration_ms + ' ms' : '—') + '</td>' +
          '<td class="muted">' + fmtTime(r.created_at) + '</td>' +
          '<td class="mono muted" title="' + esc(out) + '">' + esc(trunc(out, 40)) + '</td></tr>';
      }).join('');
      document.getElementById('exec-table').innerHTML =
        '<thead><tr><th>机器</th><th>命令</th><th>结果</th><th>耗时</th><th>时间</th><th>输出</th></tr></thead><tbody>' + rows + '</tbody>';
    } catch (e) {
      showEmpty('exec-table', '加载失败：' + e.message);
    }
  }

  async function loadReports() {
    try {
      const d = await api('/api/v1/reports');
      const rs = d.reports || [];
      if (!rs.length) {
        document.getElementById('reports-table').innerHTML = emptyRow(5, '暂无采集报告');
        return;
      }
      const rows = rs.map((rp) =>
        '<tr><td class="mono">' + esc(rp.machine_id) + '</td>' +
        '<td class="mono">' + esc(rp.filename) + '</td>' +
        '<td class="mono">' + fmtBytes(rp.size) + '</td>' +
        '<td class="muted">' + fmtTime(rp.uploaded_at) + '</td>' +
        '<td><a class="link" href="/api/v1/reports/' + rp.id + '/download">下载</a></td></tr>'
      ).join('');
      document.getElementById('reports-table').innerHTML =
        '<thead><tr><th>机器</th><th>文件名</th><th>大小</th><th>上传时间</th><th>操作</th></tr></thead><tbody>' + rows + '</tbody>';
    } catch (e) {
      showEmpty('reports-table', '加载失败：' + e.message);
    }
  }

  async function loadLogs() {
    try {
      const d = await api('/api/v1/logs');
      const logs = d.logs || [];
      if (!logs.length) {
        showEmpty('log-list', '暂无日志');
        return;
      }
      document.getElementById('log-list').innerHTML = logs.slice().reverse().map((lg) =>
        '<div class="log-entry">' +
        '<span class="log-time">' + fmtTime(lg.time) + '</span>' +
        '<span class="log-level ' + esc(lg.level || 'info') + '">' + esc(lg.level || 'info') + '</span>' +
        '<span class="log-source">' + esc(lg.source || '—') + '</span>' +
        '<span class="log-msg">' + esc(lg.message) + '</span>' +
        '</div>'
      ).join('');
    } catch (e) {
      showEmpty('log-list', '加载失败：' + e.message);
    }
  }

  async function loadConfig() {
    try {
      const cfg = await api('/api/v1/config');
      document.getElementById('sidebar-version').textContent = cfg.version || '—';
      const rows = [
        ['监听地址', cfg.listen],
        ['数据目录', cfg.data_dir],
        ['在线判定窗口', cfg.online_window_s != null ? cfg.online_window_s + ' 秒' : '—'],
        ['执行超时', cfg.exec_timeout_s != null ? cfg.exec_timeout_s + ' 秒' : '—'],
        ['服务版本', cfg.version],
      ];
      document.getElementById('config-list').innerHTML = rows.map((kv) =>
        '<div class="config-row"><div class="config-key">' + esc(kv[0]) + '</div><div class="config-val">' + esc(kv[1] == null ? '—' : kv[1]) + '</div></div>'
      ).join('');
    } catch (e) {
      showEmpty('config-list', '加载失败：' + e.message);
    }
  }

  async function loadHealth() {
    try {
      await api('/api/v1/health');
      document.getElementById('health-pill').classList.remove('down');
      document.getElementById('health-text').textContent = '服务正常';
    } catch (e) {
      document.getElementById('health-pill').classList.add('down');
      document.getElementById('health-text').textContent = '服务异常';
    }
  }

  function loadSection(name) {
    ({ overview: loadOverview, nodes: loadNodes, exec: loadExec, reports: loadReports, logs: loadLogs, config: loadConfig }[name] || loadOverview)();
  }

  // ---------- 事件绑定 ----------

  document.getElementById('nav').addEventListener('click', function (e) {
    const btn = e.target.closest('.nav-item');
    if (!btn) return;
    document.querySelectorAll('.nav-item').forEach((b) => b.classList.remove('active'));
    btn.classList.add('active');
    const sec = btn.dataset.section;
    document.querySelectorAll('.section').forEach((s) => s.classList.remove('active'));
    document.getElementById('section-' + sec).classList.add('active');
    document.getElementById('topbar-title').textContent = TITLES[sec] || sec;
    loadSection(sec);
  });

  document.addEventListener('click', function (e) {
    const b = e.target.closest('[data-refresh]');
    if (b) loadSection(b.dataset.refresh);
  });

  // ---------- 启动 ----------

  loadConfig();
  loadHealth();
  loadOverview();
  setInterval(loadHealth, 15000);
})();
