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
  // SQL 结果分页（多语句分 Tab）
  sqlResults: [],
  sqlActiveTab: 0,
  sqlCurPage: 1,
  sqlPageSize: 50,
  // 表列表分页
  tablesData: [],
  tableCurPage: 1,
  tablePageSize: 15,
  tablesCollapsed: false,
  // 当前查看的表（结构模态框用）
  curTable: '',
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

  async put(path, body) {
    const res = await fetch(API.base + path, {
      method: 'PUT',
      headers: API.headers(),
      body: JSON.stringify(body),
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
  if (name === 'slowlog') { loadSlowDsOptions(); if (slowDsId) loadSlowLogConfig(); }
  if (name === 'backup') { loadBackupDsOptions(); loadBackupConfig(); }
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
  initSlowLog();
  initBackup();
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
  $('#btnToggleSSH').addEventListener('click', toggleSSHSection);
  $('#btnTestSSH').addEventListener('click', testSSHConnection);

  // 切换数据库类型时自动更新默认端口
  $('#dsType').addEventListener('change', () => {
    const type = $('#dsType').value;
    if (type === 'postgres') {
      $('#dsPort').value = '5432';
      $('#dsUsername').placeholder = 'postgres';
    } else {
      $('#dsPort').value = '3306';
      $('#dsUsername').placeholder = 'root';
    }
  });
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
        <button class="btn btn-outline btn-sm" onclick="editDatasource(${ds.id})">编辑</button>
        <button class="btn btn-outline btn-sm" onclick="testConnById(${ds.id})" data-test-id="${ds.id}">测试</button>
        <button class="btn btn-danger btn-sm" onclick="deleteDatasource(${ds.id}, '${escHtml(ds.name)}')">删除</button>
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
  $('#dsPassword').placeholder = '输入密码';
  $('#dsPassword').required = true;
  // 重置 SSH 字段
  $('#dsSSHHost').value = '';
  $('#dsSSHPort').value = '22';
  $('#dsSSHUser').value = '';
  $('#dsSSHPassword').value = '';
  $('#dsSSHKeyPath').value = '';
  $('#sshConfigSection').style.display = 'none';
  $('#btnToggleSSH').innerHTML = '🖥️ SSH 远程备份配置（可选）▸';
  hide($('#testSSHResult'));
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
  const btn = $('#btnTestConn');

  // 防护：元素不存在则静默失败
  if (!el || !btn) return;

  show(el); // 清除内联 display:none，让 CSS class 生效
  el.className = 'test-result show';
  el.textContent = '⏳ 测试中…';
  el.style.color = 'var(--text-dim)';
  btn.disabled = true;
  btn.textContent = '⏳ 测试中…';

  const editId = $('#dsEditId').value;

  // 编辑模式下密码为空 → 使用已保存的密码测试
  if (editId && !$('#dsPassword').value) {
    try {
      const res = await API.post('/datasource/' + editId + '/test');
      show(el);
      if (res.code === 0) {
        el.textContent = '✅ 连接成功（使用已保存密码）';
        el.className = 'test-result show ok';
      } else {
        el.textContent = '❌ ' + (res.message || '连接失败');
        el.className = 'test-result show fail';
      }
    } catch (err) {
      show(el);
      el.textContent = '❌ 网络错误: ' + err.message;
      el.className = 'test-result show fail';
    } finally {
      btn.disabled = false;
      btn.textContent = '🔗 测试连接';
    }
    return;
  }

  // 创建模式 或 编辑模式改了密码：用表单字段测试
  const dsData = {
    type: $('#dsType').value,
    host: $('#dsHost').value.trim(),
    port: parseInt($('#dsPort').value) || 3306,
    database: $('#dsDatabase').value.trim(),
    username: $('#dsUsername').value.trim(),
    password: $('#dsPassword').value,
  };

  if (!dsData.host || !dsData.username) {
    show(el);
    el.textContent = '❌ 请填写主机和用户名';
    el.className = 'test-result show fail';
    btn.disabled = false;
    btn.textContent = '🔗 测试连接';
    return;
  }

  try {
    // 调用无状态测试接口，不创建数据源记录
    const testRes = await API.post('/datasource/test-connection', dsData);
    show(el);
    if (testRes.code === 0) {
      el.textContent = '✅ 连接成功';
      el.className = 'test-result show ok';
    } else {
      el.textContent = '❌ ' + (testRes.message || '连接失败');
      el.className = 'test-result show fail';
    }
  } catch (err) {
    show(el);
    el.textContent = '❌ 网络错误: ' + err.message;
    el.className = 'test-result show fail';
  } finally {
    btn.disabled = false;
    btn.textContent = '🔗 测试连接';
  }
}

async function testConnById(id) {
  const btn = document.querySelector(`[data-test-id="${id}"]`);
  if (btn) {
    btn.disabled = true;
    btn.textContent = '⏳…';
  }

  try {
    const res = await API.post('/datasource/' + id + '/test');
    if (res.code === 0) {
      showToast('✅ 连接成功');
    } else {
      showToast('❌ 连接失败: ' + res.message);
    }
  } catch (err) {
    showToast('❌ 网络错误: ' + err.message);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = '测试';
    }
  }
}

async function deleteDatasource(id, name) {
  if (!confirm('确定要删除数据源「' + name + '」吗？此操作不可撤销。')) return;

  try {
    const res = await API.del('/datasource/' + id);
    if (res.code === 0) {
      loadDatasources();
    } else {
      alert('❌ 删除失败: ' + res.message);
    }
  } catch (err) {
    alert('❌ 网络错误: ' + err.message);
  }
}

async function saveDatasource() {
  const editId = $('#dsEditId').value;
  const dsData = {
    name: $('#dsName').value.trim(),
    type: $('#dsType').value,
    host: $('#dsHost').value.trim(),
    port: parseInt($('#dsPort').value) || 3306,
    database: $('#dsDatabase').value.trim(),
    username: $('#dsUsername').value.trim(),
    password: $('#dsPassword').value,
    ssh_host: $('#dsSSHHost').value.trim(),
    ssh_port: parseInt($('#dsSSHPort').value) || 22,
    ssh_user: $('#dsSSHUser').value.trim(),
    ssh_password: $('#dsSSHPassword').value,
    ssh_key_path: $('#dsSSHKeyPath').value.trim(),
  };

  if (!dsData.name || !dsData.host || !dsData.username) {
    showDsModalMsg('请填写所有必填字段', 'error');
    return;
  }

  try {
    let res;
    if (editId) {
      // 编辑模式：如果没有输入新密码，后端不强制要求密码（密码为空则跳过更新密码字段）
      res = await API.put('/datasource/' + editId, dsData);
    } else {
      // 创建模式：密码必填
      if (!dsData.password) {
        showDsModalMsg('请填写密码', 'error');
        return;
      }
      res = await API.post('/datasource', dsData);
    }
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

function editDatasource(id) {
  const ds = state.datasources.find(d => d.id === id);
  if (!ds) return;

  $('#dsModalTitle').textContent = '编辑数据源';
  $('#dsEditId').value = ds.id;
  $('#dsName').value = ds.name;
  $('#dsType').value = ds.type;
  $('#dsHost').value = ds.host;
  $('#dsPort').value = ds.port;
  $('#dsDatabase').value = ds.database || ds.database_name || '';
  $('#dsUsername').value = ds.username;
  $('#dsPassword').value = '';  // 密码字段清空，用户选择性输入
  $('#dsPassword').placeholder = '留空则不修改密码';
  $('#dsPassword').required = false;
  // SSH 字段
  $('#dsSSHHost').value = ds.ssh_host || '';
  $('#dsSSHPort').value = ds.ssh_port || 22;
  $('#dsSSHUser').value = ds.ssh_user || '';
  $('#dsSSHPassword').value = '';
  $('#dsSSHPassword').placeholder = '留空则不修改';
  $('#dsSSHKeyPath').value = ds.ssh_key_path || '';
  // 如果已配置过 SSH，自动展开
  if (ds.ssh_host || ds.ssh_user) {
    $('#sshConfigSection').style.display = 'block';
    $('#btnToggleSSH').innerHTML = '🖥️ SSH 远程备份配置（可选）▾';
  } else {
    $('#sshConfigSection').style.display = 'none';
    $('#btnToggleSSH').innerHTML = '🖥️ SSH 远程备份配置（可选）▸';
  }
  hide($('#dsModalMsg'));
  hide($('#testConnResult'));
  hide($('#testSSHResult'));
  $('#dsModal').classList.add('show');
  $('#dsName').focus();
}

function showDsModalMsg(msg, type) {
  const el = $('#dsModalMsg');
  el.textContent = msg;
  el.className = 'status-msg ' + type + ' show';
}

// SSH 配置区域折叠/展开
function toggleSSHSection() {
  const section = $('#sshConfigSection');
  const btn = $('#btnToggleSSH');
  if (section.style.display === 'none') {
    section.style.display = 'block';
    btn.innerHTML = '🖥️ SSH 远程备份配置（可选）▾';
  } else {
    section.style.display = 'none';
    btn.innerHTML = '🖥️ SSH 远程备份配置（可选）▸';
  }
}

// 测试 SSH 连接
async function testSSHConnection() {
  const el = $('#testSSHResult');
  const btn = $('#btnTestSSH');
  if (!el || !btn) return;

  const sshHost = $('#dsSSHHost').value.trim();
  if (!sshHost) {
    show(el);
    el.textContent = '❌ 请先填写 SSH 主机';
    el.className = 'test-result show fail';
    return;
  }

  show(el);
  el.textContent = '⏳ 测试 SSH 连接…';
  el.className = 'test-result show';
  el.style.color = 'var(--text-dim)';
  btn.disabled = true;

  try {
    const res = await API.post('/ssh/test', {
      ssh_host: sshHost,
      ssh_port: parseInt($('#dsSSHPort').value) || 22,
      ssh_user: $('#dsSSHUser').value.trim(),
      ssh_password: $('#dsSSHPassword').value,
      ssh_key_path: $('#dsSSHKeyPath').value.trim(),
    });
    el.style.color = '';
    if (res.code === 0) {
      el.textContent = '✅ ' + (res.message || 'SSH 连接成功');
      el.className = 'test-result show ok';
    } else {
      el.textContent = '❌ ' + (res.message || 'SSH 连接失败');
      el.className = 'test-result show fail';
    }
  } catch (err) {
    el.style.color = '';
    el.textContent = '❌ 网络错误: ' + err.message;
    el.className = 'test-result show fail';
  } finally {
    btn.disabled = false;
  }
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
  // 切换数据源时自动加载数据库列表
  $('#sqlDsSelect').addEventListener('change', () => {
    const dsId = $('#sqlDsSelect').value;
    hide($('#tablesSection'));
    state.tablesData = [];
    if (dsId) {
      loadDatabases(dsId);
    } else {
      $('#sqlDbSelect').innerHTML = '<option value="">— 请先选择数据源 —</option>';
    }
  });
  // 切换数据库时自动加载表列表
  $('#sqlDbSelect').addEventListener('change', () => {
    const dsId = $('#sqlDsSelect').value;
    const db = $('#sqlDbSelect').value;
    if (dsId && db) {
      loadTables(dsId, db);
    } else {
      hide($('#tablesSection'));
      state.tablesData = [];
    }
  });
  // 分页控件
  $('#btnSqlPrev').addEventListener('click', () => {
    if (state.sqlCurPage > 1) { state.sqlCurPage--; renderSQLPage(); }
  });
  $('#btnSqlNext').addEventListener('click', () => {
    const data = state.sqlResults[state.sqlActiveTab];
    const totalPages = Math.ceil((data?.rows?.length || 0) / state.sqlPageSize);
    if (state.sqlCurPage < totalPages) { state.sqlCurPage++; renderSQLPage(); }
  });
  $('#sqlPageSize').addEventListener('change', () => {
    state.sqlPageSize = parseInt($('#sqlPageSize').value);
    state.sqlCurPage = 1;
    renderSQLPage();
  });
  // 下载 CSV 按钮
  $('#btnDownloadCSV').addEventListener('click', downloadSQLCSV);
  // Tab 切换
  $('#sqlResultTabs').addEventListener('click', (e) => {
    const tab = e.target.closest('.result-tab');
    if (!tab) return;
    const idx = parseInt(tab.getAttribute('data-tab'));
    if (!isNaN(idx)) {
      state.sqlActiveTab = idx;
      state.sqlCurPage = 1;
      showActiveResult();
    }
  });
  // 点击单元格复制
  $('#sqlResultBody').addEventListener('click', (e) => {
    const td = e.target.closest('td');
    if (!td) return;
    const text = td.textContent;
    if (!text) return;

    navigator.clipboard.writeText(text).then(() => {
      // 视觉反馈：短暂高亮
      td.classList.add('copied');
      setTimeout(() => td.classList.remove('copied'), 600);
      showToast('已复制：' + (text.length > 30 ? text.slice(0, 30) + '…' : text));
    }).catch(() => {
      showToast('复制失败，请手动选择');
    });
  });
  // 表列表分页
  $('#btnTablePrev').addEventListener('click', () => {
    if (state.tableCurPage > 1) { state.tableCurPage--; renderTableList(); }
  });
  $('#btnTableNext').addEventListener('click', () => {
    const totalPages = Math.max(1, Math.ceil(state.tablesData.length / state.tablePageSize));
    if (state.tableCurPage < totalPages) { state.tableCurPage++; renderTableList(); }
  });
  // 表列表按钮：📋 查询数据 / 🔍 查看结构
  $('#tablesList').addEventListener('click', (e) => {
    const btnData = e.target.closest('.btn-table-data');
    const btnStruct = e.target.closest('.btn-table-structure');
    if (btnData) {
      const tableName = btnData.getAttribute('data-table');
      if (tableName) openTable(tableName);
    } else if (btnStruct) {
      const tableName = btnStruct.getAttribute('data-table');
      if (tableName) showTableStructure(tableName);
    }
  });
  // 表列表折叠/展开
  $('#btnCollapseTables').addEventListener('click', toggleTableSection);
  $('#tablesHeader').addEventListener('click', (e) => {
    if (e.target === $('#btnCollapseTables')) return;
    toggleTableSection();
  });
  // 表结构模态框：关闭
  $('#btnCloseStructure').addEventListener('click', () => {
    $('#tableStructureModal').classList.remove('show');
  });
  $('#tableStructureModal').addEventListener('click', (e) => {
    if (e.target === $('#tableStructureModal')) $('#tableStructureModal').classList.remove('show');
  });
  // 表结构模态框：Tab 切换
  document.querySelectorAll('.structure-tab').forEach(btn => {
    btn.addEventListener('click', () => {
      document.querySelectorAll('.structure-tab').forEach(b => b.classList.remove('active'));
      btn.classList.add('active');
      const tab = btn.getAttribute('data-tab');
      hide($('#panelStructure'));
      hide($('#panelCreateSQL'));
      if (tab === 'structure') show($('#panelStructure'));
      if (tab === 'create-sql') {
        show($('#panelCreateSQL'));
        // 懒加载建表语句
        const dsId = $('#sqlDsSelect').value;
        const db = $('#sqlDbSelect').value;
        if (state.curTable) loadCreateSQL(dsId, db, state.curTable);
      }
    });
  });
  // 表结构模态框：查询数据按钮
  $('#btnQueryTable').addEventListener('click', () => {
    const tableName = state.curTable;
    if (!tableName) return;
    $('#tableStructureModal').classList.remove('show');
    // 恢复原来的行为：自动填入 SELECT * 并执行
    const db = $('#sqlDbSelect').value;
    const dbPrefix = db ? db + '.' : '';
    $('#sqlEditor').value = 'SELECT * FROM ' + dbPrefix + '`' + tableName + '` LIMIT 100;';
    runSQL();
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

async function loadDatabases(dsId) {
  const sel = $('#sqlDbSelect');
  sel.innerHTML = '<option value="">加载中…</option>';
  sel.disabled = true;

  try {
    const data = await API.get('/datasource/' + dsId + '/databases');
    if (data.code === 0 && data.data) {
      const list = data.data;
      sel.innerHTML = '<option value="">— 使用默认数据库 —</option>' +
        list.map(db => `<option value="${escHtml(db)}">${escHtml(db)}</option>`).join('');
    } else {
      sel.innerHTML = '<option value="">获取失败: ' + (data.message || '未知错误') + '</option>';
    }
  } catch (err) {
    sel.innerHTML = '<option value="">网络错误: ' + err.message + '</option>';
  } finally {
    sel.disabled = false;
  }
}

function toggleTableSection() {
  state.tablesCollapsed = !state.tablesCollapsed;
  const section = $('#tablesSection');
  const btn = $('#btnCollapseTables');
  if (state.tablesCollapsed) {
    section.classList.add('collapsed');
    btn.textContent = '+';
    btn.title = '展开表列表';
  } else {
    section.classList.remove('collapsed');
    btn.textContent = '−';
    btn.title = '收起表列表';
  }
}

async function loadTables(dsId, database) {
  const section = $('#tablesSection');
  const list = $('#tablesList');
  const title = $('#tablesTitle');
  list.innerHTML = '<div style="font-size:12px;color:var(--text-dim);padding:8px;">加载中…</div>';
  // 加载新表时自动展开
  if (state.tablesCollapsed) toggleTableSection();
  show(section);

  try {
    const data = await API.get('/datasource/' + dsId + '/tables?database=' + encodeURIComponent(database));
    if (data.code === 0 && data.data) {
      state.tablesData = Array.isArray(data.data) ? data.data : [];
      state.tableCurPage = 1;
      title.textContent = '表列表（' + state.tablesData.length + '）';
      if (state.tablesData.length === 0) {
        list.innerHTML = '<div style="font-size:12px;color:var(--text-dim);padding:8px;">该库无表</div>';
        hide($('#tablesPagination'));
      } else {
        renderTableList();
      }
    } else {
      list.innerHTML = '<div style="font-size:12px;color:var(--danger);padding:8px;">加载失败: ' + escHtml(data.message || '未知') + '</div>';
    }
  } catch (err) {
    list.innerHTML = '<div style="font-size:12px;color:var(--danger);padding:8px;">网络错误</div>';
  }
}

function renderTableList() {
  const tables = state.tablesData;
  const pageSize = state.tablePageSize;
  const totalPages = Math.max(1, Math.ceil(tables.length / pageSize));
  if (state.tableCurPage > totalPages) state.tableCurPage = totalPages;
  if (state.tableCurPage < 1) state.tableCurPage = 1;

  const start = (state.tableCurPage - 1) * pageSize;
  const pageItems = tables.slice(start, start + pageSize);

  const list = $('#tablesList');
  list.innerHTML = pageItems.map(t =>
    `<div class="table-item">
       <span class="table-name">${escHtml(t)}</span>
       <span class="table-actions">
         <button class="btn-table-data" data-table="${escHtml(t)}" title="查询表数据">📋</button>
         <button class="btn-table-structure" data-table="${escHtml(t)}" title="查看表结构">🔍</button>
       </span>
     </div>`
  ).join('');

  // 分页信息
  if (tables.length <= pageSize) {
    hide($('#tablesPagination'));
  } else {
    show($('#tablesPagination'));
    $('#tablePageInfo').textContent = `第 ${state.tableCurPage}/${totalPages} 页`;
    $('#btnTablePrev').disabled = state.tableCurPage <= 1;
    $('#btnTableNext').disabled = state.tableCurPage >= totalPages;
  }
}

function openTable(tableName) {
  const db = $('#sqlDbSelect').value;
  if (!tableName) return;

  // 恢复原有行为：自动填入 SELECT * 并执行
  const dbPrefix = db ? db + '.' : '';
  $('#sqlEditor').value = 'SELECT * FROM ' + dbPrefix + '`' + tableName + '` LIMIT 100;';
  runSQL();
}

function showTableStructure(tableName) {
  const dsId = $('#sqlDsSelect').value;
  const db = $('#sqlDbSelect').value;
  if (!dsId || !tableName) return;

  state.curTable = tableName;
  $('#tableStructureTitle').textContent = '表结构 — ' + tableName;
  $('#tableStructureModal').classList.add('show');

  // 重置到"表结构" Tab
  document.querySelectorAll('.structure-tab').forEach(b => b.classList.remove('active'));
  const firstTab = document.querySelector('.structure-tab[data-tab="structure"]');
  if (firstTab) firstTab.classList.add('active');
  show($('#panelStructure'));
  hide($('#panelCreateSQL'));

  // 加载表结构
  loadTableStructure(dsId, db, tableName);
}

async function loadTableStructure(dsId, db, tableName) {
  const tbody = $('#structureBody');
  tbody.innerHTML = '<tr><td colspan="6" class="loading">加载中…</td></tr>';

  try {
    const res = await API.get('/datasource/' + dsId + '/table/' + encodeURIComponent(tableName) + '/structure?database=' + encodeURIComponent(db));
    if (res.code === 0 && res.data) {
      tbody.innerHTML = res.data.map(s => `<tr>
        <td><strong>${escHtml(s.Field)}</strong></td>
        <td><code>${escHtml(s.Type)}</code></td>
        <td>${s.Null === 'YES' ? '✅' : '❌'}</td>
        <td>${s.Key ? '<span class="badge badge-warning">' + escHtml(s.Key) + '</span>' : ''}</td>
        <td>${s.Default !== null ? escHtml(String(s.Default)) : '<span class="text-dim">NULL</span>'}</td>
        <td>${escHtml(s.Extra || '')}</td>
      </tr>`).join('');
    } else {
      tbody.innerHTML = '<tr><td colspan="6" class="empty">加载失败：' + (res.message || '未知错误') + '</td></tr>';
    }
  } catch (err) {
    tbody.innerHTML = '<tr><td colspan="6" class="empty">网络错误：' + err.message + '</td></tr>';
  }
}

async function loadCreateSQL(dsId, db, tableName) {
  const pre = $('#createSQLPre');
  pre.textContent = '加载中…';

  try {
    const res = await API.get('/datasource/' + dsId + '/table/' + encodeURIComponent(tableName) + '/create-sql?database=' + encodeURIComponent(db));
    if (res.code === 0 && res.data) {
      pre.textContent = res.data;
    } else {
      pre.textContent = '加载失败：' + (res.message || '未知错误');
    }
  } catch (err) {
    pre.textContent = '网络错误：' + err.message;
  }
}

async function runSQL() {
  const dsId = $('#sqlDsSelect').value;
  const sql = $('#sqlEditor').value.trim();
  const database = $('#sqlDbSelect').value;
  const timeout = parseInt($('#sqlTimeout').value) || 0;

  if (!dsId) { showSQLMsg('请先选择数据源', 'error'); return; }
  if (!sql) { showSQLMsg('请输入 SQL 语句', 'error'); return; }

  hide($('#sqlResultWrap'));
  show($('#sqlResultEmpty')); // 执行中显示占位
  showSQLMsg('', '');
  $('#btnRunSQL').disabled = true;
  $('#btnRunSQL').textContent = '执行中…';

  try {
    const res = await API.post('/datasource/' + dsId + '/execute', { sql: sql, database: database || '', timeout: timeout });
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
  hide($('#sqlResultEmpty'));

  // 兼容新旧格式：新格式 data.results，旧格式 data.columns
  let results = [];
  if (data.results && Array.isArray(data.results)) {
    results = data.results;
  } else if (data.columns) {
    // 旧版单条结果兼容
    results = [{ sql: '', columns: data.columns, rows: data.rows || [], total: data.total || 0, truncated: !!data.truncated, error: '' }];
  } else {
    show(wrap);
    $('#sqlResultInfo').textContent = '查询返回空结果';
    $('#sqlResultHead').innerHTML = '';
    $('#sqlResultBody').innerHTML = '<tr><td style="text-align:center;padding:24px;color:var(--text-dim);">无返回数据</td></tr>';
    hide($('#sqlPagination'));
    return;
  }

  // 保存结果
  state.sqlResults = results;
  state.sqlActiveTab = 0;
  state.sqlCurPage = 1;

  // 渲染 Tabs
  const tabsEl = $('#sqlResultTabs');
  if (results.length > 1) {
    tabsEl.innerHTML = results.map((r, i) =>
      `<div class="result-tab${i === 0 ? ' active' : ''}${r.error ? ' error-tab' : ''}" data-tab="${i}">
        ${r.error ? '✕' : '✓'} SQL ${i + 1}
       </div>`
    ).join('');
    show(tabsEl);
  } else {
    tabsEl.innerHTML = '';
    hide(tabsEl);
  }

  show(wrap);
  showActiveResult();
}

function showActiveResult() {
  const results = state.sqlResults;
  const idx = state.sqlActiveTab;
  if (!results || idx >= results.length) return;

  const data = results[idx];
  state.sqlCurPage = 1;

  // 更新 tabs active 状态
  $$('.result-tab').forEach(t => t.classList.remove('active'));
  const activeTab = $(`.result-tab[data-tab="${idx}"]`);
  if (activeTab) activeTab.classList.add('active');

  // 截断提示（所有结果中任一截断都显示）
  const truncatedHint = $('#sqlTruncatedHint');
  const anyTruncated = results.some(r => r.truncated);
  if (anyTruncated) {
    truncatedHint.textContent = '(部分结果已截断)';
    show(truncatedHint);
  } else {
    hide(truncatedHint);
  }

  if (data.error) {
    $('#sqlResultInfo').textContent = 'SQL ' + (idx + 1) + ' 执行出错';
    $('#sqlResultHead').innerHTML = '';
    $('#sqlResultBody').innerHTML =
      '<tr><td style="text-align:center;padding:24px;color:var(--danger);">' + escHtml(data.error) + '</td></tr>';
    hide($('#sqlPagination'));
    hide($('#btnDownloadCSV'));
    return;
  }

  if (!data.columns || data.columns.length === 0) {
    $('#sqlResultInfo').textContent = 'SQL ' + (idx + 1) + ' — 查询返回空结果';
    $('#sqlResultHead').innerHTML = '';
    $('#sqlResultBody').innerHTML =
      '<tr><td style="text-align:center;padding:24px;color:var(--text-dim);">无返回数据</td></tr>';
    hide($('#sqlPagination'));
    hide($('#btnDownloadCSV'));
    return;
  }

  const rows = data.rows || [];
  const totalRows = rows.length;

  $('#sqlResultInfo').textContent =
    (data.sql ? escHtml(data.sql.substring(0, 80) + (data.sql.length > 80 ? '…' : '')) : 'SQL ' + (idx + 1)) +
    ' — 共 ' + totalRows + ' 行，' + data.columns.length + ' 列' +
    (data.truncated ? '（已截断）' : '');

  // 有数据时显示下载按钮
  if (totalRows > 0) {
    show($('#btnDownloadCSV'));
  } else {
    hide($('#btnDownloadCSV'));
  }

  // 列头
  $('#sqlResultHead').innerHTML = '<tr>' +
    data.columns.map(c => `<th>${escHtml(c)}</th>`).join('') +
    '</tr>';

  if (totalRows === 0) {
    $('#sqlResultBody').innerHTML =
      '<tr><td colspan="' + data.columns.length +
      '" style="text-align:center;padding:24px;color:var(--text-dim);">查询成功，但无数据返回</td></tr>';
    hide($('#sqlPagination'));
    return;
  }

  if (totalRows <= state.sqlPageSize) {
    hide($('#sqlPagination'));
    renderSQLRows(rows, data.columns.length);
  } else {
    show($('#sqlPagination'));
    renderSQLPage();
  }
}

// 渲染当前页的数据行
function renderSQLPage() {
  const results = state.sqlResults;
  if (!results || results.length === 0) return;
  const data = results[state.sqlActiveTab];
  if (!data || !data.rows) return;

  const rows = data.rows;
  const total = rows.length;
  const pageSize = state.sqlPageSize;
  const totalPages = Math.ceil(total / pageSize);
  if (state.sqlCurPage > totalPages) state.sqlCurPage = totalPages;
  if (state.sqlCurPage < 1) state.sqlCurPage = 1;

  const start = (state.sqlCurPage - 1) * pageSize;
  const end = Math.min(start + pageSize, total);
  const pageRows = rows.slice(start, end);

  renderSQLRows(pageRows, data.columns.length);

  // 更新分页信息
  $('#sqlPageInfo').textContent = `第 ${state.sqlCurPage}/${totalPages} 页`;
  $('#btnSqlPrev').disabled = state.sqlCurPage <= 1;
  $('#btnSqlNext').disabled = state.sqlCurPage >= totalPages;
}

// 渲染行 HTML
function renderSQLRows(rows, colCount) {
  if (rows.length === 0) {
    $('#sqlResultBody').innerHTML = '<tr><td colspan="' + colCount + '" style="text-align:center;padding:24px;color:var(--text-dim);">无数据</td></tr>';
  } else {
    $('#sqlResultBody').innerHTML = rows.map(row =>
      '<tr>' + (Array.isArray(row) ? row : []).map(cell =>
        `<td>${escHtml(cell)}</td>`
      ).join('') + '</tr>'
    ).join('');
  }
}

// 将单元格值转义为 CSV 字段（处理逗号、引号、换行）
// 轻量 toast 提示
function showToast(msg) {
  // 移除已有 toast
  const old = document.querySelector('.toast.show');
  if (old) old.remove();

  const el = document.createElement('div');
  el.className = 'toast';
  el.textContent = msg;
  document.body.appendChild(el);
  // 强制回流后显示
  requestAnimationFrame(() => {
    el.classList.add('show');
    setTimeout(() => {
      el.classList.remove('show');
      setTimeout(() => el.remove(), 200);
    }, 1500);
  });
}

function csvEscape(val) {
  if (val === null || val === undefined) return '';
  let s = String(val);
  // 如果含有逗号、双引号、换行，用双引号包裹，内部双引号转义为两个双引号
  if (s.includes(',') || s.includes('"') || s.includes('\n') || s.includes('\r')) {
    s = '"' + s.replace(/"/g, '""') + '"';
  }
  return s;
}

// 下载 SQL 查询结果为 CSV 文件
function downloadSQLCSV() {
  const results = state.sqlResults;
  if (!results || results.length === 0) return;
  const data = results[state.sqlActiveTab];
  if (!data || !data.columns || data.columns.length === 0) {
    alert('没有可导出的数据');
    return;
  }
  const rows = data.rows || [];
  if (rows.length === 0) {
    alert('没有可导出的数据');
    return;
  }

  // 构建 CSV 内容（含 BOM 头，兼容 Excel 中文）
  let csv = '\uFEFF';
  // 列头
  csv += data.columns.map(c => csvEscape(c)).join(',') + '\r\n';
  // 数据行
  rows.forEach(row => {
    if (Array.isArray(row)) {
      csv += row.map(cell => csvEscape(cell)).join(',') + '\r\n';
    }
  });

  // 创建 Blob 并触发下载
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  const now = new Date();
  const ts = now.getFullYear().toString() +
    String(now.getMonth() + 1).padStart(2, '0') +
    String(now.getDate()).padStart(2, '0') + '_' +
    String(now.getHours()).padStart(2, '0') +
    String(now.getMinutes()).padStart(2, '0') +
    String(now.getSeconds()).padStart(2, '0');
  a.href = url;
  a.download = 'query_result_' + ts + '.csv';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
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

// ============ 慢查询日志 ============
let slowLogPage = 1;
let slowLogSize = 20;
let slowLogTotal = 0;
let slowDsId = '';

function initSlowLog() {
  $('#btnLoadSlowConfig').addEventListener('click', loadSlowLogConfig);
  $('#slowDsSelect').addEventListener('change', () => {
    slowDsId = $('#slowDsSelect').value;
    if (slowDsId) {
      show($('#slowTabs'));
      switchSlowTab('slowlog-tab'); // 重置到慢查询 TAB
      loadSlowLogConfig();
    } else {
      hide($('#slowTabs'));
      hide($('#slowConfigCard'));
      hide($('#slowLogCard'));
    }
  });

  $('#btnToggleSlow').addEventListener('click', toggleSlowLog);
  $('#btnSetThreshold').addEventListener('click', setSlowThreshold);

  // SQL 展开/折叠 — 事件委托
  $('#slowLogBody').addEventListener('click', handleSlowSQLClick);
  // 双击复制 SQL
  $('#slowLogBody').addEventListener('dblclick', (e) => {
    const div = e.target.closest('.slow-sql-full');
    if (!div) return;
    const sql = div.getAttribute('data-full-sql') || div.textContent;
    navigator.clipboard.writeText(sql).then(() => showToast('SQL 已复制'));
  });

  // TAB 切换
  $$('.slow-tab').forEach(tab => {
    tab.addEventListener('click', () => {
      const tabName = tab.getAttribute('data-tab');
      switchSlowTab(tabName);
    });
  });

  // 查询分析：应用阈值
  $('#btnDigestRefresh').addEventListener('click', () => loadDigestStats(1));

  // 查询分析 SQL 展开 — 事件委托
  $('#digestBody').addEventListener('click', handleDigestSQLClick);
  // 双击复制完整 SQL
  $('#digestBody').addEventListener('dblclick', (e) => {
    const div = e.target.closest('.digest-sql-expanded');
    if (!div) return;
    const sql = div.getAttribute('data-full-sql') || div.textContent;
    navigator.clipboard.writeText(sql).then(() => showToast('SQL 模板已复制'));
  });
}

async function loadSlowDsOptions() {
  try {
    const data = await API.get('/datasource');
    if (data.code === 0 && data.data) {
      const list = Array.isArray(data.data) ? data.data : [];
      const sel = $('#slowDsSelect');
      const currentVal = sel.value;
      sel.innerHTML = '<option value="">— 请选择数据源 —</option>' +
        list.map(ds =>
          `<option value="${ds.id}">${escHtml(ds.name)} (${escHtml(ds.type)} — ${escHtml(ds.host)}:${ds.port})</option>`
        ).join('');
      if (currentVal) sel.value = currentVal;
    }
  } catch (err) { /* ignore */ }
}

async function loadSlowLogConfig() {
  if (!slowDsId) return;
  const card = $('#slowConfigCard');
  show(card);
  show($('#slowTabs'));

  try {
    const res = await API.get('/datasource/' + slowDsId + '/slow-log/config');
    if (res.code === 0 && res.data) {
      const cfg = res.data;
      $('#slowStatus').textContent = cfg.enabled === 'ON' ? '✅ 已开启' : '⏸️ 已关闭';
      $('#slowStatus').style.color = cfg.enabled === 'ON' ? 'var(--success)' : 'var(--text-dim)';
      $('#slowLogOutput').textContent = cfg.log_output || '—';
      $('#slowThreshold').textContent = (cfg.long_query_time || 0) + ' 秒';
      $('#slowLogFile').textContent = cfg.log_file || '—';

      // 开启/关闭按钮
      const btnToggle = $('#btnToggleSlow');
      btnToggle.style.display = '';
      if (cfg.enabled === 'ON') {
        btnToggle.textContent = '关闭慢查询';
        btnToggle.className = 'btn btn-sm btn-danger';
      } else {
        btnToggle.textContent = '开启慢查询';
        btnToggle.className = 'btn btn-sm btn-primary';
      }

      // 阈值设置
      const thresholdSet = $('#slowThresholdSet');
      thresholdSet.style.display = '';
      $('#slowThresholdInput').value = cfg.long_query_time || 1;

      // 如果可以查表，显示日志列表
      if (cfg.log_output_table) {
        loadSlowLogs(1);
      } else {
        hide($('#slowLogCard'));
        showSlowConfigMsg('当前 log_output=' + cfg.log_output + '，不支持直接查询。请将 log_output 设为 TABLE 或 FILE,TABLE。', 'error');
      }
    } else {
      const msg = res.message || '获取配置失败';
      // PostgreSQL 不支持慢查询日志：自动切换到查询分析
      if (msg.includes('PostgreSQL') || msg.includes('不支持')) {
        showSlowConfigMsg(msg, 'info');
        hide($('#slowLogCard'));
        $('#btnToggleSlow').style.display = 'none';
        $('#slowThresholdSet').style.display = 'none';
        // 自动切换到查询分析 TAB
        setTimeout(() => switchSlowTab('digest-tab'), 300);
      } else {
        showSlowConfigMsg(msg, 'error');
      }
    }
  } catch (err) {
    showSlowConfigMsg('网络错误: ' + err.message, 'error');
  }
}

async function toggleSlowLog() {
  const btn = $('#btnToggleSlow');
  const isOn = btn.textContent.includes('关闭');
  btn.disabled = true;
  btn.textContent = isOn ? '关闭中…' : '开启中…';

  try {
    const res = await API.post('/datasource/' + slowDsId + '/slow-log/toggle', { enable: !isOn });
    if (res.code === 0) {
      showSlowConfigMsg(isOn ? '慢查询日志已关闭' : '慢查询日志已开启', 'success');
      // 刷新配置
      setTimeout(() => loadSlowLogConfig(), 500);
    } else {
      showSlowConfigMsg(res.message || '操作失败', 'error');
    }
  } catch (err) {
    showSlowConfigMsg('网络错误: ' + err.message, 'error');
  } finally {
    btn.disabled = false;
  }
}

async function setSlowThreshold() {
  const val = parseFloat($('#slowThresholdInput').value);
  if (isNaN(val) || val <= 0) {
    showSlowConfigMsg('请输入有效的秒数（> 0）', 'error');
    return;
  }

  const btn = $('#btnSetThreshold');
  btn.disabled = true;
  btn.textContent = '设置中…';

  try {
    const res = await API.put('/datasource/' + slowDsId + '/slow-log/threshold', { seconds: val });
    if (res.code === 0) {
      showSlowConfigMsg('阈值已设为 ' + val + ' 秒', 'success');
      loadSlowLogConfig();
    } else {
      showSlowConfigMsg(res.message || '设置失败', 'error');
    }
  } catch (err) {
    showSlowConfigMsg('网络错误: ' + err.message, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = '设置';
  }
}

async function loadSlowLogs(page) {
  slowLogPage = page;
  const tbody = $('#slowLogBody');
  tbody.innerHTML = '<tr><td colspan="8" class="loading">加载中…</td></tr>';
  show($('#slowLogCard'));

  try {
    const res = await API.get('/datasource/' + slowDsId + '/slow-log?page=' + page + '&size=' + slowLogSize);
    if (res.code === 0 && res.data) {
      slowLogTotal = res.data.total || 0;
      renderSlowLogTable(res.data.list || []);
      renderSlowLogPagination(res.data.total || 0, page);
    } else {
      tbody.innerHTML = '<tr><td colspan="8"><div class="empty">' + (res.message || '加载失败') + '</div></td></tr>';
      $('#slowLogPagination').innerHTML = '';
    }
  } catch (err) {
    tbody.innerHTML = '<tr><td colspan="8"><div class="empty">网络错误: ' + escHtml(err.message) + '</div></td></tr>';
    $('#slowLogPagination').innerHTML = '';
  }
}

function getQueryTimeSeconds(timeStr) {
  // timeStr 格式可能是 "00:00:01.234" 或 "0.001234"
  if (!timeStr) return 0;

  // 格式 HH:MM:SS.xxx
  const m = timeStr.match(/^(\d+):(\d+):([\d.]+)$/);
  if (m) {
    return parseInt(m[1]) * 3600 + parseInt(m[2]) * 60 + parseFloat(m[3]);
  }

  // 纯秒数
  return parseFloat(timeStr) || 0;
}

function getQueryTimeClass(seconds) {
  if (seconds >= 5) return 'slow-time-high';
  if (seconds >= 1) return 'slow-time-mid';
  return 'slow-time-low';
}

function renderSlowLogTable(list) {
  const tbody = $('#slowLogBody');
  if (!list || list.length === 0) {
    tbody.innerHTML = '<tr><td colspan="8"><div class="empty"><div class="empty-icon">🐢</div>暂无慢查询记录</div></td></tr>';
    return;
  }

  tbody.innerHTML = list.map((e, i) => {
    const qt = getQueryTimeSeconds(e.query_time);
    const cls = getQueryTimeClass(qt);
    const sqlText = e.sql_text || '';
    const preview = sqlText.length > 80 ? sqlText.substring(0, 80) + '…' : sqlText;
    return `<tr>
      <td style="font-size:11px;">${escHtml(formatTime(e.start_time))}</td>
      <td><span class="slow-time-badge ${cls}">${escHtml(e.query_time || '-')}</span></td>
      <td style="font-size:12px;color:var(--text-dim);">${escHtml(e.lock_time || '-')}</td>
      <td>${e.rows_sent > 0 ? e.rows_sent : '-'}</td>
      <td style="color:${e.rows_examined > 10000 ? 'var(--warning)' : ''}">${e.rows_examined > 0 ? e.rows_examined.toLocaleString() : '-'}</td>
      <td><span class="badge badge-info" style="font-size:11px;">${escHtml(e.db || '-')}</span></td>
      <td style="font-size:11px;color:var(--text-dim);">${escHtml(e.user_host || '-')}</td>
      <td>
        <div class="slow-sql-preview" data-full-sql="${escHtml(sqlText).replace(/"/g, '&quot;')}">${escHtml(preview)}</div>
      </td>
    </tr>`;
  }).join('');
}

function renderSlowLogPagination(total, page) {
  const pages = Math.ceil(total / slowLogSize);
  const pag = $('#slowLogPagination');
  if (pages <= 1) { pag.innerHTML = ''; return; }

  let html = `<button ${page <= 1 ? 'disabled' : ''} id="btnSlowPrev">上一页</button>`;
  html += `<span class="page-info">第 ${page} / ${pages} 页（共 ${total} 条）</span>`;
  html += `<button ${page >= pages ? 'disabled' : ''} id="btnSlowNext">下一页</button>`;
  pag.innerHTML = html;

  const btnPrev = $('#btnSlowPrev');
  const btnNext = $('#btnSlowNext');
  if (btnPrev) btnPrev.addEventListener('click', () => loadSlowLogs(page - 1));
  if (btnNext) btnNext.addEventListener('click', () => loadSlowLogs(page + 1));
}

function toggleSlowSQL(id, preview, fullSQL) {
  const el = document.getElementById(id);
  if (!el) return;
  const isExpanded = el.classList.contains('slow-sql-full');
  if (isExpanded) {
    el.classList.remove('slow-sql-full');
    el.classList.add('slow-sql-preview');
    const sql = el.getAttribute('data-full-sql') || '';
    const p = sql.length > 80 ? sql.substring(0, 80) + '…' : sql;
    el.textContent = p;
  } else {
    el.classList.remove('slow-sql-preview');
    el.classList.add('slow-sql-full');
    el.textContent = el.getAttribute('data-full-sql') || '';
  }
}

// SQL 展开/折叠事件委托
function handleSlowSQLClick(e) {
  const div = e.target.closest('.slow-sql-preview');
  if (!div) return;
  const isExpanded = div.classList.contains('slow-sql-full');
  if (isExpanded) {
    div.classList.remove('slow-sql-full');
    div.classList.add('slow-sql-preview');
    const sql = div.getAttribute('data-full-sql') || '';
    const p = sql.length > 80 ? sql.substring(0, 80) + '…' : sql;
    div.textContent = p;
  } else {
    div.classList.remove('slow-sql-preview');
    div.classList.add('slow-sql-full');
    div.textContent = div.getAttribute('data-full-sql') || '';
  }
}

function showSlowConfigMsg(msg, type) {
  const el = $('#slowConfigMsg');
  if (!msg) { el.classList.remove('show'); return; }
  el.textContent = msg;
  el.className = 'status-msg ' + type + ' show';
}

// ============ 查询分析（Performance Schema）============
let digestPage = 1;
let digestSize = 20;
let digestTotal = 0;

function switchSlowTab(tabName) {
  // 更新 TAB 激活态
  $$('.slow-tab').forEach(t => t.classList.remove('active'));
  const tab = document.querySelector('.slow-tab[data-tab="' + tabName + '"]');
  if (tab) tab.classList.add('active');

  // 显示/隐藏内容
  $$('.slow-tab-content').forEach(c => { c.style.display = 'none'; c.classList.remove('active'); });
  const content = $('#tab-' + tabName);
  if (content) {
    content.style.display = '';
    content.classList.add('active');
  }

  // 切换到查询分析 TAB 时自动加载
  if (tabName === 'digest-tab' && slowDsId) {
    loadDigestStats(1);
  }
}

async function loadDigestStats(page) {
  if (!slowDsId) return;
  digestPage = page;
  const tbody = $('#digestBody');
  tbody.innerHTML = '<tr><td colspan="9" class="loading">加载中…</td></tr>';
  show($('#digestResultCard'));

  const threshold = parseInt($('#digestThresholdInput').value) || 0;

  try {
    const res = await API.get('/datasource/' + slowDsId + '/query-digest?page=' + page + '&size=' + digestSize + '&threshold=' + threshold);
    if (res.code === 0 && res.data) {
      digestTotal = res.data.total || 0;
      renderDigestTable(res.data.list || [], page);
      renderDigestPagination(res.data.total || 0, page);
      $('#digestPSStatus').textContent = '✅ 可用';
      $('#digestPSStatus').style.color = 'var(--success)';
      $('#digestTotal').textContent = (res.data.total || 0).toLocaleString();
      $('#digestThresholdLabel').textContent = threshold > 0 ? '>' + threshold + 'ms' : '全部';
      showDigestMsg('', '');
    } else {
      tbody.innerHTML = '<tr><td colspan="9"><div class="empty">' + (res.message || '加载失败') + '</div></td></tr>';
      $('#digestPagination').innerHTML = '';
      if (res.message && res.message.includes('performance_schema')) {
        $('#digestPSStatus').textContent = '❌ 不可用';
        $('#digestPSStatus').style.color = 'var(--danger)';
        $('#digestTotal').textContent = '—';
        $('#digestThresholdLabel').textContent = '—';
      }
      if (res.message) showDigestMsg(res.message, 'error');
    }
  } catch (err) {
    tbody.innerHTML = '<tr><td colspan="9"><div class="empty">网络错误: ' + escHtml(err.message) + '</div></td></tr>';
    $('#digestPagination').innerHTML = '';
  }
}

function fmtMs(ms) {
  if (ms >= 1000) return (ms / 1000).toFixed(2) + 's';
  if (ms >= 1) return ms.toFixed(1) + 'ms';
  return (ms * 1000).toFixed(0) + 'μs';
}

function getDigestTimeClass(ms) {
  if (ms >= 1000) return 'slow-time-high';
  if (ms >= 100) return 'slow-time-mid';
  return 'slow-time-low';
}

function renderDigestTable(list, page) {
  const tbody = $('#digestBody');
  if (!list || list.length === 0) {
    tbody.innerHTML = '<tr><td colspan="9"><div class="empty"><div class="empty-icon">📊</div>暂无匹配的查询模板</div></td></tr>';
    return;
  }

  tbody.innerHTML = list.map((e, i) => {
    const sqlText = e.digest_text || '';
    const preview = sqlText.length > 60 ? sqlText.substring(0, 60) + '…' : sqlText;
    const avgCls = getDigestTimeClass(e.avg_timer_ms);
    const maxCls = getDigestTimeClass(e.max_timer_ms);
    const globalIdx = (page - 1) * digestSize + i + 1;
    return `<tr>
      <td class="digest-num" style="color:var(--text-dim);">${globalIdx}</td>
      <td><span class="badge badge-info" style="font-size:11px;">${escHtml(e.schema_name || '-')}</span></td>
      <td>
        <div class="digest-sql-cell" data-full-sql="${escHtml(sqlText).replace(/"/g, '&quot;')}">${escHtml(preview)}</div>
      </td>
      <td class="digest-num">${(e.count_star || 0).toLocaleString()}</td>
      <td><span class="slow-time-badge ${avgCls}">${fmtMs(e.avg_timer_ms)}</span></td>
      <td><span class="slow-time-badge ${maxCls}">${fmtMs(e.max_timer_ms)}</span></td>
      <td class="digest-num" style="color:var(--text-dim);">${fmtMs(e.sum_timer_ms)}</td>
      <td class="digest-num" style="color:${(e.sum_rows_examined || 0) > 100000 ? 'var(--warning)' : ''}">${e.sum_rows_examined > 0 ? e.sum_rows_examined.toLocaleString() : '-'}</td>
      <td class="digest-num" style="color:${(e.sum_created_tmp_disk || 0) > 0 ? 'var(--danger)' : ''}">${(e.sum_created_tmp_disk || 0) > 0 ? '💾' + e.sum_created_tmp_disk : '-'}</td>
    </tr>`;
  }).join('');
}

function renderDigestPagination(total, page) {
  const pages = Math.ceil(total / digestSize);
  const pag = $('#digestPagination');
  if (pages <= 1) { pag.innerHTML = ''; return; }

  let html = `<button ${page <= 1 ? 'disabled' : ''} id="btnDigestPrev">上一页</button>`;
  html += `<span class="page-info">第 ${page} / ${pages} 页（共 ${total} 条）</span>`;
  html += `<button ${page >= pages ? 'disabled' : ''} id="btnDigestNext">下一页</button>`;
  pag.innerHTML = html;

  const btnPrev = $('#btnDigestPrev');
  const btnNext = $('#btnDigestNext');
  if (btnPrev) btnPrev.addEventListener('click', () => loadDigestStats(page - 1));
  if (btnNext) btnNext.addEventListener('click', () => loadDigestStats(page + 1));
}

function handleDigestSQLClick(e) {
  const div = e.target.closest('.digest-sql-cell');
  if (!div) return;
  const isExpanded = div.classList.contains('digest-sql-expanded');
  if (isExpanded) {
    div.classList.remove('digest-sql-expanded');
    div.classList.add('digest-sql-cell');
    const sql = div.getAttribute('data-full-sql') || '';
    const p = sql.length > 60 ? sql.substring(0, 60) + '…' : sql;
    div.textContent = p;
  } else {
    div.classList.remove('digest-sql-cell');
    div.classList.add('digest-sql-expanded');
    div.textContent = div.getAttribute('data-full-sql') || '';
  }
}

function showDigestMsg(msg, type) {
  const el = $('#digestMsg');
  if (!msg) { el.classList.remove('show'); return; }
  el.textContent = msg;
  el.className = 'status-msg ' + type + ' show';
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

// ============ 备份管理 ============
let backupDsId = 0;

function initBackup() {
  loadBackupDsOptions();
  loadBackupConfig();
  loadBackupStats();

  $('#btnTriggerBackup').addEventListener('click', triggerBackup);
  $('#btnBackupRefresh').addEventListener('click', () => loadBackupRecords(1));

  $('#backupDsSelect').addEventListener('change', () => {
    backupDsId = parseInt($('#backupDsSelect').value) || 0;
    updateManualBackupDir();
    loadBackupRecords(1);
    loadBackupStats();
  });
}

async function loadBackupDsOptions() {
  try {
    const res = await API.get('/datasource');
    if (res.code !== 0) return;
    const list = res.data || [];
    const mysqlDs = list.filter(ds => ds.type === 'mysql');

    const sel = $('#backupDsSelect');
    sel.innerHTML = '<option value="">— 请选择数据源 —</option>';
    mysqlDs.forEach(ds => {
      sel.innerHTML += '<option value="' + ds.id + '"' + (ds.id === backupDsId ? ' selected' : '') + '>' + ds.name + '</option>';
    });

    // 缓存数据源列表供自动备份使用
    window._dsList = mysqlDs;

    // 自动选中第一个 MySQL 数据源（仅当 backupDsId 尚未设置时）
    if (!backupDsId && mysqlDs.length > 0) {
      backupDsId = mysqlDs[0].id;
      sel.value = backupDsId;
      loadBackupRecords(1);
    } else if (backupDsId) {
      loadBackupRecords(1);
    }
  } catch (e) { /* ignore */ }
}

// 更新手工备份区域的目录输入框（根据所选数据源的自动备份配置）
function updateManualBackupDir() {
  var input = document.getElementById('backupDirManual');
  if (!input || !backupDsId) return;
  // 优先使用自动备份中配置的本地目录，否则清空（表示使用全局默认）
  var abList = [];
  try {
    var cfg = window._backupConfigCache;
    if (cfg && cfg.auto_backup) abList = cfg.auto_backup;
  } catch(e) {}
  var found = abList.filter(function(item) { return item.datasource_id == backupDsId; });
  input.value = (found.length > 0 && found[0].local_dir) ? found[0].local_dir : '';
}

// 缓存备份配置供 updateManualBackupDir 使用
function cacheBackupConfig(cfg) {
  window._backupConfigCache = cfg;
}

async function loadBackupConfig() {
  try {
    const res = await API.get('/backup/config');
    if (res.code !== 0 || !res.data) return;
    const cfg = res.data;

    // 缓存配置，供手工备份区域使用
    cacheBackupConfig(cfg);
    updateManualBackupDir();

    $('#backupRetentionLabel').textContent = (cfg.retention_days || 30) + ' 天';

    // 填充全局 OSS 配置
    var oss = cfg.global_oss || {};
    $('#globalOSSEndpoint').value = oss.endpoint || '';
    $('#globalOSSBucket').value = oss.bucket || '';
    $('#globalOSSRegion').value = oss.region || '';
    $('#globalOSSAK').value = oss.access_key || '';
    $('#globalOSSSK').value = oss.secret_key || '';

    // 自动备份配置（多数据源列表）
    var abList = cfg.auto_backup || [];
    var dsToolStatus = cfg.ds_tool_status || {};
    if (!Array.isArray(abList)) abList = abList.datasource_id ? [abList] : [];
    renderAutoBackupList(abList, cfg.next_runs || [], dsToolStatus);
  } catch (e) { /* ignore */ }
}

// ====== 自动备份 UI（按数据源独立配置） ======

// 获取指定数据源名称
function getDsName(dsId) {
  var list = window._dsList || [];
  for (var i = 0; i < list.length; i++) {
    if (list[i].id === dsId) return list[i].name;
  }
  return '数据源 #' + dsId;
}

// 根据存储配置生成摘要文字
// 构建单行工具状态圆点 HTML
function buildToolStatusDots(dsId, ts) {
  var isRemote = ts.is_remote || false;
  var html = '';
  ['mysqldump', 'xtrabackup'].forEach(function(tool) {
    var t = ts[tool] || {};
    var ready = t.ready;
    var info = t.info || '';
    var label = ready ? '可用' : '不可用';
    if (isRemote) label = ready ? '远程可用' : '远程不可用';
    var cls = ready ? 'ok' : 'err';
    html += '<span class="ab-tool-dot" title="' + escHtml(info) + '" style="display:inline-flex;align-items:center;gap:3px;font-size:11px;">' +
      '<span class="backup-tool-dot ' + cls + '" style="width:6px;height:6px;"></span>' +
      '<span style="color:var(--text-dim);font-family:monospace;">' + escHtml(tool) + '</span>' +
      '<span style="color:' + (ready ? 'var(--success)' : 'var(--danger)') + ';">' + label + '</span>' +
      '</span>';
  });
  return html;
}

function getStorageSummaryText(item) {
  if (item.storage_type === 'oss') {
    var bucket = $('#globalOSSBucket').value || '（全局OSS未配置）';
    var prefix = item.oss_path_prefix || 'backups/';
    return '☁️ OSS: ' + escHtml('s3://' + bucket + '/' + prefix);
  }
  var localDir = item.local_dir || '';
  return '📁 本地: ' + escHtml(localDir || '使用全局默认目录');
}

// 更新指定行的存储摘要
function updateStorageSummary(dsId) {
  var el = document.querySelector('.ab-storage-summary[data-ds-id="' + dsId + '"]');
  if (!el) return;
  var storageType = getAbValue('ab-storage', dsId) || 'local';
  if (storageType === 'oss') {
    var bucket = $('#globalOSSBucket').value || '（全局OSS未配置）';
    var prefix = getAbValue('ab-oss-prefix', dsId) || 'backups/';
    el.innerHTML = '☁️ OSS: ' + escHtml('s3://' + bucket + '/' + prefix);
  } else {
    var localDir = getAbValue('ab-local-dir', dsId) || '';
    el.innerHTML = '📁 本地: ' + escHtml(localDir || '使用全局默认目录');
  }
}

// 加载备份统计概览
async function loadBackupStats() {
  try {
    var url = '/backup/records?page=1&size=1';
    if (backupDsId) url += '&datasource_id=' + backupDsId;
    var res = await API.get(url);
    if (res.code !== 0) return;
    var total = res.data.total || 0;
    $('#statTotal').textContent = total;

    // 加载统计详情（最多取200条分析）
    var statsUrl = '/backup/records?page=1&size=200';
    if (backupDsId) statsUrl += '&datasource_id=' + backupDsId;
    var detailRes = await API.get(statsUrl);
    if (detailRes.code !== 0) return;
    var list = detailRes.data.list || [];
    var success = 0, failed = 0, today = 0;
    var todayStr = new Date().toISOString().substring(0, 10);
    list.forEach(function(r) {
      if (r.status === 'success') success++;
      else if (r.status === 'failed') failed++;
      if (r.started_at && r.started_at.substring(0, 10) === todayStr) today++;
    });
    // 如果记录数超过200，按比例估算
    if (total > 200) {
      var ratio = total / Math.max(list.length, 1);
      success = Math.round(success * ratio);
      failed = Math.round(failed * ratio);
    }
    $('#statSuccess').textContent = success;
    $('#statFailed').textContent = failed;
    $('#statToday').textContent = today;
  } catch(e) { /* ignore */ }
}

// 渲染自动备份列表
function renderAutoBackupList(abList, nextRuns, dsToolStatus) {
  dsToolStatus = dsToolStatus || {};
  var container = $('#autoBackupList');
  if (!abList || abList.length === 0) {
    container.innerHTML = '<div style="color:var(--text-dim);font-size:13px;padding:8px 0;">暂无自动备份配置，点击"+ 添加"为数据源设置定时备份</div>';
    return;
  }

  var html = '';
  abList.forEach(function(item) {
    var dsName = item.datasource_name || getDsName(item.datasource_id);
    var nextInfo = '';
    var nr = nextRuns.find(function(n) { return n.datasource_id === item.datasource_id; });
    if (nr) nextInfo = '下次执行: ' + nr.next_run;

    // 该数据源的工具状态
    var ts = dsToolStatus[item.datasource_id] || {};
    var toolDots = buildToolStatusDots(item.datasource_id, ts);

    html += '<div class="auto-backup-row" data-ds-id="' + item.datasource_id + '" style="margin-bottom:8px;border:1px solid var(--border);border-radius:6px;padding:8px;">';
    // 行头部：开关 + 名称 + 工具状态圆点 + 下次执行
    html += '<div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px;">';
    html += '<label style="display:flex;align-items:center;gap:6px;cursor:pointer;">';
    html += '<input type="checkbox" onchange="toggleAutoBackupRow(' + item.datasource_id + ');markRowDirty(' + item.datasource_id + ')"' + (item.enabled ? ' checked' : '') + '>';
    html += '<strong>' + escHtml(dsName) + '</strong>';
    html += '<span class="ab-dirty-badge" data-ds-id="' + item.datasource_id + '" style="display:none;margin-left:4px;padding:1px 6px;border-radius:10px;background:#ff9800;color:#fff;font-size:10px;font-weight:bold;">⚡ 未保存</span>';
    html += '</label>';
    html += '<span style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;">' + toolDots + '</span>';
    html += '<span style="font-size:12px;color:var(--primary);">' + escHtml(nextInfo) + '</span>';
    html += '</div>';

    // 设置区域
    html += '<div class="ab-settings" data-ds-id="' + item.datasource_id + '" style="margin-top:8px;' + (item.enabled ? '' : 'display:none;') + '">';
    html += '<div class="form-row" style="align-items:flex-end;flex-wrap:wrap;gap:6px;">';
    // 频率
    html += '<div class="form-group"><label class="form-label" style="font-size:11px;">频率</label>';
    html += '<select class="form-select ab-frequency" data-ds-id="' + item.datasource_id + '" onchange="onAbFrequencyChange(' + item.datasource_id + ')" style="min-width:90px;font-size:12px;">';
    html += '<option value="daily">每天</option><option value="weekly">每周</option><option value="custom">自定义Cron</option>';
    html += '</select></div>';
    // 星期（仅每周时显示）
    html += '<div class="form-group ab-weekday-group" data-ds-id="' + item.datasource_id + '" style="display:none;"><label class="form-label" style="font-size:11px;">星期</label>';
    html += '<select class="form-select ab-weekday" data-ds-id="' + item.datasource_id + '" style="min-width:80px;font-size:12px;">';
    ['周日','周一','周二','周三','周四','周五','周六'].forEach(function(d,i) {
      html += '<option value="' + i + '">' + d + '</option>';
    });
    html += '</select></div>';
    // 时间
    html += '<div class="form-group"><label class="form-label" style="font-size:11px;">时间</label>';
    html += '<input type="time" class="form-input ab-time" data-ds-id="' + item.datasource_id + '" value="03:00" style="width:100px;font-size:12px;">';
    html += '</div>';
    // Cron（仅自定义时显示）
    html += '<div class="form-group ab-cron-group" data-ds-id="' + item.datasource_id + '" style="display:none;flex:1;min-width:130px;"><label class="form-label" style="font-size:11px;">Cron</label>';
    html += '<input type="text" class="form-input ab-cron" data-ds-id="' + item.datasource_id + '" placeholder="分 时 日 月 周" style="font-size:12px;font-family:monospace;">';
    html += '</div>';
    // 方法
    html += '<div class="form-group"><label class="form-label" style="font-size:11px;">方式</label>';
    html += '<select class="form-select ab-method" data-ds-id="' + item.datasource_id + '" style="min-width:90px;font-size:12px;">';
    html += '<option value="mysqldump">mysqldump</option><option value="xtrabackup">xtrabackup</option>';
    html += '</select></div>';
    // 存储方式
    html += '<div class="form-group"><label class="form-label" style="font-size:11px;">存储</label>';
    html += '<select class="form-select ab-storage" data-ds-id="' + item.datasource_id + '" onchange="onStorageTypeChange(' + item.datasource_id + ')" style="min-width:90px;font-size:12px;">';
    html += '<option value="local">本地</option><option value="oss">OSS</option>';
    html += '</select></div>';
    // 保留天数
    html += '<div class="form-group"><label class="form-label" style="font-size:11px;">保留</label>';
    html += '<input type="number" class="form-input ab-retention" data-ds-id="' + item.datasource_id + '" value="30" min="1" max="365" style="width:65px;font-size:12px;">';
    html += '</div>';
    // 按钮
    html += '<div style="display:flex;align-items:center;gap:4px;">';
    html += '<button class="btn btn-primary btn-sm ab-save-btn" data-ds-id="' + item.datasource_id + '" onclick="saveAutoBackupRow(' + item.datasource_id + ')" style="font-size:12px;padding:4px 10px;transition:background 0.3s;">保存</button>';
    html += '<button class="btn btn-sm" onclick="deleteAutoBackupRow(' + item.datasource_id + ')" style="font-size:12px;padding:4px 8px;background:var(--danger);color:#fff;">删除</button>';
    html += '</div>';
    html += '</div>';
    // Cron 预览
    html += '<div class="ab-cron-preview" data-ds-id="' + item.datasource_id + '" style="margin-top:4px;font-size:11px;font-family:monospace;color:var(--text-dim);">Cron: ' + escHtml(item.cron_expression || '') + '</div>';
    // 存储目录摘要（不展开也能看到）
    html += '<div class="ab-storage-summary" data-ds-id="' + item.datasource_id + '" style="margin-top:4px;font-size:12px;color:var(--text-dim);">' + getStorageSummaryText(item) + '</div>';
    // 存储配置面板（每个数据源独立）
    html += '<div class="ab-storage-config" data-ds-id="' + item.datasource_id + '" style="margin-top:6px;border-top:1px dashed var(--border);padding-top:6px;">';
    // 本地目录
    html += '<div class="ab-storage-local" data-ds-id="' + item.datasource_id + '" style="display:none;">';
    html += '<input type="text" class="form-input ab-local-dir" data-ds-id="' + item.datasource_id + '" placeholder="本地备份目录路径" style="font-family:monospace;font-size:12px;">';
    html += '</div>';
    // OSS 路径前缀（凭证使用全局 OSS 配置）
    html += '<div class="ab-storage-oss" data-ds-id="' + item.datasource_id + '" style="display:none;">';
    html += '<div style="display:flex;flex-wrap:wrap;gap:6px;">';
    html += '<input type="text" class="form-input ab-oss-prefix" data-ds-id="' + item.datasource_id + '" placeholder="路径前缀（如 backups/）" style="flex:1;min-width:200px;font-family:monospace;font-size:12px;">';
    html += '<span style="font-size:11px;color:var(--text-dim);line-height:30px;">凭证使用全局 OSS 配置</span>';
    html += '</div>';
    html += '</div>';
    html += '</div>';
    html += '</div>';
    html += '</div>';
  });
  container.innerHTML = html;

  // 填充每个 row 的控件值
  abList.forEach(function(item) {
    parseCronToRowUI(item.datasource_id, item.cron_expression || '0 3 * * *');
    setAbSelect('ab-method', item.datasource_id, item.method || 'mysqldump');
    setAbInput('ab-retention', item.datasource_id, item.retention_days || 30);
    setAbSelect('ab-storage', item.datasource_id, item.storage_type || 'local');
    // 填充存储配置
    setAbInput('ab-local-dir', item.datasource_id, item.local_dir || '');
    setAbInput('ab-oss-prefix', item.datasource_id, item.oss_path_prefix || 'backups/');
    // 根据 storage_type 显示对应配置面板
    onStorageTypeChange(item.datasource_id);
    // 绑定变更监听（用于脏状态追踪）
    setupRowChangeListeners(item.datasource_id);
  });
}

// 将 Cron 解析到指定行的 UI 控件
function parseCronToRowUI(dsId, cronExpr) {
  var parts = (cronExpr || '').trim().split(/\s+/);
  if (parts.length < 5) {
    setAbSelect('ab-frequency', dsId, 'daily');
    setAbInput('ab-time', dsId, '03:00');
    onAbFrequencyChange(dsId);
    return;
  }
  var minute = parts[0], hour = parts[1], dom = parts[2], month = parts[3], dow = parts[4];
  var pad = function(n) { return String(n).padStart(2, '0'); };
  var timeStr = pad(hour) + ':' + pad(minute);

  if (dom === '*' && month === '*' && dow === '*') {
    setAbSelect('ab-frequency', dsId, 'daily');
    setAbInput('ab-time', dsId, timeStr);
  } else if (dom === '*' && month === '*' && /^[0-6]$/.test(dow)) {
    setAbSelect('ab-frequency', dsId, 'weekly');
    setAbSelect('ab-weekday', dsId, dow);
    setAbInput('ab-time', dsId, timeStr);
  } else {
    setAbSelect('ab-frequency', dsId, 'custom');
    setAbInput('ab-cron', dsId, cronExpr);
    if (/^\d+$/.test(hour) && /^\d+$/.test(minute)) {
      setAbInput('ab-time', dsId, timeStr);
    }
  }
  onAbFrequencyChange(dsId);
}

// 辅助：设置带 data-ds-id 的 select
function setAbSelect(cls, dsId, value) {
  var el = document.querySelector('.' + cls + '[data-ds-id="' + dsId + '"]');
  if (el) el.value = value;
}

// 辅助：设置带 data-ds-id 的 input
function setAbInput(cls, dsId, value) {
  var el = document.querySelector('.' + cls + '[data-ds-id="' + dsId + '"]');
  if (el) el.value = value;
}

// 辅助：获取带 data-ds-id 的元素值
function getAbValue(cls, dsId) {
  var el = document.querySelector('.' + cls + '[data-ds-id="' + dsId + '"]');
  return el ? el.value : '';
}

// 频率切换
function onAbFrequencyChange(dsId) {
  var freq = getAbValue('ab-frequency', dsId);
  var wg = document.querySelector('.ab-weekday-group[data-ds-id="' + dsId + '"]');
  var cg = document.querySelector('.ab-cron-group[data-ds-id="' + dsId + '"]');
  var ti = document.querySelector('.ab-time[data-ds-id="' + dsId + '"]');
  if (wg) wg.style.display = freq === 'weekly' ? 'block' : 'none';
  if (cg) cg.style.display = freq === 'custom' ? 'block' : 'none';
  if (ti) ti.style.display = freq === 'custom' ? 'none' : 'inline-block';
}

// 从行的 UI 控件构建 Cron
function buildCronFromRowUI(dsId) {
  var freq = getAbValue('ab-frequency', dsId);
  var timeVal = getAbValue('ab-time', dsId) || '03:00';
  var parts = timeVal.split(':');
  var hour = parseInt(parts[0]) || 3;
  var minute = parseInt(parts[1]) || 0;

  if (freq === 'daily') return minute + ' ' + hour + ' * * *';
  if (freq === 'weekly') {
    var dow = getAbValue('ab-weekday', dsId);
    return minute + ' ' + hour + ' * * ' + dow;
  }
  return getAbValue('ab-cron', dsId) || '0 3 * * *';
}

// 切换某行的启用/禁用
function toggleAutoBackupRow(dsId) {
  var settings = document.querySelector('.ab-settings[data-ds-id="' + dsId + '"]');
  var cb = document.querySelector('.auto-backup-row[data-ds-id="' + dsId + '"] input[type="checkbox"]');
  if (settings) settings.style.display = cb && cb.checked ? 'block' : 'none';
}

// 切换存储类型时显示对应配置面板
function onStorageTypeChange(dsId) {
  var storageType = getAbValue('ab-storage', dsId);
  var localPanel = document.querySelector('.ab-storage-local[data-ds-id="' + dsId + '"]');
  var ossPanel = document.querySelector('.ab-storage-oss[data-ds-id="' + dsId + '"]');
  if (localPanel) localPanel.style.display = storageType === 'local' ? '' : 'none';
  if (ossPanel) ossPanel.style.display = storageType === 'oss' ? '' : 'none';
  // 同步更新存储摘要
  updateStorageSummary(dsId);
}

// 添加新数据源的自动备份行
function addAutoBackupRow() {
  var list = window._dsList || [];
  var existingIds = [];
  document.querySelectorAll('.auto-backup-row').forEach(function(r) {
    var id = parseInt(r.getAttribute('data-ds-id'));
    if (id) existingIds.push(id);
  });

  var available = list.filter(function(ds) { return existingIds.indexOf(ds.id) === -1; });
  if (available.length === 0) {
    showAbMsg('所有 MySQL 数据源均已配置自动备份', 'warn');
    return;
  }

  // 弹出选择对话框
  var options = available.map(function(ds) {
    return '<option value="' + ds.id + '">' + ds.name + '</option>';
  }).join('');

  var choice = prompt('选择要添加自动备份的数据源:\n' + available.map(function(ds,i) {
    return (i+1) + '. ' + ds.name;
  }).join('\n') + '\n\n输入编号:');

  if (!choice) return;
  var idx = parseInt(choice) - 1;
  if (isNaN(idx) || idx < 0 || idx >= available.length) return showAbMsg('无效选择', 'error');

  var ds = available[idx];
  var newItem = {
    datasource_id: ds.id,
    datasource_name: ds.name,
    enabled: true,
    cron_expression: '0 3 * * *',
    method: 'mysqldump',
    retention_days: 30
  };

  // 先渲染行
  var container = $('#autoBackupList');
  var prev = container.innerHTML;
  if (prev.indexOf('暂无自动备份配置') >= 0) {
    container.innerHTML = '';
  }

  // 追加行
  var rowDiv = document.createElement('div');
  rowDiv.innerHTML = buildSingleRowHTML(newItem);
  while (rowDiv.firstChild) container.appendChild(rowDiv.firstChild);

  // 初始化控件值
  parseCronToRowUI(ds.id, '0 3 * * *');
  setAbSelect('ab-method', ds.id, 'mysqldump');
  setAbInput('ab-retention', ds.id, 30);
  setAbSelect('ab-storage', ds.id, 'local');
  setAbInput('ab-oss-prefix', ds.id, 'backups/');
  onStorageTypeChange(ds.id);

  // 自动保存
  saveAutoBackupRow(ds.id);
}

// 构建单行的 HTML
function buildSingleRowHTML(item) {
  return '<div class="auto-backup-row" data-ds-id="' + item.datasource_id + '" style="margin-bottom:8px;border:1px solid var(--border);border-radius:6px;padding:8px;">' +
    '<div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:8px;">' +
    '<label style="display:flex;align-items:center;gap:6px;cursor:pointer;">' +
    '<input type="checkbox" onchange="toggleAutoBackupRow(' + item.datasource_id + ');markRowDirty(' + item.datasource_id + ')"' + (item.enabled ? ' checked' : '') + '>' +
    '<strong>' + escHtml(item.datasource_name || getDsName(item.datasource_id)) + '</strong>' +
    '<span class="ab-dirty-badge" data-ds-id="' + item.datasource_id + '" style="display:none;margin-left:4px;padding:1px 6px;border-radius:10px;background:#ff9800;color:#fff;font-size:10px;font-weight:bold;">⚡ 未保存</span>' +
    '</label>' +
    '<span class="ab-tool-dots" data-ds-id="' + item.datasource_id + '" style="display:flex;align-items:center;gap:10px;font-size:11px;color:var(--text-dim);">检查中…</span>' +
    '<span style="font-size:12px;color:var(--primary);"></span></div>' +
    '<div class="ab-settings" data-ds-id="' + item.datasource_id + '" style="margin-top:8px;' + (item.enabled ? '' : 'display:none;') + '">' +
    '<div class="form-row" style="align-items:flex-end;flex-wrap:wrap;gap:6px;">' +
    '<div class="form-group"><label class="form-label" style="font-size:11px;">频率</label>' +
    '<select class="form-select ab-frequency" data-ds-id="' + item.datasource_id + '" onchange="onAbFrequencyChange(' + item.datasource_id + ')" style="min-width:90px;font-size:12px;">' +
    '<option value="daily">每天</option><option value="weekly">每周</option><option value="custom">自定义Cron</option></select></div>' +
    '<div class="form-group ab-weekday-group" data-ds-id="' + item.datasource_id + '" style="display:none;"><label class="form-label" style="font-size:11px;">星期</label>' +
    '<select class="form-select ab-weekday" data-ds-id="' + item.datasource_id + '" style="min-width:80px;font-size:12px;">' +
    '<option value="0">周日</option><option value="1">周一</option><option value="2">周二</option><option value="3">周三</option><option value="4">周四</option><option value="5">周五</option><option value="6">周六</option></select></div>' +
    '<div class="form-group"><label class="form-label" style="font-size:11px;">时间</label>' +
    '<input type="time" class="form-input ab-time" data-ds-id="' + item.datasource_id + '" value="03:00" style="width:100px;font-size:12px;"></div>' +
    '<div class="form-group ab-cron-group" data-ds-id="' + item.datasource_id + '" style="display:none;flex:1;min-width:130px;"><label class="form-label" style="font-size:11px;">Cron</label>' +
    '<input type="text" class="form-input ab-cron" data-ds-id="' + item.datasource_id + '" placeholder="分 时 日 月 周" style="font-size:12px;font-family:monospace;"></div>' +
    '<div class="form-group"><label class="form-label" style="font-size:11px;">方式</label>' +
    '<select class="form-select ab-method" data-ds-id="' + item.datasource_id + '" style="min-width:90px;font-size:12px;">' +
    '<option value="mysqldump">mysqldump</option><option value="xtrabackup">xtrabackup</option></select></div>' +
    '<div class="form-group"><label class="form-label" style="font-size:11px;">存储</label>' +
    '<select class="form-select ab-storage" data-ds-id="' + item.datasource_id + '" onchange="onStorageTypeChange(' + item.datasource_id + ')" style="min-width:90px;font-size:12px;">' +
    '<option value="local">本地</option><option value="oss">OSS</option></select></div>' +
    '<div class="form-group"><label class="form-label" style="font-size:11px;">保留</label>' +
    '<input type="number" class="form-input ab-retention" data-ds-id="' + item.datasource_id + '" value="30" min="1" max="365" style="width:65px;font-size:12px;"></div>' +
    '<div style="display:flex;align-items:center;gap:4px;">' +
    '<button class="btn btn-primary btn-sm ab-save-btn" data-ds-id="' + item.datasource_id + '" onclick="saveAutoBackupRow(' + item.datasource_id + ')" style="font-size:12px;padding:4px 10px;transition:background 0.3s;">保存</button>' +
    '<button class="btn btn-sm" onclick="deleteAutoBackupRow(' + item.datasource_id + ')" style="font-size:12px;padding:4px 8px;background:var(--danger);color:#fff;">删除</button></div></div>' +
    '<div class="ab-cron-preview" data-ds-id="' + item.datasource_id + '" style="margin-top:4px;font-size:11px;font-family:monospace;color:var(--text-dim);">Cron: ' + escHtml(item.cron_expression || '') + '</div>' +
    // 存储目录摘要（不展开也能看到）
    '<div class="ab-storage-summary" data-ds-id="' + item.datasource_id + '" style="margin-top:4px;font-size:12px;color:var(--text-dim);">' + getStorageSummaryText(item) + '</div>' +
    // 存储配置面板
    '<div class="ab-storage-config" data-ds-id="' + item.datasource_id + '" style="margin-top:6px;border-top:1px dashed var(--border);padding-top:6px;">' +
    '<div class="ab-storage-local" data-ds-id="' + item.datasource_id + '" style="display:none;">' +
    '<input type="text" class="form-input ab-local-dir" data-ds-id="' + item.datasource_id + '" placeholder="本地备份目录路径" style="font-family:monospace;font-size:12px;">' +
    '</div>' +
    '<div class="ab-storage-oss" data-ds-id="' + item.datasource_id + '" style="display:none;">' +
    '<div style="display:flex;flex-wrap:wrap;gap:6px;">' +
    '<input type="text" class="form-input ab-oss-prefix" data-ds-id="' + item.datasource_id + '" placeholder="路径前缀（如 backups/）" style="flex:1;min-width:200px;font-family:monospace;font-size:12px;">' +
    '<span style="font-size:11px;color:var(--text-dim);line-height:30px;">凭证使用全局 OSS 配置</span>' +
    '</div></div></div></div></div>';
}

// ====== 脏状态追踪 ======

// 标记某行为"已修改未保存"
function markRowDirty(dsId) {
  // 显示未保存标记
  var badge = document.querySelector('.ab-dirty-badge[data-ds-id="' + dsId + '"]');
  if (badge) badge.style.display = '';

  // 保存按钮变橙色
  var btn = document.querySelector('.ab-save-btn[data-ds-id="' + dsId + '"]');
  if (btn) {
    btn.style.background = '#ff9800';
    btn.style.borderColor = '#ff9800';
    btn.textContent = '💾 保存*';
  }
}

// 清除脏状态
function clearRowDirty(dsId) {
  var badge = document.querySelector('.ab-dirty-badge[data-ds-id="' + dsId + '"]');
  if (badge) badge.style.display = 'none';

  var btn = document.querySelector('.ab-save-btn[data-ds-id="' + dsId + '"]');
  if (btn) {
    btn.style.background = '';
    btn.style.borderColor = '';
    btn.textContent = '保存';
  }
}

// 为指定行的所有表单元素绑定变更监听
function setupRowChangeListeners(dsId) {
  var row = document.querySelector('.auto-backup-row[data-ds-id="' + dsId + '"]');
  if (!row) return;
  // 监听该行所有 input / select / textarea（排除开关 checkbox，它已有 onchange）
  var inputs = row.querySelectorAll('.ab-settings input, .ab-settings select, .ab-storage-config input, .ab-storage-config select');
  inputs.forEach(function(el) {
    // 避免重复绑定：用 dataset 标记
    if (el.dataset.abDirtyBound) return;
    el.dataset.abDirtyBound = '1';
    el.addEventListener('change', function() { markRowDirty(dsId); });
    el.addEventListener('input', function() { markRowDirty(dsId); });
  });
}

// 保存单行配置
async function saveAutoBackupRow(dsId) {
  var cronExpr = buildCronFromRowUI(dsId);
  var cfg = {
    datasource_id: dsId,
    datasource_name: document.querySelector('.auto-backup-row[data-ds-id="' + dsId + '"] span') ? (document.querySelector('.auto-backup-row[data-ds-id="' + dsId + '"] strong') ? document.querySelector('.auto-backup-row[data-ds-id="' + dsId + '"] strong').textContent : '') : '',
    enabled: document.querySelector('.auto-backup-row[data-ds-id="' + dsId + '"] input[type="checkbox"]').checked,
    cron_expression: cronExpr,
    method: getAbValue('ab-method', dsId),
    retention_days: parseInt(getAbValue('ab-retention', dsId)) || 30,
    storage_type: getAbValue('ab-storage', dsId) || 'local',
    // 存储配置（OSS 凭证使用全局配置）
    local_dir: getAbValue('ab-local-dir', dsId) || '',
    oss_path_prefix: getAbValue('ab-oss-prefix', dsId) || 'backups/'
  };

  if (cfg.enabled && cfg.datasource_id <= 0) {
    showAbMsg('数据源 ID 无效', 'error');
    return;
  }

  // 更新 Cron 预览
  var preview = document.querySelector('.ab-cron-preview[data-ds-id="' + dsId + '"]');
  if (preview) preview.textContent = 'Cron: ' + cronExpr;
  // 更新存储摘要
  updateStorageSummary(dsId);

  try {
    const res = await API.put('/backup/auto-config', cfg);
    if (res.code === 0) {
      clearRowDirty(dsId);
      showAbMsg('✅ ' + res.message, 'success');
      await loadBackupConfig(); // 刷新获取服务端的 next_run
      // 刷新后重新绑定监听（因为 HTML 被重建了）
      setupRowChangeListeners(dsId);
      // 刷新后重新展开存储配置面板，让用户能看到刚保存的路径
      onStorageTypeChange(dsId);
    } else {
      showAbMsg(res.message || '保存失败', 'error');
    }
  } catch (err) {
    showAbMsg('网络错误: ' + err.message, 'error');
  }
}

// 标记全局 OSS 配置已修改
function markGlobalOSSDirty() {
  var badge = $('#globalOSSDirtyBadge');
  if (badge) badge.style.display = '';
  var btn = $('#globalOSSSaveBtn');
  if (btn) {
    btn.style.background = '#ff9800';
    btn.style.borderColor = '#ff9800';
    btn.textContent = '💾 保存 OSS*';
  }
}

// 清除全局 OSS 脏状态
function clearGlobalOSSDirty() {
  var badge = $('#globalOSSDirtyBadge');
  if (badge) badge.style.display = 'none';
  var btn = $('#globalOSSSaveBtn');
  if (btn) {
    btn.style.background = '';
    btn.style.borderColor = '';
    btn.textContent = '保存 OSS 配置';
  }
}

// 保存全局 OSS 配置
async function saveGlobalOSSConfig() {
  var cfg = {
    endpoint:  $('#globalOSSEndpoint').value.trim(),
    bucket:    $('#globalOSSBucket').value.trim(),
    region:    $('#globalOSSRegion').value.trim(),
    access_key: $('#globalOSSAK').value.trim(),
    secret_key: $('#globalOSSSK').value.trim()
  };

  try {
    const res = await API.put('/backup/global-oss', cfg);
    if (res.code === 0) {
      clearGlobalOSSDirty();
      $('#globalOSSMsg').textContent = '✅ 已保存';
      $('#globalOSSMsg').style.color = 'var(--primary)';
      // 刷新所有行的存储摘要（bucket 变了）
      document.querySelectorAll('.auto-backup-row').forEach(function(row) {
        var dsId = row.getAttribute('data-ds-id');
        if (dsId) updateStorageSummary(parseInt(dsId));
      });
    } else {
      $('#globalOSSMsg').textContent = '❌ ' + (res.message || '保存失败');
      $('#globalOSSMsg').style.color = 'var(--danger)';
    }
  } catch (err) {
    $('#globalOSSMsg').textContent = '❌ 网络错误';
    $('#globalOSSMsg').style.color = 'var(--danger)';
  }
  setTimeout(function() { $('#globalOSSMsg').textContent = ''; }, 5000);
}

// 删除单行配置
async function deleteAutoBackupRow(dsId) {
  if (!confirm('确定删除该数据源的自动备份配置吗？')) return;

  try {
    const res = await API.del('/backup/auto-config/' + dsId);
    if (res.code === 0) {
      showAbMsg('✅ 已删除', 'success');
      loadBackupConfig();
    } else {
      showAbMsg(res.message || '删除失败', 'error');
    }
  } catch (err) {
    showAbMsg('网络错误: ' + err.message, 'error');
  }
}

// 显示消息
function showAbMsg(msg, type) {
  var el = $('#autoBackupMsg');
  el.textContent = msg;
  el.style.color = type === 'error' ? 'var(--danger)' : type === 'warn' ? '#e6a817' : 'var(--primary)';
  setTimeout(function() { el.textContent = ''; }, 4000);
}

// HTML 转义
function escHtml(str) {
  if (!str) return '';
  return String(str).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
}

function getSelectedBackupMethod() {
  var radio = document.querySelector('input[name="backupMethod"]:checked');
  return radio ? radio.value : 'mysqldump';
}

async function triggerBackup() {
  if (!backupDsId) { showBackupMsg('请先选择数据源', 'error'); return; }

  var method = getSelectedBackupMethod();
  var retentionDays = parseInt($('#backupRetentionDays').value) || 30;
  if (retentionDays < 1 || retentionDays > 365) { showBackupMsg('保留天数范围: 1-365', 'error'); return; }
  var backupDir = document.getElementById('backupDirManual').value.trim();

  var btn = $('#btnTriggerBackup');
  btn.disabled = true;
  btn.textContent = '⏳ 启动中...';

  try {
    var url = '/datasource/' + backupDsId + '/backup?method=' + method + '&retention_days=' + retentionDays;
    if (backupDir) url += '&backup_dir=' + encodeURIComponent(backupDir);
    const res = await API.post(url);
    if (res.code === 0) {
      showBackupMsg('✅ 备份任务已启动 (ID=' + res.data.id + ', 方式=' + method + ')，后台执行中…', 'success');
      loadBackupRecords(1);
      loadBackupStats();
    } else {
      showBackupMsg(res.message || '启动失败', 'error');
    }
  } catch (err) {
    showBackupMsg('网络错误: ' + err.message, 'error');
  }

  btn.disabled = false;
  btn.textContent = '🔒 开始备份';

  pollBackupStatus();
}

function pollBackupStatus() {
  let count = 0;
  const maxPolls = 60;
  const timer = setInterval(async () => {
    count++;
    try {
      const res = await API.get('/backup/records?page=1&size=10&datasource_id=' + backupDsId);
      if (res.code !== 0 || !res.data) return;
      const list = res.data.list || [];
      const running = list.filter(r => r.status === 'running' || r.status === 'pending');
      if (running.length === 0 || count >= maxPolls) {
        clearInterval(timer);
        loadBackupRecords(1);
        loadBackupStats();
      } else {
        renderBackupTable(list, res.data.total);
      }
    } catch (e) { clearInterval(timer); }
  }, 5000);
}

async function loadBackupRecords(page) {
  if (!backupDsId) {
    $('#backupBody').innerHTML = '<tr><td colspan="9" class="loading">请先选择数据源查看备份记录</td></tr>';
    $('#backupPagination').innerHTML = '';
    return;
  }

  try {
    let url = '/backup/records?page=' + page + '&size=20';
    url += '&datasource_id=' + backupDsId;

    const res = await API.get(url);
    if (res.code !== 0) { $('#backupBody').innerHTML = '<tr><td colspan="9" class="loading">加载失败</td></tr>'; return; }

    const result = res.data;
    renderBackupTable(result.list || [], result.total);
    renderBackupPagination(result);
  } catch (err) {
    $('#backupBody').innerHTML = '<tr><td colspan="9" class="loading">网络错误</td></tr>';
  }
}

function renderBackupTable(list, total) {
  if (!list || list.length === 0) {
    $('#backupBody').innerHTML = '<tr><td colspan="9" class="loading">暂无备份记录' + (total > 0 ? '' : '，请选择数据源后开始备份') + '</td></tr>';
    return;
  }

  var methodLabels = { xtrabackup: '🔧 xtrabackup', mysqldump: '📄 mysqldump' };
  var rows = '';
  list.forEach(r => {
    const statusClass = 'backup-status-' + r.status;
    const statusText = { success: '✅ 成功', running: '🔄 运行中', failed: '❌ 失败', pending: '⏳ 等待中', expired: '🗑️ 已过期' }[r.status] || r.status;
    const sizeText = r.file_size > 0 ? formatSize(r.file_size) : '—';
    const startTime = r.started_at ? r.started_at.substring(0, 16).replace('T', ' ') : '—';
    const finishTime = r.finished_at ? r.finished_at.substring(0, 16).replace('T', ' ') : (r.status === 'running' ? '进行中…' : '—');
    const methodLabel = methodLabels[r.backup_method] || r.backup_method || '—';
    const deleteBtn = (r.status === 'running') ? '' : '<button class="btn btn-sm btn-outline" onclick="deleteBackup(' + r.id + ')" style="color:var(--danger);border-color:var(--danger);">删除</button>';

    rows += '<tr class="' + (r.status === 'running' ? 'has-row-running' : '') + '">';
    rows += '<td>' + r.id + '</td>';
    rows += '<td>' + escHtml(r.datasource_name) + '</td>';
    rows += '<td><span class="backup-status-badge ' + statusClass + '">' + statusText + '</span></td>';
    rows += '<td style="font-size:12px;">' + methodLabel + '</td>';
    rows += '<td style="font-family:monospace;font-size:12px;">' + sizeText + '</td>';
    rows += '<td>' + r.retention_days + ' 天</td>';
    rows += '<td style="font-size:12px;color:var(--text-dim);">' + startTime + '</td>';
    rows += '<td style="font-size:12px;color:var(--text-dim);">' + finishTime + '</td>';
    rows += '<td>' + deleteBtn + '</td>';
    rows += '</tr>';
  });
  $('#backupBody').innerHTML = rows;
}

function renderBackupPagination(result) {
  const total = result.total || 0;
  const page = result.page || 1;
  const size = result.size || 20;
  const totalPages = Math.ceil(total / size) || 1;

  let html = '';
  html += '<button class="btn btn-outline btn-sm" ' + (page <= 1 ? 'disabled' : 'onclick="loadBackupRecords(' + (page - 1) + ')"') + '>上一页</button>';
  html += '<span class="page-info">第 ' + page + '/' + totalPages + ' 页 (共 ' + total + ' 条)</span>';
  html += '<button class="btn btn-outline btn-sm" ' + (page >= totalPages ? 'disabled' : 'onclick="loadBackupRecords(' + (page + 1) + ')"') + '>下一页</button>';
  $('#backupPagination').innerHTML = html;
}

async function deleteBackup(id) {
  if (!confirm('确定删除备份 #' + id + '？备份文件将被永久删除，不可恢复。')) return;

  try {
    const res = await API.del('/backup/records/' + id);
    if (res.code === 0) {
      showBackupMsg('备份已删除', 'success');
      loadBackupRecords(1);
    } else {
      showBackupMsg(res.message || '删除失败', 'error');
    }
  } catch (err) {
    showBackupMsg('网络错误: ' + err.message, 'error');
  }
}

function showBackupMsg(msg, type) {
  const el = $('#backupMsg');
  el.className = 'status-msg ' + (type || 'info');
  el.textContent = msg;
  if (type === 'success') setTimeout(() => { el.className = 'status-msg'; el.textContent = ''; }, 5000);
}

function formatSize(bytes) {
  if (bytes < 1024) return bytes + ' B';
  const units = ['KB', 'MB', 'GB', 'TB'];
  let size = bytes;
  for (let i = 0; i < units.length; i++) {
    size /= 1024;
    if (size < 1024 || i === units.length - 1) return size.toFixed(1) + ' ' + units[i];
  }
  return bytes + ' B';
}

// 页面加载完成
document.addEventListener('DOMContentLoaded', init);

// 暴露分页函数到全局
window.loadAuditLogs = loadAuditLogs;
window.testConnById = testConnById;
window.deleteDatasource = deleteDatasource;
window.editDatasource = editDatasource;
window.loadBackupRecords = loadBackupRecords;
window.deleteBackup = deleteBackup;
