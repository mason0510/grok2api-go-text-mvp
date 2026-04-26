const state = {
  accounts: [],
  filtered: [],
  readiness: null,
  selectedId: null,
};

const els = {
  adminKey: document.getElementById('adminKey'),
  saveKeyBtn: document.getElementById('saveKeyBtn'),
  reloadBtn: document.getElementById('reloadBtn'),
  refreshStatsBtn: document.getElementById('refreshStatsBtn'),
  authStatus: document.getElementById('authStatus'),
  createForm: document.getElementById('createForm'),
  createStatus: document.getElementById('createStatus'),
  searchInput: document.getElementById('searchInput'),
  statusFilter: document.getElementById('statusFilter'),
  statsGrid: document.getElementById('statsGrid'),
  accountTableBody: document.getElementById('accountTableBody'),
  tableEmpty: document.getElementById('tableEmpty'),
  boardHeadline: document.getElementById('boardHeadline'),
  boardSummary: document.getElementById('boardSummary'),
  readyBadge: document.getElementById('readyBadge'),
  readyHeadline: document.getElementById('readyHeadline'),
  runtimePostgresCard: document.getElementById('runtimePostgresCard'),
  runtimePostgresValue: document.getElementById('runtimePostgresValue'),
  runtimePostgresMeta: document.getElementById('runtimePostgresMeta'),
  runtimeRedisCard: document.getElementById('runtimeRedisCard'),
  runtimeRedisValue: document.getElementById('runtimeRedisValue'),
  runtimeRedisMeta: document.getElementById('runtimeRedisMeta'),
  runtimeUpstreamCard: document.getElementById('runtimeUpstreamCard'),
  runtimeUpstreamValue: document.getElementById('runtimeUpstreamValue'),
  runtimeUpstreamMeta: document.getElementById('runtimeUpstreamMeta'),
  runtimeSchedulerCard: document.getElementById('runtimeSchedulerCard'),
  runtimeSchedulerValue: document.getElementById('runtimeSchedulerValue'),
  runtimeSchedulerMeta: document.getElementById('runtimeSchedulerMeta'),
  metaPools: document.getElementById('metaPools'),
  metaProxies: document.getElementById('metaProxies'),
  metaChecks: document.getElementById('metaChecks'),
  metaSuccessRate: document.getElementById('metaSuccessRate'),
  detailTitle: document.getElementById('detailTitle'),
  detailStatusBadge: document.getElementById('detailStatusBadge'),
  detailId: document.getElementById('detailId'),
  detailProxyMode: document.getElementById('detailProxyMode'),
  detailLastUsed: document.getElementById('detailLastUsed'),
  detailCreated: document.getElementById('detailCreated'),
  detailMessage: document.getElementById('detailMessage'),
  editForm: document.getElementById('editForm'),
  editId: document.getElementById('editId'),
  editName: document.getElementById('editName'),
  editPool: document.getElementById('editPool'),
  editStatus: document.getElementById('editStatus'),
  editIsolated: document.getElementById('editIsolated'),
  editProxyUrl: document.getElementById('editProxyUrl'),
  editAccessToken: document.getElementById('editAccessToken'),
  editStatusText: document.getElementById('editStatusText'),
};

init();

async function init() {
  const savedKey = localStorage.getItem('grok2api_admin_key');
  if (savedKey) {
    els.adminKey.value = savedKey;
    setStatus('已载入本地保存的 Admin API Key。');
  }

  els.saveKeyBtn.addEventListener('click', saveKey);
  els.reloadBtn.addEventListener('click', () => loadAccounts());
  els.refreshStatsBtn.addEventListener('click', handleRefresh);
  els.searchInput.addEventListener('input', applyFilters);
  els.statusFilter.addEventListener('change', applyFilters);
  els.createForm.addEventListener('submit', handleCreate);
  els.editForm.addEventListener('submit', handleEditSave);

  renderSummary([]);
  renderTable([]);
  renderInspector(null);
  renderReadiness(null);

  await loadReadiness(true);
  if (savedKey) {
    await loadAccounts(true);
  }
}

function adminHeaders() {
  const key = els.adminKey.value.trim();
  if (!key) {
    throw new Error('请先输入 Admin API Key');
  }
  return {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${key}`,
  };
}

function saveKey() {
  const key = els.adminKey.value.trim();
  if (!key) {
    setStatus('Admin API Key 为空，未保存。', true);
    return;
  }
  localStorage.setItem('grok2api_admin_key', key);
  setStatus('Admin API Key 已保存到当前浏览器。');
}

async function handleRefresh() {
  await Promise.allSettled([loadReadiness(true), loadAccounts(true)]);
}

async function loadAccounts(silent = false) {
  try {
    if (!silent) setStatus('正在拉取账号列表...');
    const response = await fetch('/v1/admin/accounts', { headers: adminHeaders() });
    const payload = await response.json();
    if (!response.ok) {
      throw new Error(payload.error || '拉取账号失败');
    }
    state.accounts = Array.isArray(payload.accounts) ? payload.accounts : [];
    if (!state.selectedId || !state.accounts.some((item) => item.id === state.selectedId)) {
      state.selectedId = state.accounts[0]?.id || null;
    }
    applyFilters();
    setStatus(`已加载 ${state.accounts.length} 个账号。`);
  } catch (error) {
    state.accounts = [];
    state.filtered = [];
    state.selectedId = null;
    renderSummary([]);
    renderTable([]);
    renderInspector(null);
    setStatus(error.message || '加载失败', true);
  }
}

async function loadReadiness(silent = false) {
  try {
    const response = await fetch('/readyz');
    const payload = await response.json();
    state.readiness = payload;
    renderReadiness(payload, response.ok);
    if (!response.ok && !silent) {
      setStatus('运行矩阵存在失败项，请先看 /readyz。', true);
    }
  } catch (error) {
    state.readiness = null;
    renderReadiness(null);
    if (!silent) {
      setStatus(error.message || '读取 /readyz 失败', true);
    }
  }
}

function applyFilters() {
  const keyword = els.searchInput.value.trim().toLowerCase();
  const status = els.statusFilter.value;
  state.filtered = state.accounts.filter((account) => {
    const effectiveStatus = getEffectiveStatus(account);
    const matchesStatus = status === 'all' || effectiveStatus === status;
    const proxy = account.proxy_url || '';
    const haystack = `${account.name} ${account.pool} ${account.id} ${proxy} ${effectiveStatus}`.toLowerCase();
    const matchesKeyword = !keyword || haystack.includes(keyword);
    return matchesStatus && matchesKeyword;
  });

  if (state.filtered.length && !state.filtered.some((item) => item.id === state.selectedId)) {
    state.selectedId = state.filtered[0].id;
  }
  if (!state.filtered.length) {
    state.selectedId = null;
  }

  renderSummary(state.accounts);
  renderTable(state.filtered);
  renderInspector(findSelectedAccount());
}

function renderSummary(accounts) {
  const summary = buildSummary(accounts);
  const cards = [
    ['总账号', summary.total, '当前真实号池总量'],
    ['可调度', summary.active, 'active 且未隔离'],
    ['已停用', summary.disabled, 'disabled / 非活跃池'],
    ['隔离态', summary.isolated, '需要人工复核'],
    ['代理数', summary.proxies, '当前已接入的唯一 proxy'],
    ['成功率', summary.requests ? `${summary.successRate}%` : '--', summary.requests ? `${summary.successes}/${summary.requests}` : '暂无请求样本'],
  ];

  els.statsGrid.innerHTML = cards
    .map(([label, value, meta]) => `
      <article class="summary-card">
        <span>${escapeHTML(label)}</span>
        <strong>${escapeHTML(String(value))}</strong>
        <small>${escapeHTML(String(meta))}</small>
      </article>
    `)
    .join('');

  els.boardHeadline.textContent = summary.total
    ? `当前展示 ${state.filtered.length} / ${summary.total} 个账号`
    : '等待加载账号';
  els.boardSummary.textContent = summary.total
    ? `可调度 ${summary.active} 个，停用 ${summary.disabled} 个，隔离 ${summary.isolated} 个；共 ${summary.pools} 个 pool，${summary.proxies} 个代理，当前并发 ${summary.inflight}。`
    : '先授权，再把真实号池拉进这块编排面板。';

  els.metaPools.textContent = summary.total ? `${summary.pools} 个` : '--';
  els.metaProxies.textContent = summary.total ? `${summary.proxies} 个` : '--';
  els.metaChecks.textContent = summary.total ? Number(summary.checked).toLocaleString() : '--';
  els.metaSuccessRate.textContent = summary.requests ? `${summary.successRate}%` : '--';
}

function renderReadiness(payload, isReady = false) {
  if (!payload) {
    renderRuntimeCard(els.runtimePostgresCard, els.runtimePostgresValue, els.runtimePostgresMeta, 'pending', '--', '等待 /readyz');
    renderRuntimeCard(els.runtimeRedisCard, els.runtimeRedisValue, els.runtimeRedisMeta, 'pending', '--', '等待 /readyz');
    renderRuntimeCard(els.runtimeUpstreamCard, els.runtimeUpstreamValue, els.runtimeUpstreamMeta, 'pending', '--', '等待 /readyz');
    renderRuntimeCard(els.runtimeSchedulerCard, els.runtimeSchedulerValue, els.runtimeSchedulerMeta, 'pending', '--', '等待 /readyz');
    els.readyBadge.textContent = '等待检查';
    els.readyBadge.className = 'badge subtle';
    els.readyHeadline.textContent = '尚未读取 /readyz';
    return;
  }

  const checks = payload.checks || {};
  const postgres = checks.postgres || {};
  const redis = checks.redis || {};
  const upstream = checks.upstream || {};
  const scheduler = checks.scheduler || {};
  const pgSummary = postgres.summary || {};

  renderRuntimeCard(
    els.runtimePostgresCard,
    els.runtimePostgresValue,
    els.runtimePostgresMeta,
    postgres.status || 'fail',
    postgres.status === 'ok' ? 'OK' : 'FAIL',
    postgres.status === 'ok'
      ? `${Number(pgSummary.total_accounts || pgSummary.TotalAccounts || 0)} 账号 · ${Number(pgSummary.checked_accounts || pgSummary.CheckedAccounts || 0)} 已检查`
      : (postgres.error || '数据库不可用'),
  );
  renderRuntimeCard(
    els.runtimeRedisCard,
    els.runtimeRedisValue,
    els.runtimeRedisMeta,
    redis.status || 'fail',
    redis.status === 'ok' ? 'OK' : 'FAIL',
    redis.status === 'ok' ? '锁与缓存正常' : (redis.error || 'Redis 不可用'),
  );
  renderRuntimeCard(
    els.runtimeUpstreamCard,
    els.runtimeUpstreamValue,
    els.runtimeUpstreamMeta,
    upstream.status || 'fail',
    upstream.http_status ? `HTTP ${upstream.http_status}` : (upstream.status === 'ok' ? 'OK' : 'FAIL'),
    upstream.status === 'ok' ? '上游文本入口可达' : (upstream.error || '上游探测失败'),
  );
  renderRuntimeCard(
    els.runtimeSchedulerCard,
    els.runtimeSchedulerValue,
    els.runtimeSchedulerMeta,
    scheduler.status || 'fail',
    scheduler.status === 'ok' ? 'OK' : 'FAIL',
    scheduler.status === 'ok'
      ? `${Number(scheduler.checked_accounts || 0)} / ${Number(scheduler.total_accounts || 0)} 已检查`
      : (scheduler.error || 'scheduler 尚未就绪'),
  );

  els.readyBadge.textContent = isReady ? 'READYZ PASS' : 'READYZ FAIL';
  els.readyBadge.className = isReady ? 'badge' : 'badge subtle';
  els.readyHeadline.textContent = isReady ? '运行态已达到可测试' : '运行态仍有失败项';
}

function renderRuntimeCard(card, valueEl, metaEl, stateName, value, meta) {
  card.dataset.state = stateName || 'pending';
  valueEl.textContent = value || '--';
  metaEl.textContent = meta || '未提供明细';
}

function renderTable(accounts) {
  els.accountTableBody.innerHTML = '';
  const hasRows = accounts.length > 0;
  els.tableEmpty.classList.toggle('hidden', hasRows);
  if (!hasRows) {
    return;
  }

  const rows = accounts.map((account) => {
    const effectiveStatus = getEffectiveStatus(account);
    const row = document.createElement('tr');
    row.className = 'account-row';
    if (account.id === state.selectedId) {
      row.classList.add('active');
    }
    row.innerHTML = `
      <td>
        <div class="row-name">
          <strong>${escapeHTML(account.name)}</strong>
          <span class="row-id">${escapeHTML(account.id)}</span>
        </div>
      </td>
      <td class="mono">${escapeHTML(account.pool || '未分组')}</td>
      <td>
        <div class="row-name">
          <strong>${escapeHTML(proxyHost(account.proxy_url))}</strong>
          <span class="row-meta">${escapeHTML(detectProxyMode(account.proxy_url))}</span>
        </div>
      </td>
      <td><span class="status-chip ${escapeHTML(effectiveStatus)}">${escapeHTML(effectiveStatus)}</span></td>
      <td class="mono">${formatNumber(account.checked_count)}</td>
      <td class="mono">${formatNumber(account.success_count)}</td>
      <td class="mono">${formatNumber(account.request_count)}</td>
      <td class="mono">${formatNumber(account.in_flight)}</td>
      <td class="mono">${escapeHTML(formatTime(account.last_checked_at))}</td>
    `;
    row.addEventListener('click', () => {
      state.selectedId = account.id;
      renderTable(state.filtered);
      renderInspector(account);
    });
    return row;
  });

  rows.forEach((row) => els.accountTableBody.appendChild(row));
}

function renderInspector(account) {
  if (!account) {
    els.detailTitle.textContent = '未选中账号';
    els.detailStatusBadge.textContent = 'IDLE';
    els.detailStatusBadge.className = 'badge subtle';
    els.detailId.textContent = '--';
    els.detailProxyMode.textContent = '--';
    els.detailLastUsed.textContent = '--';
    els.detailCreated.textContent = '--';
    els.detailMessage.textContent = '从中间列表选择一个账号，右侧会进入编辑态。';
    els.editId.value = '';
    els.editName.value = '';
    els.editPool.value = '';
    els.editStatus.value = 'active';
    els.editIsolated.checked = false;
    els.editProxyUrl.value = '';
    els.editAccessToken.value = '';
    els.editStatusText.dataset.error = 'false';
    els.editStatusText.textContent = '后端不会把旧 token 再回显到前端。';
    return;
  }

  const effectiveStatus = getEffectiveStatus(account);
  els.detailTitle.textContent = account.name;
  els.detailStatusBadge.textContent = effectiveStatus.toUpperCase();
  els.detailStatusBadge.className = effectiveStatus === 'active' ? 'badge' : 'badge subtle';
  els.detailId.textContent = account.id;
  els.detailProxyMode.textContent = `${detectProxyMode(account.proxy_url)} · ${proxyHost(account.proxy_url)}`;
  els.detailLastUsed.textContent = formatTime(account.last_used_at);
  els.detailCreated.textContent = formatTime(account.created_at);
  els.detailMessage.textContent = account.last_error
    ? `最近错误：${account.last_error}`
    : `${statusCopy(effectiveStatus)}；checked=${formatNumber(account.checked_count)}，request=${formatNumber(account.request_count)}。`;

  els.editId.value = account.id;
  els.editName.value = account.name || '';
  els.editPool.value = account.pool || '';
  els.editStatus.value = account.status || 'active';
  els.editIsolated.checked = Boolean(account.isolated);
  els.editProxyUrl.value = account.proxy_url || '';
  els.editAccessToken.value = '';
  els.editStatusText.dataset.error = 'false';
  els.editStatusText.textContent = '留空不轮换 token；保存时只提交你当前修改的字段。';
}

async function handleCreate(event) {
  event.preventDefault();
  const form = new FormData(els.createForm);
  const payload = {
    name: String(form.get('name') || '').trim(),
    pool: String(form.get('pool') || '').trim(),
    access_token: String(form.get('access_token') || '').trim(),
    proxy_url: String(form.get('proxy_url') || '').trim() || null,
  };
  try {
    els.createStatus.dataset.error = 'false';
    els.createStatus.textContent = '正在创建账号...';
    const response = await fetch('/v1/admin/accounts', {
      method: 'POST',
      headers: adminHeaders(),
      body: JSON.stringify(payload),
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || '创建失败');
    }
    els.createForm.reset();
    els.createStatus.textContent = `账号 ${result.name} 已写入。`;
    await loadAccounts(true);
  } catch (error) {
    els.createStatus.dataset.error = 'true';
    els.createStatus.textContent = error.message || '创建失败';
  }
}

async function handleEditSave(event) {
  event.preventDefault();
  const accountID = els.editId.value.trim();
  if (!accountID) {
    els.editStatusText.dataset.error = 'true';
    els.editStatusText.textContent = '请先从列表中选择一个账号。';
    return;
  }
  const payload = {
    name: els.editName.value.trim(),
    pool: els.editPool.value.trim(),
    status: els.editStatus.value,
    isolated: els.editIsolated.checked,
    proxy_url: els.editProxyUrl.value.trim() || null,
    access_token: els.editAccessToken.value.trim(),
  };
  try {
    els.editStatusText.dataset.error = 'false';
    els.editStatusText.textContent = '正在保存修改...';
    const response = await fetch(`/v1/admin/accounts/${accountID}`, {
      method: 'PATCH',
      headers: adminHeaders(),
      body: JSON.stringify(payload),
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.error || '保存失败');
    }
    els.editAccessToken.value = '';
    els.editStatusText.textContent = `账号 ${result.name} 已更新。`;
    await loadAccounts(true);
  } catch (error) {
    els.editStatusText.dataset.error = 'true';
    els.editStatusText.textContent = error.message || '保存失败';
  }
}

function buildSummary(accounts) {
  const pools = new Set();
  const proxies = new Set();
  let checked = 0;
  let requests = 0;
  let successes = 0;
  let inflight = 0;

  accounts.forEach((item) => {
    pools.add(item.pool || '未分组');
    if (item.proxy_url) proxies.add(item.proxy_url);
    checked += Number(item.checked_count || 0);
    requests += Number(item.request_count || 0);
    successes += Number(item.success_count || 0);
    inflight += Number(item.in_flight || 0);
  });

  return {
    total: accounts.length,
    active: accounts.filter((item) => getEffectiveStatus(item) === 'active').length,
    disabled: accounts.filter((item) => getEffectiveStatus(item) === 'disabled').length,
    isolated: accounts.filter((item) => getEffectiveStatus(item) === 'isolated').length,
    checked,
    requests,
    successes,
    inflight,
    pools: pools.size,
    proxies: proxies.size,
    successRate: requests ? Math.round((successes / requests) * 100) : 0,
  };
}

function getEffectiveStatus(account) {
  if (account.isolated || account.status === 'isolated') {
    return 'isolated';
  }
  return account.status || 'unknown';
}

function formatTime(value) {
  if (!value) return '未记录';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '未记录';
  return `${date.getMonth() + 1}/${String(date.getDate()).padStart(2, '0')} ${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`;
}

function formatNumber(value) {
  return Number(value || 0).toLocaleString();
}

function detectProxyMode(proxyURL) {
  if (!proxyURL) return 'DIRECT';
  const normalized = String(proxyURL).toLowerCase();
  if (normalized.startsWith('socks5://')) return 'SOCKS5';
  if (normalized.startsWith('http://') || normalized.startsWith('https://')) return 'HTTP';
  return 'CUSTOM';
}

function proxyHost(proxyURL) {
  if (!proxyURL) return 'direct';
  try {
    const parsed = new URL(proxyURL);
    return parsed.host;
  } catch (_) {
    return String(proxyURL).replace(/^.+@/, '');
  }
}

function statusCopy(status) {
  switch (status) {
    case 'active':
      return '当前可调度';
    case 'limited':
      return '当前受上游限流影响';
    case 'cooling':
      return '当前处于冷却区';
    case 'disabled':
      return '当前已停用';
    case 'isolated':
      return '当前处于隔离态';
    default:
      return '当前状态未知';
  }
}

function findSelectedAccount() {
  return state.accounts.find((item) => item.id === state.selectedId) || null;
}

function setStatus(message, isError = false) {
  els.authStatus.dataset.error = isError ? 'true' : 'false';
  els.authStatus.textContent = message;
}

function escapeHTML(value) {
  return String(value)
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}
