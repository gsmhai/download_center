(() => {
  const state = {
    domain: location.host || 'gsmhai.bbroot.com',
    siteTitle: '软件下载中心',
    view: 'public',        // 'public' | 'login' | 'admin'
    authenticated: false,
    username: '',
    adminTab: 'manage',    // 'manage' | 'upload' | 'traffic' | 'github'
    uploadMode: 'update',  // 'update' | 'new'
    category: '全部',
    search: '',
    adminSearch: '',
    publicSoftware: [],
    adminSoftware: [],
    ciInfo: null,
    tokenVisible: false,
    activeModalSoft: null,
    expandedNotes: new Set(),
    expandedHistory: new Set(),
    expandedHistoryAll: new Set(),
    expandedVerNotes: new Set(),
    expandedVerVerify: new Set(),
  };

  const HISTORY_PAGE_SIZE = 5;
  const CHEVRON_SVG = `<svg class="chevron-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg>`;

  const $ = (id) => document.getElementById(id);

  // ===== Utilities =====
  function esc(str) {
    return String(str ?? '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function fmtBytes(bytes) {
    const b = Number(bytes) || 0;
    if (b < 1024) return `${b} B`;
    if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
    if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(1)} MB`;
    return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }

  function fmtDate(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }

  function fmtDateTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  }

  function fmtDateTimeShort(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  function fmtCount(n) {
    return (Number(n) || 0).toLocaleString('zh-CN');
  }

  function buildVerifyLinuxCmd(sha, filename) {
    const safeLine = `${sha}  ${filename}`.replace(/'/g, `'\\''`);
    return `echo '${safeLine}' | sha256sum -c -`;
  }

  function buildVerifyPowerShellCmd(sha, filename) {
    const safeFile = String(filename || '').replace(/[`"$]/g, '');
    return `(Get-FileHash -LiteralPath ".\\${safeFile}" -Algorithm SHA256).Hash -eq "${String(sha || '').toUpperCase()}"`;
  }

  function baseOrigin() {
    if (location.protocol === 'http:' || location.protocol === 'https:') {
      return location.origin;
    }
    return `https://${state.domain}`;
  }

  let toastTimer = null;
  function showToast(msg) {
    const el = $('toast');
    $('toast-text').textContent = msg;
    el.classList.remove('hidden');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.add('hidden'), 2400);
  }

  async function copyText(text, label) {
    try {
      await navigator.clipboard.writeText(text);
      showToast(`已复制${label}`);
    } catch {
      const ta = document.createElement('textarea');
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      document.body.removeChild(ta);
      showToast(`已复制${label}`);
    }
  }

  async function apiJSON(url, opts = {}) {
    const res = await fetch(url, {
      credentials: 'same-origin',
      ...opts,
    });
    const data = await res.json().catch(() => ({}));
    if (res.status === 401 && url.startsWith('/api/admin/')) {
      state.authenticated = false;
      state.username = '';
      setView('login');
      throw new Error(data.error || '登录已过期，请重新登录');
    }
    if (!res.ok) {
      throw new Error(data.error || `请求失败 (${res.status})`);
    }
    return data;
  }

  // ===== Theme =====
  function initTheme() {
    const saved = localStorage.getItem('dc_theme');
    if (saved === 'dark' || saved === 'light') {
      document.documentElement.setAttribute('data-theme', saved);
    }
    $('btn-theme').addEventListener('click', () => {
      const cur = document.documentElement.getAttribute('data-theme');
      const preferDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
      const next = cur ? (cur === 'dark' ? 'light' : 'dark') : (preferDark ? 'light' : 'dark');
      document.documentElement.setAttribute('data-theme', next);
      localStorage.setItem('dc_theme', next);
    });
  }

  // ===== Navigation & Header =====
  function renderHeader() {
    $('site-title').textContent = state.siteTitle;
    $('site-domain').textContent = state.domain;
    $('footer-domain').textContent = state.domain;
    document.title = `${state.siteTitle} · ${state.domain}`;

    const el = $('header-actions');
    if (!state.authenticated) {
      if (state.view === 'login') {
        el.innerHTML = `<button class="btn btn-sm" id="nav-to-public" type="button">返回下载页</button>`;
        $('nav-to-public').onclick = () => setView('public');
      } else {
        el.innerHTML = `<button class="btn btn-sm" id="nav-to-login" type="button">登录</button>`;
        $('nav-to-login').onclick = () => setView('login');
      }
    } else {
      el.innerHTML = `
        <span class="muted text-xs mono">${esc(state.username)}</span>
        ${state.view === 'admin'
          ? `<button class="btn btn-sm" id="nav-to-public" type="button">前台下载页</button>`
          : `<button class="btn btn-primary btn-sm" id="nav-to-admin" type="button">后台管理</button>`}
        <button class="btn btn-sm btn-danger" id="nav-logout" type="button">退出</button>
      `;
      const pubBtn = $('nav-to-public');
      const admBtn = $('nav-to-admin');
      if (pubBtn) pubBtn.onclick = () => setView('public');
      if (admBtn) admBtn.onclick = () => setView('admin');
      $('nav-logout').onclick = handleLogout;
    }
  }

  async function setView(view) {
    if (view === 'admin' && !state.authenticated) {
      view = 'login';
    }
    state.view = view;
    $('view-public').classList.toggle('hidden', view !== 'public');
    $('view-login').classList.toggle('hidden', view !== 'login');
    $('view-admin').classList.toggle('hidden', view !== 'admin');
    renderHeader();

    if (view === 'public') {
      await loadPublicCatalog();
    } else if (view === 'login') {
      $('login-error').classList.add('hidden');
      setTimeout(() => $('login-pass').focus(), 50);
    } else if (view === 'admin') {
      await loadAdminView();
    }
  }

  // ===== Public View =====
  async function loadPublicCatalog() {
    try {
      const data = await apiJSON('/api/public/catalog');
      state.publicSoftware = data.software || [];
      renderPublic();
    } catch (err) {
      showToast(err.message);
    }
  }

  function renderHistoryPanelInner(s) {
    const total = s.versions.length;
    const showAll = state.expandedHistoryAll.has(s.id);
    const visibleVersions = showAll ? s.versions : s.versions.slice(0, HISTORY_PAGE_SIZE);
    const hiddenCount = total - visibleVersions.length;

    return `
      <div class="vh-head">
        <div class="vh-title-row">
          <span class="vh-title">版本历史与校验信息</span>
          <span class="tag muted-tag mono">共 ${total} 个版本</span>
        </div>
        <button class="btn btn-ghost vh-btn" data-copy-sums="${esc(s.id)}" type="button">复制 SHA256SUMS</button>
      </div>
      <div class="vh-timeline">
        ${visibleVersions.map((v, idx) => {
          const isLatest = idx === 0;
          const vKey = `${s.id}::${v.id}`;
          const notes = (v.notes || '').trim();
          const showVerify = state.expandedVerVerify.has(vKey);
          const showNotes = state.expandedVerNotes.has(vKey);
          const dlHref = `/dl/${encodeURIComponent(v.filename)}`;
          const linuxCmd = buildVerifyLinuxCmd(v.sha256, v.filename);
          const psCmd = buildVerifyPowerShellCmd(v.sha256, v.filename);
          return `
            <div class="vh-item ${isLatest ? 'is-latest' : ''}">
              <div class="vh-rail" aria-hidden="true">
                <span class="vh-dot"></span>
                <span class="vh-line"></span>
              </div>
              <div class="vh-card">
                <div class="vh-top">
                  <div class="vh-info">
                    <div class="vh-ver-line">
                      <span class="vh-ver mono">${esc(v.version)}</span>
                      ${isLatest ? `<span class="tag primary-tag">最新</span>` : ''}
                      <span class="muted text-xs" title="${esc(fmtDateTime(v.created_at))}">${fmtDateTimeShort(v.created_at)}</span>
                    </div>
                    <div class="vh-file-meta mono">
                      <span class="vh-filename">${esc(v.filename)}</span>
                      <span>·</span>
                      <span>${fmtBytes(v.size)}</span>
                    </div>
                  </div>
                  <div class="vh-actions">
                    <a class="btn vh-btn vh-btn-dl" href="${dlHref}">下载</a>
                    <button class="btn btn-ghost vh-btn" data-copy-file="${esc(v.filename)}" type="button">直链</button>
                    <button class="btn btn-ghost vh-btn" data-copy-curl="${esc(v.filename)}" type="button">curl</button>
                  </div>
                </div>

                <div class="vh-sha-bar">
                  <span class="vh-sha-label mono">SHA-256</span>
                  <code class="vh-sha-val mono">${esc(v.sha256 || '未生成')}</code>
                  <div class="vh-sha-actions">
                    ${v.sha256 ? `<button class="link-btn" data-copy-sha="${esc(v.sha256)}" type="button">复制</button>` : ''}
                    ${v.sha256 ? `<button class="vh-inline-toggle" data-toggle-verify="${esc(vKey)}" data-sw-id="${esc(s.id)}" aria-expanded="${showVerify}" type="button">校验命令${CHEVRON_SVG}</button>` : ''}
                  </div>
                </div>

                ${v.sha256 && showVerify ? `
                  <div class="vh-sub-box">
                    <div class="vh-cmd-row">
                      <div class="vh-cmd-head">
                        <span>Linux / macOS (sha256sum)</span>
                        <button class="link-btn" data-copy-text="${esc(linuxCmd)}" data-copy-label=" sha256sum 校验命令" type="button">复制</button>
                      </div>
                      <code class="vh-cmd-code mono">${esc(linuxCmd)}</code>
                    </div>
                    <div class="vh-cmd-row">
                      <div class="vh-cmd-head">
                        <span>Windows (PowerShell)</span>
                        <button class="link-btn" data-copy-text="${esc(psCmd)}" data-copy-label=" PowerShell 校验命令" type="button">复制</button>
                      </div>
                      <code class="vh-cmd-code mono">${esc(psCmd)}</code>
                    </div>
                  </div>
                ` : ''}

                ${notes ? `
                  <div class="vh-extras-bar">
                    <button class="vh-inline-toggle" data-toggle-ver-notes="${esc(vKey)}" data-sw-id="${esc(s.id)}" aria-expanded="${showNotes}" type="button">${showNotes ? '收起更新说明' : '查看更新说明'}${CHEVRON_SVG}</button>
                  </div>
                  ${showNotes ? `<div class="vh-sub-box"><div class="vh-notes-text">${esc(notes)}</div></div>` : ''}
                ` : ''}
              </div>
            </div>
          `;
        }).join('')}
      </div>
      ${total > HISTORY_PAGE_SIZE ? `
        <div class="vh-more-wrap">
          <button class="btn btn-ghost vh-btn" data-toggle-history-all="${esc(s.id)}" type="button">
            ${showAll ? `收起部分版本（仅显示最近 ${HISTORY_PAGE_SIZE} 个）` : `显示其余 ${hiddenCount} 个历史版本`}
          </button>
        </div>
      ` : ''}
    `;
  }

  function bindHistoryPanelEvents(panelEl) {
    panelEl.querySelectorAll('[data-copy-file]').forEach((btn) => {
      btn.onclick = () => copyText(`${baseOrigin()}/dl/${encodeURIComponent(btn.dataset.copyFile)}`, '下载直链');
    });
    panelEl.querySelectorAll('[data-copy-curl]').forEach((btn) => {
      btn.onclick = () => copyText(`curl -C - -fLO "${baseOrigin()}/dl/${encodeURIComponent(btn.dataset.copyCurl)}"`, ' curl 命令');
    });
    panelEl.querySelectorAll('[data-copy-sha]').forEach((btn) => {
      btn.onclick = () => copyText(btn.dataset.copySha, ' SHA-256 校验值');
    });
    panelEl.querySelectorAll('[data-copy-text]').forEach((btn) => {
      btn.onclick = () => copyText(btn.dataset.copyText, btn.dataset.copyLabel || '内容');
    });
    panelEl.querySelectorAll('[data-copy-sums]').forEach((btn) => {
      btn.onclick = () => {
        const s = state.publicSoftware.find((x) => x.id === btn.dataset.copySums);
        if (!s) return;
        const lines = s.versions
          .filter((v) => v.sha256)
          .map((v) => `${v.sha256}  ${v.filename}`)
          .join('\n');
        if (!lines) {
          showToast('暂无可复制的校验值');
          return;
        }
        copyText(lines, ' SHA256SUMS');
      };
    });
    panelEl.querySelectorAll('[data-toggle-verify]').forEach((btn) => {
      btn.onclick = () => {
        const key = btn.dataset.toggleVerify;
        const swId = btn.dataset.swId;
        if (state.expandedVerVerify.has(key)) state.expandedVerVerify.delete(key);
        else state.expandedVerVerify.add(key);
        rerenderHistoryPanel(swId);
      };
    });
    panelEl.querySelectorAll('[data-toggle-ver-notes]').forEach((btn) => {
      btn.onclick = () => {
        const key = btn.dataset.toggleVerNotes;
        const swId = btn.dataset.swId;
        if (state.expandedVerNotes.has(key)) state.expandedVerNotes.delete(key);
        else state.expandedVerNotes.add(key);
        rerenderHistoryPanel(swId);
      };
    });
    panelEl.querySelectorAll('[data-toggle-history-all]').forEach((btn) => {
      btn.onclick = () => {
        const swId = btn.dataset.toggleHistoryAll;
        if (state.expandedHistoryAll.has(swId)) state.expandedHistoryAll.delete(swId);
        else state.expandedHistoryAll.add(swId);
        rerenderHistoryPanel(swId);
      };
    });
  }

  function rerenderHistoryPanel(swId) {
    const s = state.publicSoftware.find((x) => x.id === swId);
    if (!s) return;
    const card = Array.from(document.querySelectorAll('[data-sw-card]'))
      .find((el) => el.dataset.swCard === swId);
    if (!card) return;
    const panel = card.querySelector('.sw-history-panel');
    if (!panel) return;
    panel.innerHTML = renderHistoryPanelInner(s);
    bindHistoryPanelEvents(panel);
  }

  function updateNotesOverflow() {
    document.querySelectorAll('.sw-notes-box').forEach((box) => {
      const swId = box.dataset.notesBox;
      const textEl = box.querySelector('.sw-notes-text');
      const actionsEl = box.querySelector('.sw-notes-actions');
      const btn = box.querySelector('.sw-notes-toggle');
      if (!textEl || !actionsEl || !btn) return;

      const isExpanded = state.expandedNotes.has(swId);
      box.classList.toggle('is-expanded', isExpanded);
      textEl.classList.toggle('is-clamped', !isExpanded);

      if (isExpanded) {
        box.classList.add('is-overflowing');
        actionsEl.classList.remove('hidden');
        btn.setAttribute('aria-expanded', 'true');
        btn.innerHTML = `收起${CHEVRON_SVG}`;
        return;
      }

      const overflowing = textEl.scrollHeight > textEl.clientHeight + 2;
      box.classList.toggle('is-overflowing', overflowing);
      actionsEl.classList.toggle('hidden', !overflowing);
      btn.setAttribute('aria-expanded', 'false');
      btn.innerHTML = `显示更多${CHEVRON_SVG}`;
    });
  }

  function renderPublic() {
    const cats = ['全部', ...Array.from(new Set(state.publicSoftware.map((s) => s.category)))];
    if (!cats.includes(state.category)) state.category = '全部';

    const tabsEl = $('category-tabs');
    tabsEl.innerHTML = cats.map((cat) => {
      const count = cat === '全部'
        ? state.publicSoftware.length
        : state.publicSoftware.filter((s) => s.category === cat).length;
      const active = state.category === cat ? 'active' : '';
      return `<button class="cat-pill ${active}" data-cat="${esc(cat)}" type="button">${esc(cat)} ${count}</button>`;
    }).join('');
    tabsEl.querySelectorAll('.cat-pill').forEach((btn) => {
      btn.onclick = () => {
        state.category = btn.dataset.cat;
        renderPublic();
      };
    });

    const q = state.search.trim().toLowerCase();
    const filtered = state.publicSoftware.filter((s) => {
      if (state.category !== '全部' && s.category !== state.category) return false;
      if (q) {
        const latest = s.versions[0] || {};
        const hay = `${s.name} ${s.id} ${s.category} ${s.description} ${latest.version || ''} ${latest.filename || ''}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const listEl = $('software-list');
    const emptyEl = $('empty-state');

    if (filtered.length === 0) {
      listEl.innerHTML = '';
      emptyEl.classList.remove('hidden');
      const hasFilter = state.publicSoftware.length > 0 && (state.search || state.category !== '全部');
      $('empty-title').textContent = hasFilter ? '没有找到匹配的软件' : '暂无已发布的软件';
      $('empty-desc').textContent = hasFilter
        ? '请尝试更换关键词或切换回「全部」分类。'
        : '管理员登录后可手动上传安装包，或通过 GitHub Actions 自动推送发布。';
      $('btn-reset-filter').classList.toggle('hidden', !hasFilter);
      return;
    }

    emptyEl.classList.add('hidden');
    listEl.innerHTML = filtered.map((s) => {
      const latest = s.versions[0];
      const dlHref = `/dl/${encodeURIComponent(latest.filename)}`;
      const notesText = (latest.notes || '').trim();
      const notesExpanded = state.expandedNotes.has(s.id);
      const historyExpanded = state.expandedHistory.has(s.id);

      return `
        <article class="card sw-card ${historyExpanded ? 'is-history-open' : ''}" data-sw-card="${esc(s.id)}">
          <div class="sw-main">
            <div class="sw-left">
              <div class="sw-icon" aria-hidden="true">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z"/>
                  <path d="M3.27 6.96 12 12.01l8.73-5.05M12 22.08V12"/>
                </svg>
              </div>
              <div class="sw-info">
                <div class="title-row">
                  <h2 class="sw-name">${esc(s.name)}</h2>
                  <span class="tag mono">${esc(latest.version)}</span>
                  <span class="tag muted-tag">${esc(s.category)}</span>
                </div>
                <p class="sw-desc">${esc(s.description)}</p>
                <div class="sw-meta mono">
                  <span>${esc(latest.filename)}</span>
                  <span>·</span>
                  <span>${fmtBytes(latest.size)}</span>
                  <span>·</span>
                  <span>更新于 ${fmtDate(latest.created_at)}</span>
                </div>
              </div>
            </div>

            <div class="sw-actions">
              <a class="btn btn-primary" href="${dlHref}">立即下载</a>
              <div class="sw-sub-actions">
                <button class="btn btn-ghost btn-sm" data-copy-file="${esc(latest.filename)}" type="button">复制直链</button>
                <button class="btn btn-ghost btn-sm" data-detail-id="${esc(s.id)}" type="button">详情</button>
              </div>
            </div>
          </div>

          <div class="sw-foot">
            <div class="sw-foot-head">
              <span class="sw-foot-label">最新更新${latest.version ? ` · <span class="mono">${esc(latest.version)}</span>` : ''}</span>
              <button class="sw-history-toggle" data-toggle-history="${esc(s.id)}" aria-expanded="${historyExpanded}" type="button">
                <span>校验值与历史版本 (${s.versions.length})</span>${CHEVRON_SVG}
              </button>
            </div>
            ${notesText ? `
              <div class="sw-notes-box ${notesExpanded ? 'is-expanded is-overflowing' : ''}" data-notes-box="${esc(s.id)}">
                <div class="sw-notes-text-wrap">
                  <div class="sw-notes-text ${notesExpanded ? '' : 'is-clamped'}">${esc(notesText)}</div>
                </div>
                <div class="sw-notes-actions ${notesExpanded ? '' : 'hidden'}">
                  <button class="sw-notes-toggle" data-toggle-notes="${esc(s.id)}" aria-expanded="${notesExpanded}" type="button">${notesExpanded ? `收起${CHEVRON_SVG}` : `显示更多${CHEVRON_SVG}`}</button>
                </div>
              </div>
            ` : `
              <div class="sw-foot-empty">支持 HTTP 断点续传与 SHA-256 完整性校验 · 暂无更新说明</div>
            `}
          </div>

          <div class="sw-history-panel ${historyExpanded ? '' : 'hidden'}">
            ${historyExpanded ? renderHistoryPanelInner(s) : ''}
          </div>
        </article>
      `;
    }).join('');

    listEl.querySelectorAll('.sw-actions [data-copy-file]').forEach((btn) => {
      btn.onclick = () => copyText(`${baseOrigin()}/dl/${encodeURIComponent(btn.dataset.copyFile)}`, '下载直链');
    });
    listEl.querySelectorAll('[data-detail-id]').forEach((btn) => {
      btn.onclick = () => openDetailModal(btn.dataset.detailId);
    });
    listEl.querySelectorAll('[data-toggle-notes]').forEach((btn) => {
      btn.onclick = () => {
        const swId = btn.dataset.toggleNotes;
        if (state.expandedNotes.has(swId)) state.expandedNotes.delete(swId);
        else state.expandedNotes.add(swId);
        updateNotesOverflow();
      };
    });
    listEl.querySelectorAll('[data-toggle-history]').forEach((btn) => {
      btn.onclick = () => {
        const swId = btn.dataset.toggleHistory;
        const card = btn.closest('.sw-card');
        const panel = card ? card.querySelector('.sw-history-panel') : null;
        const s = state.publicSoftware.find((x) => x.id === swId);
        if (!card || !panel || !s) return;

        const willOpen = !state.expandedHistory.has(swId);
        if (willOpen) {
          state.expandedHistory.add(swId);
          panel.innerHTML = renderHistoryPanelInner(s);
          bindHistoryPanelEvents(panel);
        } else {
          state.expandedHistory.delete(swId);
          panel.innerHTML = '';
        }
        panel.classList.toggle('hidden', !willOpen);
        card.classList.toggle('is-history-open', willOpen);
        btn.setAttribute('aria-expanded', String(willOpen));
      };
    });
    listEl.querySelectorAll('.sw-history-panel').forEach((panel) => {
      if (!panel.classList.contains('hidden')) {
        bindHistoryPanelEvents(panel);
      }
    });

    updateNotesOverflow();
    requestAnimationFrame(updateNotesOverflow);
  }

  function openDetailModal(softId) {
    const s = state.publicSoftware.find((x) => x.id === softId);
    if (!s || !s.versions.length) return;
    state.activeModalSoft = s;
    const latest = s.versions[0];
    const dlUrl = `${baseOrigin()}/dl/${encodeURIComponent(latest.filename)}`;
    const latestUrl = `${baseOrigin()}/dl/latest/${encodeURIComponent(s.id)}`;

    $('m-name').textContent = s.name;
    $('m-ver').textContent = latest.version;
    $('m-cat').textContent = s.category;
    $('m-meta').textContent = `${latest.filename} · ${fmtBytes(latest.size)} · ${fmtDateTime(latest.created_at)}`;
    $('m-desc').textContent = s.description;
    $('m-latest-url').textContent = latestUrl;
    $('m-curl').textContent = `curl -C - -fLO "${dlUrl}"`;
    $('m-sha').textContent = latest.sha256;
    $('m-notes').textContent = latest.notes || '暂无更新说明';
    $('m-dl-link').href = `/dl/${encodeURIComponent(latest.filename)}`;

    $('detail-modal').classList.remove('hidden');
  }

  // ===== Auth =====
  async function handleLogin(e) {
    e.preventDefault();
    const errEl = $('login-error');
    const btn = $('btn-login-submit');
    errEl.classList.add('hidden');
    btn.disabled = true;
    btn.textContent = '登录中...';

    try {
      const data = await apiJSON('/api/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          username: $('login-user').value.trim(),
          password: $('login-pass').value,
        }),
      });
      state.authenticated = true;
      state.username = data.username || 'admin';
      $('login-pass').value = '';
      showToast('登录成功');
      await setView('admin');
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove('hidden');
    } finally {
      btn.disabled = false;
      btn.textContent = '登录后台';
    }
  }

  async function handleLogout() {
    try {
      await apiJSON('/api/auth/logout', { method: 'POST' });
    } catch { /* ignore */ }
    state.authenticated = false;
    state.username = '';
    showToast('已退出登录');
    await setView('public');
  }

  // ===== Admin Dashboard =====
  async function loadAdminView() {
    switchAdminTab(state.adminTab);
  }

  async function switchAdminTab(tab) {
    state.adminTab = tab;
    document.querySelectorAll('.tab-btn').forEach((b) => {
      b.classList.toggle('active', b.dataset.atab === tab);
    });
    ['manage', 'upload', 'traffic', 'github'].forEach((t) => {
      $('admin-sub-' + t).classList.toggle('hidden', t !== tab);
    });

    if (tab === 'manage' || tab === 'upload') {
      await loadAdminSoftware();
      if (tab === 'upload') populateUploadSelector();
    } else if (tab === 'traffic') {
      await loadTraffic();
    } else if (tab === 'github') {
      await loadCIInfo();
    }
  }

  async function loadAdminSoftware() {
    try {
      const data = await apiJSON('/api/admin/software');
      state.adminSoftware = data.software || [];
      renderAdminSoftware();
    } catch (err) {
      showToast(err.message);
    }
  }

  function renderAdminSoftware() {
    const el = $('admin-software-list');
    const summaryEl = $('admin-manage-summary');
    if (state.adminSoftware.length === 0) {
      if (summaryEl) summaryEl.textContent = '';
      el.innerHTML = `<div class="empty-card"><div class="empty-title">还没有上传任何软件</div><div class="empty-desc">点击右上角「+ 手动上传」或配置「GitHub 自动推送」发布 sap-tool。</div></div>`;
      return;
    }

    const totalVersions = state.adminSoftware.reduce((sum, s) => sum + (s.versions?.length || 0), 0);
    const totalActiveDownloads = state.adminSoftware.reduce((sum, s) => sum + (Number(s.download_count) || 0), 0);
    const totalLifetimeDownloads = state.adminSoftware.reduce((sum, s) => sum + (Number(s.total_download_count ?? s.download_count) || 0), 0);
    if (summaryEl) {
      summaryEl.textContent = `共 ${state.adminSoftware.length} 个软件 · ${totalVersions} 个版本 · 累计下载 ${fmtCount(totalActiveDownloads)} 次`;
      summaryEl.title = totalLifetimeDownloads > totalActiveDownloads
        ? `按下载请求统计（含 206 续传）；含已删除历史版本共 ${fmtCount(totalLifetimeDownloads)} 次`
        : '按下载请求统计（含 206 续传）';
    }

    const q = state.adminSearch.trim().toLowerCase();
    const visibleSoftware = q
      ? state.adminSoftware.filter((s) => {
          const swHay = `${s.name} ${s.id} ${s.category} ${s.description || ''}`.toLowerCase();
          if (swHay.includes(q)) return true;
          return (s.versions || []).some((v) =>
            `${v.version} ${v.filename} ${v.source || ''}`.toLowerCase().includes(q)
          );
        })
      : state.adminSoftware;

    if (visibleSoftware.length === 0) {
      el.innerHTML = `<div class="empty-card"><div class="empty-title">没有匹配的软件或版本</div><div class="empty-desc">请尝试更换筛选关键词或清空搜索框。</div></div>`;
      return;
    }

    el.innerHTML = visibleSoftware.map((s) => {
      const swCount = Number(s.download_count) || 0;
      const swBytes = Number(s.download_bytes) || 0;
      const swLifetime = Number(s.total_download_count ?? swCount) || 0;
      const swTitleParts = [`累计流量 ${fmtBytes(swBytes)}`, '按下载请求统计（含 206 续传）'];
      if (swLifetime > swCount) {
        swTitleParts.push(`另有已删除版本 ${fmtCount(swLifetime - swCount)} 次，历史总计 ${fmtCount(swLifetime)} 次`);
      }
      const swTitle = swTitleParts.join(' · ');

      return `
      <div class="admin-sw-block">
        <div class="admin-sw-head">
          <div class="title-row">
            <strong>${esc(s.name)}</strong>
            <span class="tag mono muted-tag">${esc(s.id)}</span>
            <span class="tag muted-tag">${esc(s.category)}</span>
            <span class="tag count-tag mono ${swCount > 0 ? '' : 'is-zero'}" title="${esc(swTitle)}">总下载 ${fmtCount(swCount)} 次</span>
            <span class="muted text-xs">共 ${s.versions.length} 个版本</span>
          </div>
          <div class="btn-group">
            <button class="btn btn-ghost btn-sm" data-copy-latest="${esc(s.id)}" type="button" title="复制固定最新版链接 /dl/latest/${esc(s.id)}">固定直链</button>
            <button class="btn btn-ghost btn-sm" data-edit-sw="${esc(s.id)}" type="button">编辑信息</button>
            <button class="btn btn-ghost btn-sm" data-quick-up="${esc(s.id)}" type="button">+ 发新版</button>
            <button class="btn btn-ghost btn-sm btn-danger" data-del-entire-sw="${esc(s.id)}" data-sw-name="${esc(s.name)}" data-ver-count="${s.versions.length}" type="button">删除软件</button>
          </div>
        </div>
        <div class="admin-ver-list divide-list">
          ${s.versions.map((v, idx) => {
            const verCount = Number(v.download_count) || 0;
            const verBytes = Number(v.download_bytes) || 0;
            const verTitle = `累计流量 ${fmtBytes(verBytes)} · 按下载请求统计（含 206 续传）`;
            return `
            <div class="admin-ver-row">
              <div class="title-row min-w-0">
                <span class="mono"><strong>${esc(v.version)}</strong></span>
                ${idx === 0 ? `<span class="tag primary-tag">最新版</span>` : ''}
                <span class="tag muted-tag">${esc(v.source || '手动上传')}</span>
                <span class="mono muted">${esc(v.filename)}</span>
                <span class="muted">· ${fmtBytes(v.size)} · ${fmtDateTime(v.created_at)}</span>
                <span class="tag count-tag mono ${verCount > 0 ? '' : 'is-zero'}" title="${esc(verTitle)}">下载 ${fmtCount(verCount)} 次</span>
              </div>
              <div class="btn-group">
                ${idx !== 0 ? `<button class="btn btn-sm" data-set-latest="${esc(s.id)}" data-rel="${esc(v.id)}" type="button">设为最新</button>` : ''}
                <button class="btn btn-sm" data-edit-ver="${esc(s.id)}" data-rel="${esc(v.id)}" type="button">编辑</button>
                <button class="btn btn-sm" data-copy-ver="${esc(v.filename)}" type="button">直链</button>
                <button class="btn btn-sm btn-danger" data-del-sw="${esc(s.id)}" data-rel="${esc(v.id)}" data-ver="${esc(v.version)}" type="button">删除</button>
              </div>
            </div>
          `;
          }).join('')}
        </div>
      </div>
    `;
    }).join('');

    el.querySelectorAll('[data-copy-latest]').forEach((b) => {
      b.onclick = () => copyText(`${baseOrigin()}/dl/latest/${encodeURIComponent(b.dataset.copyLatest)}`, '固定最新版链接');
    });
    el.querySelectorAll('[data-edit-sw]').forEach((b) => {
      b.onclick = () => openEditModal(b.dataset.editSw);
    });
    el.querySelectorAll('[data-edit-ver]').forEach((b) => {
      b.onclick = () => openEditVersionModal(b.dataset.editVer, b.dataset.rel);
    });
    el.querySelectorAll('[data-del-entire-sw]').forEach((b) => {
      b.onclick = async () => {
        const msg = `确定删除整个软件「${b.dataset.swName}」及其全部 ${b.dataset.verCount} 个版本吗？所有磁盘文件将被永久删除。`;
        if (!confirm(msg)) return;
        try {
          await apiJSON(`/api/admin/software/${encodeURIComponent(b.dataset.delEntireSw)}`, {
            method: 'DELETE',
          });
          showToast(`已删除软件 ${b.dataset.swName}`);
          await loadAdminSoftware();
        } catch (err) { showToast(err.message); }
      };
    });
    el.querySelectorAll('[data-quick-up]').forEach((b) => {
      b.onclick = () => {
        state.uploadMode = 'update';
        switchAdminTab('upload').then(() => {
          $('u-existing-id').value = b.dataset.quickUp;
        });
      };
    });
    el.querySelectorAll('[data-copy-ver]').forEach((b) => {
      b.onclick = () => copyText(`${baseOrigin()}/dl/${encodeURIComponent(b.dataset.copyVer)}`, '下载直链');
    });
    el.querySelectorAll('[data-set-latest]').forEach((b) => {
      b.onclick = async () => {
        try {
          await apiJSON(`/api/admin/software/${encodeURIComponent(b.dataset.setLatest)}/latest`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ release_id: b.dataset.rel }),
          });
          showToast('已设为最新版本');
          await loadAdminSoftware();
        } catch (err) { showToast(err.message); }
      };
    });
    el.querySelectorAll('[data-del-sw]').forEach((b) => {
      b.onclick = async () => {
        if (!confirm(`确定删除 ${b.dataset.delSw} 的 ${b.dataset.ver} 版本吗？磁盘文件也会一并删除。`)) return;
        try {
          await apiJSON(`/api/admin/software/${encodeURIComponent(b.dataset.delSw)}/versions/${encodeURIComponent(b.dataset.rel)}`, {
            method: 'DELETE',
          });
          showToast('已删除该版本');
          await loadAdminSoftware();
        } catch (err) { showToast(err.message); }
      };
    });
  }

  // ===== Upload =====
  function setUploadMode(mode) {
    if (mode === 'update' && state.adminSoftware.length === 0) {
      mode = 'new';
    }
    state.uploadMode = mode;
    $('mode-update').classList.toggle('active', mode === 'update');
    $('mode-new').classList.toggle('active', mode === 'new');
    $('field-existing-wrap').classList.toggle('hidden', mode !== 'update');
    $('field-new-wrap').classList.toggle('hidden', mode !== 'new');
    $('u-new-name').required = mode === 'new';
    $('u-new-cat').required = mode === 'new';
  }

  function populateUploadSelector() {
    const sel = $('u-existing-id');
    sel.innerHTML = state.adminSoftware.map((s) =>
      `<option value="${esc(s.id)}">${esc(s.name)}（当前最新：${esc(s.versions[0]?.version || '-')}）</option>`
    ).join('');
    setUploadMode(state.adminSoftware.length ? state.uploadMode : 'new');
  }

  function handleFileSelected(file) {
    if (!file) return;
    $('u-file-label').textContent = `已选择：${file.name} (${fmtBytes(file.size)})`;
    if (!$('u-filename').value.trim()) {
      $('u-filename').value = file.name;
    } else {
      $('u-filename').value = file.name;
    }
    // Auto-extract version like v1.2.0 if present in filename
    const m = file.name.match(/(v\d+\.\d+(?:\.\d+)?(?:[-._a-zA-Z0-9]+)?)/i);
    if (m && !$('u-version').value.trim()) {
      $('u-version').value = m[1];
    }
  }

  function handleUploadSubmit(e) {
    e.preventDefault();
    const errEl = $('upload-error');
    errEl.classList.add('hidden');

    const fileInput = $('u-file');
    const file = fileInput.files && fileInput.files[0];
    if (!file) {
      errEl.textContent = '请先选择要上传的安装包文件';
      errEl.classList.remove('hidden');
      return;
    }

    const fd = new FormData();
    if (state.uploadMode === 'update') {
      const id = $('u-existing-id').value;
      const sw = state.adminSoftware.find((x) => x.id === id);
      fd.append('software_id', id);
      if (sw) fd.append('software_name', sw.name);
    } else {
      const name = $('u-new-name').value.trim();
      const id = $('u-new-id').value.trim() || name;
      fd.append('software_id', id);
      fd.append('software_name', name);
      fd.append('category', $('u-new-cat').value.trim() || '工具软件');
      fd.append('description', $('u-new-desc').value.trim());
    }
    fd.append('version', $('u-version').value.trim());
    fd.append('filename', $('u-filename').value.trim());
    fd.append('notes', $('u-notes').value);
    fd.append('file', file);

    const btn = $('btn-upload-submit');
    const wrap = $('upload-progress-wrap');
    const bar = $('upload-progress-bar');
    const pct = $('upload-progress-pct');
    const txt = $('upload-progress-text');

    btn.disabled = true;
    wrap.classList.remove('hidden');
    bar.style.width = '0%';
    pct.textContent = '0%';
    txt.textContent = '正在上传...';

    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/api/admin/upload', true);
    xhr.withCredentials = true;

    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable) {
        const p = Math.round((ev.loaded / ev.total) * 100);
        bar.style.width = `${p}%`;
        pct.textContent = `${p}%`;
        txt.textContent = p >= 100 ? '文件传输完成，服务端正在计算 SHA-256...' : `已上传 ${fmtBytes(ev.loaded)} / ${fmtBytes(ev.total)}`;
      }
    };

    xhr.onload = async () => {
      btn.disabled = false;
      wrap.classList.add('hidden');
      let data = {};
      try { data = JSON.parse(xhr.responseText); } catch { /* ignore */ }
      if (xhr.status >= 200 && xhr.status < 300) {
        $('upload-form').reset();
        $('u-file-label').textContent = '点击选择或拖拽安装包文件到此处';
        showToast(`发布成功：${data.filename}`);
        await switchAdminTab('manage');
      } else {
        if (xhr.status === 401) {
          state.authenticated = false;
          setView('login');
        }
        errEl.textContent = data.error || `上传失败 (${xhr.status})`;
        errEl.classList.remove('hidden');
      }
    };

    xhr.onerror = () => {
      btn.disabled = false;
      wrap.classList.add('hidden');
      errEl.textContent = '网络错误，上传中断';
      errEl.classList.remove('hidden');
    };

    xhr.send(fd);
  }

  // ===== Traffic & IP Stats =====
  let trafficSearchTimer = null;
  async function loadTraffic() {
    try {
      const q = encodeURIComponent($('ip-filter').value.trim());
      const data = await apiJSON(`/api/admin/traffic?q=${q}&limit=200`);
      renderTraffic(data);
    } catch (err) {
      showToast(err.message);
    }
  }

  function renderTraffic(data) {
    $('stat-today-bw').textContent = fmtBytes(data.today_bytes);
    $('stat-today-req').textContent = `${data.today_requests || 0} 次下载请求`;
    $('stat-7d-bw').textContent = fmtBytes(data.seven_day_bytes);
    $('stat-today-ip').textContent = data.today_unique_ips || 0;
    $('stat-total-ip').textContent = data.total_unique_ips || 0;
    $('stat-total-entries').textContent = `共 ${data.total_log_entries || 0} 条记录`;

    const daily = data.daily || [];
    const maxBytes = Math.max(...daily.map((d) => d.bytes), 1024 * 1024);
    $('traffic-chart').innerHTML = daily.map((d, idx) => {
      const mb = d.bytes / (1024 * 1024);
      const pct = Math.max(4, Math.round((d.bytes / maxBytes) * 100));
      const isToday = idx === daily.length - 1;
      const valLabel = mb >= 10 ? Math.round(mb) : (mb > 0 ? mb.toFixed(1) : '0');
      return `
        <div class="bar-col" title="${esc(d.date)}: ${fmtBytes(d.bytes)} (${d.count} 次)">
          <span class="bar-val">${valLabel}</span>
          <div class="bar-fill ${isToday ? 'today' : ''}" style="height:${pct}%"></div>
          <span class="bar-lbl">${esc(d.label)}</span>
        </div>
      `;
    }).join('');

    const logs = data.logs || [];
    const tbody = $('ip-log-tbody');
    if (logs.length === 0) {
      tbody.innerHTML = `<tr><td colspan="6" class="muted" style="text-align:center;padding:24px">暂无下载流量记录</td></tr>`;
      return;
    }

    tbody.innerHTML = logs.map((l) => {
      let statusLabel = `${l.status}`;
      if (l.status === 200) statusLabel = l.completed ? '200 完整' : '200 中断';
      else if (l.status === 206) statusLabel = '206 续传';
      return `
        <tr>
          <td class="mono muted">${fmtDateTime(l.time)}</td>
          <td class="mono"><strong>${esc(l.ip)}</strong></td>
          <td class="mono">${esc(l.filename)}</td>
          <td class="mono">${fmtBytes(l.bytes_sent)}</td>
          <td><span class="tag">${esc(statusLabel)}</span></td>
          <td class="muted" style="max-width:260px;overflow:hidden;text-overflow:ellipsis" title="${esc(l.user_agent)}">${esc(l.user_agent || '-')}</td>
        </tr>
      `;
    }).join('');
  }

  // ===== GitHub Actions Integration =====
  function buildWorkflowYaml(endpoint) {
    return `name: Build & Push to ${state.domain}

on:
  release:
    types: [published]
  push:
    tags:
      - 'v*'

jobs:
  publish:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      # 1. 替换为您的实际构建/打包命令
      - name: Build sap-tool
        run: |
          VERSION=\${GITHUB_REF_NAME}
          mkdir -p dist
          zip -r "dist/sap-tool-\${VERSION}.zip" . -x ".git/*"

      # 2. 推送安装包与多行更新说明到服务器
      - name: Upload to ${state.domain}
        env:
          DEPLOY_TOKEN: \${{ secrets.GSMHAI_DEPLOY_TOKEN }}
          RELEASE_NOTES: \${{ github.event.release.body }}
        run: |
          VERSION=\${GITHUB_REF_NAME}
          FILE="dist/sap-tool-\${VERSION}.zip"
          if [ -z "$RELEASE_NOTES" ]; then
            RELEASE_NOTES=$(git log -n 5 --pretty=format:"- %s")
          fi
          curl -fSL -X POST "${endpoint}" \\
            -H "Authorization: Bearer \${DEPLOY_TOKEN}" \\
            -F "software_id=sap-tool" \\
            -F "software_name=sap-tool" \\
            -F "category=SAP 工具" \\
            -F "version=\${VERSION}" \\
            -F "repo=\${GITHUB_REPOSITORY}" \\
            -F "notes=\${RELEASE_NOTES}" \\
            -F "file=@\${FILE}"`;
  }

  async function loadCIInfo() {
    try {
      state.ciInfo = await apiJSON('/api/admin/ci');
      renderCI();
    } catch (err) {
      showToast(err.message);
    }
  }

  function renderCI() {
    if (!state.ciInfo) return;
    const { endpoint, token, history } = state.ciInfo;
    $('ci-endpoint').textContent = `POST ${endpoint}`;
    const masked = token.length > 14 ? `${token.slice(0, 10)}••••••••••••••••${token.slice(-4)}` : '••••••••';
    $('ci-token').textContent = state.tokenVisible ? token : masked;
    $('btn-toggle-token').textContent = state.tokenVisible ? '隐藏' : '显示';
    $('gh-yaml').textContent = buildWorkflowYaml(endpoint);

    const histEl = $('ci-history-list');
    if (!history || history.length === 0) {
      histEl.innerHTML = `<div class="empty-card"><div class="empty-desc" style="margin:0">暂无 GitHub Actions 推送记录</div></div>`;
      return;
    }
    histEl.innerHTML = history.map((h) => `
      <div class="ci-row">
        <div class="title-row">
          <span class="tag success-tag">${esc(h.status || '成功')}</span>
          <span class="mono"><strong>${esc(h.software_id)} ${esc(h.version)}</strong></span>
          ${h.repo ? `<span class="mono muted">${esc(h.repo)}</span>` : ''}
          <span class="muted">→ ${esc(h.filename)} (${fmtBytes(h.size)})</span>
        </div>
        <span class="mono muted">${fmtDateTime(h.time)}</span>
      </div>
    `).join('');
  }

  // ===== Edit Software, Version & Password Modals =====
  function openEditModal(softId) {
    const sw = state.adminSoftware.find((x) => x.id === softId);
    if (!sw) return;
    $('edit-id').value = sw.id;
    $('edit-name').value = sw.name;
    $('edit-cat').value = sw.category;
    $('edit-desc').value = sw.description;
    $('edit-modal').classList.remove('hidden');
  }

  let evOriginalFilename = '';
  function clearEditVerFile() {
    $('ev-file').value = '';
    $('ev-file-label').textContent = '点击选择或拖拽新安装包到此处替换';
    $('ev-clear-file').classList.add('hidden');
  }

  function handleEditVerFileSelected(file) {
    if (!file) {
      clearEditVerFile();
      return;
    }
    $('ev-file-label').textContent = `待替换：${file.name} (${fmtBytes(file.size)})`;
    $('ev-clear-file').classList.remove('hidden');
    if ($('ev-filename').value.trim() === evOriginalFilename || !$('ev-filename').value.trim()) {
      $('ev-filename').value = file.name;
    }
  }

  function openEditVersionModal(softId, relId) {
    const sw = state.adminSoftware.find((x) => x.id === softId);
    if (!sw) return;
    const rel = (sw.versions || []).find((v) => v.id === relId);
    if (!rel) return;

    $('ev-soft-id').value = sw.id;
    $('ev-rel-id').value = rel.id;
    $('ev-title').textContent = `编辑版本 · ${sw.name}`;
    const shortSha = rel.sha256 ? `${rel.sha256.slice(0, 12)}…` : '-';
    $('ev-current-meta').textContent = `当前文件：${rel.filename} · ${fmtBytes(rel.size)} · SHA-256 ${shortSha}`;
    $('ev-version').value = rel.version || '';
    $('ev-filename').value = rel.filename || '';
    evOriginalFilename = rel.filename || '';
    $('ev-notes').value = rel.notes || '';
    clearEditVerFile();
    $('ev-error').classList.add('hidden');
    $('ev-progress-wrap').classList.add('hidden');
    $('btn-ev-submit').disabled = false;
    $('btn-ev-submit').textContent = '保存修改';
    $('edit-ver-modal').classList.remove('hidden');
  }

  function handleEditVersionSubmit(e) {
    e.preventDefault();
    const errEl = $('ev-error');
    errEl.classList.add('hidden');

    const softId = $('ev-soft-id').value;
    const relId = $('ev-rel-id').value;
    const version = $('ev-version').value.trim();
    const filename = $('ev-filename').value.trim();
    const notes = $('ev-notes').value;
    const fileInput = $('ev-file');
    const file = fileInput.files && fileInput.files[0];

    if (!version) {
      errEl.textContent = '版本号不能为空';
      errEl.classList.remove('hidden');
      return;
    }
    if (!filename) {
      errEl.textContent = '下载文件名不能为空';
      errEl.classList.remove('hidden');
      return;
    }

    const fd = new FormData();
    fd.append('version', version);
    fd.append('filename', filename);
    fd.append('notes', notes);
    if (file) {
      fd.append('file', file);
    }

    const btn = $('btn-ev-submit');
    const wrap = $('ev-progress-wrap');
    const bar = $('ev-progress-bar');
    const pct = $('ev-progress-pct');
    const txt = $('ev-progress-text');

    btn.disabled = true;
    btn.textContent = file ? '正在上传替换...' : '保存中...';
    if (file) {
      wrap.classList.remove('hidden');
      bar.style.width = '0%';
      pct.textContent = '0%';
      txt.textContent = '正在上传替换文件...';
    }

    const xhr = new XMLHttpRequest();
    xhr.open('PUT', `/api/admin/software/${encodeURIComponent(softId)}/versions/${encodeURIComponent(relId)}`, true);
    xhr.withCredentials = true;

    xhr.upload.onprogress = (ev) => {
      if (file && ev.lengthComputable) {
        const p = Math.round((ev.loaded / ev.total) * 100);
        bar.style.width = `${p}%`;
        pct.textContent = `${p}%`;
        txt.textContent = p >= 100 ? '文件传输完成，服务端正在计算 SHA-256...' : `已上传 ${fmtBytes(ev.loaded)} / ${fmtBytes(ev.total)}`;
      }
    };

    xhr.onload = async () => {
      btn.disabled = false;
      btn.textContent = '保存修改';
      wrap.classList.add('hidden');
      let data = {};
      try { data = JSON.parse(xhr.responseText); } catch { /* ignore */ }
      if (xhr.status >= 200 && xhr.status < 300) {
        $('edit-ver-modal').classList.add('hidden');
        clearEditVerFile();
        showToast(data.replaced ? `已更新版本 ${data.version} 并替换安装包` : `已保存版本 ${data.version} 的修改`);
        await loadAdminSoftware();
      } else {
        if (xhr.status === 401) {
          $('edit-ver-modal').classList.add('hidden');
          state.authenticated = false;
          setView('login');
        }
        errEl.textContent = data.error || `保存失败 (${xhr.status})`;
        errEl.classList.remove('hidden');
      }
    };

    xhr.onerror = () => {
      btn.disabled = false;
      btn.textContent = '保存修改';
      wrap.classList.add('hidden');
      errEl.textContent = '网络错误，保存中断';
      errEl.classList.remove('hidden');
    };

    xhr.send(fd);
  }

  async function handleEditSubmit(e) {
    e.preventDefault();
    const id = $('edit-id').value;
    try {
      await apiJSON(`/api/admin/software/${encodeURIComponent(id)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: $('edit-name').value.trim(),
          category: $('edit-cat').value.trim(),
          description: $('edit-desc').value.trim(),
        }),
      });
      $('edit-modal').classList.add('hidden');
      showToast('已保存修改');
      await loadAdminSoftware();
    } catch (err) {
      showToast(err.message);
    }
  }

  async function handlePwdSubmit(e) {
    e.preventDefault();
    const errEl = $('pwd-error');
    errEl.classList.add('hidden');
    try {
      await apiJSON('/api/admin/password', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          old_password: $('pwd-old').value,
          new_password: $('pwd-new').value,
        }),
      });
      $('pwd-form').reset();
      $('pwd-modal').classList.add('hidden');
      showToast('密码已更新');
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove('hidden');
    }
  }

  // ===== Event Wiring =====
  function bindEvents() {
    $('btn-go-home').onclick = () => setView('public');
    $('btn-back-public').onclick = () => setView('public');
    $('login-form').onsubmit = handleLogin;

    $('search-input').oninput = (e) => {
      state.search = e.target.value;
      $('search-clear').classList.toggle('hidden', !state.search);
      renderPublic();
    };
    $('search-clear').onclick = () => {
      $('search-input').value = '';
      state.search = '';
      $('search-clear').classList.add('hidden');
      renderPublic();
    };
    $('btn-reset-filter').onclick = () => {
      state.category = '全部';
      state.search = '';
      $('search-input').value = '';
      $('search-clear').classList.add('hidden');
      renderPublic();
    };

    // Detail modal
    const closeDetail = () => $('detail-modal').classList.add('hidden');
    $('btn-close-detail').onclick = closeDetail;
    $('btn-close-detail-2').onclick = closeDetail;
    $('detail-modal').onclick = (e) => { if (e.target.id === 'detail-modal') closeDetail(); };
    $('btn-copy-latest-url').onclick = () => copyText($('m-latest-url').textContent, '最新版链接');
    $('btn-copy-curl').onclick = () => copyText($('m-curl').textContent, ' curl 命令');
    $('btn-copy-sha').onclick = () => copyText($('m-sha').textContent, ' SHA-256 校验值');

    // Admin tabs
    document.querySelectorAll('.tab-btn').forEach((b) => {
      b.onclick = () => switchAdminTab(b.dataset.atab);
    });
    document.querySelectorAll('[data-goto-atab]').forEach((b) => {
      b.onclick = () => switchAdminTab(b.dataset.gotoAtab);
    });

    // Upload form & dropzone
    $('mode-update').onclick = () => setUploadMode('update');
    $('mode-new').onclick = () => setUploadMode('new');
    $('u-file').onchange = (e) => handleFileSelected(e.target.files[0]);
    $('upload-form').onsubmit = handleUploadSubmit;

    const dz = $('dropzone');
    dz.ondragover = (e) => { e.preventDefault(); dz.classList.add('dragover'); };
    dz.ondragleave = () => dz.classList.remove('dragover');
    dz.ondrop = (e) => {
      e.preventDefault();
      dz.classList.remove('dragover');
      if (e.dataTransfer.files && e.dataTransfer.files[0]) {
        $('u-file').files = e.dataTransfer.files;
        handleFileSelected(e.dataTransfer.files[0]);
      }
    };

    // Traffic
    $('btn-refresh-traffic').onclick = loadTraffic;
    $('ip-filter').oninput = () => {
      clearTimeout(trafficSearchTimer);
      trafficSearchTimer = setTimeout(loadTraffic, 250);
    };

    // GitHub CI
    $('btn-copy-endpoint').onclick = () => state.ciInfo && copyText(state.ciInfo.endpoint, '推送接口地址');
    $('btn-copy-token').onclick = () => state.ciInfo && copyText(state.ciInfo.token, ' Deploy Token');
    $('btn-toggle-token').onclick = () => { state.tokenVisible = !state.tokenVisible; renderCI(); };
    $('btn-copy-yaml').onclick = () => copyText($('gh-yaml').textContent, ' Workflow YAML');
    $('btn-rotate-token').onclick = async () => {
      if (!confirm('重置后旧 Token 将立即失效，需要同步更新 GitHub Secrets，确定重置？')) return;
      try {
        const res = await apiJSON('/api/admin/ci/rotate', { method: 'POST' });
        state.ciInfo.token = res.token;
        state.tokenVisible = true;
        renderCI();
        showToast('Token 已重置，请更新 GitHub Secrets');
      } catch (err) { showToast(err.message); }
    };

    // Password & Edit modals
    $('btn-open-pwd').onclick = () => { $('pwd-error').classList.add('hidden'); $('pwd-modal').classList.remove('hidden'); };
    const closePwd = () => $('pwd-modal').classList.add('hidden');
    $('btn-close-pwd').onclick = closePwd;
    $('btn-cancel-pwd').onclick = closePwd;
    $('pwd-modal').onclick = (e) => { if (e.target.id === 'pwd-modal') closePwd(); };
    $('pwd-form').onsubmit = handlePwdSubmit;

    const closeEdit = () => $('edit-modal').classList.add('hidden');
    $('btn-close-edit').onclick = closeEdit;
    $('btn-cancel-edit').onclick = closeEdit;
    $('edit-modal').onclick = (e) => { if (e.target.id === 'edit-modal') closeEdit(); };
    $('edit-form').onsubmit = handleEditSubmit;

    // Admin software filter & refresh
    $('admin-sw-filter').oninput = (e) => {
      state.adminSearch = e.target.value;
      renderAdminSoftware();
    };
    $('btn-refresh-admin-sw').onclick = async () => {
      await loadAdminSoftware();
      showToast('已刷新软件列表');
    };

    // Edit version / replace file modal
    const closeEditVer = () => $('edit-ver-modal').classList.add('hidden');
    $('btn-close-ev').onclick = closeEditVer;
    $('btn-cancel-ev').onclick = closeEditVer;
    $('edit-ver-modal').onclick = (e) => { if (e.target.id === 'edit-ver-modal') closeEditVer(); };
    $('ev-file').onchange = (e) => handleEditVerFileSelected(e.target.files[0]);
    $('ev-clear-file').onclick = clearEditVerFile;
    $('edit-ver-form').onsubmit = handleEditVersionSubmit;

    const evDz = $('ev-dropzone');
    evDz.ondragover = (e) => { e.preventDefault(); evDz.classList.add('dragover'); };
    evDz.ondragleave = () => evDz.classList.remove('dragover');
    evDz.ondrop = (e) => {
      e.preventDefault();
      evDz.classList.remove('dragover');
      if (e.dataTransfer.files && e.dataTransfer.files[0]) {
        $('ev-file').files = e.dataTransfer.files;
        handleEditVerFileSelected(e.dataTransfer.files[0]);
      }
    };

    // Close open modals with Escape key
    document.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return;
      ['edit-ver-modal', 'edit-modal', 'pwd-modal', 'detail-modal'].forEach((id) => {
        const m = $(id);
        if (m && !m.classList.contains('hidden')) m.classList.add('hidden');
      });
    });

    // Re-check release notes overflow on viewport resize
    let resizeTimer = null;
    window.addEventListener('resize', () => {
      if (state.view !== 'public') return;
      clearTimeout(resizeTimer);
      resizeTimer = setTimeout(updateNotesOverflow, 120);
    });
  }

  // ===== Bootstrap =====
  async function init() {
    initTheme();
    bindEvents();

    try {
      const [cfg, me] = await Promise.all([
        apiJSON('/api/public/config'),
        apiJSON('/api/auth/me'),
      ]);
      if (cfg.domain) state.domain = cfg.domain;
      if (cfg.site_title) state.siteTitle = cfg.site_title;
      state.authenticated = Boolean(me.authenticated);
      state.username = me.username || '';
    } catch { /* fallback defaults */ }

    if (location.hash === '#login') {
      await setView(state.authenticated ? 'admin' : 'login');
    } else if (location.hash === '#admin' && state.authenticated) {
      await setView('admin');
    } else {
      await setView('public');
    }
  }

  init();
})();
