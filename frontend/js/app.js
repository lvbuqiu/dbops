/* ============================================================
   dbops — 前端交互逻辑 (Vanilla JS SPA)
   ============================================================ */

// ============ 全局状态 ============
const state = {
  token: localStorage.getItem('dbops_token') || '',
  username: localStorage.getItem('dbops_username') || '',
  currentPage: 'datasource',
  auditPage: 1,
  auditSize: 15,
  datasources: [],
};

// ============ API 封装 ============
const API = {
  base: '/api/v1',

  headers() {
    const h = { 'Content-Type': 'application/json' };
    if (state.token) h['Authorization'] = 'Bearer ' + state.token;
    return h;
  },

  async get(path) {
    const res = await fetch(API.base + path, { headers: API.headers() });
    return res.json();
  },

  async post(path, body) {
    const res = await fetch(API.base + path, {
      method: 'POST',
      headers: API.headers(),
      body: JSON.stringify(body),
    });
    return res.json();
  },

  async del(path) {
    const res = await fetch(API.base + path, {
      method: 'DELETE',
      headers: API.headers(),
    });
    return res.json();
  },
};

// ============ 工具函数 ============
const $ = (sel) => document.querySelector(sel);
const $$ = (sel) => document.querySelectorAll(sel);

function show(el) { el.style.display = ''; }
function hide(el) { el.style.display = 'none'; }

function escHtml(s) {
  if (s === null || s === undefined) return '-';
  return String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

function formatTime(ts) {
  if (!ts) return '-';
  try {
    const d = new Date(ts);
    if (isNaN(d.getTime())) return ts;
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  } catch { return ts; }
}

// ============ 导航 ============
function initNav() {
  $$('.sidebar-nav a').forEach(a => {
    a.addEventListener('click', (e) => {
      e.preventDefault();
      const page = a.dataset.page;
      switchPage(page);
    });
  });

  $('#btnLogout').addEventListener('click', logout);
}

function switchPage(name) {
  state.currentPage = name;
  $$('.sidebar-nav a').forEach(a => {
    a.classList.toggle('active', a.dataset.page === name);
  });
  $$('.page').forEach(p => {
    p.classList.toggle('active', p.id === 'page-' + name);
  });

  if (name === 'datasource') loadDatasources();
  if (name === 'sqlrunner') loadDsOptions();
  if (name === 'audit') loadAuditLogs(1);
}

// ============ 登录/注册 ============
function initAuth() {
  $('#loginForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const user = $('#loginUser').value.trim();
    const pass = $('#loginPass').value;
    if (!user || !pass) return;

    try {
      const data = await API.post('/login', { username: user, password: pass });
      if (data.code === 0 && data.data && data.data.token) {
        state.token = data.data.token;
        state.username = user;
        localStorage.setItem('dbops_token', data.data.token);
        localStorage.setItem('dbops_username', user);
        showApp();
      } else {
        showLoginMsg(data.message || '登录失败', 'error');
      }
    } catch (err) {
      showLoginMsg('网络错误: ' + err.message, 'error');
    }
  });

  $('#regForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const user = $('#regUser').value.trim();
    const pass = $('#regPass').value;
    const pass2 = $('#regPass2').value;
    if (pass !== pass2) { showLoginMsg('两次密码输入不一致', 'error'); return; }
    if (pass.length < 6) { showLoginMsg('密码至少 6 位', 'error'); return; }

    try {
      const data = await API.post('/register', { username: user, password: pass });
      if (data.code === 0) {
        showLoginMsg('注册成功，请登录', 'success');
        showLogin();
      } else {
        showLoginMsg(data.message || '注册失败', 'error');
      }
    } catch (err) {
      showLoginMsg('网络错误: ' + err.message, 'error');
    }
  });

  let isLoginMode = true;
  $('#switchLink').addEventListener('click', () => {
    isLoginMode = !isLoginMode;
    isLoginMode ? showLogin() : showRegister();
  });
}

function showLogin() {
  hide($('#regForm'));
  show($('#loginForm'));
  $('#switchLabel').textContent = '没有账号？';
  $('#switchLink').textContent = '去注册';
  $('#loginSubtitle').textContent = '数据库运维管理平台';
  $('#loginMsg').classList.remove('show');
  $('#loginUser').focus();
}

function showRegister() {
  hide($('#loginForm'));
  show($('#regForm'));
  $('#switchLabel').textContent = '已有账号？';
  $('#switchLink').textContent = '去登录';
  $('#loginSubtitle').textContent = '创建新账号';
  $('#loginMsg').classList.remove('show');
  $('#regUser').focus();
}

function showLoginMsg(msg, type) {
  const el = $('#loginMsg');
  el.textContent = msg;
  el.className = 'status-msg ' + type + ' show';
}

function logout() {
  state.token = '';
  state.username = '';
  localStorage.removeItem('dbops_token');
  localStorage.removeItem('dbops_username');
  hide($('#appPage'));
  show($('#loginPage'));
  $('#loginUser').value = '';
  $('#loginPass').value = '';
  showLogin();
}

function showApp() {
  hide($('#loginPage'));
  show($('#appPage'));
  $('#sidebarUser').textContent = state.username;
  initNav();
  initDatasource();
  initSQLRunner();
  initAudit();
  switchPage('datasource');
}

// ============ 数据源管理 ============
function initDatasource() {
  $('#btnAddDS').addEventListener('click', openDsModal);
  $('#btnRefreshDS').addEventListener('click', loadDatasources);

  $('#btnDsCancel').addEventListener('click', closeDsModal);
  $('#dsModal').addEventListener('click', (e) => {
    if (e.target === $('#dsModal')) closeDsModal();
  });

  $('#dsForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    await saveDatasource();
  });

  $('#btnTestConn').addEventListener('click', testConnection);
}

async function loadDatasources() {
  const tbody = $('#dsTableBody');
  tbody.innerHTML = '<tr><td colspan="8" class="loading">加载中…</td></tr>';

  try {
    const data = await API.get('/datasource');
    if (data.code === 0 && data.data) {
      // data.data 直接是数组
      const list = Array.isArray(data.data) ? data.data : [];
      state.datasources = list;
      renderDsTable(list);
    } else {
      tbody.innerHTML = '<tr><td colspan="8"><div class="empty"><div class="empty-icon">📊</div>暂无数据源</div></td></tr>';
    }
  } catch (err) {
    tbody.innerHTML = '<tr><td colspan="8"><div class="empty"><div class="empty-icon">❌</div>加载失败: ' + escHtml(err.message) + '</div></td></tr>';
  }
}

function renderDsTable(list) {
  const tbody = $('#dsTableBody');
  if (!list || list.length === 0) {
    tbody.innerHTML = '<tr><td colspan="8"><div class="empty"><div class="empty-icon">📊</div>暂无数据源，点击"添加数据源"开始</div></td></tr>';
    return;
  }

  tbody.innerHTML = list.map(ds => `
    <tr>
      <td>${ds.id}</td>
      <td><strong>${escHtml(ds.name)}</strong></td>
      <td><span class="badge badge-info">${escHtml(ds.type)}</span></td>
      <td>${escHtml(ds.host)}</td>
      <td>${ds.port}</td>
      <td>${escHtml(ds.database || '-')}</td>
      <td>${escHtml(ds.created_by || '-')}</td>
      <td class="actions">
        <button class="btn btn-outline btn-sm" onclick="testConnById(${ds.id})">测试</button>
      </td>
    </tr>
  `).join('');
}

function openDsModal() {
  $('#dsModalTitle').textContent = '添加数据源';
  $('#dsEditId').value = '';
  $('#dsName').value = '';
  $('#dsType').value = 'mysql';
  $('#dsHost').value = '127.0.0.1';
  $('#dsPort').value = '3306';
  $('#dsDatabase').value = '';
  $('#dsUsername').value = 'root';
  $('#dsPassword').value = '';
  hide($('#dsModalMsg'));
  hide($('#testConnResult'));
  $('#dsModal').classList.add('show');
  $('#dsName').focus();
}

function closeDsModal() {
  $('#dsModal').classList.remove('show');
}

async function testConnectionInternal(name, type, host, port, database, username, password) {
  const tmpDs = { name, type, host, port, database, username, password };
  try {
    const createRes = await API.post('/datasource', tmpDs);
    if (createRes.code !== 0) {
      return { ok: false, msg: '创建临时数据源失败: ' + createRes.message };
    }
    const tmpId = createRes.data ? createRes.data.id : null;
    if (!tmpId) return { ok: false, msg: '未获取到临时数据源 ID' };

    // 如果用 DELETE 接口删除，先不用删也行，或者只测试
    // 实际上后端没有提供连通测试独立接口...等等，有 TestDatasource 接口
    // 让我检查 —— 我们有 POST /api/v1/datasource/:id/test
    // 好的，先创建再测试
    return { ok: false, msg: '请先保存数据源再测试连接' };
  } catch (err) {
    return { ok: false, msg: err.message };
  }
}

async function testConnection() {
  const el = $('#testConnResult');
  el.className = 'test-result show';
  el.textContent = '测试中…';
  el.style.color = 'var(--text-dim)';

  // 先保存临时数据源，再测试
  const dsData = {
    name: $('#dsName').value.trim() || '临时测试',
    type: $('#dsType').value,
    host: $('#dsHost').value.trim(),
    port: parseInt($('#dsPort').value) || 3306,
    database: $('#dsDatabase').value.trim(),
    username: $('#dsUsername').value.trim(),
    password: $('#dsPassword').value,
  };

  try {
    // 创建一个临时数据源来测试
    const createRes = await API.post('/datasource', dsData);
    if (createRes.code !== 0) {
      el.textContent = '创建失败: ' + createRes.message;
      el.className = 'test-result show fail';
      return;
    }
    const id = createRes.data.id;

    // 测试连接
    const testRes = await API.post('/datasource/' + id + '/test');
    if (testRes.code === 0) {
      el.textContent = '✅ 连接成功';
      el.className = 'test-result show ok';
    } else {
      el.textContent = '❌ ' + (testRes.message || '连接失败');
      el.className = 'test-result show fail';
    }
  } catch (err) {
    el.textContent = '❌ 网络错误: ' + err.message;
    el.className = 'test-result show fail';
  }
}

async function testConnById(id) {
  try {
    const res = await API.post('/datasource/' + id + '/test');
    if (res.code === 0) {
      alert('✅ 连接成功');
    } else {
      alert('❌ 连接失败: ' + res.message);
    }
  } catch (err) {
    alert('❌ 网络错误: ' + err.message);
  }
}

async function saveDatasource() {
  const dsData = {
    name: $('#dsName').value.trim(),
    type: $('#dsType').value,
    host: $('#dsHost').value.trim(),
    port: parseInt($('#dsPort').value) || 3306,
    database: $('#dsDatabase').value.trim(),
    username: $('#dsUsername').value.trim(),
    password: $('#dsPassword').value,
  };

  if (!dsData.name || !dsData.host || !dsData.username || !dsData.password) {
    showDsModalMsg('请填写所有必填字段', 'error');
    return;
  }

  try {
    const res = await API.post('/datasource', dsData);
    if (res.code === 0) {
      closeDsModal();
      loadDatasources();
    } else {
      showDsModalMsg(res.message || '保存失败', 'error');
    }
  } catch (err) {
    showDsModalMsg('网络错误: ' + err.message, 'error');
  }
}

function showDsModalMsg(msg, type) {
  const el = $('#dsModalMsg');
  el.textContent = msg;
  el.className = 'status-msg ' + type + ' show';
}

// ============ SQL 执行 ============
function initSQLRunner() {
  $('#btnRunSQL').addEventListener('click', runSQL);
  // 快捷键 Ctrl+Enter 执行
  $('#sqlEditor').addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault();
      runSQL();
    }
  });
}

async function loadDsOptions() {
  try {
    const data = await API.get('/datasource');
    if (data.code === 0 && data.data) {
      const list = Array.isArray(data.data) ? data.data : [];
      state.datasources = list;
      const sel = $('#sqlDsSelect');
      sel.innerHTML = '<option value="">— 请选择数据源 —</option>' +
        list.map(ds =>
          `<option value="${ds.id}">${escHtml(ds.name)} (${escHtml(ds.type)} — ${escHtml(ds.host)}:${ds.port})</option>`
        ).join('');
    }
  } catch (err) {
    // ignore
  }
}

async function runSQL() {
  const dsId = $('#sqlDsSelect').value;
  const sql = $('#sqlEditor').value.trim();

  if (!dsId) { showSQLMsg('请先选择数据源', 'error'); return; }
  if (!sql) { showSQLMsg('请输入 SQL 语句', 'error'); return; }

  hide($('#sqlResultWrap'));
  showSQLMsg('', '');
  $('#btnRunSQL').disabled = true;
  $('#btnRunSQL').textContent = '执行中…';

  try {
    const res = await API.post('/datasource/' + dsId + '/execute', { sql: sql });
    if (res.code === 0 && res.data) {
      renderSQLResult(res.data);
      showSQLMsg('执行成功', 'success');
    } else {
      showSQLMsg(res.message || '执行失败', 'error');
    }
  } catch (err) {
    showSQLMsg('网络错误: ' + err.message, 'error');
  } finally {
    $('#btnRunSQL').disabled = false;
    $('#btnRunSQL').textContent = '▶ 执行';
  }
}

function renderSQLResult(data) {
  const wrap = $('#sqlResultWrap');
  if (!data.columns || data.columns.length === 0) {
    show(wrap);
    $('#sqlResultInfo').textContent = '查询返回空结果';
    $('#sqlResultHead').innerHTML = '';
    $('#sqlResultBody').innerHTML = '<tr><td style="text-align:center;padding:24px;color:var(--text-dim);">无返回数据</td></tr>';
    return;
  }

  $('#sqlResultInfo').textContent = '返回 ' + (data.rows ? data.rows.length : 0) + ' 行，' + data.columns.length + ' 列';

  $('#sqlResultHead').innerHTML = '<tr>' +
    data.columns.map(c => `<th>${escHtml(c)}</th>`).join('') +
    '</tr>';

  const rows = data.rows || [];
  if (rows.length === 0) {
    $('#sqlResultBody').innerHTML = '<tr><td colspan="' + data.columns.length + '" style="text-align:center;padding:24px;color:var(--text-dim);">查询成功，但无数据返回</td></tr>';
  } else {
    $('#sqlResultBody').innerHTML = rows.map(row =>
      '<tr>' + (Array.isArray(row) ? row : []).map(cell =>
        `<td>${escHtml(cell)}</td>`
      ).join('') + '</tr>'
    ).join('');
  }

  show(wrap);
}

function showSQLMsg(msg, type) {
  const el = $('#sqlMsg');
  if (!msg) { el.classList.remove('show'); return; }
  el.textContent = msg;
  el.className = 'status-msg ' + type + ' show';
}

// ============ 审计日志 ============
function initAudit() {
  $('#btnRefreshAudit').addEventListener('click', () => loadAuditLogs(state.auditPage));
}

async function loadAuditLogs(page) {
  state.auditPage = page;
  const tbody = $('#auditTableBody');
  tbody.innerHTML = '<tr><td colspan="7" class="loading">加载中…</td></tr>';

  try {
    const data = await API.get('/audit?page=' + page + '&size=' + state.auditSize);
    if (data.code === 0 && data.data) {
      renderAuditTable(data.data.list || []);
      renderAuditPagination(data.data.total || 0, page);
    } else {
      tbody.innerHTML = '<tr><td colspan="7"><div class="empty">加载失败: ' + escHtml(data.message || '') + '</div></td></tr>';
    }
  } catch (err) {
    tbody.innerHTML = '<tr><td colspan="7"><div class="empty">加载失败: ' + escHtml(err.message) + '</div></td></tr>';
  }
}

function renderAuditTable(list) {
  const tbody = $('#auditTableBody');
  if (!list || list.length === 0) {
    tbody.innerHTML = '<tr><td colspan="7"><div class="empty"><div class="empty-icon">📋</div>暂无审计记录</div></td></tr>';
    return;
  }

  tbody.innerHTML = list.map(log => {
    const badgeClass = log.success ? 'badge-success' : 'badge-danger';
    const statusText = log.success ? '成功' : '失败';
    return `
      <tr>
        <td>${log.id}</td>
        <td><strong>${escHtml(log.username)}</strong></td>
        <td>${escHtml(log.operation)}</td>
        <td>${escHtml(log.datasource_name || '-')}</td>
        <td><code style="font-size:11px;background:var(--bg-input);padding:2px 6px;border-radius:4px;">${escHtml(log.detail)}</code></td>
        <td><span class="badge ${badgeClass}">${statusText}</span></td>
        <td style="font-size:12px;color:var(--text-dim);">${formatTime(log.created_at)}</td>
      </tr>`;
  }).join('');
}

function renderAuditPagination(total, page) {
  const pages = Math.ceil(total / state.auditSize);
  const pag = $('#auditPagination');

  if (pages <= 1) {
    pag.innerHTML = '';
    return;
  }

  let html = `<button ${page <= 1 ? 'disabled' : ''} onclick="loadAuditLogs(${page-1})">上一页</button>`;
  html += `<span class="page-info">第 ${page} / ${pages} 页（共 ${total} 条）</span>`;
  html += `<button ${page >= pages ? 'disabled' : ''} onclick="loadAuditLogs(${page+1})">下一页</button>`;

  pag.innerHTML = html;
}

// ============ 启动 ============
function init() {
  if (state.token) {
    // 验证 token 是否有效
    API.get('/user/info').then(data => {
      if (data.code === 0) {
        state.username = data.data && data.data.username ? data.data.username : state.username;
        showApp();
      } else {
        // token 过期，清除并跳转登录
        state.token = '';
        localStorage.removeItem('dbops_token');
        localStorage.removeItem('dbops_username');
        hide($('#appPage'));
        show($('#loginPage'));
        initAuth();
        showLogin();
      }
    }).catch(() => {
      hide($('#appPage'));
      show($('#loginPage'));
      initAuth();
      showLogin();
    });
  } else {
    show($('#loginPage'));
    initAuth();
    showLogin();
  }
}

// 页面加载完成
document.addEventListener('DOMContentLoaded', init);

// 暴露分页函数到全局
window.loadAuditLogs = loadAuditLogs;
window.testConnById = testConnById;
