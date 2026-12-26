(function () {
  'use strict';

  var TOKEN_KEY = 'tu.gui.token';
  var THEME_KEY = 'tu.gui.theme';
  var COMPACT_KEY = 'tu.gui.compact';
  var GROUP_BY_KEY = 'tu.gui.group_by';
  var appEl = document.getElementById('app');
  var sheetEl = document.getElementById('sheet-root');
  var toastEl = document.getElementById('toast-root');

  var NAV_ITEMS = [
    { id: 'overview', labelKey: 'gui.ui.nav.overview', icon: 'overview' },
    { id: 'accounts', labelKey: 'gui.ui.nav.accounts', icon: 'users' },
    { id: 'import', labelKey: 'gui.ui.nav.import', icon: 'download' },
    { id: 'codex', labelKey: 'gui.ui.nav.codex', icon: 'terminal' },
    { id: 'gemini', labelKey: 'gui.ui.nav.gemini', icon: 'sparkle' },
    { id: 'settings', labelKey: 'gui.ui.nav.settings', icon: 'settings' }
  ];

  var TABS = ['overview', 'accounts', 'import', 'codex', 'gemini', 'settings'];
  var COMPLETION_SHELLS = ['bash', 'zsh', 'fish', 'powershell'];
  var SESSION_OPS = ['unscope', 'restore', 'repair'];

  var FILTERS = [
    { id: 'all', labelKey: 'gui.ui.overview.filter.all' },
    { id: 'subscription', labelKey: 'gui.ui.overview.filter.subscription' },
    { id: 'payg', labelKey: 'gui.ui.overview.filter.payg' },
    { id: 'other', labelKey: 'gui.ui.overview.filter.other' },
    { id: 'exhausted', labelKey: 'gui.ui.overview.filter.exhausted' }
  ];

  var GROUP_ORDER = ['coding-plan', 'token-plan', 'exhausted', 'payg', 'other'];
  var MODES = ['coding-plan', 'token-plan', 'payg', 'other'];

  var WINDOW_DEFS = [
    { key: 'rolling', labelKey: 'gui.ui.card.window.rolling' },
    { key: 'weekly', labelKey: 'gui.ui.card.window.weekly' },
    { key: 'monthly', labelKey: 'gui.ui.card.window.monthly' }
  ];

  var ICONS = {
    overview: '<rect x="3" y="3" width="7.5" height="7.5" rx="2.2"/><rect x="13.5" y="3" width="7.5" height="7.5" rx="2.2"/><rect x="3" y="13.5" width="7.5" height="7.5" rx="2.2"/><rect x="13.5" y="13.5" width="7.5" height="7.5" rx="2.2"/>',
    users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>',
    user: '<path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>',
    download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/>',
    settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>',
    refresh: '<polyline points="23 4 23 10 17 10"/><polyline points="1 20 1 14 7 14"/><path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"/>',
    search: '<circle cx="11" cy="11" r="7"/><line x1="21" y1="21" x2="16.65" y2="16.65"/>',
    plus: '<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>',
    x: '<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>',
    star: '<polygon points="12 2.5 15 9 22 9.8 17 14.7 18.2 21.7 12 18.4 5.8 21.7 7 14.7 2 9.8 9 9" fill="currentColor" stroke="none"/>',
    trash: '<polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6"/><path d="M14 11v6"/><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/>',
    edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/>',
    swap: '<polyline points="17 1 21 5 17 9"/><path d="M3 11V9a4 4 0 0 1 4-4h14"/><polyline points="7 23 3 19 7 15"/><path d="M21 13v2a4 4 0 0 1-4 4H3"/>',
    chevronDown: '<polyline points="6 9 12 15 18 9"/>',
    lock: '<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
    check: '<polyline points="20 6 9 17 4 12"/>',
    alert: '<path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/>',
    clock: '<circle cx="12" cy="12" r="9"/><polyline points="12 7 12 12 15.5 14"/>',
    key: '<path d="M21 2l-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0l3 3L22 7l-3-3m-3.5 3.5L19 4"/>',
    terminal: '<polyline points="4 17 10 11 4 5"/><line x1="12" y1="19" x2="20" y2="19"/>',
    activity: '<polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/>',
    power: '<path d="M18.36 6.64a9 9 0 1 1-12.73 0"/><line x1="12" y1="2" x2="12" y2="12"/>',
    monitor: '<rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/>',
    info: '<circle cx="12" cy="12" r="9"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/>',
    scan: '<path d="M3 7V5a2 2 0 0 1 2-2h2"/><path d="M17 3h2a2 2 0 0 1 2 2v2"/><path d="M21 17v2a2 2 0 0 1-2 2h-2"/><path d="M7 21H5a2 2 0 0 1-2-2v-2"/><line x1="7" y1="12" x2="17" y2="12"/>',
    arrowRight: '<line x1="5" y1="12" x2="19" y2="12"/><polyline points="12 5 19 12 12 19"/>',
    sparkle: '<path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9L12 3z"/><path d="M19 16l.7 1.8L21.5 18.5l-1.8.7L19 21l-.7-1.8-1.8-.7 1.8-.7L19 16z"/>',
    globe: '<circle cx="12" cy="12" r="9"/><line x1="3" y1="12" x2="21" y2="12"/><path d="M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18z"/>',
    copy: '<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
    upload: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/>',
    pin: '<path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/>',
    eyeOff: '<path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94"/><path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19"/><line x1="1" y1="1" x2="23" y2="23"/>',
    eye: '<path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/>',
    sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>',
    moon: '<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>',
    folder: '<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>',
    compact: '<rect x="3" y="4" width="18" height="6" rx="2"/><rect x="3" y="14" width="18" height="6" rx="2"/>'
  };

  var FALLBACK_MESSAGES = {
    en: {
      'gui.ui.app.name': 'Token Usage',
      'gui.ui.app.tagline': 'Quota dashboard',
      'gui.ui.app.version_label': 'Version %s',
      'gui.ui.app.local_only': 'Local only · token protected',
      'gui.ui.loading': 'Loading…',
      'gui.ui.auth.title': 'Connect to Token Usage',
      'gui.ui.auth.body': 'Open the full URL printed by token-usage gui in your terminal, or paste the token from that link below.',
      'gui.ui.auth.token_label': 'Access token',
      'gui.ui.auth.token_placeholder': 'Paste token',
      'gui.ui.auth.connect': 'Connect',
      'gui.ui.auth.empty': 'Please enter a token.',
      'gui.ui.auth.invalid': 'That token is missing or no longer valid. Reopen the URL printed by the terminal.',
      'gui.ui.auth.hint': 'The token stays in this browser tab only.',
      'gui.ui.error.title': 'Something went wrong',
      'gui.ui.error.body': 'Could not load the GUI data.',
      'gui.ui.error.network': 'Network error. Is the local server still running?',
      'gui.ui.error.request_failed': 'Request failed',
      'gui.ui.error.retry': 'Retry',
      'gui.ui.ended.title': 'Server stopped',
      'gui.ui.ended.body': 'Token Usage GUI is no longer running. You can close this tab, or run token-usage gui again in the terminal.'
    },
    zh: {
      'gui.ui.app.name': 'Token Usage',
      'gui.ui.app.tagline': '配额面板',
      'gui.ui.app.version_label': '版本 %s',
      'gui.ui.app.local_only': '仅本机访问 · 令牌保护',
      'gui.ui.loading': '加载中…',
      'gui.ui.auth.title': '连接到 Token Usage',
      'gui.ui.auth.body': '请在终端中打开 token-usage gui 输出的完整链接，或在下方粘贴链接中的令牌。',
      'gui.ui.auth.token_label': '访问令牌',
      'gui.ui.auth.token_placeholder': '粘贴令牌',
      'gui.ui.auth.connect': '连接',
      'gui.ui.auth.empty': '请输入令牌。',
      'gui.ui.auth.invalid': '令牌无效或已失效，请重新打开终端输出的链接。',
      'gui.ui.auth.hint': '令牌仅保存在当前浏览器标签页中。',
      'gui.ui.error.title': '出了点问题',
      'gui.ui.error.body': '无法加载界面数据。',
      'gui.ui.error.network': '网络错误，本地服务可能已停止运行。',
      'gui.ui.error.request_failed': '请求失败',
      'gui.ui.error.retry': '重试',
      'gui.ui.ended.title': '服务已停止',
      'gui.ui.ended.body': 'Token Usage 界面已停止运行。可以关闭此标签页，或在终端重新运行 token-usage gui。'
    }
  };

  function makeQuotaState() {
    return { data: null, loading: false, refreshing: false, streaming: false, cached: false, streamDone: 0, streamTotal: 0, error: null, inFlight: false, pending: false, pendingManual: false, lastFetchedAt: 0 };
  }
  function makeAccountsState() {
    return { data: null, loading: false, error: null, loaded: false, inFlight: false, pending: false };
  }
  function makeImportState() {
    return { includeWindows: false, scanData: null, selected: [], loading: false, applying: false, scanError: null, applyError: null, result: null };
  }
  function makeTokenPageState() {
    return { data: null, loading: false, refreshing: false, error: null, loaded: false, inFlight: false, pending: false };
  }
  function makeUpdateState() {
    return { loading: false, data: null, error: null, installResult: null };
  }
  function makeAliasState() {
    return { loading: false, data: null, error: null, loaded: false, inFlight: false };
  }
  function makeCompletionState() {
    return { shell: 'bash', loading: false, error: null };
  }
  function makeBackupState() {
    return { exportBusy: false, quotaBusy: false, exportError: null, importFileName: '', importData: '', importResult: null, importReadError: null };
  }
  function makeResetCreditsState() {
    return { data: null, loading: false, inFlight: false, error: null, fetchedAt: 0, lastAttempt: 0, pending: false, pendingManual: false };
  }
  function makeReminderState() {
    return { browserEnabled: false, dismissed: {}, notified: {} };
  }

  var state = {
    token: '',
    screen: 'loading',
    tokenError: '',
    tokenBusy: false,
    fatalError: '',
    meta: null,
    messages: {},
    lang: (navigator.language || '').toLowerCase().indexOf('zh') === 0 ? 'zh' : 'en',
    tab: 'overview',
    quota: makeQuotaState(),
    accounts: makeAccountsState(),
    importState: makeImportState(),
    codex: makeTokenPageState(),
    codexSessions: makeTokenPageState(),
    agy: makeTokenPageState(),
    doctor: { loading: false, data: null, error: null },
    catalog: { loading: false, data: null, error: null },
    update: makeUpdateState(),
    alias: makeAliasState(),
    autostart: { loaded: false, loading: false, busy: false, data: null },
    bindings: { loaded: false, loading: false, busy: false, data: null, error: null, form: { path: '', provider: 'codex', account: '' } },
    thresholdsForm: { warning: '', danger: '', busy: false, error: '' },
    theme: 'system',
    compactMode: false,
    groupBy: 'provider',
    completion: makeCompletionState(),
    backup: makeBackupState(),
    resetCredits: {},
    reminders: makeReminderState(),
    codexLoginForm: { name: '', device: false },
    agyLoginForm: { name: '' },
    codexEvalForm: { model: '', deep: false },
    evalConfirmChecked: false,
    jobTimer: null,
    search: '',
    overviewFilter: 'all',
    showHiddenAccounts: false,
    sheet: null,
    sheetBusy: false,
    sheetDisabledByUs: null,
    addForm: null,
    busy: {},
    toastTimer: null
  };
  state.messages = FALLBACK_MESSAGES[state.lang] || FALLBACK_MESSAGES.en;

  function loadInitialThemeAndCompact() {
    var savedTheme = 'system';
    try { savedTheme = localStorage.getItem(THEME_KEY) || 'system'; } catch (e) {}
    if (savedTheme !== 'light' && savedTheme !== 'dark') savedTheme = 'system';
    state.theme = savedTheme;
    applyThemeDom(savedTheme);

    var savedCompact = false;
    try { savedCompact = localStorage.getItem(COMPACT_KEY) === '1'; } catch (e) {}
    state.compactMode = savedCompact;
    if (document.body) document.body.classList.toggle('compact-mode', savedCompact);

    var savedGroupBy = 'provider';
    try { savedGroupBy = localStorage.getItem(GROUP_BY_KEY) || 'provider'; } catch (e) {}
    if (savedGroupBy !== 'type') savedGroupBy = 'provider';
    state.groupBy = savedGroupBy;
  }

  function setGroupBy(next) {
    var val = next === 'type' ? 'type' : 'provider';
    if (state.groupBy === val) return;
    state.groupBy = val;
    try { localStorage.setItem(GROUP_BY_KEY, val); } catch (e) {}
    if (state.screen === 'app' && state.tab === 'overview') {
      var btns = document.querySelectorAll('.seg-btn[data-group-by]');
      for (var i = 0; i < btns.length; i++) {
        var active = btns[i].getAttribute('data-group-by') === val;
        btns[i].classList.toggle('is-active', active);
        btns[i].setAttribute('aria-pressed', active ? 'true' : 'false');
      }
      var results = document.getElementById('ov-results');
      if (results) results.innerHTML = quotaResultsHtml();
    }
  }

  function applyThemeDom(theme) {
    if (theme === 'light' || theme === 'dark') {
      document.documentElement.setAttribute('data-theme', theme);
    } else {
      document.documentElement.removeAttribute('data-theme');
    }
  }

  function setTheme(next) {
    var val = (next === 'light' || next === 'dark') ? next : 'system';
    state.theme = val;
    try { localStorage.setItem(THEME_KEY, val); } catch (e) {}
    applyThemeDom(val);
    if (state.screen === 'app') {
      renderChrome();
      if (state.tab === 'settings') renderSettings();
    }
  }

  function cycleTheme() {
    var order = ['system', 'dark', 'light'];
    var idx = order.indexOf(state.theme);
    setTheme(order[(idx + 1) % order.length]);
  }

  function syncDesktopCompactWindow(compact) {
    var appBinding = window.go && window.go.main && window.go.main.App;
    if (!appBinding) return;
    if (typeof appBinding.SetCompactWindow === 'function') {
      try { appBinding.SetCompactWindow(!!compact); } catch (e) {}
    } else if (typeof appBinding.ToggleCompactWindow === 'function') {
      try { appBinding.ToggleCompactWindow(); } catch (e) {}
    }
  }

  function toggleCompactMode() {
    state.compactMode = !state.compactMode;
    try { localStorage.setItem(COMPACT_KEY, state.compactMode ? '1' : '0'); } catch (e) {}
    if (document.body) document.body.classList.toggle('compact-mode', state.compactMode);
    syncDesktopCompactWindow(state.compactMode);
    if (state.screen === 'app' && state.tab === 'overview') renderOverview();
  }

  loadInitialThemeAndCompact();

  // ---------- basic helpers ----------

  function escapeHtml(value) {
    return String(value == null ? '' : value)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }
  var esc = escapeHtml;

  function t(key) {
    var args = Array.prototype.slice.call(arguments, 1);
    var msg;
    if (state.messages && Object.prototype.hasOwnProperty.call(state.messages, key)) {
      msg = state.messages[key];
    } else if (FALLBACK_MESSAGES[state.lang] && Object.prototype.hasOwnProperty.call(FALLBACK_MESSAGES[state.lang], key)) {
      msg = FALLBACK_MESSAGES[state.lang][key];
    } else if (FALLBACK_MESSAGES.en && Object.prototype.hasOwnProperty.call(FALLBACK_MESSAGES.en, key)) {
      msg = FALLBACK_MESSAGES.en[key];
    } else {
      msg = key;
    }
    var i = 0;
    return String(msg).replace(/%[sdv]/g, function (match) {
      if (i < args.length) {
        var out = args[i++];
        return out == null ? '' : String(out);
      }
      return match;
    });
  }

  function icon(name, size) {
    var s = size || 20;
    var body = ICONS[name] || '';
    return '<svg class="icon" width="' + s + '" height="' + s + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + body + '</svg>';
  }

  function clampNum(n, lo, hi) {
    if (!isFinite(n)) return lo;
    if (n < lo) return lo;
    if (n > hi) return hi;
    return n;
  }

  function errMessage(e) {
    if (e && typeof e.message === 'string' && e.message) return e.message;
    return t('gui.ui.error.generic');
  }

  function isAuthError(e) {
    return !!e && (e.status === 401 || e.status === 423);
  }

  function ApiError(message, status, code) {
    this.name = 'ApiError';
    this.message = message;
    this.status = status || 0;
    this.code = code || '';
  }
  ApiError.prototype = Object.create(Error.prototype);
  ApiError.prototype.constructor = ApiError;

  function api(path, opts) {
    opts = opts || {};
    var headers = { Accept: 'application/json' };
    if (state.token) headers.Authorization = 'Bearer ' + state.token;
    var body;
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(opts.body);
    }
    return fetch('/api/v1' + path, {
      method: opts.method || 'GET',
      headers: headers,
      body: body,
      cache: 'no-store',
      credentials: 'omit'
    }).catch(function () {
      throw new ApiError(t('gui.ui.error.network'), 0, 'network');
    }).then(function (res) {
      return res.text().catch(function () { return ''; }).then(function (text) {
        var data = null;
        if (text) {
          try { data = JSON.parse(text); } catch (e) { data = null; }
        }
        if (res.status === 401) {
          handleUnauthorized();
          throw new ApiError(t('gui.ui.auth.invalid'), 401, 'unauthorized');
        }
        if (res.status === 423) {
          if (state.screen === 'app') {
            if (state.meta) state.meta.locked = true;
            openUnlockSheet();
          }
          var lockedMsg = data && typeof data.error === 'string' && data.error ? data.error : t('gui.ui.error.locked');
          throw new ApiError(lockedMsg, 423, (data && data.code) || 'master_password_locked');
        }
        if (!res.ok) {
          var msg = data && typeof data.error === 'string' && data.error
            ? data.error
            : t('gui.ui.error.request_failed') + ' (' + res.status + ')';
          var apiErr = new ApiError(msg, res.status, data && data.code);
          apiErr.body = data;
          throw apiErr;
        }
        if (data === null) return {};
        return data;
      });
    });
  }

  function formatPercentValue(value) {
    if (typeof value !== 'number' || !isFinite(value) || value <= 0) return '0%';
    var rounded = Math.round(value * 100) / 100;
    if (rounded === 0) return '<0.01%';
    var s = rounded.toFixed(2);
    if (s.indexOf('.') !== -1) {
      s = s.replace(/0+$/, '').replace(/\.$/, '');
    }
    return s + '%';
  }

  function windowRemaining(w) {
    if (!w || typeof w !== 'object') return null;
    if (w.status === 'exhausted') return 0;
    if (typeof w.remaining === 'number' && isFinite(w.remaining)) return clampNum(w.remaining, 0, 100);
    if (typeof w.percent === 'number' && isFinite(w.percent)) return clampNum(100 - w.percent, 0, 100);
    return null;
  }

  function windowPercentText(w) {
    if (!w || typeof w !== 'object') return '—';
    if (w.status === 'exhausted') return '0%';
    var rem = windowRemaining(w);
    if (rem === null) return '—';
    return formatPercentValue(rem);
  }

  function thresholds() {
    var th = (state.meta && state.meta.thresholds) || {};
    var warning = Number(th.warning);
    var danger = Number(th.danger);
    if (!isFinite(warning) || warning <= 0) warning = 50;
    if (!isFinite(danger) || danger <= 0) danger = 80;
    return { warning: warning, danger: danger };
  }

  function toneForRemaining(remaining, exhausted) {
    if (exhausted) return 'red';
    var th = thresholds();
    var used = clampNum(100 - remaining, 0, 100);
    if (used >= th.danger) return 'red';
    if (used >= th.warning) return 'orange';
    return 'green';
  }

  function parseDate(value) {
    if (value == null || value === '') return null;
    var d;
    if (typeof value === 'number') {
      d = new Date(value < 1e12 ? value * 1000 : value);
    } else {
      d = new Date(String(value));
    }
    var ms = d.getTime();
    if (!isFinite(ms)) return null;
    if (d.getFullYear() < 2000) return null;
    return d;
  }

  function formatDurationParts(ms) {
    var totalSec = Math.max(0, Math.floor(ms / 1000));
    var days = Math.floor(totalSec / 86400);
    var hours = Math.floor((totalSec % 86400) / 3600);
    var mins = Math.floor((totalSec % 3600) / 60);
    if (days > 0) {
      var dayParts = [t('gui.ui.time.day', days)];
      if (hours > 0) dayParts.push(t('gui.ui.time.hour', hours));
      return dayParts.join(' ');
    }
    if (hours > 0) {
      var hourParts = [t('gui.ui.time.hour', hours)];
      if (mins > 0) hourParts.push(t('gui.ui.time.minute', mins));
      return hourParts.join(' ');
    }
    if (mins > 0) return t('gui.ui.time.minute', mins);
    if (totalSec > 0) return t('gui.ui.time.less_minute');
    return '';
  }

  function resetCountdownText(date) {
    var diff = date.getTime() - Date.now();
    if (diff <= 0) return t('gui.ui.card.resets_now');
    var parts = formatDurationParts(diff);
    return t('gui.ui.card.resets', parts || t('gui.ui.time.less_minute'));
  }

  function formatDateTime(date) {
    var locale = state.lang === 'zh' ? 'zh-CN' : 'en-US';
    var opts = { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' };
    if (date.getFullYear() !== new Date().getFullYear()) opts.year = 'numeric';
    try {
      return new Intl.DateTimeFormat(locale, opts).format(date);
    } catch (e) {
      return date.toLocaleString();
    }
  }

  function formatClock(date) {
    var locale = state.lang === 'zh' ? 'zh-CN' : 'en-US';
    try {
      return new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' }).format(date);
    } catch (e) {
      return date.toLocaleTimeString();
    }
  }

  function emblemClass(id) {
    var s = String(id || '');
    var h = 0;
    for (var i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
    return 'e' + (h % 8);
  }

  function initials(obj) {
    var raw = String(obj.provider_short || obj.provider_display || obj.provider_code || obj.provider || obj.display || obj.id || '?').trim();
    if (!raw) return '?';
    var words = raw.split(/[\s\-_/·()]+/).filter(Boolean);
    var out = '';
    if (words.length >= 2 && /^[A-Za-z0-9]/.test(words[0]) && /^[A-Za-z0-9]/.test(words[1])) {
      out = words[0].charAt(0) + words[1].charAt(0);
    } else {
      out = Array.from(raw).slice(0, 2).join('');
    }
    return out.toUpperCase();
  }

  function modeLabel(mode) {
    var m = MODES.indexOf(mode) !== -1 ? mode : 'other';
    return t('gui.ui.mode.' + m);
  }

  function formatPlanType(raw) {
    var s = String(raw == null ? '' : raw).trim();
    if (!s) return '';
    return s.replace(/[_-]+/g, ' ').replace(/\b\w/g, function (ch) { return ch.toUpperCase(); });
  }

  function modeBadgeHtml(mode) {
    var m = MODES.indexOf(mode) !== -1 ? mode : 'other';
    return '<span class="badge badge-mode">' + esc(modeLabel(m)) + '</span>';
  }

  function platformLabel() {
    var meta = state.meta || {};
    if (meta.is_wsl) return t('gui.ui.settings.platform.wsl');
    var p = String(meta.platform || '').toLowerCase();
    if (p === 'windows' || p === 'win32') return t('gui.ui.settings.platform.windows');
    if (p === 'darwin' || p === 'macos') return t('gui.ui.settings.platform.macos');
    if (p === 'linux') return t('gui.ui.settings.platform.linux');
    return meta.platform ? String(meta.platform) : t('gui.ui.settings.platform.other');
  }

  function pluralAccounts(n) {
    var num = Number(n);
    if (!isFinite(num)) num = 0;
    if (num === 1) return t('gui.ui.overview.account_count_one');
    return t('gui.ui.overview.accounts_count', num);
  }

  function currentTabLabel() {
    for (var i = 0; i < NAV_ITEMS.length; i++) {
      if (NAV_ITEMS[i].id === state.tab) return t(NAV_ITEMS[i].labelKey);
    }
    return t('gui.ui.app.name');
  }

  // ---------- toast / button busy ----------

  function showToast(message, tone) {
    if (!message || !toastEl) return;
    var kind = tone || 'info';
    var iconName = kind === 'success' ? 'check' : (kind === 'error' || kind === 'warning') ? 'alert' : 'info';
    var el = document.createElement('div');
    el.className = 'toast toast-' + kind;
    el.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    el.innerHTML = '<span class="toast-icon">' + icon(iconName, 16) + '</span><span class="toast-text">' + esc(message) + '</span>';
    toastEl.innerHTML = '';
    toastEl.appendChild(el);
    if (state.toastTimer) clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(function () {
      if (el.parentNode === toastEl) toastEl.removeChild(el);
      state.toastTimer = null;
    }, kind === 'error' || kind === 'warning' ? 6000 : 3600);
  }

  function fallbackCopyText(value) {
    try {
      var ta = document.createElement('textarea');
      ta.value = value;
      ta.setAttribute('readonly', '');
      ta.className = 'copy-helper-textarea';
      document.body.appendChild(ta);
      ta.select();
      var ok = false;
      try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
      document.body.removeChild(ta);
      return ok;
    } catch (e) {
      return false;
    }
  }

  function copyTextToClipboard(text) {
    var value = String(text == null ? '' : text);
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(value).then(function () { return true; }).catch(function () {
        return fallbackCopyText(value);
      });
    }
    return Promise.resolve(fallbackCopyText(value));
  }

  function downloadTextFile(filename, text, mime) {
    try {
      var blob = new Blob([String(text == null ? '' : text)], { type: mime || 'application/json' });
      var url = URL.createObjectURL(blob);
      var a = document.createElement('a');
      a.href = url;
      a.download = filename;
      a.rel = 'noopener';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      setTimeout(function () { try { URL.revokeObjectURL(url); } catch (e) {} }, 1500);
      return true;
    } catch (e) {
      return false;
    }
  }

  function setButtonBusy(btn, busy, label) {
    if (!btn) return;
    if (busy) {
      if (btn.dataset.originalHtml === undefined) btn.dataset.originalHtml = btn.innerHTML;
      btn.disabled = true;
      btn.classList.add('is-busy');
      btn.setAttribute('aria-busy', 'true');
      btn.innerHTML = '<span class="spinner" aria-hidden="true"></span><span>' + esc(label || t('gui.ui.common.working')) + '</span>';
    } else {
      btn.disabled = false;
      btn.classList.remove('is-busy');
      btn.removeAttribute('aria-busy');
      if (btn.dataset.originalHtml !== undefined) {
        btn.innerHTML = btn.dataset.originalHtml;
        delete btn.dataset.originalHtml;
      }
    }
  }

  // ---------- meta / session ----------

  function applyMeta(meta) {
    state.meta = meta || {};
    state.messages = (meta && meta.messages && typeof meta.messages === 'object') ? meta.messages : state.messages;
    state.lang = (meta && meta.language) || state.lang || 'en';
    document.documentElement.lang = state.lang === 'zh' ? 'zh-CN' : 'en';
    document.title = t('gui.ui.app.name');
  }

  function stopJobPolling() {
    if (state.jobTimer) {
      clearInterval(state.jobTimer);
      state.jobTimer = null;
    }
  }

  function resetDataState() {
    stopJobPolling();
    state.meta = null;
    state.quota = makeQuotaState();
    state.accounts = makeAccountsState();
    state.importState = makeImportState();
    state.codex = makeTokenPageState();
    state.codexSessions = makeTokenPageState();
    state.agy = makeTokenPageState();
    state.doctor = { loading: false, data: null, error: null };
    state.catalog = { loading: false, data: null, error: null };
    state.update = makeUpdateState();
    state.alias = makeAliasState();
    state.autostart = { loaded: false, loading: false, busy: false, data: null };
    state.bindings = { loaded: false, loading: false, busy: false, data: null, error: null, form: { path: '', provider: 'codex', account: '' } };
    state.thresholdsForm = { warning: '', danger: '', busy: false, error: '' };
    state.completion = makeCompletionState();
    state.backup = makeBackupState();
    state.resetCredits = {};
    state.reminders = makeReminderState();
    state.codexLoginForm = { name: '', device: false };
    state.agyLoginForm = { name: '' };
    state.codexEvalForm = { model: '', deep: false };
    state.evalConfirmChecked = false;
    state.search = '';
    state.overviewFilter = 'all';
    state.addForm = null;
    state.busy = {};
  }

  function clearSheetDom() {
    stopJobPolling();
    if (state.sheet && state.sheet.type === 'backup-import' && state.backup) {
      state.backup.importData = '';
      state.backup.importFileName = '';
    }
    state.sheet = null;
    state.sheetBusy = false;
    state.sheetDisabledByUs = null;
    state.addForm = null;
    state.catalog = { loading: false, data: null, error: null };
    if (sheetEl) sheetEl.innerHTML = '';
    document.body.classList.remove('sheet-open');
  }

  function handleUnauthorized() {
    state.token = '';
    try { sessionStorage.removeItem(TOKEN_KEY); } catch (e) {}
    clearSheetDom();
    resetDataState();
    state.screen = 'token';
    state.tokenError = t('gui.ui.auth.invalid');
    state.tokenBusy = false;
    if (appEl) appEl.innerHTML = '';
    if (toastEl) toastEl.innerHTML = '';
    renderTokenScreen();
  }

  function loadMeta() {
    return api('/meta').then(function (meta) {
      applyMeta(meta);
      state.screen = 'app';
      state.tab = 'overview';
      state.tokenError = '';
      state.fatalError = '';
      mountApp();
      if (meta && meta.locked) {
        renderCurrentPage();
        openUnlockSheet();
        return;
      }
      loadInitialData();
    }).catch(function (e) {
      if (e && e.status === 401) return;
      state.screen = 'fatal';
      state.fatalError = errMessage(e);
      renderFatalScreen();
    });
  }

  function loadInitialData() {
    var meta = state.meta || {};
    state.quota.loading = false;
    state.quota.error = null;
    state.accounts.error = null;
    var hasAccounts = typeof meta.account_count === 'number' ? meta.account_count > 0 : true;
    if (!hasAccounts) {
      state.quota.data = state.quota.data || { accounts: [], fetched_at: '' };
      state.quota.loading = false;
      fetchAccounts();
      return;
    }
    state.quota.loading = !state.quota.data;
    if (state.tab === 'overview') renderOverview();
    fetchAccounts();
    fetchQuota(false);
  }

  function fetchMetaQuiet() {
    return api('/meta').then(function (meta) {
      applyMeta(meta);
      if (state.screen !== 'app') return;
      if (meta && meta.locked) {
        openUnlockSheet();
        return;
      }
      renderChrome();
      if (state.tab === 'overview') renderOverview();
      else if (state.tab === 'accounts') renderAccounts();
      else if (state.tab === 'import') renderImport();
      else if (state.tab === 'codex') renderCodex();
      else if (state.tab === 'gemini') renderGemini();
      else if (state.tab === 'settings') renderSettings();
    }).catch(function (e) {
      if (e && (e.status === 401 || e.status === 423)) return;
    });
  }

  function refreshAfterMutation() {
    var tasks = [fetchMetaQuiet(), fetchAccounts(), fetchQuota(false)];
    if (state.tab === 'codex' || state.codex.data) {
      tasks.push(fetchCodex(false));
      tasks.push(fetchCodexSessions(false));
    }
    if (state.tab === 'gemini' || state.agy.data) tasks.push(fetchAgy(false));
    if (state.tab === 'settings' && state.alias.loaded) tasks.push(fetchAlias(false));
    return Promise.allSettled(tasks);
  }

  // ---------- data fetching ----------

  function accountPrefKey(providerId, accountName) {
    return String(providerId || '').trim().toLowerCase() + '/' + String(accountName || '').trim().toLowerCase();
  }

  function pinnedSet() {
    var list = (state.quota.data && Array.isArray(state.quota.data.pinned_accounts))
      ? state.quota.data.pinned_accounts
      : (state.meta && Array.isArray(state.meta.pinned_accounts) ? state.meta.pinned_accounts : []);
    var map = {};
    for (var i = 0; i < list.length; i++) {
      var k = String(list[i] || '').trim().toLowerCase();
      if (k) map[k] = true;
    }
    return map;
  }

  function hiddenSet() {
    var list = (state.quota.data && Array.isArray(state.quota.data.hidden_accounts))
      ? state.quota.data.hidden_accounts
      : (state.meta && Array.isArray(state.meta.hidden_accounts) ? state.meta.hidden_accounts : []);
    var map = {};
    for (var i = 0; i < list.length; i++) {
      var k = String(list[i] || '').trim().toLowerCase();
      if (k) map[k] = true;
    }
    return map;
  }

  function applyPrefLists(pinned, hidden) {
    if (Array.isArray(pinned)) {
      if (state.meta) state.meta.pinned_accounts = pinned.slice();
      if (state.quota.data) state.quota.data.pinned_accounts = pinned.slice();
    }
    if (Array.isArray(hidden)) {
      if (state.meta) state.meta.hidden_accounts = hidden.slice();
      if (state.quota.data) state.quota.data.hidden_accounts = hidden.slice();
    }
  }

  function upsertStreamAccount(acc, runway) {
    if (!acc) return;
    if (!state.quota.data) {
      state.quota.data = { version: '2', fetched_at: new Date().toISOString(), accounts: [], runways: {} };
    }
    if (!Array.isArray(state.quota.data.accounts)) state.quota.data.accounts = [];
    if (!state.quota.data.runways || typeof state.quota.data.runways !== 'object') state.quota.data.runways = {};
    var key = accountPrefKey(acc.provider, acc.account);
    var list = state.quota.data.accounts;
    var replaced = false;
    for (var i = 0; i < list.length; i++) {
      if (accountPrefKey(list[i].provider, list[i].account) === key) {
        list[i] = acc;
        replaced = true;
        break;
      }
    }
    if (!replaced) list.push(acc);
    if (runway) state.quota.data.runways[key] = runway;
  }

  function handleStreamEvent(ev) {
    if (!ev || typeof ev !== 'object') return;
    if (ev.type === 'snapshot') {
      state.quota.data = {
        version: '2',
        fetched_at: ev.fetched_at || '',
        accounts: Array.isArray(ev.accounts) ? ev.accounts : [],
        runways: (ev.runways && typeof ev.runways === 'object') ? ev.runways : {},
        pinned_accounts: Array.isArray(ev.pinned_accounts) ? ev.pinned_accounts : undefined,
        hidden_accounts: Array.isArray(ev.hidden_accounts) ? ev.hidden_accounts : undefined
      };
      applyPrefLists(ev.pinned_accounts, ev.hidden_accounts);
      state.quota.cached = true;
      state.quota.loading = false;
      state.quota.error = null;
      refreshOverviewDomSafe();
    } else if (ev.type === 'item') {
      state.quota.streamDone = Number(ev.done) || 0;
      state.quota.streamTotal = Number(ev.total) || 0;
      upsertStreamAccount(ev.account, ev.runway);
      state.quota.loading = false;
      refreshOverviewDomSafe();
    } else if (ev.type === 'done') {
      state.quota.data = {
        version: '2',
        fetched_at: ev.fetched_at || new Date().toISOString(),
        accounts: Array.isArray(ev.accounts) ? ev.accounts : [],
        runways: (ev.runways && typeof ev.runways === 'object') ? ev.runways : {},
        pinned_accounts: Array.isArray(ev.pinned_accounts) ? ev.pinned_accounts : undefined,
        hidden_accounts: Array.isArray(ev.hidden_accounts) ? ev.hidden_accounts : undefined
      };
      applyPrefLists(ev.pinned_accounts, ev.hidden_accounts);
      state.quota.cached = false;
      state.quota.streaming = false;
      state.quota.error = null;
      state.quota.lastFetchedAt = Date.now();
    } else if (ev.type === 'error') {
      state.quota.error = ev.error || t('gui.ui.error.request_failed');
    }
  }

  function refreshOverviewDomSafe() {
    if (state.screen !== 'app' || state.tab !== 'overview') return;
    if (!document.getElementById('ov-results') || !document.getElementById('page-overview')) {
      renderOverview();
    } else {
      updateQuotaDom();
    }
  }

  function fetchQuotaStream(manual) {
    if (typeof fetch !== 'function' || typeof ReadableStream === 'undefined' || typeof TextDecoder === 'undefined') {
      return api('/quota' + (manual ? '?refresh=1' : '')).then(function (data) {
        state.quota.data = data || { accounts: [] };
        applyPrefLists(state.quota.data.pinned_accounts, state.quota.data.hidden_accounts);
        state.quota.cached = false;
        state.quota.error = null;
        state.quota.lastFetchedAt = Date.now();
      });
    }
    var url = '/api/v1/quota/stream' + (manual ? '?refresh=1' : '');
    var headers = { 'Accept': 'application/x-ndjson' };
    if (state.token) headers['Authorization'] = 'Bearer ' + state.token;
    return fetch(url, { method: 'GET', headers: headers, credentials: 'omit', cache: 'no-store' }).catch(function () {
      var netErr = new Error(t('gui.ui.error.network'));
      netErr.status = 0;
      netErr.code = 'network';
      throw netErr;
    }).then(function (res) {
      if (!res.ok) {
        return res.json().catch(function () { return {}; }).then(function (body) {
          var err = new Error((body && body.error) || t('gui.ui.error.request_failed'));
          err.status = res.status;
          err.code = (body && body.code) || '';
          if (res.status === 401) {
            handleUnauthorized();
          } else if (res.status === 423 || err.code === 'master_password_locked') {
            if (state.screen === 'app') {
              if (state.meta) state.meta.locked = true;
              openUnlockSheet();
            }
          }
          throw err;
        });
      }
      if (!res.body || typeof res.body.getReader !== 'function') {
        return res.text().then(function (txt) {
          var lines = txt.split('\n');
          for (var i = 0; i < lines.length; i++) {
            var line = lines[i].trim();
            if (!line) continue;
            try { handleStreamEvent(JSON.parse(line)); } catch (_) {}
          }
        });
      }
      var reader = res.body.getReader();
      var decoder = new TextDecoder('utf-8');
      var buffer = '';
      function pump() {
        return reader.read().then(function (chunk) {
          if (chunk.done) {
            var tail = (buffer + decoder.decode()).trim();
            if (tail) {
              try { handleStreamEvent(JSON.parse(tail)); } catch (_) {}
            }
            return;
          }
          buffer += decoder.decode(chunk.value, { stream: true });
          var idx;
          while ((idx = buffer.indexOf('\n')) !== -1) {
            var line = buffer.slice(0, idx).trim();
            buffer = buffer.slice(idx + 1);
            if (!line) continue;
            try { handleStreamEvent(JSON.parse(line)); } catch (_) {}
          }
          return pump();
        });
      }
      return pump();
    });
  }

  function fetchQuota(manual) {
    if (state.quota.inFlight) {
      state.quota.pending = true;
      state.quota.pendingManual = state.quota.pendingManual || !!manual;
      if (manual) {
        state.quota.refreshing = true;
        if (state.screen === 'app' && state.tab === 'overview') updateRefreshButton();
      }
      return Promise.resolve();
    }
    if (!state.token || !state.meta || state.screen !== 'app') return Promise.resolve();
    var isFirst = !state.quota.data;
    state.quota.inFlight = true;
    state.quota.streaming = true;
    state.quota.streamDone = 0;
    state.quota.streamTotal = 0;
    state.quota.error = null;
    if (manual) state.quota.refreshing = true;
    if (isFirst) state.quota.loading = true;
    if (state.screen === 'app' && state.tab === 'overview') {
      if (isFirst) renderOverview();
      else if (manual) updateRefreshButton();
    }
    return fetchQuotaStream(!!manual).catch(function (e) {
      if (isAuthError(e)) {
        state.quota.error = null;
      } else {
        state.quota.error = errMessage(e);
      }
    }).then(function () {
      state.quota.inFlight = false;
      state.quota.loading = false;
      state.quota.refreshing = false;
      state.quota.streaming = false;
      state.quota.cached = false;
      if (state.screen === 'app' && state.tab === 'overview') {
        if (!document.getElementById('ov-results') && !document.getElementById('page-overview')) {
          renderOverview();
        } else if (state.meta && Number(state.meta.account_count) === 0) {
          renderOverview();
        } else if (!document.getElementById('ov-results')) {
          renderOverview();
        } else {
          updateQuotaDom();
        }
      }
      if (state.quota.data && !state.quota.error) prefetchResetCredits(!!manual);
      maybeNotifyReminders();
      if (state.quota.pending) {
        var m = state.quota.pendingManual;
        state.quota.pending = false;
        state.quota.pendingManual = false;
        state.quota.refreshing = false;
        fetchQuota(!!m);
      }
    });
  }

  // ---------- Codex reset credits ----------

  function resetAccountKey(acc) {
    return String(acc && acc.account != null ? acc.account : '').trim();
  }

  function resetCreditsSummaryFor(acc) {
    var rc = acc && acc.quota && acc.quota.resetCredits;
    if (!rc || typeof rc !== 'object') return null;
    var count = Number(rc.availableCount);
    if (!isFinite(count) || count < 0) count = 0;
    return { availableCount: Math.floor(count) };
  }

  function resetCreditsState(key) {
    var st = state.resetCredits[key];
    if (!st) {
      st = makeResetCreditsState();
      state.resetCredits[key] = st;
    }
    return st;
  }

  function findQuotaAccount(key) {
    var accounts = (state.quota.data && Array.isArray(state.quota.data.accounts)) ? state.quota.data.accounts : [];
    for (var i = 0; i < accounts.length; i++) {
      if (resetAccountKey(accounts[i]) === key) return accounts[i];
    }
    return null;
  }

  function rerenderResetCreditsSheet(key) {
    if (state.sheet && state.sheet.type === 'reset-credits' && state.sheet.account === key) {
      renderSheet(false);
    }
  }

  function afterResetCreditsChange(key) {
    rerenderResetCreditsSheet(key);
    if (state.screen === 'app' && state.tab === 'overview') updateQuotaDom();
    maybeNotifyReminders();
  }

  function fetchResetCredits(acc, manual) {
    var key = resetAccountKey(acc);
    if (!key || !state.token || !state.meta || state.screen !== 'app') return Promise.resolve();
    var st = resetCreditsState(key);
    if (st.inFlight) {
      st.pending = true;
      st.pendingManual = st.pendingManual || !!manual;
      return Promise.resolve();
    }
    var first = !st.data;
    st.inFlight = true;
    st.lastAttempt = Date.now();
    st.error = null;
    if (first) st.loading = true;
    rerenderResetCreditsSheet(key);
    if (state.screen === 'app' && state.tab === 'overview') updateQuotaDom();
    var path = '/codex/reset-credits?account=' + encodeURIComponent(key) + (manual ? '&refresh=1' : '');
    return api(path).then(function (data) {
      st.data = data || { available_count: 0, credits: [] };
      st.fetchedAt = Date.now();
      st.error = null;
    }).catch(function (e) {
      if (!isAuthError(e)) st.error = errMessage(e);
      else st.error = null;
    }).then(function () {
      st.inFlight = false;
      st.loading = false;
      afterResetCreditsChange(key);
      if (st.pending) {
        var m = st.pendingManual;
        st.pending = false;
        st.pendingManual = false;
        var fresh = findQuotaAccount(key) || acc;
        fetchResetCredits(fresh, !!m);
      }
    });
  }

  function prefetchResetCredits(manual) {
    var accounts = (state.quota.data && Array.isArray(state.quota.data.accounts)) ? state.quota.data.accounts : [];
    accounts.forEach(function (acc) {
      if (acc.provider !== 'codex' || acc.error) return;
      var summary = resetCreditsSummaryFor(acc);
      if (!summary || summary.availableCount <= 0) return;
      var key = resetAccountKey(acc);
      if (!key) return;
      var st = state.resetCredits[key];
      if (st && st.inFlight) return;
      // Detail cards change rarely; refresh them in the background at most
      // every few minutes (backend TTL still governs network requests), or
      // force on an explicit user refresh.
      if (!manual && st && st.data && Date.now() - (st.fetchedAt || 0) < 5 * 60 * 1000) return;
      if (!manual && st && st.error && Date.now() - (st.lastAttempt || 0) < 5 * 60 * 1000) return;
      fetchResetCredits(acc, !!manual);
    });
  }

  function resetCreditExpiryText(value) {
    var d = parseDate(value);
    if (!d) return '';
    var diff = d.getTime() - Date.now();
    if (diff > 0 && diff <= 48 * 3600 * 1000) {
      return t('gui.ui.reset_credits.expires_in', formatDurationParts(diff) || t('gui.ui.time.less_minute'));
    }
    return t('gui.ui.reset_credits.expires', formatDateTime(d));
  }

  function resetCreditsSummaryHtml(acc) {
    var summary = resetCreditsSummaryFor(acc);
    if (!summary) return '';
    var key = resetAccountKey(acc);
    var st = state.resetCredits[key] || {};
    var detail = st.data;
    var count = summary.availableCount;
    var expiryHtml = '';
    if (count > 0) {
      var exp = detail && detail.nearest_expiry ? parseDate(detail.nearest_expiry) : null;
      if (exp) {
        expiryHtml = '<span class="reset-credit-expiry">' + esc(t('gui.ui.reset_credits.nearest_expiry', formatDateTime(exp))) + '</span>';
      } else if (detail) {
        expiryHtml = '<span class="reset-credit-expiry is-muted">' + esc(t('gui.ui.reset_credits.no_expiry')) + '</span>';
      } else if (st.inFlight || st.loading) {
        expiryHtml = '<span class="reset-credit-expiry is-muted">' + esc(t('gui.ui.reset_credits.loading_details')) + '</span>';
      } else {
        expiryHtml = '<span class="reset-credit-expiry is-muted">' + esc(t('gui.ui.reset_credits.details_failed')) + '</span>';
      }
    }
    return '<div class="reset-credit-row">' +
      '<div class="reset-credit-text">' +
      '<span class="reset-credit-label">' + icon('clock', 14) + '<span>' + esc(t('gui.ui.reset_credits.label')) + '</span></span>' +
      '<span class="reset-credit-count' + (count > 0 ? ' is-active' : '') + '">' + esc(count > 0 ? t('gui.ui.reset_credits.count_value', count) : t('gui.ui.reset_credits.none')) + '</span>' +
      expiryHtml +
      '</div>' +
      '<button type="button" class="btn btn-quiet btn-small" data-action="open-reset-credits" data-account="' + esc(key) + '">' + esc(t('gui.ui.reset_credits.view_more')) + '</button>' +
      '</div>';
  }

  function openResetCreditsSheet(key) {
    var acc = findQuotaAccount(key);
    if (!acc) return;
    var summary = resetCreditsSummaryFor(acc);
    var st = resetCreditsState(key);
    var mismatch = !!(st.data && summary && Number(st.data.available_count) !== summary.availableCount);
    setSheet({
      type: 'reset-credits',
      account: key,
      accountDisplay: acc.account_display || acc.name || key
    }, false);
    if (!st.data || mismatch) fetchResetCredits(acc, mismatch);
  }

  function refreshResetCreditsSheet() {
    var s = state.sheet;
    if (!s || s.type !== 'reset-credits') return;
    var acc = findQuotaAccount(s.account);
    if (acc) fetchResetCredits(acc, true);
  }

  function resetCreditsSheetHtml() {
    var s = state.sheet || {};
    var key = s.account || '';
    var st = state.resetCredits[key] || {};
    var body = '';
    if ((st.loading || st.inFlight) && !st.data) {
      body = '<div class="sheet-loading"><span class="spinner" aria-hidden="true"></span><span>' + esc(t('gui.ui.reset_credits.details_loading')) + '</span></div>';
    } else {
      if (st.error) {
        body += inlineErrorHtml(t('gui.ui.reset_credits.details_error'), st.error, 'reset-credits-refresh', t('gui.ui.error.retry'));
      }
      if (st.data) {
        var d = st.data;
        var count = Number(d.available_count || 0);
        var near = parseDate(d.nearest_expiry);
        var summary = near
          ? t('gui.ui.reset_credits.details_summary', count, formatDateTime(near))
          : t('gui.ui.reset_credits.details_summary_no_expiry', count);
        body += '<div class="reset-credit-sheet-summary">' + esc(summary) + '</div>';
        var credits = Array.isArray(d.credits) ? d.credits : [];
        if (!credits.length) {
          body += '<div class="reset-credit-empty">' + esc(t('gui.ui.reset_credits.details_empty')) + '</div>';
        } else {
          body += '<div class="reset-credit-list">' + credits.map(function (c) {
            var title = c.title || t('gui.ui.reset_credits.card_fallback');
            var meta = [];
            var granted = parseDate(c.granted_at);
            if (granted) meta.push(t('gui.ui.reset_credits.granted', formatDateTime(granted)));
            meta.push(c.expires_at ? resetCreditExpiryText(c.expires_at) : t('gui.ui.reset_credits.no_expiry'));
            return '<div class="reset-credit-item">' +
              '<div class="reset-credit-item-head">' +
              '<span class="reset-credit-item-title">' + esc(title) + '</span>' +
              '<span class="badge badge-green">' + esc(t('gui.ui.reset_credits.status.available')) + '</span>' +
              '</div>' +
              (c.description ? '<div class="reset-credit-item-desc">' + esc(c.description) + '</div>' : '') +
              '<div class="reset-credit-item-meta">' + esc(meta.join(' · ')) + '</div>' +
              '</div>';
          }).join('') + '</div>';
        }
        body += '<p class="field-hint">' + esc(t('gui.ui.reset_credits.details_updated')) + '</p>';
      } else if (!st.error && !st.inFlight && !st.loading) {
        body = '<div class="reset-credit-empty">' + esc(t('gui.ui.reset_credits.details_empty')) + '</div>';
      }
    }
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.reset_credits.close')) + '</button>' +
      '<button type="button" class="btn btn-secondary" data-action="reset-credits-refresh"' + (st.inFlight ? ' disabled' : '') + '>' +
      (st.inFlight ? '<span class="spinner" aria-hidden="true"></span>' : icon('refresh', 16)) +
      '<span>' + esc(t('gui.ui.reset_credits.refresh')) + '</span></button>';
    return sheetFrameHtml({
      title: t('gui.ui.reset_credits.details_title'),
      subtitle: s.accountDisplay || '',
      body: body,
      footer: footer
    });
  }

  // ---------- quota reminders ----------

  function browserRemindersSupported() {
    return typeof window !== 'undefined' && typeof window.Notification !== 'undefined';
  }

  function browserRemindersActive() {
    return !!(state.reminders && state.reminders.browserEnabled && browserRemindersSupported() && Notification.permission === 'granted');
  }

  function handleReminderPermission(permission) {
    if (permission === 'granted') {
      state.reminders.browserEnabled = true;
      showToast(t('gui.ui.reminders.browser_enabled'), 'success');
      if (state.tab === 'settings') renderSettings();
      maybeNotifyReminders();
    } else {
      state.reminders.browserEnabled = false;
      if (state.tab === 'settings') renderSettings();
      showToast(t(permission === 'denied' ? 'gui.ui.reminders.browser_denied' : 'gui.ui.reminders.enable_first'), 'warning');
    }
  }

  function enableBrowserReminders() {
    if (!browserRemindersSupported()) {
      showToast(t('gui.ui.reminders.browser_unsupported'), 'warning');
      return;
    }
    if (Notification.permission === 'granted') {
      handleReminderPermission('granted');
      return;
    }
    if (Notification.permission === 'denied') {
      handleReminderPermission('denied');
      return;
    }
    try {
      var handled = false;
      var done = function (perm) {
        if (handled) return;
        handled = true;
        handleReminderPermission(perm);
      };
      var result = Notification.requestPermission(done);
      if (result && typeof result.then === 'function') {
        result.then(done).catch(function () {});
      }
    } catch (e) {
      showToast(t('gui.ui.reminders.browser_unsupported'), 'warning');
    }
  }

  function sendTestReminder() {
    if (!browserRemindersSupported()) {
      showToast(t('gui.ui.reminders.browser_unsupported'), 'warning');
      return;
    }
    if (!browserRemindersActive()) {
      showToast(t('gui.ui.reminders.enable_first'), 'warning');
      return;
    }
    try {
      new Notification(t('gui.ui.reminders.test_title'), {
        body: t('gui.ui.reminders.test_body'),
        tag: 'tu-reminder-test'
      });
      showToast(t('gui.ui.reminders.test_sent'), 'success');
    } catch (e) {
      showToast(t('gui.ui.reminders.browser_denied'), 'warning');
    }
  }

  function collectReminders() {
    var out = [];
    var data = state.quota && state.quota.data;
    if (!data || !Array.isArray(data.accounts)) return out;
    var now = Date.now();
    var dismissed = (state.reminders && state.reminders.dismissed) || {};
    data.accounts.forEach(function (acc) {
      if (acc.error) return;
      var key = resetAccountKey(acc);
      if (!key) return;
      var label = acc.account_display || acc.name || key;
      var st = state.resetCredits[key];
      if (st && st.data && Array.isArray(st.data.credits)) {
        st.data.credits.forEach(function (credit, idx) {
          var exp = parseDate(credit.expires_at);
          if (!exp) return;
          var ms = exp.getTime() - now;
          if (ms <= 0 || ms > 24 * 3600 * 1000) return;
          var dedupe = 'reset:' + key + ':' + (credit.expires_at || idx) + ':' + (credit.granted_at || '');
          if (dismissed[dedupe]) return;
          out.push({
            key: dedupe,
            level: ms <= 6 * 3600 * 1000 ? 'urgent' : 'warn',
            title: t('gui.ui.reminders.reset_title'),
            body: t('gui.ui.reminders.reset_body', label, formatDurationParts(ms) || t('gui.ui.time.less_minute')),
            sort: ms
          });
        });
      }
      var quota = acc.quota || {};
      WINDOW_DEFS.forEach(function (def) {
        // Skip 5-hour rolling windows: they always reset within 5 hours, so
        // alerting <=6h before reset spams every healthy account.
        if (def.key === 'rolling') return;
        var w = quota[def.key];
        if (!w || w.status !== 'ok') return;
        var reset = parseDate(w.resetsAt);
        if (!reset) return;
        var ms = reset.getTime() - now;
        if (ms <= 0 || ms > 12 * 3600 * 1000) return;
        var rem = windowRemaining(w);
        if (rem === null || rem < 50) return;
        var dedupe = 'window:' + key + ':' + def.key + ':' + (w.resetsAt || '');
        if (dismissed[dedupe]) return;
        out.push({
          key: dedupe,
          level: 'warn',
          title: t('gui.ui.reminders.window_title'),
          body: t('gui.ui.reminders.window_body', label, t(def.labelKey), formatPercentValue(rem), formatDurationParts(ms) || t('gui.ui.time.less_minute')),
          sort: ms
        });
      });
    });
    out.sort(function (a, b) { return a.sort - b.sort; });
    return out;
  }

  function remindersHtml() {
    var items = collectReminders();
    if (!items.length) return '';
    var dismissAllBtn = items.length > 1
      ? '<button type="button" class="btn btn-quiet btn-xs" data-action="dismiss-all-reminders">' + esc(t('gui.ui.reminders.dismiss_all')) + '</button>'
      : '';
    return '<section class="card reminder-banner" aria-live="polite">' +
      '<div class="reminder-head">' + icon('clock', 18) +
      '<span class="reminder-title">' + esc(t('gui.ui.reminders.banner_title')) + '</span>' +
      '<span class="badge badge-orange">' + items.length + '</span>' + dismissAllBtn + '</div>' +
      '<div class="reminder-list">' + items.map(function (r) {
        return '<div class="reminder-item' + (r.level === 'urgent' ? ' is-urgent' : '') + '">' +
          '<div class="reminder-text"><strong>' + esc(r.title) + '</strong><span>' + esc(r.body) + '</span></div>' +
          '<button type="button" class="btn btn-quiet btn-small" data-action="dismiss-reminder" data-reminder="' + esc(r.key) + '">' + esc(t('gui.ui.reminders.dismiss')) + '</button>' +
          '</div>';
      }).join('') + '</div></section>';
  }

  function maybeNotifyReminders() {
    if (!browserRemindersActive()) return;
    var items = collectReminders();
    if (!items.length) return;
    var notified = state.reminders.notified || (state.reminders.notified = {});
    var changed = false;
    items.forEach(function (r) {
      if (notified[r.key]) return;
      try {
        new Notification(r.title, { body: r.body, tag: r.key });
        notified[r.key] = Date.now();
        changed = true;
      } catch (e) {}
    });
    if (changed) {
      var cutoff = Date.now() - 7 * 24 * 3600 * 1000;
      Object.keys(notified).forEach(function (k) {
        if (notified[k] < cutoff) delete notified[k];
      });
    }
  }

  function fetchAccounts() {
    if (state.accounts.inFlight) {
      state.accounts.pending = true;
      return Promise.resolve();
    }
    if (!state.token || !state.meta || state.screen !== 'app') return Promise.resolve();
    var first = !state.accounts.data;
    state.accounts.inFlight = true;
    state.accounts.error = null;
    if (first) state.accounts.loading = true;
    if (state.screen === 'app' && state.tab === 'accounts' && first) renderAccounts();
    return api('/accounts').then(function (data) {
      state.accounts.data = data || { providers: [], total_accounts: 0 };
      state.accounts.loaded = true;
      state.accounts.error = null;
    }).catch(function (e) {
      if (!isAuthError(e)) state.accounts.error = errMessage(e);
      else state.accounts.error = null;
    }).then(function () {
      state.accounts.inFlight = false;
      state.accounts.loading = false;
      if (state.screen === 'app' && state.tab === 'accounts') renderAccounts();
      else if (state.screen === 'app' && state.tab === 'overview' && state.quota.data) updateQuotaDom();
      if (state.accounts.pending) {
        state.accounts.pending = false;
        fetchAccounts();
      }
    });
  }

  function renderManagedFor(kind) {
    if (state.screen !== 'app') return;
    if (kind === 'agy') {
      if (state.tab === 'gemini') renderGemini();
    } else if (state.tab === 'codex') {
      renderCodex();
    }
  }

  function fetchTokenData(kind, path, manual) {
    var st = state[kind];
    if (!st) return Promise.resolve();
    if (st.inFlight) {
      st.pending = true;
      return Promise.resolve();
    }
    if (!state.token || !state.meta || state.screen !== 'app') return Promise.resolve();
    var first = !st.data;
    st.inFlight = true;
    st.error = null;
    st.loading = first;
    if (manual) st.refreshing = true;
    renderManagedFor(kind);
    return api(path).then(function (data) {
      st.data = data || {};
      st.loaded = true;
      st.error = null;
    }).catch(function (e) {
      if (!isAuthError(e)) st.error = errMessage(e);
      else st.error = null;
    }).then(function () {
      st.inFlight = false;
      st.loading = false;
      st.refreshing = false;
      renderManagedFor(kind);
      if (st.pending) {
        st.pending = false;
        fetchTokenData(kind, path, false);
      }
    });
  }

  function fetchCodex(manual) {
    return fetchTokenData('codex', '/codex', manual);
  }

  function fetchCodexSessions(manual) {
    return fetchTokenData('codexSessions', '/codex/sessions', manual);
  }

  function fetchAgy(manual) {
    return fetchTokenData('agy', '/agy', manual);
  }

  function fetchAlias(manual) {
    if (state.alias.inFlight) return Promise.resolve();
    if (!state.token || !state.meta || state.screen !== 'app') return Promise.resolve();
    state.alias.inFlight = true;
    state.alias.error = null;
    state.alias.loading = !state.alias.data;
    if (state.tab === 'settings') renderSettings();
    return api('/alias').then(function (data) {
      state.alias.data = data || {};
      state.alias.loaded = true;
      state.alias.error = null;
    }).catch(function (e) {
      if (!isAuthError(e)) state.alias.error = errMessage(e);
      else state.alias.error = null;
    }).then(function () {
      state.alias.inFlight = false;
      state.alias.loading = false;
      if (state.tab === 'settings') renderSettings();
    });
  }

  // ---------- screens ----------

  function render() {
    if (state.screen === 'loading') renderSplash();
    else if (state.screen === 'token') renderTokenScreen();
    else if (state.screen === 'fatal') renderFatalScreen();
    else if (state.screen === 'ended') renderEndedScreen();
  }

  function renderSplash() {
    if (!appEl) return;
    appEl.innerHTML = '<div class="screen splash-screen">' +
      '<img class="splash-mark" src="/assets/icon.svg" alt="" width="72" height="72">' +
      '<span class="spinner spinner-lg" aria-hidden="true"></span>' +
      '<p class="splash-text">' + esc(t('gui.ui.loading')) + '</p>' +
      '</div>';
  }

  function renderTokenScreen() {
    if (!appEl) return;
    var err = state.tokenError || '';
    appEl.innerHTML = '<div class="screen auth-screen">' +
      '<div class="auth-glow auth-glow-a" aria-hidden="true"></div>' +
      '<div class="auth-glow auth-glow-b" aria-hidden="true"></div>' +
      '<div class="card auth-card">' +
      '<img class="auth-mark" src="/assets/icon.svg" alt="" width="78" height="78">' +
      '<h1 class="auth-title">' + esc(t('gui.ui.auth.title')) + '</h1>' +
      '<p class="auth-body">' + esc(t('gui.ui.auth.body')) + '</p>' +
      '<form class="auth-form" data-form="token" novalidate>' +
      '<label class="field-label" for="token-input">' + esc(t('gui.ui.auth.token_label')) + '</label>' +
      '<input id="token-input" class="input" type="password" autocomplete="off" spellcheck="false" autocapitalize="off" placeholder="' + esc(t('gui.ui.auth.token_placeholder')) + '">' +
      '<div class="form-error" data-auth-error ' + (err ? '' : 'hidden') + '>' + esc(err) + '</div>' +
      '<button type="submit" class="btn btn-primary btn-block">' + esc(t('gui.ui.auth.connect')) + '</button>' +
      '</form>' +
      '<p class="auth-hint">' + esc(t('gui.ui.auth.hint')) + '</p>' +
      '</div>' +
      '</div>';
    var input = document.getElementById('token-input');
    if (input) input.focus();
  }

  function renderFatalScreen() {
    if (!appEl) return;
    appEl.innerHTML = '<div class="screen auth-screen">' +
      '<div class="auth-glow auth-glow-a" aria-hidden="true"></div>' +
      '<div class="auth-glow auth-glow-b" aria-hidden="true"></div>' +
      '<div class="card auth-card auth-card-narrow">' +
      '<img class="auth-mark" src="/assets/icon.svg" alt="" width="64" height="64">' +
      '<h1 class="auth-title">' + esc(t('gui.ui.error.title')) + '</h1>' +
      '<p class="auth-body">' + esc(t('gui.ui.error.body')) + '</p>' +
      '<div class="form-error" role="alert">' + esc(state.fatalError || '') + '</div>' +
      '<button type="button" class="btn btn-primary btn-block" data-action="retry-meta">' + esc(t('gui.ui.error.retry')) + '</button>' +
      '</div>' +
      '</div>';
  }

  function renderEndedScreen() {
    if (appEl) {
      appEl.innerHTML = '<div class="screen auth-screen ended-screen">' +
        '<div class="card auth-card auth-card-narrow">' +
        '<div class="ended-icon" aria-hidden="true">' + icon('power', 30) + '</div>' +
        '<h1 class="auth-title">' + esc(t('gui.ui.ended.title')) + '</h1>' +
        '<p class="auth-body">' + esc(t('gui.ui.ended.body')) + '</p>' +
        '</div>' +
        '</div>';
    }
    document.title = t('gui.ui.app.name');
    if (sheetEl) sheetEl.innerHTML = '';
    if (toastEl) toastEl.innerHTML = '';
    document.body.classList.remove('sheet-open');
  }

  // ---------- app shell ----------

  function navItemsHtml(mobile) {
    var cls = mobile ? 'tab-item' : 'nav-item';
    return NAV_ITEMS.map(function (item) {
      var active = state.tab === item.id;
      return '<button type="button" class="' + cls + (active ? ' is-active' : '') + '" data-action="tab" data-tab="' + item.id + '"' + (active ? ' aria-current="page"' : '') + '>' +
        icon(item.icon, mobile ? 22 : 20) +
        '<span>' + esc(t(item.labelKey)) + '</span>' +
        '</button>';
    }).join('');
  }

  function renderChrome() {
    if (state.screen !== 'app') return;
    var sidebar = document.getElementById('sidebar');
    var mobileHeader = document.getElementById('mobile-header');
    var tabbar = document.getElementById('tabbar');
    var meta = state.meta || {};
    if (sidebar) {
      var themeIcon = state.theme === 'light' ? 'sun' : state.theme === 'dark' ? 'moon' : 'monitor';
      var themeLabel = t('gui.ui.settings.theme.' + (state.theme || 'system'));
      sidebar.innerHTML = '<div class="brand">' +
        '<img class="brand-mark" src="/assets/icon.svg" alt="" width="42" height="42">' +
        '<div class="brand-text">' +
        '<div class="brand-name">' + esc(t('gui.ui.app.name')) + '</div>' +
        '<div class="brand-tag">' + esc(t('gui.ui.app.tagline')) + '</div>' +
        '</div>' +
        '</div>' +
        '<nav class="side-nav" aria-label="' + esc(t('gui.ui.nav.primary')) + '">' + navItemsHtml(false) + '</nav>' +
        '<div class="sidebar-foot">' +
        '<div class="sidebar-theme-row">' +
        '<button type="button" class="theme-quick-btn" data-action="cycle-theme" title="' + esc(t('gui.ui.settings.theme')) + '">' + icon(themeIcon, 14) + '<span>' + esc(themeLabel) + '</span></button>' +
        '</div>' +
        '<div class="foot-row">' +
        '<span class="env-pill" title="' + esc(meta.config_path || '') + '">' + icon('monitor', 14) + '<span>' + esc(platformLabel()) + '</span></span>' +
        '<span class="foot-version">' + esc(t('gui.ui.app.version_label', meta.version || '—')) + '</span>' +
        '</div>' +
        '<div class="foot-note"><span class="status-dot status-green"></span><span>' + esc(t('gui.ui.app.local_only')) + '</span></div>' +
        '</div>';
    }
    if (mobileHeader) {
      mobileHeader.innerHTML = '<img class="mobile-mark" src="/assets/icon.svg" alt="" width="28" height="28">' +
        '<span class="mobile-title">' + esc(t('gui.ui.app.name')) + '</span>' +
        '<span class="mobile-page">' + esc(currentTabLabel()) + '</span>';
    }
    if (tabbar) {
      tabbar.innerHTML = navItemsHtml(true);
    }
  }

  function mountApp() {
    if (!appEl) return;
    appEl.innerHTML = '<div class="shell">' +
      '<aside class="sidebar" id="sidebar"></aside>' +
      '<div class="content-col">' +
      '<header class="mobile-header" id="mobile-header"></header>' +
      '<main class="main" id="main"></main>' +
      '</div>' +
      '<nav class="tabbar" id="tabbar" aria-label="' + esc(t('gui.ui.nav.primary')) + '"></nav>' +
      '</div>';
    renderChrome();
    renderCurrentPage();
  }

  function renderCurrentPage() {
    if (state.screen !== 'app') return;
    if (state.tab === 'overview') renderOverview();
    else if (state.tab === 'accounts') renderAccounts();
    else if (state.tab === 'import') renderImport();
    else if (state.tab === 'codex') renderCodex();
    else if (state.tab === 'gemini') renderGemini();
    else if (state.tab === 'settings') renderSettings();
  }

  function switchTab(tab) {
    if (TABS.indexOf(tab) === -1) return;
    if (state.tab === tab) return;
    state.tab = tab;
    renderChrome();
    renderCurrentPage();
    window.scrollTo(0, 0);
    if (tab === 'accounts' && !state.accounts.loaded && !state.accounts.inFlight && !state.accounts.error) {
      fetchAccounts();
    }
    if (tab === 'codex') {
      if (!state.codex.loaded && !state.codex.inFlight && !state.codex.error) fetchCodex(false);
      if (!state.codexSessions.loaded && !state.codexSessions.inFlight && !state.codexSessions.error) fetchCodexSessions(false);
    }
    if (tab === 'gemini' && !state.agy.loaded && !state.agy.inFlight && !state.agy.error) {
      fetchAgy(false);
    }
    if (tab === 'overview' && state.meta && !state.meta.locked && Number(state.meta.account_count) !== 0) {
      if (!state.quota.data && !state.quota.loading && !state.quota.inFlight && !state.quota.error) {
        fetchQuota(false);
      } else if (state.quota.data && !state.quota.inFlight && state.quota.lastFetchedAt && Date.now() - state.quota.lastFetchedAt > 60000) {
        fetchQuota(false);
      }
    }
  }

  function pageHeaderHtml(opts) {
    return '<header class="page-header">' +
      '<div class="page-heading">' +
      '<h1 class="large-title">' + esc(opts.title) + '</h1>' +
      '<div class="page-subtitle">' + (opts.subtitle || '') + '</div>' +
      '</div>' +
      (opts.actions ? '<div class="page-actions">' + opts.actions + '</div>' : '') +
      '</header>';
  }

  function overviewUpdatedHtml() {
    if (state.quota.streaming) {
      if (state.quota.streamTotal > 0) {
        return '<span class="stream-pill"><span class="spinner spinner-xs" aria-hidden="true"></span><span>' +
          esc(t('gui.ui.overview.streaming', state.quota.streamDone, state.quota.streamTotal)) + '</span></span>';
      }
      if (state.quota.cached) {
        return '<span class="stream-pill"><span class="spinner spinner-xs" aria-hidden="true"></span><span>' +
          esc(t('gui.ui.overview.cached_badge')) + '</span></span>';
      }
    }
    if (!state.quota.data) {
      if (state.quota.loading) return esc(t('gui.ui.loading'));
      return esc(t('gui.ui.overview.never_updated'));
    }
    var d = parseDate(state.quota.data.fetched_at);
    if (!d) return esc(t('gui.ui.overview.never_updated'));
    return esc(t('gui.ui.overview.updated_at', formatClock(d)));
  }

  function refreshButtonHtml() {
    var refreshing = state.quota.refreshing;
    return '<button type="button" id="ov-refresh-btn" class="btn btn-secondary" data-action="refresh-quota"' + (refreshing ? ' disabled' : '') + '>' +
      (refreshing ? '<span class="spinner" aria-hidden="true"></span>' : icon('refresh', 18)) +
      '<span class="btn-label">' + esc(refreshing ? t('gui.ui.overview.refreshing') : t('gui.ui.overview.refresh')) + '</span>' +
      '</button>';
  }

  function updateRefreshButton() {
    var old = document.getElementById('ov-refresh-btn');
    if (!old) return;
    var wrap = document.createElement('div');
    wrap.innerHTML = refreshButtonHtml();
    var next = wrap.firstElementChild;
    if (next) old.parentNode.replaceChild(next, old);
  }

  // ---------- overview ----------

  function accountWindows(acc) {
    var quota = acc && acc.quota;
    if (!quota || typeof quota !== 'object') return [];
    var out = [];
    for (var i = 0; i < WINDOW_DEFS.length; i++) {
      var def = WINDOW_DEFS[i];
      var w = quota[def.key];
      if (w && typeof w === 'object' && !Array.isArray(w)) {
        out.push({ key: def.key, labelKey: def.labelKey, window: w });
      }
    }
    return out;
  }

  function isExhausted(acc) {
    var wins = accountWindows(acc);
    for (var i = 0; i < wins.length; i++) {
      if (wins[i].window.status === 'exhausted') return true;
    }
    return false;
  }

  function groupKeyForAccount(acc) {
    if (isExhausted(acc)) return 'exhausted';
    if (acc.mode === 'coding-plan' || acc.mode === 'token-plan' || acc.mode === 'payg') return acc.mode;
    return 'other';
  }

  function filterMatch(acc, filterId) {
    var exh = isExhausted(acc);
    if (filterId === 'all') return true;
    if (filterId === 'exhausted') return exh;
    if (exh) return false;
    if (filterId === 'subscription') return acc.mode === 'coding-plan' || acc.mode === 'token-plan';
    if (filterId === 'payg') return acc.mode === 'payg';
    if (filterId === 'other') return acc.mode !== 'coding-plan' && acc.mode !== 'token-plan' && acc.mode !== 'payg';
    return true;
  }

  function matchesSearch(acc, query) {
    if (!query) return true;
    var q = query.toLowerCase();
    var fields = [acc.provider_display, acc.provider_short, acc.provider_code, acc.provider, acc.account_display, acc.account, acc.name, acc.plan_type];
    for (var i = 0; i < fields.length; i++) {
      if (fields[i] && String(fields[i]).toLowerCase().indexOf(q) !== -1) return true;
    }
    return false;
  }

  function hasAttentionWindow(acc) {
    var th = thresholds();
    var wins = accountWindows(acc);
    for (var i = 0; i < wins.length; i++) {
      var w = wins[i].window;
      if (w.status !== 'ok') continue;
      var rem = windowRemaining(w);
      if (rem === null) continue;
      if (100 - rem >= th.warning) return true;
    }
    return false;
  }

  function computeQuotaStats() {
    var accounts = (state.quota.data && Array.isArray(state.quota.data.accounts)) ? state.quota.data.accounts : [];
    var healthy = 0, attention = 0, exhausted = 0;
    for (var i = 0; i < accounts.length; i++) {
      var acc = accounts[i];
      if (isExhausted(acc)) exhausted++;
      else if (acc.error) attention++;
      else if (hasAttentionWindow(acc)) attention++;
      else healthy++;
    }
    return { total: accounts.length, healthy: healthy, attention: attention, exhausted: exhausted };
  }

  function statsHtml() {
    var counts = state.quota.data ? computeQuotaStats() : { healthy: '–', attention: '–', exhausted: '–' };
    return '<div class="stat-card">' +
      '<div class="stat-icon tone-green">' + icon('check', 18) + '</div>' +
      '<div class="stat-body"><div class="stat-value">' + esc(counts.healthy) + '</div><div class="stat-label">' + esc(t('gui.ui.overview.stat.healthy')) + '</div></div>' +
      '</div>' +
      '<div class="stat-card">' +
      '<div class="stat-icon tone-orange">' + icon('alert', 18) + '</div>' +
      '<div class="stat-body"><div class="stat-value">' + esc(counts.attention) + '</div><div class="stat-label">' + esc(t('gui.ui.overview.stat.attention')) + '</div></div>' +
      '</div>' +
      '<div class="stat-card">' +
      '<div class="stat-icon tone-red">' + icon('x', 18) + '</div>' +
      '<div class="stat-body"><div class="stat-value">' + esc(counts.exhausted) + '</div><div class="stat-label">' + esc(t('gui.ui.overview.stat.exhausted')) + '</div></div>' +
      '</div>';
  }

  function chipsHtml() {
    var accounts = (state.quota.data && Array.isArray(state.quota.data.accounts)) ? state.quota.data.accounts : [];
    return FILTERS.map(function (f) {
      var count = 0;
      for (var i = 0; i < accounts.length; i++) {
        if (filterMatch(accounts[i], f.id)) count++;
      }
      var active = state.overviewFilter === f.id;
      return '<button type="button" class="chip' + (active ? ' is-active' : '') + '" data-action="filter" data-filter="' + f.id + '" aria-pressed="' + (active ? 'true' : 'false') + '">' +
        esc(t(f.labelKey)) + '<span class="chip-count">' + count + '</span>' +
        '</button>';
    }).join('');
  }

  function updateOverviewFilterDom() {
    var chips = document.querySelectorAll('.chip[data-filter]');
    for (var i = 0; i < chips.length; i++) {
      var active = chips[i].getAttribute('data-filter') === state.overviewFilter;
      chips[i].classList.toggle('is-active', active);
      chips[i].setAttribute('aria-pressed', active ? 'true' : 'false');
    }
    var results = document.getElementById('ov-results');
    if (results) results.innerHTML = quotaResultsHtml();
  }

  function exhaustedRecoveryMs(acc) {
    var wins = accountWindows(acc);
    var latest = null;
    for (var i = 0; i < wins.length; i++) {
      if (wins[i].window.status !== 'exhausted') continue;
      var d = parseDate(wins[i].window.resetsAt);
      if (d && (latest === null || d.getTime() > latest)) latest = d.getTime();
    }
    return latest;
  }

  function tightestRemaining(acc) {
    if (!acc || acc.error || acc.mode === 'payg') return null;
    if (isExhausted(acc)) return 0;
    var wins = accountWindows(acc);
    var best = null;
    for (var i = 0; i < wins.length; i++) {
      var w = wins[i].window;
      if (w.status !== 'ok' && w.status !== 'exhausted') continue;
      var rem = w.status === 'exhausted' ? 0 : windowRemaining(w);
      if (rem === null) continue;
      if (best === null || rem < best) best = rem;
    }
    return best;
  }

  function managedInfoForQuotaAccount(acc) {
    if (!acc || (acc.provider !== 'codex' && acc.provider !== 'antigravity')) return null;
    var info = findAccountInfo(acc.provider, acc.account);
    if (info && info.account) {
      return {
        managed: !!info.account.managed,
        active: !!info.account.active,
        providerDisplay: info.providerDisplay || acc.provider_display || acc.provider,
        accountDisplay: info.accountDisplay || acc.account_display || acc.account
      };
    }
    return null;
  }

  function recommendedSwitchesHtml(accounts) {
    if (!Array.isArray(accounts) || !accounts.length) return '';
    var providers = ['codex', 'antigravity'];
    var banners = [];
    for (var pIdx = 0; pIdx < providers.length; pIdx++) {
      var pid = providers[pIdx];
      var activeAcc = null;
      var activeRem = null;
      var bestAlt = null;
      var bestAltRem = -1;
      for (var i = 0; i < accounts.length; i++) {
        var acc = accounts[i];
        if (acc.provider !== pid) continue;
        var mInfo = managedInfoForQuotaAccount(acc);
        var rem = tightestRemaining(acc);
        if (mInfo && mInfo.active) {
          activeAcc = acc;
          activeRem = rem;
        } else if (mInfo && mInfo.managed && rem !== null && rem > bestAltRem) {
          bestAlt = acc;
          bestAltRem = rem;
        }
      }
      if (!activeAcc || !bestAlt || activeRem === null) continue;
      var shouldSuggest = (activeRem === 0 && bestAltRem > 0) || (activeRem < 20 && bestAltRem >= Math.max(25, activeRem + 15));
      if (!shouldSuggest) continue;
      var activeLabel = (activeAcc.provider_short || activeAcc.provider_display || pid) + ' · ' + (activeAcc.account_display || activeAcc.account);
      var altLabel = bestAlt.account_display || bestAlt.account;
      banners.push(
        '<div class="recommend-banner">' +
        '<div class="recommend-banner-main">' +
        '<span class="recommend-icon">' + icon('swap', 16) + '</span>' +
        '<span>' + esc(t('gui.ui.overview.recommended_switch', activeLabel, altLabel, formatPercentValue(bestAltRem))) + '</span>' +
        '</div>' +
        '<button type="button" class="btn btn-primary btn-small" data-action="open-switch" data-provider="' + esc(pid) + '" data-account="' + esc(bestAlt.account) + '" data-provider-display="' + esc(bestAlt.provider_display || pid) + '" data-display="' + esc(altLabel) + '">' +
        icon('swap', 14) + '<span>' + esc(t('gui.ui.overview.recommended_action')) + '</span>' +
        '</button>' +
        '</div>'
      );
    }
    return banners.join('');
  }

  function formatRunwayDuration(secs) {
    var s = Number(secs);
    if (!isFinite(s) || s <= 0) return '0m';
    if (s < 3600) return Math.max(1, Math.round(s / 60)) + 'm';
    if (s < 86400) {
      var h = Math.floor(s / 3600);
      var m = Math.round((s % 3600) / 60);
      return m > 0 && h < 12 ? (h + 'h ' + m + 'm') : (h + 'h');
    }
    var d = Math.floor(s / 86400);
    var rh = Math.floor((s % 86400) / 3600);
    return rh > 0 ? (d + 'd ' + rh + 'h') : (d + 'd');
  }

  function sparklineSvgHtml(points, tone) {
    if (!Array.isArray(points) || points.length < 2) return '';
    var w = 72, h = 20, pad = 2;
    var step = (w - pad * 2) / (points.length - 1);
    var coords = [];
    for (var i = 0; i < points.length; i++) {
      var x = pad + i * step;
      var v = clampNum(points[i], 0, 100);
      var y = pad + (1 - v / 100) * (h - pad * 2);
      coords.push(x.toFixed(1) + ',' + y.toFixed(1));
    }
    return '<svg class="sparkline tone-' + esc(tone) + '" viewBox="0 0 ' + w + ' ' + h + '" width="' + w + '" height="' + h + '" aria-hidden="true">' +
      '<polyline fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" points="' + coords.join(' ') + '"/>' +
      '</svg>';
  }

  function runwayLineHtml(acc) {
    var runways = state.quota.data && state.quota.data.runways;
    if (!runways || typeof runways !== 'object') return '';
    var r = runways[accountPrefKey(acc.provider, acc.account)];
    if (!r || typeof r !== 'object') return '';
    var tone = 'blue';
    var label = '';
    var rate = Number(r.burn_rate_per_hour);
    if (isFinite(rate) && rate > 0.05) {
      var rateText = formatPercentValue(rate);
      if (r.will_survive_reset === true) {
        tone = 'green';
        label = t('gui.ui.card.runway_safe', rateText);
      } else {
        tone = r.will_survive_reset === false ? 'orange' : 'blue';
        label = t('gui.ui.card.runway_warn', formatRunwayDuration(r.estimated_deplete_secs), rateText);
      }
    } else if (Array.isArray(r.sparkline) && r.sparkline.length >= 2) {
      tone = 'green';
      label = t('gui.ui.card.runway_stable');
    } else {
      return '';
    }
    return '<div class="runway-row tone-' + tone + '">' +
      '<span class="runway-label">' + esc(label) + '</span>' +
      sparklineSvgHtml(r.sparkline, tone) +
      '</div>';
  }

  function cardFooterActionsHtml(acc) {
    var key = accountPrefKey(acc.provider, acc.account);
    var isPinned = !!pinnedSet()[key];
    var isHidden = !!hiddenSet()[key];
    var mInfo = managedInfoForQuotaAccount(acc);
    var left = [];
    if (mInfo && mInfo.managed && !mInfo.active) {
      left.push(
        '<button type="button" class="btn btn-quiet btn-xs btn-card-switch" data-action="open-switch" data-provider="' + esc(acc.provider) + '" data-account="' + esc(acc.account) + '" data-provider-display="' + esc(mInfo.providerDisplay) + '" data-display="' + esc(mInfo.accountDisplay) + '">' +
        icon('swap', 13) + '<span>' + esc(t('gui.ui.card.switch_here')) + '</span>' +
        '</button>'
      );
    }
    var right = [
      '<button type="button" class="icon-btn icon-btn-xs' + (isPinned ? ' is-pinned' : '') + '" data-action="toggle-pin" data-provider="' + esc(acc.provider) + '" data-account="' + esc(acc.account) + '" data-pinned="' + (isPinned ? '1' : '0') + '" title="' + esc(t(isPinned ? 'gui.ui.card.unpin' : 'gui.ui.card.pin')) + '" aria-label="' + esc(t(isPinned ? 'gui.ui.card.unpin' : 'gui.ui.card.pin')) + '">' + icon('pin', 13) + '</button>',
      '<button type="button" class="icon-btn icon-btn-xs" data-action="toggle-hide" data-provider="' + esc(acc.provider) + '" data-account="' + esc(acc.account) + '" data-hidden="' + (isHidden ? '1' : '0') + '" title="' + esc(t(isHidden ? 'gui.ui.card.unhide' : 'gui.ui.card.hide')) + '" aria-label="' + esc(t(isHidden ? 'gui.ui.card.unhide' : 'gui.ui.card.hide')) + '">' + icon(isHidden ? 'eye' : 'eyeOff', 13) + '</button>'
    ];
    return '<div class="quota-card-footer">' +
      '<div class="quota-card-footer-left">' + left.join('') + '</div>' +
      '<div class="quota-card-footer-right">' + right.join('') + '</div>' +
      '</div>';
  }

  function handleToggleAccountPref(providerId, accountName, field, nextVal) {
    var payload = { provider: providerId, account: accountName };
    payload[field] = !!nextVal;
    api('/actions/preferences/accounts', { method: 'POST', body: payload }).then(function (res) {
      if (res) applyPrefLists(res.pinned_accounts, res.hidden_accounts);
      updateQuotaDom();
      showToast(t('gui.ui.card.prefs_saved'));
    }).catch(function (e) {
      showToast(errMessage(e), 'error');
    });
  }

  function isAccountActive(acc) {
    if (!acc) return false;
    if (acc.active) return true;
    var info = findAccountInfo(acc.provider, acc.account);
    return !!(info && info.account && info.account.active);
  }

  function isAccountDefault(acc) {
    if (!acc) return false;
    if (acc.default) return true;
    var info = findAccountInfo(acc.provider, acc.account);
    return !!(info && info.account && info.account.default);
  }

  function providerAccountCounts(accounts) {
    var counts = {};
    if (!Array.isArray(accounts)) return counts;
    for (var i = 0; i < accounts.length; i++) {
      var pid = String(accounts[i].provider || '').toLowerCase();
      if (!pid) continue;
      counts[pid] = (counts[pid] || 0) + 1;
    }
    return counts;
  }

  function sortProviderCards(cards) {
    return cards.slice().sort(function (a, b) {
      var aAct = isAccountActive(a) ? 1 : 0;
      var bAct = isAccountActive(b) ? 1 : 0;
      if (aAct !== bAct) return bAct - aAct;
      var aDef = isAccountDefault(a) ? 1 : 0;
      var bDef = isAccountDefault(b) ? 1 : 0;
      if (aDef !== bDef) return bDef - aDef;
      var aErr = a.error ? 1 : 0;
      var bErr = b.error ? 1 : 0;
      if (aErr !== bErr) return aErr - bErr;
      var aExh = isExhausted(a) ? 1 : 0;
      var bExh = isExhausted(b) ? 1 : 0;
      if (aExh !== bExh) return aExh - bExh;
      var aRem = tightestRemaining(a);
      var bRem = tightestRemaining(b);
      if (aRem !== null && bRem !== null && aRem !== bRem) return bRem - aRem;
      return 0;
    });
  }

  function providerSectionHeaderHtml(pid, cards) {
    var first = cards[0] || {};
    var title = first.provider_display || first.provider_short || first.provider_code || pid;
    var activeAcc = null;
    var bestRem = null;
    for (var i = 0; i < cards.length; i++) {
      if (!activeAcc && isAccountActive(cards[i])) activeAcc = cards[i];
      var rem = tightestRemaining(cards[i]);
      if (rem !== null && (bestRem === null || rem > bestRem)) bestRem = rem;
    }
    var meta = [];
    if (activeAcc) {
      var actLabel = activeAcc.account_display || activeAcc.account || '';
      if (actLabel) {
        meta.push('<span class="badge badge-active-live"><span class="status-dot status-green"></span><span>' + esc(t('gui.ui.overview.provider_active_summary', actLabel)) + '</span></span>');
      }
    }
    if (bestRem !== null) {
      var tone = toneForRemaining(bestRem, bestRem === 0);
      var badgeCls = tone === 'green' ? 'badge-green' : tone === 'orange' ? 'badge-orange' : 'badge-red';
      meta.push('<span class="badge ' + badgeCls + '">' + esc(t('gui.ui.overview.provider_best_left', formatPercentValue(bestRem))) + '</span>');
    }
    return '<div class="group-title-bar">' +
      '<h2 class="group-title">' +
      '<span class="provider-dot ' + emblemClass(pid || title) + '" aria-hidden="true">' + esc(initials({ provider_short: first.provider_short, provider_display: title, provider: pid })) + '</span>' +
      '<span>' + esc(title) + '</span>' +
      '<span class="group-count">' + cards.length + '</span>' +
      '</h2>' +
      (meta.length ? '<div class="provider-section-meta">' + meta.join('') + '</div>' : '') +
      '</div>';
  }

  function paygBalanceText(acc) {
    var quota = acc && acc.quota;
    var noteText = quota && typeof quota.note === 'string' ? quota.note.trim() : '';
    noteText = noteText.replace(/^\s*(balance|余额)\s*[:：]\s*/i, '');
    return noteText || '—';
  }

  function paygDrawerHtml(paygCards, openByDefault, countsMap) {
    if (!paygCards.length) return '';
    var previews = paygCards.slice(0, 3).map(function (acc) {
      var label = acc.provider_short || acc.provider_display || acc.provider || '';
      return label + ' ' + paygBalanceText(acc);
    });
    var previewText = previews.join(' · ') + (paygCards.length > 3 ? ' …' : '');
    return '<details class="card payg-drawer"' + (openByDefault ? ' open' : '') + '>' +
      '<summary class="payg-drawer-summary">' +
      '<div class="payg-drawer-left">' +
      '<span class="payg-drawer-title">' + esc(t('gui.ui.overview.payg_drawer_title')) + '</span>' +
      '<span class="group-count">' + paygCards.length + '</span>' +
      '<span class="payg-drawer-preview">' + esc(previewText) + '</span>' +
      '</div>' +
      '<span class="payg-drawer-chevron" aria-hidden="true">' + icon('chevronDown', 16) + '</span>' +
      '</summary>' +
      '<div class="payg-drawer-body"><div class="quota-grid">' +
      paygCards.map(function (acc) { return quotaCardHtml(acc, countsMap); }).join('') +
      '</div></div>' +
      '</details>';
  }

  function quotaResultsHtml() {
    if (state.quota.loading && !state.quota.data) return skeletonCardsHtml();
    if (state.quota.error && !state.quota.data) {
      return errorStateHtml(t('gui.ui.overview.error_title'), state.quota.error, 'retry-quota');
    }
    var data = state.quota.data;
    var accounts = data && Array.isArray(data.accounts) ? data.accounts : [];
    var html = '';
    if (state.quota.error && data) {
      html += inlineErrorHtml(t('gui.ui.overview.error_title'), state.quota.error, 'retry-quota', t('gui.ui.error.retry'));
    }
    html += recommendedSwitchesHtml(accounts);
    var hidden = hiddenSet();
    var pinned = pinnedSet();
    var countsMap = providerAccountCounts(accounts);
    var hiddenCount = 0;
    for (var hi = 0; hi < accounts.length; hi++) {
      if (hidden[accountPrefKey(accounts[hi].provider, accounts[hi].account)]) hiddenCount++;
    }
    if (hiddenCount > 0) {
      html += '<div class="hidden-toggle-row"><button type="button" class="btn btn-quiet btn-small" data-action="toggle-show-hidden">' +
        icon(state.showHiddenAccounts ? 'eyeOff' : 'eye', 14) +
        '<span>' + esc(state.showHiddenAccounts ? t('gui.ui.overview.hide_hidden') : t('gui.ui.overview.show_hidden', hiddenCount)) + '</span>' +
        '</button></div>';
    }
    var query = state.search.trim();
    var filtered = accounts.filter(function (acc) {
      if (!state.showHiddenAccounts && hidden[accountPrefKey(acc.provider, acc.account)]) return false;
      return filterMatch(acc, state.overviewFilter) && matchesSearch(acc, query);
    });
    if (filtered.length === 0) {
      var title;
      if (query) title = t('gui.ui.overview.empty_search');
      else if (accounts.length === 0) title = t('gui.ui.overview.empty_accounts');
      else title = t('gui.ui.overview.empty_filtered');
      html += emptyStateHtml(icon('search', 26), title, '');
      return html;
    }

    var pinnedCards = [];
    var rest = [];
    filtered.forEach(function (acc) {
      if (pinned[accountPrefKey(acc.provider, acc.account)]) pinnedCards.push(acc);
      else rest.push(acc);
    });
    if (pinnedCards.length) {
      html += '<section class="quota-group">' +
        '<h2 class="group-title"><span>' + esc(t('gui.ui.overview.pinned_section')) + '</span><span class="group-count">' + pinnedCards.length + '</span></h2>' +
        '<div class="quota-grid">' + sortProviderCards(pinnedCards).map(function (acc) { return quotaCardHtml(acc, countsMap); }).join('') + '</div>' +
        '</section>';
    }

    if (state.groupBy === 'type') {
      var groups = {};
      GROUP_ORDER.forEach(function (g) { groups[g] = []; });
      rest.forEach(function (acc) {
        groups[groupKeyForAccount(acc)].push(acc);
      });
      if (groups.exhausted.length > 1) {
        groups.exhausted.sort(function (a, b) {
          var ta = exhaustedRecoveryMs(a);
          var tb = exhaustedRecoveryMs(b);
          if (ta === null && tb === null) return 0;
          if (ta === null) return 1;
          if (tb === null) return -1;
          return ta - tb;
        });
      }
      GROUP_ORDER.forEach(function (g) {
        if (!groups[g].length) return;
        html += '<section class="quota-group">' +
          '<h2 class="group-title"><span>' + esc(t('gui.ui.group.' + g)) + '</span><span class="group-count">' + groups[g].length + '</span></h2>' +
          '<div class="quota-grid">' + groups[g].map(function (acc) { return quotaCardHtml(acc, countsMap); }).join('') + '</div>' +
          '</section>';
      });
      return html;
    }

    // Default 'provider' grouping (Option A):
    // 1) Multi-account subscription providers each get a dedicated section
    //    (all accounts kept together, active first, best backup next).
    // 2) Single-account subscriptions share a compact 2-column section.
    // 3) Exhausted single-account subscriptions appear below healthy ones.
    // 4) Pay-as-you-go balances collapse into a low-noise drawer at bottom.
    var multiBuckets = {};
    var multiOrder = [];
    var singleSubs = [];
    var singleExhausted = [];
    var paygCards = [];

    rest.forEach(function (acc) {
      if (acc.mode === 'payg') {
        paygCards.push(acc);
        return;
      }
      var pid = String(acc.provider || '').toLowerCase();
      if ((countsMap[pid] || 0) >= 2) {
        if (!multiBuckets[pid]) {
          multiBuckets[pid] = [];
          multiOrder.push(pid);
        }
        multiBuckets[pid].push(acc);
      } else if (isExhausted(acc)) {
        singleExhausted.push(acc);
      } else {
        singleSubs.push(acc);
      }
    });

    // Prioritize primary multi-account coding providers first.
    var priorityRank = { codex: 1, antigravity: 2, opencode: 3, claude: 4 };
    multiOrder.sort(function (a, b) {
      var ra = priorityRank[a] || 99;
      var rb = priorityRank[b] || 99;
      if (ra !== rb) return ra - rb;
      return multiBuckets[b].length - multiBuckets[a].length;
    });

    multiOrder.forEach(function (pid) {
      var cards = sortProviderCards(multiBuckets[pid]);
      html += '<section class="quota-group provider-section" data-provider-section="' + esc(pid) + '">' +
        providerSectionHeaderHtml(pid, cards) +
        '<div class="quota-grid">' + cards.map(function (acc) { return quotaCardHtml(acc, countsMap); }).join('') + '</div>' +
        '</section>';
    });

    if (singleSubs.length) {
      html += '<section class="quota-group">' +
        '<h2 class="group-title"><span>' + esc(t('gui.ui.overview.single_subscriptions')) + '</span><span class="group-count">' + singleSubs.length + '</span></h2>' +
        '<div class="quota-grid">' + singleSubs.map(function (acc) { return quotaCardHtml(acc, countsMap); }).join('') + '</div>' +
        '</section>';
    }

    if (singleExhausted.length) {
      singleExhausted.sort(function (a, b) {
        var ta = exhaustedRecoveryMs(a);
        var tb = exhaustedRecoveryMs(b);
        if (ta === null && tb === null) return 0;
        if (ta === null) return 1;
        if (tb === null) return -1;
        return ta - tb;
      });
      html += '<section class="quota-group">' +
        '<h2 class="group-title"><span>' + esc(t('gui.ui.group.exhausted')) + '</span><span class="group-count">' + singleExhausted.length + '</span></h2>' +
        '<div class="quota-grid">' + singleExhausted.map(function (acc) { return quotaCardHtml(acc, countsMap); }).join('') + '</div>' +
        '</section>';
    }

    var hasSubs = pinnedCards.length > 0 || multiOrder.length > 0 || singleSubs.length > 0 || singleExhausted.length > 0;
    var openPayg = state.overviewFilter === 'payg' || !!query || !hasSubs;
    html += paygDrawerHtml(paygCards, openPayg, countsMap);
    return html;
  }

  function skeletonCardsHtml() {
    var card = '<div class="card quota-card skeleton-card" aria-hidden="true">' +
      '<div class="sk-head"><div class="skeleton sk-emblem"></div><div class="sk-lines"><div class="skeleton sk-line w55"></div><div class="skeleton sk-line w35"></div></div><div class="skeleton sk-ring"></div></div>' +
      '<div class="sk-row"><div class="skeleton sk-line w25"></div><div class="skeleton sk-bar"></div></div>' +
      '<div class="sk-row"><div class="skeleton sk-line w25"></div><div class="skeleton sk-bar"></div></div>' +
      '</div>';
    return '<div class="quota-grid" aria-busy="true">' + card + card + card + card + '</div>';
  }

  function emptyStateHtml(iconHtml, title, body, actionsHtml) {
    return '<div class="card state-card empty-card">' +
      '<div class="state-icon">' + iconHtml + '</div>' +
      '<h2 class="state-title">' + esc(title) + '</h2>' +
      (body ? '<p class="state-body">' + esc(body) + '</p>' : '') +
      (actionsHtml ? '<div class="state-actions">' + actionsHtml + '</div>' : '') +
      '</div>';
  }

  function errorStateHtml(title, message, retryAction) {
    return '<div class="card state-card error-state-card">' +
      '<div class="state-icon tone-red">' + icon('alert', 26) + '</div>' +
      '<h2 class="state-title">' + esc(title) + '</h2>' +
      '<p class="state-body">' + esc(message || '') + '</p>' +
      '<div class="state-actions"><button type="button" class="btn btn-secondary" data-action="' + esc(retryAction) + '">' + icon('refresh', 17) + '<span>' + esc(t('gui.ui.error.retry')) + '</span></button></div>' +
      '</div>';
  }

  function inlineErrorHtml(title, message, retryAction, retryLabel) {
    return '<div class="card inline-error" role="alert">' +
      '<span class="inline-error-icon">' + icon('alert', 18) + '</span>' +
      '<div class="inline-error-text"><strong>' + esc(title) + '</strong><span>' + esc(message || '') + '</span></div>' +
      (retryAction ? '<button type="button" class="btn btn-quiet btn-small" data-action="' + esc(retryAction) + '">' + esc(retryLabel || t('gui.ui.error.retry')) + '</button>' : '') +
      '</div>';
  }

  function accountLineText(acc) {
    var title = acc.provider_display || acc.provider_short || acc.provider_code || acc.provider || '';
    var sub = acc.account_display || acc.account || '';
    if (sub) return sub;
    if (acc.name && acc.name !== title) return acc.name;
    return title;
  }

  function cardHeadHtml(acc, rightHtml, extraBadges, countsMap) {
    var display = acc.provider_display || acc.provider_short || acc.provider_code || acc.provider || '';
    var accountLine = accountLineText(acc);
    var active = isAccountActive(acc);
    var pid = String(acc.provider || '').toLowerCase();
    var isMulti = countsMap && (countsMap[pid] || 0) >= 2;
    var badges = '';
    if (active) {
      badges += '<span class="badge badge-active-live"><span class="status-dot status-green"></span><span>' + esc(t('gui.ui.card.active_now')) + '</span></span>';
    } else if (isMulti && isAccountDefault(acc)) {
      badges += '<span class="badge badge-yellow">' + icon('star', 11) + '<span>' + esc(t('gui.ui.card.default_badge')) + '</span></span>';
    }
    if (acc.plan_type) badges += '<span class="badge badge-blue">' + esc(formatPlanType(acc.plan_type)) + '</span>';
    if (extraBadges) badges += extraBadges;
    if (!badges) badges += modeBadgeHtml(acc.mode);
    return '<div class="quota-card-head">' +
      '<div class="emblem ' + emblemClass(acc.provider || acc.provider_code || display) + '" aria-hidden="true">' + esc(initials({ provider_short: acc.provider_short, provider_display: display, provider: acc.provider })) + '</div>' +
      '<div class="quota-head-text">' +
      '<div class="provider-name" title="' + esc(display) + '">' + esc(display) + '</div>' +
      '<div class="account-line" title="' + esc(accountLine) + '">' + esc(accountLine) + '</div>' +
      '<div class="badges">' + badges + '</div>' +
      '</div>' +
      (rightHtml || '') +
      '</div>';
  }

  function ringHtml(percent, tone, exhausted) {
    var rem = clampNum(percent, 0, 100);
    var radius = 25;
    var circumference = 2 * Math.PI * radius;
    var offset = circumference * (1 - rem / 100);
    var text = exhausted ? '0%' : formatPercentValue(rem);
    var small = text.length > 4 ? ' ring-label-small' : '';
    return '<div class="ring" role="img" aria-label="' + esc(t('gui.ui.card.remaining', text)) + '">' +
      '<svg viewBox="0 0 60 60" width="60" height="60" aria-hidden="true">' +
      '<circle class="ring-bg" cx="30" cy="30" r="' + radius + '" fill="none" stroke-width="6"/>' +
      '<circle class="ring-fg tone-' + tone + '" cx="30" cy="30" r="' + radius + '" fill="none" stroke-width="6" stroke-linecap="round" stroke-dasharray="' + circumference.toFixed(2) + '" stroke-dashoffset="' + offset.toFixed(2) + '" transform="rotate(-90 30 30)"/>' +
      '</svg>' +
      '<span class="ring-label' + small + '">' + esc(text) + '</span>' +
      '</div>';
  }

  function windowRowHtml(item) {
    var w = item.window;
    var exhausted = w.status === 'exhausted';
    var rem = windowRemaining(w);
    if (rem === null) rem = 0;
    var tone = toneForRemaining(rem, exhausted);
    var pct = windowPercentText(w);
    var resetDate = parseDate(w.resetsAt);
    var resetHtml = resetDate ? '<div class="window-reset">' + esc(resetCountdownText(resetDate)) + '</div>' : '';
    return '<div class="window-row">' +
      '<div class="window-head">' +
      '<span class="window-label">' + esc(t(item.labelKey)) + '</span>' +
      '<span class="window-value tone-' + tone + '">' + esc(t('gui.ui.card.remaining', pct)) + '</span>' +
      '</div>' +
      '<progress class="bar tone-' + tone + '" max="100" value="' + rem.toFixed(3) + '"></progress>' +
      resetHtml +
      '</div>';
  }

  function statusRowHtml(item) {
    var w = item.window;
    var label;
    if (w.status === 'idle') label = t('gui.ui.card.window.idle');
    else label = t('gui.ui.card.window.na');
    return '<div class="window-row window-row-status">' +
      '<div class="window-head"><span class="window-label">' + esc(t(item.labelKey)) + '</span><span class="window-muted">' + esc(label) + '</span></div>' +
      '</div>';
  }

  function quotaCardHtml(acc, countsMap) {
    var footer = cardFooterActionsHtml(acc);
    var activeCls = isAccountActive(acc) ? ' is-active-account' : '';
    if (acc.error) {
      var errBadge = '<span class="badge badge-red">' + esc(t('gui.ui.card.error_badge')) + '</span>';
      return '<article class="card quota-card error-card' + activeCls + '">' +
        cardHeadHtml(acc, '', errBadge, countsMap) +
        '<div class="card-error-box">' +
        '<span class="card-error-icon">' + icon('alert', 18) + '</span>' +
        '<div class="card-error-text"><div>' + esc(acc.error) + '</div><div class="card-error-hint">' + esc(t('gui.ui.card.error_retry_hint')) + '</div></div>' +
        '</div>' +
        footer +
        '</article>';
    }
    if (isExhausted(acc)) {
      var wins = accountWindows(acc);
      var exhaustedWins = wins.filter(function (item) { return item.window.status === 'exhausted'; });
      var latest = null;
      for (var i = 0; i < exhaustedWins.length; i++) {
        var d = parseDate(exhaustedWins[i].window.resetsAt);
        if (d && (!latest || d.getTime() > latest.getTime())) latest = d;
      }
      var chips = exhaustedWins.map(function (item) {
        return '<span class="window-chip"><span>' + esc(t(item.labelKey)) + '</span><strong>0%</strong></span>';
      }).join('');
      var recovery = latest
        ? '<div class="recovery-line">' + icon('clock', 16) + '<span class="recovery-label">' + esc(t('gui.ui.card.recovery')) + '</span><strong>' + esc(formatDateTime(latest)) + '</strong></div>'
        : '<div class="recovery-line">' + icon('clock', 16) + '<span class="recovery-label">' + esc(t('gui.ui.card.recovery')) + '</span><strong>' + esc(t('gui.ui.card.recovery_unknown')) + '</strong></div>';
      var note = acc.quota && acc.quota.note ? '<div class="note-line">' + esc(acc.quota.note) + '</div>' : '';
      var showModeBadge = !acc.plan_type || formatPlanType(acc.plan_type).toLowerCase() !== modeLabel(acc.mode).toLowerCase();
      return '<article class="card quota-card exhausted-card' + activeCls + '">' +
        cardHeadHtml(acc, '', '<span class="badge badge-red">' + esc(t('gui.ui.card.exhausted_badge')) + '</span>' + (showModeBadge ? modeBadgeHtml(acc.mode) : ''), countsMap) +
        (chips ? '<div class="window-chips">' + chips + '</div>' : '') +
        recovery + note + resetCreditsSummaryHtml(acc) + footer +
        '</article>';
    }
    var quota = acc.quota || {};
    if (acc.mode === 'payg') {
      return '<article class="card quota-card payg-card' + activeCls + '">' +
        cardHeadHtml(acc, '', '', countsMap) +
        '<div class="balance-box">' +
        '<div class="balance-label">' + esc(t('gui.ui.card.balance')) + '</div>' +
        '<div class="balance-value">' + esc(paygBalanceText(acc)) + '</div>' +
        '</div>' +
        footer +
        '</article>';
    }
    var allWins = accountWindows(acc);
    var meaningful = allWins.filter(function (item) { return item.window.status === 'ok' || item.window.status === 'exhausted'; });
    var bodyHtml = '';
    if (meaningful.length > 0) {
      bodyHtml += '<div class="windows">' + meaningful.map(windowRowHtml).join('') + '</div>';
    } else {
      var other = allWins.filter(function (item) { return item.window.status !== 'none'; });
      if (other.length > 0) {
        bodyHtml += '<div class="windows">' + other.map(statusRowHtml).join('') + '</div>';
      } else {
        bodyHtml += '<div class="window-none">' + esc(t('gui.ui.card.window.no_data')) + '</div>';
      }
    }
    bodyHtml += runwayLineHtml(acc);
    if (quota.note) bodyHtml += '<div class="note-line">' + esc(quota.note) + '</div>';
    bodyHtml += resetCreditsSummaryHtml(acc);
    var ringFocus = null;
    for (var j = 0; j < meaningful.length; j++) {
      var rem = windowRemaining(meaningful[j].window);
      if (rem === null) continue;
      if (!ringFocus || rem < ringFocus.rem) ringFocus = { rem: rem, exhausted: meaningful[j].window.status === 'exhausted' };
    }
    var right = ringFocus ? ringHtml(ringFocus.rem, toneForRemaining(ringFocus.rem, ringFocus.exhausted), ringFocus.exhausted) : '';
    return '<article class="card quota-card' + activeCls + '">' +
      cardHeadHtml(acc, right, '', countsMap) +
      bodyHtml +
      footer +
      '</article>';
  }

  function onboardingHtml() {
    return '<section class="card onboarding-card">' +
      '<div class="onboarding-art" aria-hidden="true">' +
      '<span class="orb orb-a"></span><span class="orb orb-b"></span><span class="orb orb-c"></span>' +
      '<img class="onboarding-mark" src="/assets/icon.svg" alt="" width="86" height="86">' +
      '</div>' +
      '<h2 class="onboarding-title">' + esc(t('gui.ui.onboarding.title')) + '</h2>' +
      '<p class="onboarding-body">' + esc(t('gui.ui.onboarding.body')) + '</p>' +
      '<div class="onboarding-actions">' +
      '<button type="button" class="btn btn-primary" data-action="onboarding-scan">' + icon('scan', 18) + '<span>' + esc(t('gui.ui.onboarding.scan')) + '</span></button>' +
      '<button type="button" class="btn btn-secondary" data-action="go-add-account">' + icon('plus', 18) + '<span>' + esc(t('gui.ui.onboarding.manual')) + '</span></button>' +
      '</div>' +
      '</section>';
  }

  function renderOverview() {
    if (state.screen !== 'app') return;
    var main = document.getElementById('main');
    if (!main) return;
    var meta = state.meta || {};
    var onboarding = Number(meta.account_count) === 0;
    var subtitle = '<span class="env-chip" title="' + esc(meta.config_path || '') + '">' + icon('monitor', 14) + '<span>' + esc(platformLabel()) + '</span></span>';
    if (onboarding) {
      subtitle += '<span class="dot-sep" aria-hidden="true">·</span><span>' + esc(pluralAccounts(0)) + '</span>';
    } else {
      subtitle += '<span class="dot-sep" aria-hidden="true">·</span><span>' + esc(pluralAccounts(meta.account_count || 0)) + '</span>' +
        '<span class="dot-sep" aria-hidden="true">·</span><span id="ov-updated" class="updated-text">' + overviewUpdatedHtml() + '</span>';
    }
    var body;
    if (onboarding) {
      body = onboardingHtml();
    } else {
      var groupByHtml = '<div class="segmented group-by-segmented" role="group" aria-label="' + esc(t('gui.ui.overview.group_by')) + '">' +
        '<button type="button" class="seg-btn' + (state.groupBy === 'provider' ? ' is-active' : '') + '" data-action="set-group-by" data-group-by="provider" aria-pressed="' + (state.groupBy === 'provider' ? 'true' : 'false') + '">' + esc(t('gui.ui.overview.group_by.provider')) + '</button>' +
        '<button type="button" class="seg-btn' + (state.groupBy === 'type' ? ' is-active' : '') + '" data-action="set-group-by" data-group-by="type" aria-pressed="' + (state.groupBy === 'type' ? 'true' : 'false') + '">' + esc(t('gui.ui.overview.group_by.type')) + '</button>' +
        '</div>';
      body = '<div id="ov-body">' +
        '<div id="ov-stats" class="stat-grid">' + statsHtml() + '</div>' +
        '<div class="toolbar">' +
        '<div class="search-wrap">' + icon('search', 18) +
        '<input id="ov-search" class="search-input" type="search" autocomplete="off" spellcheck="false" aria-label="' + esc(t('gui.ui.overview.search_label')) + '" placeholder="' + esc(t('gui.ui.overview.search_placeholder')) + '" value="' + esc(state.search) + '">' +
        '</div>' +
        '<div class="toolbar-bar">' +
        '<div class="chip-row" role="group" aria-label="' + esc(t('gui.ui.overview.filter_label')) + '">' + chipsHtml() + '</div>' +
        groupByHtml +
        '</div>' +
        '</div>' +
        '<div id="ov-reminders">' + remindersHtml() + '</div>' +
        '<div id="ov-results">' + quotaResultsHtml() + '</div>' +
        '</div>';
    }
    var compactBtn = '<button type="button" id="ov-compact-btn" class="btn btn-secondary" data-action="toggle-compact" aria-pressed="' + (state.compactMode ? 'true' : 'false') + '">' +
      icon('compact', 16) +
      '<span>' + esc(t(state.compactMode ? 'gui.ui.overview.full_mode' : 'gui.ui.overview.compact_mode')) + '</span>' +
      '</button>';
    main.innerHTML = '<section class="page" id="page-overview">' +
      pageHeaderHtml({
        title: t('gui.ui.overview.title'),
        subtitle: subtitle,
        actions: onboarding ? '' : (compactBtn + refreshButtonHtml())
      }) +
      body +
      '</section>';
  }

  function updateQuotaDom() {
    if (state.screen !== 'app' || state.tab !== 'overview') return;
    var results = document.getElementById('ov-results');
    if (results) results.innerHTML = quotaResultsHtml();
    var reminders = document.getElementById('ov-reminders');
    if (reminders) reminders.innerHTML = remindersHtml();
    var stats = document.getElementById('ov-stats');
    if (stats) stats.innerHTML = statsHtml();
    var updated = document.getElementById('ov-updated');
    if (updated) updated.innerHTML = overviewUpdatedHtml();
    var chips = document.querySelectorAll('.chip[data-filter]');
    if (chips.length) {
      var accounts = (state.quota.data && Array.isArray(state.quota.data.accounts)) ? state.quota.data.accounts : [];
      for (var i = 0; i < chips.length; i++) {
        var fid = chips[i].getAttribute('data-filter');
        var count = 0;
        for (var j = 0; j < accounts.length; j++) {
          if (filterMatch(accounts[j], fid)) count++;
        }
        var countEl = chips[i].querySelector('.chip-count');
        if (countEl) countEl.textContent = String(count);
      }
    }
    updateRefreshButton();
  }

  // ---------- accounts ----------

  function statusTone(status) {
    var s = String(status || '').toLowerCase();
    if (s === 'ok' || s === 'valid' || s === 'active') return 'green';
    if (s === 'managed') return 'blue';
    if (s.indexOf('err') !== -1 || s.indexOf('fail') !== -1 || s.indexOf('invalid') !== -1 || s.indexOf('expired') !== -1 || s.indexOf('revok') !== -1) return 'red';
    return 'orange';
  }

  function findAccountInfo(providerId, accountName) {
    var providers = (state.accounts.data && Array.isArray(state.accounts.data.providers)) ? state.accounts.data.providers : [];
    for (var i = 0; i < providers.length; i++) {
      var p = providers[i];
      if (p.id !== providerId) continue;
      var accounts = Array.isArray(p.accounts) ? p.accounts : [];
      for (var j = 0; j < accounts.length; j++) {
        if (accounts[j].account === accountName) {
          return {
            provider: p,
            account: accounts[j],
            providerDisplay: p.display || p.id || providerId,
            accountDisplay: accounts[j].account_display || accounts[j].account || accountName
          };
        }
      }
      return { provider: p, account: null, providerDisplay: p.display || p.id || providerId, accountDisplay: accountName };
    }
    return { provider: null, account: null, providerDisplay: providerId, accountDisplay: accountName };
  }

  function accountsSkeletonHtml() {
    var row = '<div class="card provider-card skeleton-card" aria-hidden="true">' +
      '<div class="sk-head"><div class="skeleton sk-emblem"></div><div class="sk-lines"><div class="skeleton sk-line w45"></div><div class="skeleton sk-line w25"></div></div><div class="skeleton sk-toggle"></div></div>' +
      '<div class="sk-row"><div class="skeleton sk-line w35"></div><div class="skeleton sk-line w65"></div></div>' +
      '</div>';
    return '<div aria-busy="true">' + row + row + row + '</div>';
  }

  function accountRowHtml(p, a) {
    var display = a.account_display || a.account || '';
    var badges = [];
    if (a.default) badges.push('<span class="badge badge-yellow">' + icon('star', 12) + '<span>' + esc(t('gui.ui.accounts.default_badge')) + '</span></span>');
    if (a.active) badges.push('<span class="badge badge-green">' + esc(t('gui.ui.accounts.active_badge')) + '</span>');
    if (a.managed) badges.push('<span class="badge badge-blue">' + esc(t('gui.ui.accounts.managed_badge')) + '</span>');
    var meta = [];
    if (a.identity) meta.push('<span class="meta-pill">' + icon('user', 13) + '<span>' + esc(a.identity) + '</span></span>');
    if (a.source_label) meta.push('<span class="meta-pill"><span>' + esc(a.source_label) + '</span></span>');
    if (a.key_id) meta.push('<span class="meta-pill meta-mono">' + esc(t('gui.ui.accounts.key_suffix', a.key_id)) + '</span>');
    if (a.plan) meta.push('<span class="meta-pill">' + esc(t('gui.ui.accounts.plan_badge', formatPlanType(a.plan))) + '</span>');
    if (a.status_label) meta.push('<span class="meta-pill status-pill tone-' + statusTone(a.status) + '"><span class="status-dot status-' + statusTone(a.status) + '"></span><span>' + esc(a.status_label) + '</span></span>');
    if (a.last_verified_label) meta.push('<span class="meta-pill">' + icon('clock', 13) + '<span>' + esc(a.last_verified_label) + '</span></span>');
    var actions = [];
    actions.push('<button type="button" class="btn btn-action" data-action="open-rename" data-provider="' + esc(p.id) + '" data-account="' + esc(a.account) + '">' + icon('edit', 14) + '<span>' + esc(t('gui.ui.accounts.action.rename')) + '</span></button>');
    if (!a.managed && !a.default) {
      actions.push('<button type="button" class="btn btn-action" data-action="set-default" data-provider="' + esc(p.id) + '" data-account="' + esc(a.account) + '">' + icon('star', 14) + '<span>' + esc(t('gui.ui.accounts.action.set_default')) + '</span></button>');
    }
    if (a.managed && (p.id === 'codex' || p.id === 'antigravity') && !a.active) {
      actions.push('<button type="button" class="btn btn-action btn-action-blue" data-action="open-switch" data-provider="' + esc(p.id) + '" data-account="' + esc(a.account) + '">' + icon('swap', 14) + '<span>' + esc(t('gui.ui.accounts.action.switch')) + '</span></button>');
    }
    actions.push('<button type="button" class="btn btn-action btn-action-danger" data-action="open-remove-account" data-provider="' + esc(p.id) + '" data-account="' + esc(a.account) + '">' + icon('trash', 14) + '<span>' + esc(t('gui.ui.accounts.action.remove')) + '</span></button>');
    return '<div class="account-row">' +
      '<div class="account-main">' +
      '<div class="account-name-row"><span class="account-name">' + esc(display || a.account || '') + '</span>' + badges.join('') + '</div>' +
      (meta.length ? '<div class="meta-row">' + meta.join('') + '</div>' : '') +
      '</div>' +
      '<div class="account-actions">' + actions.join('') + '</div>' +
      '</div>';
  }

  function providerCardHtml(p) {
    var accounts = Array.isArray(p.accounts) ? p.accounts : [];
    var display = p.display || p.id || '';
    var busyKey = 'provider:' + p.id;
    var isBusy = !!state.busy[busyKey];
    var badges = [];
    badges.push('<span class="badge badge-mode">' + esc(modeLabel(p.mode)) + '</span>');
    if (p.custom) badges.push('<span class="badge badge-purple">' + esc(t('gui.ui.accounts.custom_badge')) + '</span>');
    if (!p.enabled) badges.push('<span class="badge badge-gray">' + esc(t('gui.ui.accounts.provider_disabled_badge')) + '</span>');
    var removeFull = p.custom ? t('gui.ui.accounts.remove_provider_custom') : t('gui.ui.accounts.disable_provider');
    var removeShort = p.custom ? t('gui.ui.accounts.remove_short') : t('gui.ui.accounts.disable_short');
    var toggleLabel = t('gui.ui.accounts.toggle_provider', display);
    // Preset providers already expose an inline enable/disable toggle switch,
    // so only custom providers render the destructive Remove button.
    var providerRemoveHtml = p.custom
      ? '<button type="button" class="btn btn-quiet btn-small btn-remove-provider" data-action="open-remove-provider" data-provider="' + esc(p.id) + '" aria-label="' + esc(removeFull) + '" title="' + esc(removeFull) + '">' + icon('trash', 15) + '<span>' + esc(removeShort) + '</span></button>'
      : '';
    var rows = accounts.length
      ? '<div class="account-list">' + accounts.map(function (a) { return accountRowHtml(p, a); }).join('') + '</div>'
      : '<div class="provider-empty">' + icon('info', 16) + '<span>' + esc(t('gui.ui.accounts.provider_empty')) + '</span></div>';
    return '<section class="card provider-card' + (p.enabled ? '' : ' is-disabled') + '">' +
      '<div class="provider-head">' +
      '<div class="emblem ' + emblemClass(p.id || display) + '" aria-hidden="true">' + esc(initials({ provider_short: p.short, provider_display: display, provider: p.id })) + '</div>' +
      '<div class="provider-title">' +
      '<div class="provider-name-row"><span class="provider-name">' + esc(display) + '</span>' + badges.join('') + '</div>' +
      '<div class="provider-sub">' + esc(pluralAccounts(accounts.length)) + '</div>' +
      '</div>' +
      '<div class="provider-controls">' +
      '<label class="switch" title="' + esc(toggleLabel) + '">' +
      '<input type="checkbox" class="switch-input" data-change="provider-toggle" data-provider="' + esc(p.id) + '" aria-label="' + esc(toggleLabel) + '"' + (p.enabled ? ' checked' : '') + (isBusy ? ' disabled' : '') + '>' +
      '<span class="switch-track" aria-hidden="true"></span>' +
      '</label>' +
      providerRemoveHtml +
      '</div>' +
      '</div>' +
      rows +
      '</section>';
  }

  function renderAccounts() {
    if (state.screen !== 'app') return;
    var main = document.getElementById('main');
    if (!main) return;
    var data = state.accounts.data;
    var actions = '<button type="button" class="btn btn-primary" data-action="open-add">' + icon('plus', 18) + '<span>' + esc(t('gui.ui.accounts.add')) + '</span></button>';
    var subtitle = '<span>' + esc(t('gui.ui.accounts.subtitle')) + '</span>';
    var body = '';
    if (state.accounts.loading && !data) {
      body = accountsSkeletonHtml();
    } else if (state.accounts.error && !data) {
      body = errorStateHtml(t('gui.ui.accounts.error_title'), state.accounts.error, 'retry-accounts');
    } else if (!data || !Array.isArray(data.providers)) {
      body = accountsSkeletonHtml();
    } else if (data.providers.length === 0) {
      var emptyActions = '<button type="button" class="btn btn-primary" data-action="onboarding-scan">' + icon('scan', 18) + '<span>' + esc(t('gui.ui.onboarding.scan')) + '</span></button>' +
        '<button type="button" class="btn btn-secondary" data-action="open-add">' + icon('plus', 18) + '<span>' + esc(t('gui.ui.onboarding.manual')) + '</span></button>';
      body = emptyStateHtml(icon('users', 26), t('gui.ui.accounts.empty_title'), t('gui.ui.accounts.empty_body'), emptyActions);
    } else {
      if (state.accounts.error) {
        body += inlineErrorHtml(t('gui.ui.accounts.error_title'), state.accounts.error, 'retry-accounts', t('gui.ui.error.retry'));
      }
      body += '<div class="provider-list">' + data.providers.map(providerCardHtml).join('') + '</div>';
    }
    main.innerHTML = '<section class="page" id="page-accounts">' +
      pageHeaderHtml({ title: t('gui.ui.accounts.title'), subtitle: subtitle, actions: actions }) +
      body +
      '</section>';
  }

  // ---------- import ----------

  function importRowHtml(c) {
    var supported = !!c.supported;
    var checked = supported && state.importState.selected.indexOf(c.id) !== -1;
    var providerText = [c.provider_display || c.provider || '', c.account_display || c.account || ''].filter(Boolean).join(' · ');
    var badges = [];
    if (c.active) badges.push('<span class="badge badge-green">' + esc(t('gui.ui.accounts.active_badge')) + '</span>');
    if (c.kind_label) badges.push('<span class="badge">' + esc(c.kind_label) + '</span>');
    if (!supported) badges.push('<span class="badge badge-gray">' + esc(t('gui.ui.import.unsupported')) + '</span>');
    return '<label class="import-row' + (checked ? ' is-selected' : '') + (supported ? '' : ' is-unsupported') + '">' +
      '<input type="checkbox" class="round-check" data-change="import-candidate" data-id="' + esc(c.id) + '"' + (checked ? ' checked' : '') + (supported ? '' : ' disabled') + '>' +
      '<div class="import-row-main">' +
      '<div class="import-row-top"><span class="import-tool">' + esc(c.tool_label || c.tool || '') + '</span>' + badges.join('') + '</div>' +
      '<div class="import-row-sub">' + esc(providerText) + ((c.source && c.source !== (c.tool_label || c.tool)) ? '<span class="import-source"> · ' + esc(c.source) + '</span>' : '') + '</div>' +
      (c.source_path ? '<div class="import-path" title="' + esc(c.source_path) + '">' + esc(c.source_path) + '</div>' : '') +
      (!supported && c.reason ? '<div class="import-reason">' + icon('alert', 14) + '<span>' + esc(c.reason) + '</span></div>' : '') +
      '</div>' +
      '</label>';
  }

  function importResultHtml(res) {
    var keys = ['added', 'refreshed', 'skipped', 'failed'];
    var stats = keys.map(function (k) {
      return '<div class="result-stat result-' + k + '">' +
        '<div class="result-value">' + Number(res[k] || 0) + '</div>' +
        '<div class="result-label">' + esc(t('gui.ui.import.result.' + k)) + '</div>' +
        '</div>';
    }).join('');
    var results = Array.isArray(res.results) ? res.results : [];
    var rows = results.map(function (r) {
      var status = ['added', 'refreshed', 'skipped', 'failed'].indexOf(r.status) !== -1 ? r.status : 'skipped';
      return '<div class="result-row">' +
        '<span class="badge result-badge-' + status + '">' + esc(t('gui.ui.import.result.' + status)) + '</span>' +
        '<div class="result-row-text">' +
        '<div class="result-row-label">' + esc(r.label || r.id || '') + '</div>' +
        (r.message ? '<div class="result-message' + (status === 'failed' ? ' is-error' : '') + '">' + esc(r.message) + '</div>' : '') +
        '</div>' +
        '</div>';
    }).join('');
    return '<section class="card import-result-card">' +
      '<div class="result-head">' +
      '<div class="result-icon">' + icon('check', 24) + '</div>' +
      '<div><h2 class="card-title">' + esc(t('gui.ui.import.result_title')) + '</h2></div>' +
      '</div>' +
      '<div class="result-stats">' + stats + '</div>' +
      (rows ? '<div class="result-list">' + rows + '</div>' : '') +
      '<div class="result-actions">' +
      '<button type="button" class="btn btn-primary" data-action="import-view-overview"><span>' + esc(t('gui.ui.import.view_overview')) + '</span>' + icon('arrowRight', 16) + '</button>' +
      '<button type="button" class="btn btn-secondary" data-action="import-scan">' + icon('scan', 17) + '<span>' + esc(t('gui.ui.import.rescan')) + '</span></button>' +
      '</div>' +
      '</section>';
  }

  function renderImport() {
    if (state.screen !== 'app') return;
    var main = document.getElementById('main');
    if (!main) return;
    var meta = state.meta || {};
    var imp = state.importState;
    var subtitle = '<span>' + esc(t('gui.ui.import.subtitle')) + '</span>';
    var body = '';
    if (imp.result) {
      body += importResultHtml(imp.result);
    } else {
      if (!meta.first_scan_done) {
        body += '<section class="card first-scan-card">' +
          '<div class="first-scan-icon">' + icon('sparkle', 20) + '</div>' +
          '<div class="first-scan-text"><div class="card-heading">' + esc(t('gui.ui.import.first_scan_title')) + '</div><p class="card-desc">' + esc(t('gui.ui.import.first_scan_body')) + '</p></div>' +
          '<button type="button" class="btn btn-secondary btn-small" data-action="import-skip" ' + (imp.loading || imp.applying ? 'disabled' : '') + '>' + esc(t('gui.ui.import.skip')) + '</button>' +
          '</section>';
      }
      var scanDisabled = imp.loading || imp.applying;
      var scanLabel = imp.loading ? t('gui.ui.import.scanning') : (imp.scanData ? t('gui.ui.import.rescan') : t('gui.ui.import.scan'));
      body += '<section class="card scan-card">' +
        '<div class="scan-card-top">' +
        '<div class="scan-icon">' + icon('scan', 22) + '</div>' +
        '<div class="scan-text"><div class="card-heading">' + esc(t('gui.ui.import.scan_title')) + '</div><p class="card-desc">' + esc(t('gui.ui.import.intro')) + '</p></div>' +
        '</div>' +
        (meta.is_wsl ? '<label class="toggle-row">' +
          '<span class="switch"><input type="checkbox" class="switch-input" data-change="import-include-windows"' + (imp.includeWindows ? ' checked' : '') + (scanDisabled ? ' disabled' : '') + '><span class="switch-track" aria-hidden="true"></span></span>' +
          '<span class="toggle-text"><span class="toggle-title">' + esc(t('gui.ui.import.include_windows')) + '</span><span class="toggle-desc">' + esc(t('gui.ui.import.include_windows_hint')) + '</span></span>' +
          '</label>' : '') +
        '<div class="scan-actions"><button type="button" class="btn btn-primary" data-action="import-scan"' + (scanDisabled ? ' disabled' : '') + '>' +
        (imp.loading ? '<span class="spinner" aria-hidden="true"></span>' : icon('scan', 18)) + '<span>' + esc(scanLabel) + '</span></button></div>' +
        '</section>';
      if (imp.scanError) {
        body += inlineErrorHtml(t('gui.ui.import.title'), imp.scanError, 'import-scan', t('gui.ui.error.retry'));
      }
      if (imp.loading) {
        var skelet = '<div class="card import-skeleton-card" aria-hidden="true"><div class="sk-row"><div class="skeleton sk-check"></div><div class="sk-lines"><div class="skeleton sk-line w45"></div><div class="skeleton sk-line w70"></div></div></div></div>';
        body += skelet + skelet + skelet;
      } else if (imp.scanData) {
        var candidates = Array.isArray(imp.scanData.candidates) ? imp.scanData.candidates : [];
        var notes = Array.isArray(imp.scanData.notes) ? imp.scanData.notes : [];
        if (notes.length > 0) {
          body += '<div class="card notes-card"><div class="notes-title">' + esc(t('gui.ui.import.notes')) + '</div><ul class="notes-list">' + notes.map(function (n) { return '<li>' + esc(n) + '</li>'; }).join('') + '</ul></div>';
        }
        if (candidates.length === 0) {
          var emptyActions = '<button type="button" class="btn btn-secondary" data-action="import-scan">' + icon('scan', 18) + '<span>' + esc(t('gui.ui.import.rescan')) + '</span></button>' +
            '<button type="button" class="btn btn-secondary" data-action="go-add-account">' + icon('plus', 18) + '<span>' + esc(t('gui.ui.onboarding.manual')) + '</span></button>';
          if (!meta.first_scan_done) {
            emptyActions += '<button type="button" class="btn btn-primary" data-action="import-skip">' + esc(t('gui.ui.import.skip')) + '</button>';
          }
          body += emptyStateHtml(icon('search', 26), t('gui.ui.import.empty_title'), t('gui.ui.import.empty_body'), emptyActions);
        } else {
          var supportedCount = candidates.filter(function (c) { return c.supported; }).length;
          var selectedCount = imp.selected.length;
          var toolbarDisabled = scanDisabled ? ' disabled' : '';
          if (imp.applyError) {
            body += inlineErrorHtml(t('gui.ui.import.result_title'), imp.applyError, 'import-apply', t('gui.ui.error.retry'));
          }
          body += '<div class="import-toolbar">' +
            '<div class="import-select-actions">' +
            '<button type="button" class="btn btn-quiet btn-small" data-action="import-select-all"' + toolbarDisabled + '>' + esc(t('gui.ui.import.select_all')) + '</button>' +
            '<button type="button" class="btn btn-quiet btn-small" data-action="import-select-none"' + toolbarDisabled + '>' + esc(t('gui.ui.import.select_none')) + '</button>' +
            '</div>' +
            '<span id="import-selection-count" class="import-count">' + esc(t('gui.ui.import.selected_count', selectedCount, supportedCount)) + '</span>' +
            '</div>' +
            '<div class="card import-list">' + candidates.map(importRowHtml).join('') + '</div>' +
            '<div class="import-footer-actions">' +
            '<button type="button" id="import-apply-btn" class="btn btn-primary" data-action="import-apply"' + ((scanDisabled || selectedCount === 0) ? ' disabled' : '') + '>' +
            (imp.applying ? '<span class="spinner" aria-hidden="true"></span>' : icon('download', 18)) +
            '<span>' + esc(imp.applying ? t('gui.ui.import.applying') : t('gui.ui.import.apply', selectedCount)) + '</span>' +
            '</button>' +
            '</div>';
        }
      }
    }
    main.innerHTML = '<section class="page" id="page-import">' +
      pageHeaderHtml({ title: t('gui.ui.import.title'), subtitle: subtitle }) +
      body +
      '</section>';
  }

  function updateImportSelectionUi() {
    if (state.tab !== 'import') return;
    var candidates = (state.importState.scanData && Array.isArray(state.importState.scanData.candidates)) ? state.importState.scanData.candidates : [];
    var supported = candidates.filter(function (c) { return c.supported; });
    var countEl = document.getElementById('import-selection-count');
    if (countEl) countEl.textContent = t('gui.ui.import.selected_count', state.importState.selected.length, supported.length);
    var btn = document.getElementById('import-apply-btn');
    if (btn) {
      var disabled = state.importState.applying || state.importState.selected.length === 0;
      btn.disabled = disabled;
      var label = btn.querySelector('span:last-child');
      if (label) label.textContent = t('gui.ui.import.apply', state.importState.selected.length);
    }
    var rows = document.querySelectorAll('.import-row');
    for (var i = 0; i < rows.length; i++) {
      var input = rows[i].querySelector('.round-check');
      if (!input) continue;
      rows[i].classList.toggle('is-selected', input.checked);
    }
  }

  function runImportScan() {
    if (state.importState.loading || state.importState.applying) return;
    if (!state.token || !state.meta || state.screen !== 'app') return;
    var imp = state.importState;
    imp.loading = true;
    imp.scanError = null;
    imp.applyError = null;
    imp.result = null;
    imp.scanData = null;
    imp.selected = [];
    if (state.tab === 'import') renderImport();
    api('/actions/import/scan', { method: 'POST', body: { include_windows: !!imp.includeWindows } }).then(function (data) {
      imp.loading = false;
      imp.scanData = data || { candidates: [], notes: [], include_windows: !!imp.includeWindows };
      var candidates = Array.isArray(imp.scanData.candidates) ? imp.scanData.candidates : [];
      imp.selected = candidates.filter(function (c) { return c.supported; }).map(function (c) { return c.id; });
    }).catch(function (e) {
      imp.loading = false;
      if (!isAuthError(e)) imp.scanError = errMessage(e);
    }).then(function () {
      if (state.screen === 'app' && state.tab === 'import') renderImport();
    });
  }

  function applyImportSelection() {
    var imp = state.importState;
    if (imp.applying || imp.loading) return;
    if (!imp.selected || imp.selected.length === 0) return;
    imp.applying = true;
    imp.applyError = null;
    if (state.tab === 'import') renderImport();
    var ids = imp.selected.slice();
    api('/actions/import/apply', { method: 'POST', body: { include_windows: !!imp.includeWindows, ids: ids, mark_done: true } }).then(function (data) {
      imp.applying = false;
      imp.result = data || { added: 0, refreshed: 0, skipped: 0, failed: 0, results: [], done: true };
      imp.scanData = null;
      imp.selected = [];
      imp.applyError = null;
      imp.scanError = null;
      if (state.screen === 'app' && state.tab === 'import') renderImport();
      refreshAfterMutation();
    }).catch(function (e) {
      imp.applying = false;
      if (!isAuthError(e)) imp.applyError = errMessage(e);
      if (state.screen === 'app' && state.tab === 'import') renderImport();
    });
  }

  // ---------- codex / gemini shared rendering ----------

  function hasMessage(key) {
    if (state.messages && Object.prototype.hasOwnProperty.call(state.messages, key)) return true;
    if (FALLBACK_MESSAGES[state.lang] && Object.prototype.hasOwnProperty.call(FALLBACK_MESSAGES[state.lang], key)) return true;
    if (FALLBACK_MESSAGES.en && Object.prototype.hasOwnProperty.call(FALLBACK_MESSAGES.en, key)) return true;
    return false;
  }

  function mappedLabel(prefix, code, fallbackKey) {
    var raw = String(code == null ? '' : code);
    var norm = raw.toLowerCase().replace(/[^a-z0-9_-]+/g, '_');
    if (norm && hasMessage(prefix + norm)) return t(prefix + norm);
    if (raw) return raw;
    return fallbackKey ? t(fallbackKey) : '—';
  }

  function tokenStatusTone(code) {
    var s = String(code || '').toLowerCase();
    if (s === 'ok') return 'green';
    if (s === 'expired' || s === 'invalid' || s === 'error' || s === 'conflict') return 'red';
    if (s === 'missing' || s === 'no-refresh') return 'orange';
    return 'gray';
  }

  function tokenStatusBadgeHtml(code) {
    var s = String(code || '').toLowerCase();
    var key = 'gui.ui.tokstatus.' + s;
    var label = s && hasMessage(key) ? t(key) : (code ? String(code) : t('gui.ui.tokstatus.unknown'));
    var tone = tokenStatusTone(code);
    return '<span class="badge badge-' + tone + '">' + esc(label) + '</span>';
  }

  function daemonTone(stateCode) {
    var s = String(stateCode || '').toLowerCase();
    if (s === 'running') return 'green';
    if (s === 'stopped') return 'gray';
    if (s === 'unsupported') return 'orange';
    return 'gray';
  }

  function daemonBadgeHtml(stateCode) {
    var s = String(stateCode || 'unknown').toLowerCase();
    var label = mappedLabel('gui.ui.daemon.', s, 'gui.ui.daemon.unknown');
    return '<span class="badge badge-' + daemonTone(s) + '">' + esc(label) + '</span>';
  }

  function kindBadgeHtml(kind) {
    var k = String(kind || '').toLowerCase();
    var tone = k === 'active' ? 'green' : k === 'managed' ? 'blue' : k === 'discovered' ? 'gray' : 'gray';
    var label = mappedLabel('gui.ui.kind.', k, 'gui.ui.kind.discovered');
    return '<span class="badge badge-' + tone + '">' + esc(label) + '</span>';
  }

  function noticeBoxHtml(tone, text) {
    var iconName = tone === 'warn' || tone === 'danger' ? 'alert' : 'info';
    return '<div class="notice-box notice-' + esc(tone || 'info') + '">' + icon(iconName, 16) + '<span>' + esc(text) + '</span></div>';
  }

  function metricCardHtml(label, valueHtml) {
    return '<div class="metric-card"><div class="metric-label">' + esc(label) + '</div><div class="metric-value">' + valueHtml + '</div></div>';
  }

  function processDetailsHtml(processes) {
    var list = Array.isArray(processes) ? processes : [];
    if (list.length === 0) {
      return '<div class="status-muted-row">' + icon('terminal', 15) + '<span>' + esc(t('gui.ui.status_card.processes_none')) + '</span></div>';
    }
    return '<details class="process-details">' +
      '<summary><span class="process-summary-label">' + icon('terminal', 15) + '<span>' + esc(t('gui.ui.status_card.processes', list.length)) + '</span></span>' + icon('chevronDown', 15) + '</summary>' +
      '<div class="process-list">' + list.map(function (p) {
        return '<div class="process-row"><span class="process-pid mono">PID ' + esc(p.pid) + '</span><span class="process-cmd mono">' + esc(p.command || '') + '</span></div>';
      }).join('') + '</div>' +
      '</details>';
  }

  function pathRowHtml(label, path, existsFlag) {
    var value = path || '—';
    var existsHtml = '';
    if (typeof existsFlag === 'boolean') {
      existsHtml = '<span class="badge ' + (existsFlag ? 'badge-green' : 'badge-orange') + '">' + esc(t(existsFlag ? 'gui.ui.status_card.path_present' : 'gui.ui.status_card.path_missing')) + '</span>';
    }
    return '<div class="list-row"><span class="list-label">' + esc(label) + '</span><span class="list-value"><span class="mono-path">' + esc(value) + '</span>' + existsHtml + '</span></div>';
  }

  function noticesHtml(items, tone) {
    var list = Array.isArray(items) ? items : [];
    if (list.length === 0) return '';
    return '<div class="notice-list">' + list.map(function (item) { return noticeBoxHtml(tone, item); }).join('') + '</div>';
  }

  function statusOverviewCardHtml(opts) {
    var data = opts.data || {};
    var gridCls = opts.balancedGrid ? 'metric-grid metric-grid-balanced' : 'metric-grid';
    var html = '<section class="card token-status-card">' +
      '<div class="card-head-row"><div><h2 class="card-title">' + esc(opts.title) + '</h2></div></div>' +
      '<div class="' + gridCls + '">';
    opts.metrics.forEach(function (m) {
      html += metricCardHtml(m.label, m.valueHtml);
    });
    html += '</div>';
    if (data.active_error) {
      html += noticeBoxHtml('danger', data.active_error);
    }
    html += '<div class="list-rows">' + opts.listRows + '</div>';
    if (opts.processes) html += processDetailsHtml(opts.processes);
    html += noticesHtml(opts.warnings, 'warn');
    html += noticesHtml(opts.notes, 'info');
    html += '</section>';
    return html;
  }

  function tokenAccountRowHtml(providerId, providerDisplay, acc) {
    var name = acc.name || acc.managed_id || acc.identity || '—';
    var kind = String(acc.kind || 'managed').toLowerCase();
    var badges = [];
    badges.push(kindBadgeHtml(kind));
    if (acc.active && kind !== 'active') badges.push('<span class="badge badge-green">' + esc(t('gui.ui.accounts.active_badge')) + '</span>');
    if (acc.plan) badges.push('<span class="badge badge-blue">' + esc(t('gui.ui.accounts.plan_badge', formatPlanType(acc.plan))) + '</span>');
    if (acc.status) badges.push(tokenStatusBadgeHtml(acc.status));
    if (acc.conflict) badges.push('<span class="badge badge-orange">' + esc(t('gui.ui.kind.conflict')) + '</span>');
    var meta = [];
    if (acc.identity) meta.push('<span class="meta-pill">' + icon('user', 13) + '<span>' + esc(acc.identity) + '</span></span>');
    if (acc.managed_id) meta.push('<span class="meta-pill meta-mono">' + esc(t('gui.ui.managed.id_pill', acc.managed_id)) + '</span>');
    if (typeof acc.has_refresh === 'boolean') {
      meta.push('<span class="meta-pill">' + esc(t(acc.has_refresh ? 'gui.ui.managed.has_refresh' : 'gui.ui.managed.no_refresh')) + '</span>');
    }
    var conflictPaths = Array.isArray(acc.conflict_paths) ? acc.conflict_paths : [];
    var pathHtml = acc.path ? '<div class="account-path mono-path" title="' + esc(acc.path) + '">' + esc(acc.path) + '</div>' : '';
    var conflictHtml = conflictPaths.length
      ? '<div class="account-conflicts">' + icon('alert', 14) + '<span>' + esc(t('gui.ui.managed.conflict_paths', conflictPaths.join(', '))) + '</span></div>'
      : '';
    var actions = [];
    if (kind === 'managed') {
      if (!acc.active) {
        actions.push('<button type="button" class="btn btn-action btn-action-blue" data-action="open-switch" data-provider="' + esc(providerId) + '" data-account="' + esc(name) + '" data-provider-display="' + esc(providerDisplay) + '" data-display="' + esc(acc.identity || name) + '">' + icon('swap', 14) + '<span>' + esc(t('gui.ui.accounts.action.switch')) + '</span></button>');
      }
      actions.push('<button type="button" class="btn btn-action" data-action="open-rename" data-provider="' + esc(providerId) + '" data-account="' + esc(name) + '" data-provider-display="' + esc(providerDisplay) + '" data-display="' + esc(acc.identity || name) + '">' + icon('edit', 14) + '<span>' + esc(t('gui.ui.accounts.action.rename')) + '</span></button>');
      actions.push('<button type="button" class="btn btn-action btn-action-danger" data-action="open-remove-account" data-provider="' + esc(providerId) + '" data-account="' + esc(name) + '" data-provider-display="' + esc(providerDisplay) + '" data-display="' + esc(acc.identity || name) + '" data-managed="1">' + icon('trash', 14) + '<span>' + esc(t('gui.ui.accounts.action.remove')) + '</span></button>');
    } else {
      actions.push('<button type="button" class="btn btn-action btn-action-blue" data-action="open-adopt" data-provider="' + esc(providerId) + '" data-path="' + esc(acc.path || '') + '" data-provider-display="' + esc(providerDisplay) + '">' + icon('download', 14) + '<span>' + esc(t('gui.ui.adopt.action')) + '</span></button>');
    }
    return '<div class="account-row">' +
      '<div class="account-main">' +
      '<div class="account-name-row"><span class="account-name">' + esc(name) + '</span>' + badges.join('') + '</div>' +
      (meta.length ? '<div class="meta-row">' + meta.join('') + '</div>' : '') +
      pathHtml + conflictHtml +
      '</div>' +
      '<div class="account-actions">' + actions.join('') + '</div>' +
      '</div>';
  }

  function tokenAccountsSectionHtml(opts) {
    var accounts = Array.isArray(opts.accounts) ? opts.accounts : [];
    var html = '<section class="token-section">' +
      '<div class="section-head"><div><h2 class="section-title">' + esc(opts.title) + '</h2><p class="section-desc">' + esc(opts.subtitle) + '</p></div></div>';
    if (accounts.length === 0) {
      html += emptyStateHtml(opts.emptyIcon, opts.emptyTitle, opts.emptyBody, opts.emptyActionsHtml);
    } else {
      html += '<div class="card token-accounts-card"><div class="account-list">' +
        accounts.map(function (a) { return tokenAccountRowHtml(opts.providerId, opts.providerDisplay, a); }).join('') +
        '</div></div>';
    }
    html += '</section>';
    return html;
  }

  function refreshPageButtonHtml(action, busy, labelKey) {
    return '<button type="button" class="btn btn-secondary" data-action="' + esc(action) + '"' + (busy ? ' disabled' : '') + '>' +
      (busy ? '<span class="spinner" aria-hidden="true"></span>' : icon('refresh', 18)) +
      '<span>' + esc(t(busy ? 'gui.ui.common.refreshing' : labelKey)) + '</span></button>';
  }

  // ---------- codex page ----------

  function codexStatusCardHtml(data) {
    var daemon = data.daemon || 'unknown';
    var activeVal = '<span class="metric-text">' + esc(data.active_account || '—') + '</span>';
    if (data.active_plan) {
      activeVal += ' <span class="badge badge-blue">' + esc(formatPlanType(data.active_plan)) + '</span>';
    }
    var metrics = [
      { label: t('gui.ui.status_card.active_account'), valueHtml: activeVal },
      { label: t('gui.ui.status_card.active_status'), valueHtml: tokenStatusBadgeHtml(data.active_status || 'unknown') },
      { label: t('gui.ui.status_card.daemon'), valueHtml: daemonBadgeHtml(daemon) },
      { label: t('gui.ui.status_card.managed_count'), valueHtml: esc(Number(data.managed_count || 0)) },
      { label: t('gui.ui.status_card.discovery_count'), valueHtml: esc(Number(data.discovery_count || 0)) },
      { label: t('gui.ui.status_card.conflict_count'), valueHtml: esc(Number(data.conflict_count || 0)) }
    ];
    var listRows = pathRowHtml(t('gui.ui.status_card.active_path'), data.active_path, typeof data.active_exists === 'boolean' ? data.active_exists : null) +
      pathRowHtml(t('gui.ui.status_card.store_root'), data.store_root, null);
    return statusOverviewCardHtml({
      title: t('gui.ui.status_card.title'),
      data: data,
      balancedGrid: true,
      metrics: metrics,
      listRows: listRows,
      processes: data.processes,
      warnings: data.warnings,
      notes: data.notes
    });
  }

  function codexSkeletonHtml() {
    return '<div class="token-stack" aria-busy="true">' +
      '<section class="card token-status-card"><div class="sk-lines"><div class="skeleton sk-line w35"></div><div class="skeleton sk-line w65"></div><div class="skeleton sk-line w55"></div></div></section>' +
      accountsSkeletonHtml() +
      '</div>';
  }

  function sessionsSummaryHtml(d) {
    var backups = (d && d.backups && typeof d.backups === 'object') ? d.backups : {};
    var primaryMetrics = [
      { label: t('gui.ui.sessions.total'), value: Number(d.total_sessions || 0) },
      { label: t('gui.ui.sessions.scoped'), value: Number(d.scoped || 0) },
      { label: t('gui.ui.sessions.unscoped'), value: Number(d.unscoped || 0) },
      { label: t('gui.ui.sessions.backups_total'), value: Number(backups.total || 0) }
    ];
    var html = '<div class="metric-grid">' + primaryMetrics.map(function (m) {
      return metricCardHtml(m.label, esc(m.value));
    }).join('') + '</div>';
    html += noticesHtml(d.warnings, 'warn');
    html += '<div class="ops-grid">' + SESSION_OPS.map(function (op) {
      return '<div class="op-card">' +
        '<div class="op-title">' + esc(t('gui.ui.sessions.op.' + op)) + '</div>' +
        '<p class="op-desc">' + esc(t('gui.ui.sessions.op.' + op + '_hint')) + '</p>' +
        '<button type="button" class="btn btn-secondary btn-small" data-action="open-session-op" data-op="' + esc(op) + '">' + esc(t('gui.ui.sessions.open')) + '</button>' +
        '</div>';
    }).join('') + '</div>';

    var sqliteAvailable = !!d.sqlite_available;
    var sqliteRows = Number(d.sqlite_creator_rows);
    if (!isFinite(sqliteRows)) sqliteRows = -1;
    var sqliteValue = (!sqliteAvailable || sqliteRows < 0) ? t('gui.ui.sessions.sqlite_unknown') : String(sqliteRows);
    var resumeCheck = (typeof d.resume_account_check === 'boolean') ? d.resume_account_check : (typeof d.cli_resume_account_check === 'boolean' ? d.cli_resume_account_check : null);
    var rows = [];
    if (d.codex_home) rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.codex_home')) + '</span><span class="list-value"><span class="mono-path">' + esc(d.codex_home) + '</span></span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.daemon')) + '</span><span class="list-value">' + daemonBadgeHtml(d.daemon || 'unknown') + '</span></div>');
    if (resumeCheck !== null) rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.resume_check')) + '</span><span class="list-value"><span class="badge ' + (resumeCheck ? 'badge-green' : 'badge-gray') + '">' + esc(t(resumeCheck ? 'gui.ui.sessions.resume_check_on' : 'gui.ui.sessions.resume_check_off')) + '</span></span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.creator_fields')) + '</span><span class="list-value">' + esc(Number(d.creator_fields || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.legacy_modified')) + '</span><span class="list-value">' + esc(Number(d.legacy_modified || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.projection_risk')) + '</span><span class="list-value">' + esc(Number(d.projection_risk || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.invalid')) + '</span><span class="list-value">' + esc(Number(d.invalid || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.sqlite')) + '</span><span class="list-value"><span class="badge ' + (sqliteAvailable ? 'badge-green' : 'badge-gray') + '">' + esc(t(sqliteAvailable ? 'gui.ui.sessions.sqlite_available' : 'gui.ui.sessions.sqlite_unavailable')) + '</span><span class="badge ' + (sqliteRows > 0 ? 'badge-orange' : 'badge-gray') + '">' + esc(t('gui.ui.sessions.sqlite_rows_value', sqliteValue)) + '</span></span></div>');
    if (typeof d.thread_history_present === 'boolean') rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.thread_history')) + '</span><span class="list-value"><span class="badge ' + (d.thread_history_present ? 'badge-green' : 'badge-gray') + '">' + esc(t(d.thread_history_present ? 'gui.ui.sessions.thread_present' : 'gui.ui.sessions.thread_absent')) + '</span></span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.skipped_symlinks')) + '</span><span class="list-value">' + esc(Number(d.skipped_symlinks || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.unsupported_zstd')) + '</span><span class="list-value">' + esc(Number(d.unsupported_zstd || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.unsupported_archived')) + '</span><span class="list-value">' + esc(Number(d.unsupported_archived || 0)) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.legacy_backup')) + '</span><span class="list-value">' + esc(d.legacy_backup_present ? t('gui.ui.sessions.legacy_backup_present', Number(d.legacy_backup_entries || 0)) : t('gui.ui.sessions.legacy_backup_absent')) + '</span></div>');
    rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.pending_recovery')) + '</span><span class="list-value">' + esc(Number(d.pending_recovery || 0)) + '</span></div>');

    var latestDate = parseDate(backups.latest_created_at);
    var latestText = backups.latest_backup_id
      ? (backups.latest_backup_id + (latestDate ? ' · ' + formatDateTime(latestDate) : ''))
      : t('gui.ui.sessions.backups_none');
    var backupMetrics = [
      { label: t('gui.ui.sessions.backups_total'), value: Number(backups.total || 0) },
      { label: t('gui.ui.sessions.backups_committed'), value: Number(backups.committed || 0) },
      { label: t('gui.ui.sessions.backups_pending'), value: Number(backups.pending || 0) },
      { label: t('gui.ui.sessions.backups_corrupt'), value: Number(backups.corrupt || 0) }
    ];
    var techBody = '<div class="list-rows">' + rows.join('') + '</div>' +
      '<div class="sub-card"><div class="sub-card-title">' + esc(t('gui.ui.sessions.backups_title')) + '</div>' +
      '<div class="metric-grid metric-grid-compact">' + backupMetrics.map(function (m) { return metricCardHtml(m.label, esc(m.value)); }).join('') + '</div>' +
      '<div class="list-rows">' +
      (backups.root ? '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.backups_root')) + '</span><span class="list-value"><span class="mono-path">' + esc(backups.root) + '</span></span></div>' : '') +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.backups_latest')) + '</span><span class="list-value"><span class="mono-path">' + esc(latestText) + '</span></span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.sessions.modified_files')) + '</span><span class="list-value">' + esc(Number(backups.modified_files || 0)) + '</span></div>' +
      '</div></div>';

    html += '<details class="tech-details">' +
      '<summary><span>' + esc(t('gui.ui.codex.sessions.advanced_details')) + '</span>' + icon('chevronDown', 16) + '</summary>' +
      '<div class="tech-details-body">' + techBody + '</div>' +
      '</details>';
    return html;
  }

  function sessionsCardHtml() {
    var s = state.codexSessions;
    var inner = '';
    if (s.loading && !s.data) {
      inner = '<div class="doctor-skeleton" aria-hidden="true"><div class="skeleton sk-line w45"></div><div class="skeleton sk-line w75"></div><div class="skeleton sk-line w55"></div></div>';
    } else if (s.error && !s.data) {
      inner = inlineErrorHtml(t('gui.ui.sessions.error'), s.error, 'retry-codex-sessions', t('gui.ui.error.retry'));
    } else if (s.data) {
      if (s.error) inner += inlineErrorHtml(t('gui.ui.sessions.error'), s.error, 'retry-codex-sessions', t('gui.ui.error.retry'));
      inner += sessionsSummaryHtml(s.data);
    } else {
      inner = '<div class="sheet-loading"><span class="spinner" aria-hidden="true"></span><span>' + esc(t('gui.ui.sessions.loading')) + '</span></div>';
    }
    return '<details class="card maint-card">' +
      '<summary class="maint-summary">' +
      '<div class="maint-summary-text"><span class="maint-title">' + esc(t('gui.ui.codex.sessions.friendly_title')) + '</span><span class="maint-desc">' + esc(t('gui.ui.codex.sessions.friendly_desc')) + '</span></div>' +
      '<span class="maint-chevron" aria-hidden="true">' + icon('chevronDown', 18) + '</span>' +
      '</summary>' +
      '<div class="maint-body">' + inner + '</div>' +
      '</details>';
  }

  function evalCardHtml() {
    var f = state.codexEvalForm;
    return '<section class="card eval-card">' +
      '<div class="eval-head">' +
      '<div class="eval-icon" aria-hidden="true">' + icon('activity', 20) + '</div>' +
      '<div><h2 class="card-title">' + esc(t('gui.ui.eval.title')) + '</h2><p class="card-desc">' + esc(t('gui.ui.eval.subtitle')) + '</p></div>' +
      '</div>' +
      noticeBoxHtml('warn', t('gui.ui.eval.warning')) +
      '<div class="field">' +
      '<label class="field-label" for="eval-model">' + esc(t('gui.ui.eval.model_label')) + '</label>' +
      '<input id="eval-model" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" value="' + esc(f.model || '') + '" placeholder="' + esc(t('gui.ui.eval.model_placeholder')) + '">' +
      '</div>' +
      '<label class="toggle-row">' +
      '<span class="switch"><input type="checkbox" class="switch-input" data-change="eval-deep"' + (f.deep ? ' checked' : '') + '><span class="switch-track" aria-hidden="true"></span></span>' +
      '<span class="toggle-text"><span class="toggle-title">' + esc(t('gui.ui.eval.deep')) + '</span><span class="toggle-desc">' + esc(t('gui.ui.eval.deep_hint')) + '</span></span>' +
      '</label>' +
      '<div class="inline-actions"><button type="button" class="btn btn-primary" data-action="open-eval-confirm">' + icon('activity', 16) + '<span>' + esc(t('gui.ui.eval.start')) + '</span></button></div>' +
      '</section>';
  }

  function maybeLoadCodex() {
    if (!state.meta || state.meta.locked) return;
    if (!state.codex.loaded && !state.codex.inFlight && !state.codex.error && !state.codex.loading) fetchCodex(false);
    if (!state.codexSessions.loaded && !state.codexSessions.inFlight && !state.codexSessions.error && !state.codexSessions.loading) fetchCodexSessions(false);
  }

  function renderCodex() {
    if (state.screen !== 'app') return;
    var main = document.getElementById('main');
    if (!main) return;
    var c = state.codex;
    var data = c.data;
    var busy = c.inFlight || state.codexSessions.inFlight;
    var actions = '<button type="button" class="btn btn-primary" data-action="open-codex-login"' + (data && data.cli_available === false ? ' disabled' : '') + '>' + icon('terminal', 18) + '<span>' + esc(t('gui.ui.codex.login')) + '</span></button>' +
      refreshPageButtonHtml('refresh-codex', busy, 'gui.ui.common.refresh');
    var body = '';
    if (c.loading && !data) {
      body = codexSkeletonHtml();
    } else if (c.error && !data) {
      body = errorStateHtml(t('gui.ui.codex.error_title'), c.error, 'refresh-codex');
    } else if (data) {
      if (c.error) body += inlineErrorHtml(t('gui.ui.codex.error_title'), c.error, 'refresh-codex', t('gui.ui.error.retry'));
      if (data.cli_available === false) {
        body += noticeBoxHtml('warn', t('gui.ui.codex.missing_cli_body'));
      }
      body += codexStatusCardHtml(data);
      var emptyActions = '<button type="button" class="btn btn-primary" data-action="open-codex-login"' + (data.cli_available === false ? ' disabled' : '') + '>' + icon('terminal', 18) + '<span>' + esc(t('gui.ui.codex.login')) + '</span></button>';
      body += tokenAccountsSectionHtml({
        providerId: 'codex',
        providerDisplay: 'Codex',
        title: t('gui.ui.codex.accounts_title'),
        subtitle: t('gui.ui.codex.accounts_subtitle'),
        accounts: data.accounts,
        emptyIcon: icon('terminal', 26),
        emptyTitle: t('gui.ui.codex.accounts_empty'),
        emptyBody: t('gui.ui.codex.accounts_empty_hint'),
        emptyActionsHtml: emptyActions
      });
      body += sessionsCardHtml();
      body += evalCardHtml();
      body = '<div class="token-stack">' + body + '</div>';
    }
    main.innerHTML = '<section class="page" id="page-codex">' +
      pageHeaderHtml({ title: t('gui.ui.codex.title'), subtitle: '<span>' + esc(t('gui.ui.codex.subtitle')) + '</span>', actions: actions }) +
      body +
      '</section>';
    maybeLoadCodex();
  }

  function refreshCodexPage() {
    return Promise.allSettled([fetchCodex(true), fetchCodexSessions(true)]);
  }

  // ---------- gemini (antigravity) page ----------

  function geminiStatusCardHtml(data) {
    var metrics = [
      { label: t('gui.ui.status_card.active_account'), valueHtml: '<span class="metric-text">' + esc(data.active_account || '—') + '</span>' },
      { label: t('gui.ui.status_card.active_status'), valueHtml: tokenStatusBadgeHtml(data.active_status || 'unknown') },
      { label: t('gui.ui.status_card.server'), valueHtml: daemonBadgeHtml(data.server || 'unknown') },
      { label: t('gui.ui.status_card.managed_count'), valueHtml: esc(Number(data.managed_count || 0)) },
      { label: t('gui.ui.status_card.discovery_count'), valueHtml: esc(Number(data.discovery_count || 0)) },
      { label: t('gui.ui.status_card.conflict_count'), valueHtml: esc(Number(data.conflict_count || 0)) }
    ];
    var listRows = pathRowHtml(t('gui.ui.status_card.active_path'), data.active_path, typeof data.active_exists === 'boolean' ? data.active_exists : null) +
      pathRowHtml(t('gui.ui.status_card.store_root'), data.store_root, null);
    return statusOverviewCardHtml({
      title: t('gui.ui.status_card.title'),
      data: data,
      balancedGrid: true,
      metrics: metrics,
      listRows: listRows,
      processes: null,
      warnings: data.warnings,
      notes: data.notes
    });
  }

  function maybeLoadGemini() {
    if (!state.meta || state.meta.locked) return;
    if (!state.agy.loaded && !state.agy.inFlight && !state.agy.error && !state.agy.loading) fetchAgy(false);
  }

  function renderGemini() {
    if (state.screen !== 'app') return;
    var main = document.getElementById('main');
    if (!main) return;
    var g = state.agy;
    var data = g.data;
    var loginAction = '<button type="button" class="btn btn-primary" data-action="open-agy-login"' + (data && data.cli_available === false ? ' disabled' : '') + '>' + icon('terminal', 18) + '<span>' + esc(t('gui.ui.agy.login')) + '</span></button>';
    var actions = loginAction + refreshPageButtonHtml('refresh-gemini', g.inFlight, 'gui.ui.common.refresh');
    var body = '';
    if (g.loading && !data) {
      body = codexSkeletonHtml();
    } else if (g.error && !data) {
      body = errorStateHtml(t('gui.ui.gemini.error_title'), g.error, 'refresh-gemini');
    } else if (data) {
      if (g.error) body += inlineErrorHtml(t('gui.ui.gemini.error_title'), g.error, 'refresh-gemini', t('gui.ui.error.retry'));
      if (data.cli_available === false) {
        body += noticeBoxHtml('warn', t('gui.ui.agy.missing_cli_body'));
      }
      body += geminiStatusCardHtml(data);
      body += tokenAccountsSectionHtml({
        providerId: 'antigravity',
        providerDisplay: 'Gemini (Antigravity)',
        title: t('gui.ui.gemini.accounts_title'),
        subtitle: t('gui.ui.gemini.accounts_subtitle'),
        accounts: data.accounts,
        emptyIcon: icon('sparkle', 26),
        emptyTitle: t('gui.ui.gemini.accounts_empty'),
        emptyBody: t('gui.ui.gemini.accounts_empty_hint'),
        emptyActionsHtml: loginAction
      });
      body = '<div class="token-stack">' + body + '</div>';
    }
    main.innerHTML = '<section class="page" id="page-gemini">' +
      pageHeaderHtml({ title: t('gui.ui.gemini.title'), subtitle: '<span>' + esc(t('gui.ui.gemini.subtitle')) + '</span>', actions: actions }) +
      body +
      '</section>';
    maybeLoadGemini();
  }

  function refreshGeminiPage() {
    return fetchAgy(true);
  }

  // ---------- settings ----------

  function doctorBodyHtml() {
    var doc = state.doctor;
    var html = '';
    if (doc.loading && !doc.data) {
      html += '<div class="doctor-skeleton" aria-hidden="true">' +
        '<div class="skeleton sk-line w55"></div><div class="skeleton sk-line w75"></div><div class="skeleton sk-line w65"></div>' +
        '</div>';
      return html;
    }
    if (doc.error) {
      html += inlineErrorHtml(t('gui.ui.settings.doctor_error'), doc.error, 'doctor-run', t('gui.ui.error.retry'));
    }
    if (!doc.data) {
      if (!doc.error) html += '<p class="doctor-empty">' + esc(t('gui.ui.settings.doctor_empty')) + '</p>';
      return html;
    }
    var failed = Number(doc.data.failed);
    if (!isFinite(failed)) failed = 0;
    var ok = !!doc.data.ok && failed === 0;
    html += '<div class="doctor-summary">' +
      '<span class="badge ' + (ok ? 'badge-green' : 'badge-red') + '">' + icon(ok ? 'check' : 'alert', 13) + '<span>' + esc(ok ? t('gui.ui.settings.doctor_ok') : t('gui.ui.settings.doctor_failed', failed)) + '</span></span>' +
      '</div>';
    var checks = Array.isArray(doc.data.checks) ? doc.data.checks : [];
    if (checks.length === 0) {
      html += '<p class="doctor-empty">' + esc(t('gui.ui.settings.doctor_empty')) + '</p>';
      return html;
    }
    html += '<div class="doctor-list' + (doc.loading ? ' is-loading' : '') + '">' + checks.map(function (c) {
      var raw = String(c.status || '').toUpperCase();
      var tone = raw === 'OK' ? 'ok' : raw === 'WARN' ? 'warn' : raw === 'FAIL' ? 'fail' : 'unknown';
      var labelKey = tone === 'ok' ? 'gui.ui.settings.doctor_status.ok' : tone === 'warn' ? 'gui.ui.settings.doctor_status.warn' : tone === 'fail' ? 'gui.ui.settings.doctor_status.fail' : '';
      var label = labelKey ? t(labelKey) : (c.status || '');
      return '<div class="doctor-row">' +
        '<span class="doctor-dot doctor-dot-' + tone + '" aria-hidden="true"></span>' +
        '<div class="doctor-row-text">' +
        '<div class="doctor-row-top"><span class="doctor-name">' + esc(c.name || '') + '</span><span class="badge doctor-badge-' + tone + '">' + esc(label) + '</span></div>' +
        (c.detail ? '<div class="doctor-detail">' + esc(c.detail) + '</div>' : '') +
        '</div>' +
        '</div>';
    }).join('') + '</div>';
    return html;
  }

  function updateCardHtml() {
    var u = state.update;
    var meta = state.meta || {};
    var current = (u.data && u.data.current) || meta.version || '—';
    var inner = '';
    if (u.error) {
      inner += inlineErrorHtml(t('gui.ui.update.error'), u.error, 'update-check', t('gui.ui.error.retry'));
    }
    if (u.installResult) {
      if (u.installResult.updated) {
        inner += noticeBoxHtml('warn', t('gui.ui.update.installed') + ': ' + t('gui.ui.update.restart'));
      } else {
        inner += noticeBoxHtml('info', t('gui.ui.update.installed_no_update'));
      }
    }
    if (u.data) {
      var d = u.data;
      if (d.up_to_date) {
        inner += noticeBoxHtml('info', t('gui.ui.update.up_to_date'));
      } else if (d.skipped_newer) {
        inner += noticeBoxHtml('info', t('gui.ui.update.skipped_newer'));
      } else if (d.update_available) {
        inner += noticeBoxHtml('warn', t('gui.ui.update.available', (d.release_tag || d.latest || '').replace(/^v/, '') || d.latest || ''));
        if (meta.desktop_app) {
          inner += noticeBoxHtml('info', t('gui.ui.update.desktop_hint'));
        } else {
          inner += '<div class="inline-actions"><button type="button" class="btn btn-primary btn-small" data-action="open-update-install">' + icon('download', 15) + '<span>' + esc(t('gui.ui.update.install')) + '</span></button></div>';
        }
      }
    }
    var rows = '<div class="list-rows">' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.update.current')) + '</span><span class="list-value mono">' + esc(current) + '</span></div>' +
      (u.data && u.data.latest ? '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.update.latest')) + '</span><span class="list-value mono">' + esc(String(u.data.latest).replace(/^v/, '')) + '</span></div>' : '') +
      (u.data && u.data.release_tag ? '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.update.release_tag')) + '</span><span class="list-value mono">' + esc(u.data.release_tag) + '</span></div>' : '') +
      '</div>';
    var checkLabel = u.loading ? t('gui.ui.update.checking') : t('gui.ui.update.check');
    return '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.update.title')) + '</h2><p class="card-desc">' + esc(t('gui.ui.update.hint')) + '</p></div>' +
      '<button type="button" class="btn btn-secondary" data-action="update-check"' + (u.loading ? ' disabled' : '') + '>' +
      (u.loading ? '<span class="spinner" aria-hidden="true"></span>' : icon('refresh', 18)) + '<span>' + esc(checkLabel) + '</span></button>' +
      '</div>' +
      rows + inner +
      '</section>';
  }

  function aliasSectionHtml() {
    var a = state.alias;
    var data = a.data;
    var html = '<div class="sub-card">' +
      '<div class="sub-card-title">' + esc(t('gui.ui.cli_integration.alias_title')) + '</div>';
    if (a.loading && !data) {
      html += '<div class="doctor-skeleton" aria-hidden="true"><div class="skeleton sk-line w55"></div><div class="skeleton sk-line w75"></div></div>';
      return html + '</div>';
    }
    if (a.error && !data) {
      html += inlineErrorHtml(t('gui.ui.cli_integration.alias_error'), a.error, 'alias-retry', t('gui.ui.error.retry'));
      return html + '</div>';
    }
    if (!data) {
      html += '<div class="sheet-loading"><span class="spinner" aria-hidden="true"></span><span>' + esc(t('gui.ui.cli_integration.loading')) + '</span></div>';
      return html + '</div>';
    }
    if (a.error) html += inlineErrorHtml(t('gui.ui.cli_integration.alias_error'), a.error, 'alias-retry', t('gui.ui.error.retry'));
    if (data.supported === false) {
      html += noticeBoxHtml('warn', data.platform_error || t('gui.ui.cli_integration.windows_unsupported'));
      return html + '</div>';
    }
    var rcFile = data.rc_file || '—';
    var badges = '<span class="badge ' + (data.installed ? 'badge-green' : 'badge-gray') + '">' + esc(t(data.installed ? 'gui.ui.cli_integration.installed' : 'gui.ui.cli_integration.not_installed')) + '</span>';
    if (data.foreign_alias) badges += '<span class="badge badge-orange">' + esc(t('gui.ui.cli_integration.foreign')) + '</span>';
    html += '<div class="list-rows">' +
      (data.shell ? '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.cli_integration.shell')) + '</span><span class="list-value mono">' + esc(data.shell) + '</span></div>' : '') +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.cli_integration.rc_file')) + '</span><span class="list-value"><span class="mono-path">' + esc(rcFile) + '</span><span class="badges">' + badges + '</span></span></div>' +
      '</div>';
    if (data.foreign_alias) {
      html += noticeBoxHtml('warn', t('gui.ui.cli_integration.foreign_hint', rcFile));
    }
    var btnHtml = '';
    if (data.installed) {
      btnHtml = '<button type="button" class="btn btn-danger-soft btn-small" data-action="open-alias-uninstall">' + icon('trash', 15) + '<span>' + esc(t('gui.ui.cli_integration.uninstall')) + '</span></button>';
    } else {
      btnHtml = '<button type="button" class="btn btn-secondary btn-small" data-action="open-alias-install"' + (data.foreign_alias ? ' disabled' : '') + '>' + icon('terminal', 15) + '<span>' + esc(t('gui.ui.cli_integration.install')) + '</span></button>';
    }
    html += '<div class="inline-actions">' + btnHtml + '</div>';
    html += '</div>';
    return html;
  }

  function completionSectionHtml() {
    var c = state.completion;
    var options = COMPLETION_SHELLS.map(function (sh) {
      return '<option value="' + esc(sh) + '"' + (c.shell === sh ? ' selected' : '') + '>' + esc(sh) + '</option>';
    }).join('');
    var label = c.loading ? t('gui.ui.cli_integration.completion_generating') : t('gui.ui.cli_integration.completion_generate');
    var html = '<div class="sub-card">' +
      '<div class="sub-card-title">' + esc(t('gui.ui.cli_integration.completion_title')) + '</div>' +
      '<p class="card-desc">' + esc(t('gui.ui.cli_integration.completion_hint')) + '</p>' +
      '<div class="field">' +
      '<label class="field-label" for="completion-shell">' + esc(t('gui.ui.cli_integration.completion_shell')) + '</label>' +
      '<div class="select-wrap"><select id="completion-shell" class="select" data-change="completion-shell">' + options + '</select>' + icon('chevronDown', 16) + '</div>' +
      '</div>' +
      '<div class="inline-actions"><button type="button" class="btn btn-secondary btn-small" data-action="completion-generate"' + (c.loading ? ' disabled' : '') + '>' +
      (c.loading ? '<span class="spinner" aria-hidden="true"></span>' : icon('terminal', 15)) + '<span>' + esc(label) + '</span></button></div>';
    if (c.error) html += inlineErrorHtml(t('gui.ui.cli_integration.completion_error'), c.error, '', '');
    html += '</div>';
    return html;
  }

  function cliIntegrationCardHtml() {
    return '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.cli_integration.title')) + '</h2><p class="card-desc">' + esc(t('gui.ui.cli_integration.hint')) + '</p></div>' +
      '</div>' +
      aliasSectionHtml() +
      completionSectionHtml() +
      '</section>';
  }

  function backupImportResultHtml(res) {
    if (!res) return '';
    var results = Array.isArray(res.results) ? res.results : [];
    var rows = results.map(function (r) {
      var status = String(r.status || '').toLowerCase() === 'imported' ? 'imported' : 'skipped';
      return '<div class="result-row">' +
        '<span class="badge result-badge-' + status + '">' + esc(t('gui.ui.backup.status.' + status)) + '</span>' +
        '<div class="result-row-text">' +
        '<div class="result-row-label">' + esc((r.provider || '') + ' / ' + (r.account_display || '')) + '</div>' +
        (r.message ? '<div class="result-message' + (status === 'skipped' ? ' is-error' : '') + '">' + esc(r.message) + '</div>' : '') +
        '</div>' +
        '</div>';
    }).join('');
    return '<div class="sub-card">' +
      '<div class="sub-card-title">' + esc(t('gui.ui.backup.import_result_title')) + '</div>' +
      '<div class="result-stats result-stats-2">' +
      '<div class="result-stat result-added"><div class="result-value">' + esc(Number(res.imported || 0)) + '</div><div class="result-label">' + esc(t('gui.ui.backup.imported')) + '</div></div>' +
      '<div class="result-stat result-skipped"><div class="result-value">' + esc(Number(res.skipped || 0)) + '</div><div class="result-label">' + esc(t('gui.ui.backup.skipped')) + '</div></div>' +
      '</div>' +
      (rows ? '<div class="result-list">' + rows + '</div>' : '') +
      '</div>';
  }

  function backupCardHtml() {
    var b = state.backup;
    var exportLabel = b.exportBusy ? t('gui.ui.backup.exporting') : t('gui.ui.backup.export');
    return '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.backup.title')) + '</h2><p class="card-desc">' + esc(t('gui.ui.backup.hint')) + '</p></div>' +
      '</div>' +
      '<p class="card-desc">' + esc(t('gui.ui.backup.export_note')) + '</p>' +
      '<div class="inline-actions">' +
      '<button type="button" class="btn btn-secondary btn-small" data-action="backup-export"' + (b.exportBusy ? ' disabled' : '') + '>' +
      (b.exportBusy ? '<span class="spinner" aria-hidden="true"></span>' : icon('download', 15)) + '<span>' + esc(exportLabel) + '</span></button>' +
      '<button type="button" class="btn btn-secondary btn-small" data-action="backup-export-quota"' + (b.quotaBusy ? ' disabled' : '') + '>' +
      (b.quotaBusy ? '<span class="spinner" aria-hidden="true"></span>' : icon('download', 15)) + '<span>' + esc(t(b.quotaBusy ? 'gui.ui.backup.exporting' : 'gui.ui.backup.export_quota')) + '</span></button>' +
      '<button type="button" class="btn btn-secondary btn-small" data-action="backup-import-pick">' + icon('upload', 15) + '<span>' + esc(t('gui.ui.backup.import')) + '</span></button>' +
      '</div>' +
      '<input type="file" id="backup-import-file" class="visually-hidden" accept=".json,application/json" data-change="backup-import-file">' +
      '<p class="field-hint">' + esc(t('gui.ui.backup.import_hint')) + '</p>' +
      (b.exportError ? inlineErrorHtml(t('gui.ui.backup.export'), b.exportError, '', '') : '') +
      (b.importReadError ? inlineErrorHtml(t('gui.ui.backup.import_error'), b.importReadError, 'backup-import-pick', t('gui.ui.backup.import')) : '') +
      backupImportResultHtml(b.importResult) +
      '</section>';
  }

  function maybeLoadAlias() {
    if (!state.meta || state.meta.locked) return;
    if (!state.alias.loaded && !state.alias.inFlight && !state.alias.error && !state.alias.loading) fetchAlias(false);
  }

  function fetchAutostart(force) {
    if (!state.meta || state.meta.locked) return Promise.resolve();
    if (state.autostart.loading) return Promise.resolve();
    if (state.autostart.loaded && !force) return Promise.resolve();
    state.autostart.loading = true;
    return api('/autostart').then(function (data) {
      state.autostart.data = data || { supported: false, enabled: false };
      state.autostart.loaded = true;
    }).catch(function () {
      state.autostart.data = { supported: false, enabled: false };
      state.autostart.loaded = true;
    }).then(function () {
      state.autostart.loading = false;
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function handleToggleAutostart(nextVal) {
    if (state.autostart.busy) return;
    state.autostart.busy = true;
    if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    api('/actions/autostart', { method: 'POST', body: { enabled: !!nextVal } }).then(function (data) {
      state.autostart.data = data || { supported: true, enabled: !!nextVal };
      state.autostart.loaded = true;
      showToast(t(state.autostart.data.enabled ? 'gui.ui.settings.autostart_enabled' : 'gui.ui.settings.autostart_disabled'), 'success');
    }).catch(function (e) {
      showToast(errMessage(e), 'error');
    }).then(function () {
      state.autostart.busy = false;
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function autostartCardHtml() {
    var as = state.autostart;
    if (!as.loaded && !as.loading) fetchAutostart(false);
    if (!as.data || !as.data.supported) return '';
    return '<section class="card settings-card">' +
      '<div class="settings-row">' +
      '<div class="settings-row-text"><div class="settings-label">' + esc(t('gui.ui.settings.autostart_title')) + '</div><div class="settings-desc">' + esc(t('gui.ui.settings.autostart_desc')) + '</div></div>' +
      '<label class="switch"><input type="checkbox" class="switch-input" data-action="toggle-autostart"' + (as.data.enabled ? ' checked' : '') + (as.busy ? ' disabled' : '') + '><span class="switch-track" aria-hidden="true"></span></label>' +
      '</div>' +
      '</section>';
  }

  function themeCardHtml() {
    var cur = state.theme || 'system';
    return '<section class="card settings-card">' +
      '<div class="settings-row">' +
      '<div class="settings-row-text"><div class="settings-label">' + esc(t('gui.ui.settings.theme')) + '</div><div class="settings-desc">' + esc(t('gui.ui.settings.theme_hint')) + '</div></div>' +
      '<div class="segmented theme-segmented" role="group" aria-label="' + esc(t('gui.ui.settings.theme')) + '">' +
      '<button type="button" class="seg-btn' + (cur === 'system' ? ' is-active' : '') + '" data-action="set-theme" data-theme="system" aria-pressed="' + (cur === 'system' ? 'true' : 'false') + '">' + esc(t('gui.ui.settings.theme.system')) + '</button>' +
      '<button type="button" class="seg-btn' + (cur === 'light' ? ' is-active' : '') + '" data-action="set-theme" data-theme="light" aria-pressed="' + (cur === 'light' ? 'true' : 'false') + '">' + esc(t('gui.ui.settings.theme.light')) + '</button>' +
      '<button type="button" class="seg-btn' + (cur === 'dark' ? ' is-active' : '') + '" data-action="set-theme" data-theme="dark" aria-pressed="' + (cur === 'dark' ? 'true' : 'false') + '">' + esc(t('gui.ui.settings.theme.dark')) + '</button>' +
      '</div>' +
      '</div>' +
      '</section>';
  }

  function thresholdsCardHtml() {
    var th = thresholds();
    var tf = state.thresholdsForm;
    var warnVal = tf.warning !== '' ? tf.warning : String(th.warning);
    var dangerVal = tf.danger !== '' ? tf.danger : String(th.danger);
    return '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.settings.thresholds')) + '</h2><p class="card-desc">' + esc(t('gui.ui.settings.thresholds_hint')) + '</p></div>' +
      '</div>' +
      '<form class="threshold-form" data-form="thresholds" novalidate>' +
      '<div class="threshold-grid">' +
      '<div class="field"><label class="field-label" for="th-warning">' + esc(t('gui.ui.settings.thresholds_warning')) + '</label>' +
      '<input id="th-warning" class="input input-mono" type="number" min="1" max="98" data-threshold-field="warning" value="' + esc(warnVal) + '"></div>' +
      '<div class="field"><label class="field-label" for="th-danger">' + esc(t('gui.ui.settings.thresholds_danger')) + '</label>' +
      '<input id="th-danger" class="input input-mono" type="number" min="2" max="99" data-threshold-field="danger" value="' + esc(dangerVal) + '"></div>' +
      '</div>' +
      (tf.error ? '<div class="form-error" role="alert">' + esc(tf.error) + '</div>' : '') +
      '<div class="inline-actions"><button type="submit" class="btn btn-secondary btn-small"' + (tf.busy ? ' disabled' : '') + '>' +
      (tf.busy ? '<span class="spinner" aria-hidden="true"></span>' : icon('check', 15)) +
      '<span>' + esc(t('gui.ui.settings.thresholds_save')) + '</span></button></div>' +
      '</form>' +
      '</section>';
  }

  function handleThresholdsSubmit() {
    var tf = state.thresholdsForm;
    if (tf.busy) return;
    var th = thresholds();
    var w = parseInt(tf.warning !== '' ? tf.warning : String(th.warning), 10);
    var d = parseInt(tf.danger !== '' ? tf.danger : String(th.danger), 10);
    if (!isFinite(w) || !isFinite(d) || w < 1 || w > 98 || d <= w || d > 99) {
      tf.error = t('gui.ui.settings.thresholds_invalid');
      if (state.tab === 'settings') renderSettings();
      return;
    }
    tf.busy = true;
    tf.error = '';
    if (state.tab === 'settings') renderSettings();
    api('/actions/settings/thresholds', { method: 'POST', body: { warning: w, danger: d } }).then(function (res) {
      tf.busy = false;
      tf.error = '';
      tf.warning = String(w);
      tf.danger = String(d);
      if (state.meta) {
        state.meta.thresholds = (res && res.thresholds) || { warning: w, danger: d };
      }
      showToast(t('gui.ui.settings.thresholds_saved'), 'success');
      if (state.tab === 'settings') renderSettings();
    }).catch(function (e) {
      tf.busy = false;
      if (!isAuthError(e)) tf.error = errMessage(e);
      if (state.tab === 'settings') renderSettings();
    });
  }

  function fetchBindings(force) {
    if (!state.meta || state.meta.locked) return Promise.resolve();
    if (state.bindings.loading) return Promise.resolve();
    if (state.bindings.loaded && !force) return Promise.resolve();
    state.bindings.loading = true;
    state.bindings.error = null;
    return api('/bindings').then(function (data) {
      state.bindings.data = data || { bindings: [], managed: { codex: [], antigravity: [] } };
      state.bindings.loaded = true;
      var prov = state.bindings.form.provider || 'codex';
      var opts = (state.bindings.data.managed && state.bindings.data.managed[prov]) || [];
      if (!state.bindings.form.account && opts.length) {
        state.bindings.form.account = opts[0].account;
      }
    }).catch(function (e) {
      if (!isAuthError(e)) state.bindings.error = errMessage(e);
    }).then(function () {
      state.bindings.loading = false;
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function bindingsCardHtml() {
    var b = state.bindings;
    if (!b.loaded && !b.loading && !b.error) fetchBindings(false);
    var inner = '';
    if (b.loading && !b.data) {
      inner = '<div class="doctor-skeleton" aria-hidden="true"><div class="skeleton sk-line w55"></div><div class="skeleton sk-line w75"></div></div>';
    } else if (b.error && !b.data) {
      inner = inlineErrorHtml(t('gui.ui.settings.bindings'), b.error, 'bindings-retry', t('gui.ui.error.retry'));
    } else {
      var list = (b.data && Array.isArray(b.data.bindings)) ? b.data.bindings : [];
      var managed = (b.data && b.data.managed) || { codex: [], antigravity: [] };
      if (list.length === 0) {
        inner += '<p class="doctor-empty">' + esc(t('gui.ui.settings.bindings_empty')) + '</p>';
      } else {
        inner += '<div class="binding-list">' + list.map(function (entry) {
          var badges = (entry.accounts || []).map(function (a) {
            return '<span class="badge badge-blue">' + esc(a.provider + ' · ' + (a.account_display || a.account)) + '</span>';
          }).join('');
          return '<div class="binding-row">' +
            '<div class="binding-main"><span class="mono-path">' + esc(entry.path) + '</span><div class="badges">' + badges + '</div></div>' +
            '<div class="binding-actions">' +
            '<button type="button" class="btn btn-action btn-action-blue" data-action="open-binding-apply" data-path="' + esc(entry.path) + '">' + icon('swap', 14) + '<span>' + esc(t('gui.ui.settings.bindings_apply')) + '</span></button>' +
            '<button type="button" class="btn btn-action btn-action-danger" data-action="binding-remove" data-path="' + esc(entry.path) + '">' + icon('trash', 14) + '<span>' + esc(t('gui.ui.settings.bindings_remove')) + '</span></button>' +
            '</div>' +
            '</div>';
        }).join('') + '</div>';
      }
      var curProv = b.form.provider || 'codex';
      var acctOpts = Array.isArray(managed[curProv]) ? managed[curProv] : [];
      var acctSelectHtml = acctOpts.length
        ? '<div class="select-wrap"><select id="binding-account" class="select" data-change="binding-account">' +
          acctOpts.map(function (opt) {
            return '<option value="' + esc(opt.account) + '"' + (b.form.account === opt.account ? ' selected' : '') + '>' + esc(opt.account_display || opt.account) + '</option>';
          }).join('') + '</select>' + icon('chevronDown', 16) + '</div>'
        : '<input id="binding-account" class="input" type="text" disabled value="' + esc(t('gui.ui.settings.bindings_no_managed')) + '">';

      inner += '<form class="binding-form" data-form="binding-add" novalidate>' +
        '<div class="field"><label class="field-label" for="binding-path">' + esc(t('gui.ui.settings.bindings_path')) + '</label>' +
        '<input id="binding-path" class="input input-mono" type="text" autocomplete="off" spellcheck="false" data-binding-field="path" placeholder="' + esc(t('gui.ui.settings.bindings_path_placeholder')) + '" value="' + esc(b.form.path || '') + '"></div>' +
        '<div class="field"><label class="field-label" for="binding-provider">' + esc(t('gui.ui.settings.bindings_provider')) + '</label>' +
        '<div class="select-wrap"><select id="binding-provider" class="select" data-change="binding-provider">' +
        '<option value="codex"' + (curProv === 'codex' ? ' selected' : '') + '>Codex</option>' +
        '<option value="antigravity"' + (curProv === 'antigravity' ? ' selected' : '') + '>Gemini (Antigravity)</option>' +
        '</select>' + icon('chevronDown', 16) + '</div></div>' +
        '<div class="field"><label class="field-label" for="binding-account">' + esc(t('gui.ui.settings.bindings_account')) + '</label>' + acctSelectHtml + '</div>' +
        '<button type="submit" class="btn btn-primary btn-small"' + (b.busy || acctOpts.length === 0 ? ' disabled' : '') + '>' + icon('plus', 15) + '<span>' + esc(t('gui.ui.settings.bindings_add')) + '</span></button>' +
        '</form>';
    }
    return '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.settings.bindings')) + '</h2><p class="card-desc">' + esc(t('gui.ui.settings.bindings_hint')) + '</p></div>' +
      '</div>' +
      inner +
      '</section>';
  }

  function handleBindingAddSubmit() {
    var b = state.bindings;
    if (b.busy) return;
    var path = String(b.form.path || '').trim();
    var prov = b.form.provider || 'codex';
    var acct = String(b.form.account || '').trim();
    if (!acct && b.data && b.data.managed && b.data.managed[prov] && b.data.managed[prov].length) {
      acct = b.data.managed[prov][0].account;
    }
    if (!path || !acct) {
      showToast(t('gui.ui.error.request_failed'), 'error');
      return;
    }
    b.busy = true;
    if (state.tab === 'settings') renderSettings();
    api('/actions/bindings/set', { method: 'POST', body: { path: path, provider: prov, account: acct } }).then(function (data) {
      b.busy = false;
      b.data = data || b.data;
      b.form.path = '';
      showToast(t('gui.ui.settings.bindings_saved'), 'success');
      if (state.tab === 'settings') renderSettings();
    }).catch(function (e) {
      b.busy = false;
      if (!isAuthError(e)) showToast(errMessage(e), 'error');
      if (state.tab === 'settings') renderSettings();
    });
  }

  function handleBindingRemove(path) {
    var b = state.bindings;
    if (!path || b.busy) return;
    b.busy = true;
    if (state.tab === 'settings') renderSettings();
    api('/actions/bindings/remove', { method: 'POST', body: { path: path } }).then(function (data) {
      b.busy = false;
      b.data = data || b.data;
      showToast(t('gui.ui.settings.bindings_removed'), 'success');
      if (state.tab === 'settings') renderSettings();
    }).catch(function (e) {
      b.busy = false;
      if (!isAuthError(e)) showToast(errMessage(e), 'error');
      if (state.tab === 'settings') renderSettings();
    });
  }

  function bindingApplySheetHtml() {
    var s = state.sheet;
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.settings.bindings_apply_body', s.path || '')) + '</p>' +
      '<div class="impact-list"><div class="impact-item">' + icon('info', 15) + '<span>' + esc(t('gui.ui.switch.hint')) + '</span></div></div>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>';
    if (Array.isArray(s.blockingProcesses) && s.blockingProcesses.length > 0) {
      var items = s.blockingProcesses.map(function (p) {
        return '<li><span class="mono">PID ' + esc(String(p.pid || '')) + '</span> · <span class="mono">' + esc(p.command || '') + '</span></li>';
      }).join('');
      body += '<div class="notice-box notice-warn notice-stack">' +
        '<div class="notice-stack-head">' + icon('alert', 16) + '<span>' + esc(t('gui.ui.switch.processes_title', s.blockingProcesses.length)) + '</span></div>' +
        '<p class="notice-body">' + esc(t('gui.ui.switch.processes_body')) + '</p>' +
        '<ul class="notes-list">' + items + '</ul>' +
        '</div>';
      footer += '<button type="button" class="btn btn-danger" data-submit data-action="confirm-binding-apply-stop">' + icon('swap', 16) + '<span>' + esc(t('gui.ui.switch.stop_and_switch')) + '</span></button>';
    } else {
      footer += '<button type="button" class="btn btn-primary" data-submit data-action="confirm-binding-apply">' + icon('swap', 16) + '<span>' + esc(t('gui.ui.settings.bindings_apply')) + '</span></button>';
    }
    return sheetFrameHtml({ title: t('gui.ui.settings.bindings_apply_title'), body: body, footer: footer });
  }

  function handleConfirmBindingApply(btn, stopProcesses) {
    var s = state.sheet;
    if (!s || s.type !== 'binding-apply') return;
    var payload = { path: s.path, confirm: true };
    if (stopProcesses) payload.stop_processes = true;
    withSheetAction(btn, t('gui.ui.switch.working'), function (sheetRef) {
      return api('/actions/bindings/apply', { method: 'POST', body: payload }).then(function () {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.settings.bindings_applied'), 'success');
        return refreshAfterMutation();
      }).catch(function (e) {
        if (e && e.status === 409 && e.code === 'processes_running' && e.body && Array.isArray(e.body.processes) && state.sheet === sheetRef) {
          sheetRef.blockingProcesses = e.body.processes;
          renderSheet(false);
          return;
        }
        throw e;
      });
    });
  }

  function renderSettings() {
    if (state.screen !== 'app') return;
    var main = document.getElementById('main');
    if (!main) return;
    var meta = state.meta || {};
    var lang = meta.language === 'zh' ? 'zh' : 'en';
    var subtitle = '<span>' + esc(t('gui.ui.settings.subtitle')) + '</span>';
    var languageCard = '<section class="card settings-card">' +
      '<div class="settings-row">' +
      '<div class="settings-row-text"><div class="settings-label">' + esc(t('gui.ui.settings.language')) + '</div><div class="settings-desc">' + esc(t('gui.ui.settings.language_hint')) + '</div></div>' +
      '<div class="segmented lang-segmented" role="group" aria-label="' + esc(t('gui.ui.settings.language')) + '">' +
      '<button type="button" class="seg-btn' + (lang === 'zh' ? ' is-active' : '') + '" data-action="set-language" data-lang="zh" aria-pressed="' + (lang === 'zh' ? 'true' : 'false') + '">' + esc(t('gui.ui.settings.language.zh')) + '</button>' +
      '<button type="button" class="seg-btn' + (lang === 'en' ? ' is-active' : '') + '" data-action="set-language" data-lang="en" aria-pressed="' + (lang === 'en' ? 'true' : 'false') + '">' + esc(t('gui.ui.settings.language.en')) + '</button>' +
      '</div>' +
      '</div>' +
      '</section>';
    var configExists = !!meta.config_exists;
    var keyringOk = !!meta.keyring_available;
    var remindersSupported = browserRemindersSupported();
    var remindersActive = browserRemindersActive();
    var remindersCard = '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.reminders.title')) + '</h2><p class="card-desc">' + esc(t('gui.ui.reminders.hint')) + '</p></div>' +
      '</div>' +
      '<div class="settings-row">' +
      '<div class="settings-row-text"><div class="settings-label">' + esc(t('gui.ui.reminders.browser_status', t(remindersActive ? 'gui.ui.reminders.status_on' : 'gui.ui.reminders.status_off'))) + '</div></div>' +
      '<div class="settings-row-actions">' +
      '<button type="button" class="btn btn-secondary btn-small" data-action="reminders-enable"' + (!remindersSupported || remindersActive ? ' disabled' : '') + '>' + icon('clock', 15) + '<span>' + esc(t('gui.ui.reminders.browser_enable')) + '</span></button>' +
      '<button type="button" class="btn btn-secondary btn-small" data-action="reminders-test"' + (!remindersSupported ? ' disabled' : '') + '>' + icon('info', 15) + '<span>' + esc(t('gui.ui.reminders.test')) + '</span></button>' +
      '</div>' +
      '</div>' +
      '</section>';
    var environmentCard = '<section class="card settings-card">' +
      '<h2 class="card-title">' + esc(t('gui.ui.settings.environment')) + '</h2>' +
      '<div class="list-rows">' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.settings.platform')) + '</span><span class="list-value">' + esc(platformLabel()) + '</span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.settings.config_path')) + '</span><span class="list-value"><span class="mono-path">' + esc(meta.config_path || '—') + '</span><span class="badge ' + (configExists ? 'badge-green' : 'badge-gray') + '">' + esc(t(configExists ? 'gui.ui.settings.config_exists' : 'gui.ui.settings.config_missing')) + '</span></span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.settings.keyring')) + '</span><span class="list-value"><span class="badge ' + (keyringOk ? 'badge-green' : 'badge-gray') + '">' + esc(t(keyringOk ? 'gui.ui.settings.keyring_available' : 'gui.ui.settings.keyring_unavailable')) + '</span></span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.settings.version')) + '</span><span class="list-value mono">' + esc(meta.version || '—') + '</span></div>' +
      '</div>' +
      '</section>';
    var masterCard = '';
    if (meta.master_password_required) {
      var locked = !!meta.locked;
      masterCard = '<section class="card settings-card">' +
        '<div class="settings-row">' +
        '<div class="settings-row-text"><div class="settings-label">' + esc(t('gui.ui.settings.master_password')) + '</div><div class="settings-desc">' + esc(t('gui.ui.settings.master_password_hint')) + '</div></div>' +
        '<div class="settings-row-actions">' +
        '<span class="badge ' + (locked ? 'badge-orange' : 'badge-green') + '"><span class="status-dot ' + (locked ? 'status-orange' : 'status-green') + '"></span><span>' + esc(t(locked ? 'gui.ui.settings.master_locked' : 'gui.ui.settings.master_unlocked')) + '</span></span>' +
        '<button type="button" class="btn btn-secondary btn-small" data-action="open-unlock">' + icon('lock', 15) + '<span>' + esc(t('gui.ui.settings.unlock')) + '</span></button>' +
        '</div>' +
        '</div>' +
        '</section>';
    }
    var doctorButtonLabel = state.doctor.loading ? t('gui.ui.settings.doctor_running') : (state.doctor.data ? t('gui.ui.settings.doctor_rerun') : t('gui.ui.settings.doctor_run'));
    var doctorCard = '<section class="card settings-card">' +
      '<div class="settings-card-head">' +
      '<div class="settings-row-text"><h2 class="card-title">' + esc(t('gui.ui.settings.doctor')) + '</h2><p class="card-desc">' + esc(t('gui.ui.settings.doctor_hint')) + '</p></div>' +
      '<button type="button" class="btn btn-secondary" data-action="doctor-run"' + (state.doctor.loading ? ' disabled' : '') + '>' +
      (state.doctor.loading ? '<span class="spinner" aria-hidden="true"></span>' : icon('activity', 18)) + '<span>' + esc(doctorButtonLabel) + '</span></button>' +
      '</div>' +
      doctorBodyHtml() +
      '</section>';
    var isDesktop = !!meta.desktop_app;
    var quitTitle = isDesktop ? t('gui.ui.settings.desktop_app') : t('gui.ui.settings.server');
    var quitDesc = isDesktop ? t('gui.ui.settings.desktop_app_hint') : t('gui.ui.settings.server_hint');
    var quitBtn = isDesktop ? t('gui.ui.settings.desktop_quit') : t('gui.ui.settings.quit');
    var serverCard = '<section class="card settings-card">' +
      '<div class="settings-row">' +
      '<div class="settings-row-text"><div class="settings-label">' + esc(quitTitle) + '</div><div class="settings-desc">' + esc(quitDesc) + '</div></div>' +
      '<button type="button" class="btn btn-danger-soft" data-action="open-quit">' + icon('power', 16) + '<span>' + esc(quitBtn) + '</span></button>' +
      '</div>' +
      '</section>';
    var cliCard = (isDesktop && String(meta.platform || '').toLowerCase() === 'windows') ? '' : cliIntegrationCardHtml();
    main.innerHTML = '<section class="page" id="page-settings">' +
      pageHeaderHtml({ title: t('gui.ui.settings.title'), subtitle: subtitle }) +
      languageCard + themeCardHtml() + autostartCardHtml() + thresholdsCardHtml() + bindingsCardHtml() + remindersCard + environmentCard + masterCard + updateCardHtml() + cliCard + backupCardHtml() + doctorCard + serverCard +
      '</section>';
    if (cliCard) maybeLoadAlias();
  }

  // ---------- sheets ----------

  function setSheetError(message) {
    if (!sheetEl) return;
    var el = sheetEl.querySelector('[data-sheet-error]');
    if (!el) return;
    if (message) {
      el.textContent = message;
      el.hidden = false;
    } else {
      el.textContent = '';
      el.hidden = true;
    }
  }

  function setSheetBusy(busy, activeBtn, busyLabel) {
    state.sheetBusy = busy;
    if (!sheetEl) return;
    if (busy) {
      var disabled = [];
      var controls = sheetEl.querySelectorAll('button[data-submit], .sheet-close, button[data-action="sheet-close"]');
      for (var i = 0; i < controls.length; i++) {
        var b = controls[i];
        if (b !== activeBtn && !b.disabled) {
          b.disabled = true;
          disabled.push(b);
        }
      }
      state.sheetDisabledByUs = disabled;
      if (activeBtn) setButtonBusy(activeBtn, true, busyLabel);
    } else {
      if (Array.isArray(state.sheetDisabledByUs)) {
        state.sheetDisabledByUs.forEach(function (b) { if (b && b.isConnected) b.disabled = false; });
      }
      state.sheetDisabledByUs = null;
      if (activeBtn && activeBtn.isConnected) setButtonBusy(activeBtn, false);
    }
  }

  function withSheetAction(btn, busyLabel, action) {
    if (state.sheetBusy) return Promise.resolve();
    var sheet = state.sheet;
    if (!sheet) return Promise.resolve();
    setSheetError('');
    setSheetBusy(true, btn, busyLabel);
    return Promise.resolve().then(function () {
      return action(sheet);
    }).catch(function (e) {
      if (isAuthError(e)) return;
      if (state.sheet === sheet) setSheetError(errMessage(e));
      else showToast(errMessage(e), 'error');
    }).then(function () {
      if (state.sheet === sheet) {
        setSheetBusy(false, btn);
      } else {
        state.sheetBusy = false;
        state.sheetDisabledByUs = null;
      }
    });
  }

  function sheetFrameHtml(opts) {
    var tag = opts.form ? 'form' : 'div';
    var formAttr = opts.form ? ' data-form="' + esc(opts.form) + '" novalidate' : '';
    var closeBtn = opts.closable === false ? '' :
      '<button type="button" class="icon-btn sheet-close" data-action="sheet-close" aria-label="' + esc(t('gui.ui.sheet.close')) + '">' + icon('x', 18) + '</button>';
    return '<div class="sheet-layer">' +
      '<div class="sheet-backdrop" data-action="sheet-backdrop"></div>' +
      '<' + tag + ' class="sheet' + (opts.wide ? ' sheet-wide' : '') + '"' + formAttr + ' role="dialog" aria-modal="true" aria-labelledby="sheet-title">' +
      '<div class="sheet-head">' +
      '<div class="sheet-head-text"><h2 class="sheet-title" id="sheet-title">' + esc(opts.title) + '</h2>' + (opts.subtitle ? '<p class="sheet-subtitle">' + esc(opts.subtitle) + '</p>' : '') + '</div>' +
      closeBtn +
      '</div>' +
      '<div class="sheet-body">' + opts.body + '</div>' +
      '<div class="sheet-foot-wrap">' +
      '<div class="form-error sheet-error" data-sheet-error hidden></div>' +
      '<div class="sheet-footer">' + opts.footer + '</div>' +
      '</div>' +
      '</' + tag + '>' +
      '</div>';
  }

  function getCatalog() {
    var c = (state.catalog && state.catalog.data) || {};
    return {
      existing: Array.isArray(c.existing) ? c.existing : [],
      templates: Array.isArray(c.templates) ? c.templates : [],
      cli: Array.isArray(c.cli) ? c.cli : [],
      custom: (c.custom && typeof c.custom === 'object') ? c.custom : {}
    };
  }

  function initAddForm() {
    var cat = getCatalog();
    var existing = cat.existing;
    var templates = cat.templates;
    var target = 'existing';
    if (existing.length === 0) target = templates.length > 0 ? 'template' : 'custom';
    var firstExisting = existing.length ? existing[0].id : '';
    var firstTemplate = templates.length ? templates[0].template_id : '';
    return {
      tab: 'manual',
      target: target,
      existingId: firstExisting,
      templateId: firstTemplate,
      templateProviderId: templates.length ? (templates[0].suggested_id || '') : '',
      providerId: 'custom',
      baseUrl: '',
      account: 'main',
      apiKey: '',
      opencodeEntry: '',
      definitionOnly: false,
      cliPlan: {}
    };
  }

  function selectedExisting() {
    var cat = getCatalog();
    if (!state.addForm) return null;
    return cat.existing.filter(function (e) { return e.id === state.addForm.existingId; })[0] || cat.existing[0] || null;
  }

  function selectedTemplate() {
    var cat = getCatalog();
    if (!state.addForm) return null;
    return cat.templates.filter(function (x) { return x.template_id === state.addForm.templateId; })[0] || cat.templates[0] || null;
  }

  function cliNameFor(providerId) {
    if (providerId === 'antigravity') return 'agy';
    if (providerId === 'volcengine') return 'arkcli';
    if (providerId === 'bailian') return 'bl';
    return providerId || '';
  }

  function planLabel(plan) {
    if (plan === 'coding') return t('gui.ui.add.plan.coding');
    if (plan === 'agent') return t('gui.ui.add.plan.agent');
    return plan;
  }

  function addSheetHtml() {
    var f = state.addForm;
    var cat = getCatalog();
    var isManual = f.tab !== 'cli';
    var tabs = '<div class="segmented sheet-tabs" role="group" aria-label="' + esc(t('gui.ui.add.title')) + '">' +
      '<button type="button" class="seg-btn' + (isManual ? ' is-active' : '') + '" data-action="add-tab" data-tab="manual" aria-pressed="' + (isManual ? 'true' : 'false') + '">' + esc(t('gui.ui.add.tab.manual')) + '</button>' +
      '<button type="button" class="seg-btn' + (!isManual ? ' is-active' : '') + '" data-action="add-tab" data-tab="cli" aria-pressed="' + (!isManual ? 'true' : 'false') + '">' + esc(t('gui.ui.add.tab.cli')) + '</button>' +
      '</div>';
    if (isManual) {
      var tpl = selectedTemplate();
      var ex = selectedExisting();
      var target = f.target;
      var targetSeg = '<div class="segmented segmented-3" role="group" aria-label="' + esc(t('gui.ui.add.target_label')) + '">' +
        '<button type="button" class="seg-btn' + (target === 'existing' ? ' is-active' : '') + '" data-action="add-target" data-target="existing" aria-pressed="' + (target === 'existing' ? 'true' : 'false') + '"' + (cat.existing.length ? '' : ' disabled') + '>' + esc(t('gui.ui.add.target.existing')) + '</button>' +
        '<button type="button" class="seg-btn' + (target === 'template' ? ' is-active' : '') + '" data-action="add-target" data-target="template" aria-pressed="' + (target === 'template' ? 'true' : 'false') + '"' + (cat.templates.length ? '' : ' disabled') + '>' + esc(t('gui.ui.add.target.template')) + '</button>' +
        '<button type="button" class="seg-btn' + (target === 'custom' ? ' is-active' : '') + '" data-action="add-target" data-target="custom" aria-pressed="' + (target === 'custom' ? 'true' : 'false') + '">' + esc(t('gui.ui.add.target.custom')) + '</button>' +
        '</div>';
      var fields = '';
      var keyHint = '';
      if (target === 'existing') {
        if (cat.existing.length === 0) {
          fields += '<div class="info-box">' + icon('info', 16) + '<span>' + esc(t('gui.ui.add.no_existing')) + '</span></div>';
        } else {
          var options = cat.existing.map(function (e) {
            return '<option value="' + esc(e.id) + '">' + esc(e.display || e.id) + '</option>';
          }).join('');
          fields += '<div class="field">' +
            '<label class="field-label" for="add-existing">' + esc(t('gui.ui.add.field.existing_provider')) + '</label>' +
            '<div class="select-wrap"><select id="add-existing" class="select" data-add-field="existingId">' + options + '</select>' + icon('chevronDown', 16) + '</div>' +
            (ex ? '<div class="field-hint">' + esc(modeLabel(ex.mode)) + '</div>' : '') +
            '</div>';
          if (ex && ex.custom) {
            fields += '<div class="field">' +
              '<label class="field-label" for="add-opencode-entry">' + esc(t('gui.ui.add.field.opencode_entry')) + '</label>' +
              '<input id="add-opencode-entry" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-add-field="opencodeEntry" placeholder="' + esc(t('gui.ui.add.opencode_placeholder')) + '">' +
              '<div class="field-hint">' + esc(t('gui.ui.add.opencode_hint')) + '</div>' +
              '</div>';
          }
          if (ex && ex.key_hint) keyHint = ex.key_hint;
        }
      } else if (target === 'template') {
        if (cat.templates.length === 0) {
          fields += '<div class="info-box">' + icon('info', 16) + '<span>' + esc(t('gui.ui.add.no_templates')) + '</span></div>';
        } else {
          var tplOptions = cat.templates.map(function (x) {
            return '<option value="' + esc(x.template_id) + '">' + esc(x.display || x.template_id) + '</option>';
          }).join('');
          fields += '<div class="field">' +
            '<label class="field-label" for="add-template">' + esc(t('gui.ui.add.field.template')) + '</label>' +
            '<div class="select-wrap"><select id="add-template" class="select" data-add-field="templateId">' + tplOptions + '</select>' + icon('chevronDown', 16) + '</div>' +
            '</div>';
          if (tpl) {
            fields += '<div class="template-info">' +
              '<div class="badges">' +
              (tpl.vendor ? '<span class="badge">' + esc(tpl.vendor) + '</span>' : '') +
              (tpl.region ? '<span class="badge">' + esc(tpl.region) + '</span>' : '') +
              '<span class="badge badge-mode">' + esc(modeLabel(tpl.mode)) + '</span>' +
              (tpl.query_type ? '<span class="badge">' + esc(tpl.query_type) + '</span>' : '') +
              '</div>' +
              (tpl.base_url ? '<div class="template-url">' + esc(tpl.base_url) + '</div>' : '') +
              '</div>';
            if (tpl.key_hint) keyHint = tpl.key_hint;
          }
          fields += '<div class="field">' +
            '<label class="field-label" for="add-template-provider-id">' + esc(t('gui.ui.add.field.provider_id_optional')) + '</label>' +
            '<input id="add-template-provider-id" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-add-field="templateProviderId" placeholder="' + esc(tpl ? (tpl.suggested_id || '') : '') + '">' +
            '</div>';
        }
      } else {
        var queryType = (cat.custom && cat.custom.query_type) || 'openai-compatible';
        fields += '<div class="field">' +
          '<label class="field-label" for="add-provider-id">' + esc(t('gui.ui.add.field.provider_id')) + '</label>' +
          '<input id="add-provider-id" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-add-field="providerId">' +
          '</div>' +
          '<div class="field">' +
          '<label class="field-label" for="add-base-url">' + esc(t('gui.ui.add.field.base_url')) + '</label>' +
          '<input id="add-base-url" class="input input-mono" type="url" autocomplete="off" spellcheck="false" autocapitalize="off" data-add-field="baseUrl" placeholder="' + esc(t('gui.ui.add.field.base_url_placeholder')) + '">' +
          '<div class="field-hint">' + esc(t('gui.ui.add.custom_hint', queryType)) + '</div>' +
          '</div>';
      }
      var definitionOnly = !!f.definitionOnly && target !== 'existing';
      var definitionToggle = '';
      if (target !== 'existing') {
        definitionToggle = '<label class="checkbox-row"><input type="checkbox" class="round-check" data-change="add-definition-only"' + (definitionOnly ? ' checked' : '') + '><span>' + esc(t('gui.ui.add.definition_only')) + '</span></label>' +
          (definitionOnly ? '<div class="field-hint">' + esc(t('gui.ui.add.definition_only_hint')) + '</div>' : '');
      }
      if (!definitionOnly) {
        fields += '<div class="field">' +
          '<label class="field-label" for="add-account">' + esc(t('gui.ui.add.field.account')) + '</label>' +
          '<input id="add-account" class="input" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-add-field="account" placeholder="' + esc(t('gui.ui.add.field.account_placeholder')) + '">' +
          '</div>';
        fields += '<div class="field">' +
          '<label class="field-label" for="add-api-key">' + esc(t('gui.ui.add.field.api_key')) + '</label>' +
          '<input id="add-api-key" class="input input-mono" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off" data-add-field="apiKey" placeholder="' + esc(t('gui.ui.add.field.api_key_placeholder')) + '">' +
          '<div class="field-hint">' + esc(keyHint || t('gui.ui.add.api_key_note')) + '</div>' +
          '</div>';
      }
      var body = tabs + '<div class="field"><span class="field-label">' + esc(t('gui.ui.add.target_label')) + '</span>' + targetSeg + '</div>' + definitionToggle + fields;
      var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
        '<button type="submit" class="btn btn-primary" data-submit>' + icon(definitionOnly ? 'plus' : 'key', 16) + '<span>' + esc(t(definitionOnly ? 'gui.ui.add.submit_definition' : 'gui.ui.add.submit_key')) + '</span></button>';
      return sheetFrameHtml({ title: t('gui.ui.add.title'), wide: true, form: 'add-manual', body: body, footer: footer });
    }
    var cliList = cat.cli;
    var cliBody = tabs + '<p class="sheet-desc">' + esc(t('gui.ui.add.cli_body')) + '</p>';
    if (cliList.length === 0) {
      cliBody += '<div class="info-box">' + icon('info', 16) + '<span>' + esc(t('gui.ui.add.cli_empty')) + '</span></div>';
    } else {
      cliBody += '<div class="cli-list">' + cliList.map(function (c) {
        var available = !!c.available;
        var plans = Array.isArray(c.plans) ? c.plans : [];
        var curPlan = f.cliPlan[c.id] || (plans.length ? plans[0] : '');
        var planHtml = '';
        if (plans.length > 0) {
          planHtml = '<div class="field"><span class="field-label">' + esc(t('gui.ui.add.field.plan')) + '</span>' +
            '<div class="segmented">' + plans.map(function (p) {
              return '<button type="button" class="seg-btn' + (curPlan === p ? ' is-active' : '') + '" data-action="add-plan" data-provider="' + esc(c.id) + '" data-plan="' + esc(p) + '" aria-pressed="' + (curPlan === p ? 'true' : 'false') + '">' + esc(planLabel(p)) + '</button>';
            }).join('') + '</div></div>';
        }
        return '<div class="cli-card' + (available ? '' : ' is-unavailable') + '">' +
          '<div class="cli-head">' +
          '<div class="emblem ' + emblemClass(c.id) + '" aria-hidden="true">' + esc(initials({ provider_display: c.display, provider: c.id })) + '</div>' +
          '<div class="cli-head-text">' +
          '<div class="provider-name">' + esc(c.display || c.id) + '</div>' +
          '<div class="badges"><span class="badge badge-mode">' + esc(modeLabel(c.mode)) + '</span><span class="badge ' + (available ? 'badge-green' : 'badge-orange') + '">' + esc(t(available ? 'gui.ui.add.cli_available_badge' : 'gui.ui.add.cli_unavailable_badge')) + '</span></div>' +
          '</div>' +
          '</div>' +
          planHtml +
          (!available ? '<p class="field-hint">' + esc(t('gui.ui.add.cli_hint', cliNameFor(c.id))) + '</p>' : '') +
          '<button type="button" class="btn btn-primary btn-block" data-submit data-action="add-cli-submit" data-provider="' + esc(c.id) + '"' + (available ? '' : ' disabled') + '>' + icon('terminal', 16) + '<span>' + esc(t('gui.ui.add.submit_cli')) + '</span></button>' +
          '</div>';
      }).join('') + '</div>';
    }
    var cliFooter = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>';
    return sheetFrameHtml({ title: t('gui.ui.add.title'), wide: true, body: cliBody, footer: cliFooter });
  }

  function hydrateAddSheet() {
    if (!state.addForm) return;
    var f = state.addForm;
    var els = sheetEl.querySelectorAll('[data-add-field]');
    for (var i = 0; i < els.length; i++) {
      var el = els[i];
      var field = el.getAttribute('data-add-field');
      if (field === 'apiKey') el.value = f.apiKey || '';
      else if (field === 'opencodeEntry') el.value = f.opencodeEntry || '';
      else if (field === 'account') el.value = f.account || '';
      else if (field === 'providerId') el.value = f.providerId || '';
      else if (field === 'baseUrl') el.value = f.baseUrl || '';
      else if (field === 'templateProviderId') el.value = f.templateProviderId || '';
      else if (field === 'existingId') el.value = f.existingId || '';
      else if (field === 'templateId') el.value = f.templateId || '';
    }
  }

  function unlockSheetHtml() {
    var lockedState = !!(state.meta && state.meta.locked);
    var body = '<div class="unlock-hero">' +
      '<div class="unlock-icon" aria-hidden="true">' + icon('lock', 26) + '</div>' +
      '<p class="sheet-desc">' + esc(t('gui.ui.unlock.body')) + '</p>' +
      '</div>' +
      '<div class="field">' +
      '<label class="field-label" for="unlock-password">' + esc(t('gui.ui.unlock.label')) + '</label>' +
      '<input id="unlock-password" class="input" type="password" autocomplete="current-password" spellcheck="false" data-autofocus placeholder="' + esc(t('gui.ui.unlock.placeholder')) + '">' +
      '</div>';
    var cancelBtn = lockedState ? '' : '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>';
    var submitBtn = '<button type="submit" class="btn btn-primary' + (lockedState ? ' btn-block' : '') + '" data-submit>' + icon('lock', 16) + '<span>' + esc(t('gui.ui.unlock.submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.unlock.title'), closable: !lockedState, form: 'unlock', body: body, footer: cancelBtn + submitBtn });
  }

  function renameSheetHtml() {
    var s = state.sheet;
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.rename.body', s.providerDisplay, s.accountDisplay)) + '</p>' +
      '<div class="field">' +
      '<label class="field-label" for="rename-input">' + esc(t('gui.ui.rename.label')) + '</label>' +
      '<input id="rename-input" class="input" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-autofocus value="' + esc(s.newName || '') + '" placeholder="' + esc(t('gui.ui.rename.placeholder')) + '">' +
      '</div>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="submit" class="btn btn-primary" data-submit>' + icon('edit', 16) + '<span>' + esc(t('gui.ui.rename.submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.rename.title'), form: 'rename', body: body, footer: footer });
  }

  function removeAccountSheetHtml() {
    var s = state.sheet;
    var impacts = (s.impacts || []).map(function (text) {
      return '<div class="impact-item">' + icon('info', 15) + '<span>' + esc(text) + '</span></div>';
    }).join('');
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.remove_account.body', s.providerDisplay, s.accountDisplay)) + '</p>' +
      (impacts ? '<div class="impact-list">' + impacts + '</div>' : '');
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-danger" data-submit data-action="confirm-remove-account">' + icon('trash', 16) + '<span>' + esc(t('gui.ui.remove_account.submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.remove_account.title'), body: body, footer: footer });
  }

  function removeProviderSheetHtml() {
    var s = state.sheet;
    var custom = !!s.custom;
    var title = t(custom ? 'gui.ui.remove_provider.title_custom' : 'gui.ui.remove_provider.title_preset');
    var bodyKey = custom ? 'gui.ui.remove_provider.body_custom' : 'gui.ui.remove_provider.body_preset';
    var submitKey = custom ? 'gui.ui.remove_provider.submit_custom' : 'gui.ui.remove_provider.submit_preset';
    var body = '<p class="sheet-desc">' + esc(t(bodyKey, s.providerDisplay)) + '</p>';
    if (custom && s.accountCount > 0) {
      body += '<div class="impact-list"><div class="impact-item">' + icon('key', 15) + '<span>' + esc(t('gui.ui.remove_provider.impact_keys')) + '</span></div></div>';
    }
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-danger" data-submit data-action="confirm-remove-provider">' + icon('trash', 16) + '<span>' + esc(t(submitKey)) + '</span></button>';
    return sheetFrameHtml({ title: title, body: body, footer: footer });
  }

  function switchSheetHtml() {
    var s = state.sheet;
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.switch.body', s.providerDisplay, s.accountDisplay)) + '</p>' +
      '<div class="impact-list"><div class="impact-item">' + icon('info', 15) + '<span>' + esc(t('gui.ui.switch.hint')) + '</span></div></div>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>';
    if (Array.isArray(s.blockingProcesses) && s.blockingProcesses.length > 0) {
      var items = s.blockingProcesses.map(function (p) {
        return '<li><span class="mono">PID ' + esc(String(p.pid || '')) + '</span> · <span class="mono">' + esc(p.command || '') + '</span></li>';
      }).join('');
      body += '<div class="notice-box notice-warn notice-stack">' +
        '<div class="notice-stack-head">' + icon('alert', 16) + '<span>' + esc(t('gui.ui.switch.processes_title', s.blockingProcesses.length)) + '</span></div>' +
        '<p class="notice-body">' + esc(t('gui.ui.switch.processes_body')) + '</p>' +
        '<ul class="notes-list">' + items + '</ul>' +
        '</div>';
      footer += '<button type="button" class="btn btn-danger" data-submit data-action="confirm-switch-stop">' + icon('swap', 16) + '<span>' + esc(t('gui.ui.switch.stop_and_switch')) + '</span></button>';
    } else {
      footer += '<button type="button" class="btn btn-primary" data-submit data-action="confirm-switch">' + icon('swap', 16) + '<span>' + esc(t('gui.ui.switch.submit')) + '</span></button>';
    }
    return sheetFrameHtml({ title: t('gui.ui.switch.title'), body: body, footer: footer });
  }

  function quitSheetHtml() {
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.quit.body')) + '</p>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-danger" data-submit data-action="confirm-quit">' + icon('power', 16) + '<span>' + esc(t('gui.ui.quit.submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.quit.title'), body: body, footer: footer });
  }

  function skipImportSheetHtml() {
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.import.skip_confirm_body')) + '</p>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-primary" data-submit data-action="confirm-skip-import">' + '<span>' + esc(t('gui.ui.import.skip_confirm_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.import.skip_confirm_title'), body: body, footer: footer });
  }

  function adoptSheetHtml() {
    var s = state.sheet;
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.adopt.body', s.providerDisplay)) + '</p>' +
      noticeBoxHtml('info', t('gui.ui.adopt.safety')) +
      '<div class="field">' +
      '<label class="field-label" for="adopt-path">' + esc(t('gui.ui.adopt.path_label')) + '</label>' +
      '<input id="adopt-path" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-autofocus value="' + esc(s.path || '') + '" placeholder="' + esc(t('gui.ui.adopt.path_placeholder')) + '">' +
      '</div>' +
      '<div class="field">' +
      '<label class="field-label" for="adopt-name">' + esc(t('gui.ui.adopt.name_label')) + '</label>' +
      '<input id="adopt-name" class="input" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" value="' + esc(s.name || '') + '" placeholder="' + esc(t('gui.ui.adopt.name_placeholder')) + '">' +
      '</div>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="submit" class="btn btn-primary" data-submit>' + icon('download', 16) + '<span>' + esc(t('gui.ui.adopt.submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.adopt.title'), form: 'adopt', body: body, footer: footer });
  }

  function agyLoginSheetHtml() {
    var f = state.agyLoginForm || { name: '' };
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.agy.login_body')) + '</p>' +
      noticeBoxHtml('info', t('gui.ui.agy.login_note')) +
      '<div class="field">' +
      '<label class="field-label" for="agy-login-name">' + esc(t('gui.ui.agy.login_name_label')) + '</label>' +
      '<input id="agy-login-name" class="input" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-agy-field="name" data-autofocus value="' + esc(f.name || '') + '" placeholder="' + esc(t('gui.ui.agy.login_name_placeholder')) + '">' +
      '</div>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="submit" class="btn btn-primary" data-submit>' + icon('terminal', 16) + '<span>' + esc(t('gui.ui.agy.login_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.agy.login_title'), form: 'agy-login', body: body, footer: footer });
  }

  function codexLoginSheetHtml() {
    var f = state.codexLoginForm || { name: '', device: false };
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.codex.login_body')) + '</p>' +
      noticeBoxHtml('info', t('gui.ui.codex.login_note')) +
      '<div class="field">' +
      '<label class="field-label" for="codex-login-name">' + esc(t('gui.ui.codex.login_name_label')) + '</label>' +
      '<input id="codex-login-name" class="input" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-codex-field="name" data-autofocus value="' + esc(f.name || '') + '" placeholder="' + esc(t('gui.ui.codex.login_name_placeholder')) + '">' +
      '</div>' +
      '<label class="toggle-row">' +
      '<span class="switch"><input type="checkbox" class="switch-input" data-change="codex-device"' + (f.device ? ' checked' : '') + '><span class="switch-track" aria-hidden="true"></span></span>' +
      '<span class="toggle-text"><span class="toggle-title">' + esc(t('gui.ui.codex.login_device')) + '</span><span class="toggle-desc">' + esc(t('gui.ui.codex.login_device_hint')) + '</span></span>' +
      '</label>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="submit" class="btn btn-primary" data-submit>' + icon('terminal', 16) + '<span>' + esc(t('gui.ui.codex.login_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.codex.login_title'), form: 'codex-login', body: body, footer: footer });
  }

  function jobStateBadgeHtml(stateCode) {
    var s = String(stateCode || 'running').toLowerCase();
    var tone = s === 'succeeded' ? 'green' : s === 'failed' ? 'red' : s === 'canceled' ? 'gray' : 'blue';
    var iconName = s === 'succeeded' ? 'check' : s === 'failed' ? 'alert' : s === 'canceled' ? 'x' : 'clock';
    var iconHtml = s === 'running' ? '<span class="spinner spinner-xs" aria-hidden="true"></span>' : icon(iconName, 13);
    return '<span class="badge badge-' + tone + '">' + iconHtml + '<span>' + esc(mappedLabel('gui.ui.job.status.', s, 'gui.ui.job.status.running')) + '</span></span>';
  }

  function jobLoginResultHtml(result) {
    var acc = result && result.account ? result.account : null;
    var html = noticeBoxHtml('info', t('gui.ui.job.login_success'));
    if (acc) {
      var rows = [];
      if (acc.name) rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.managed.name')) + '</span><span class="list-value">' + esc(acc.name) + '</span></div>');
      if (acc.identity) rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.managed.identity')) + '</span><span class="list-value">' + esc(acc.identity) + '</span></div>');
      if (acc.plan) rows.push('<div class="list-row"><span class="list-label">' + esc(t('gui.ui.status_card.active_plan')) + '</span><span class="list-value">' + esc(formatPlanType(acc.plan)) + '</span></div>');
      if (rows.length) html += '<div class="sub-card"><div class="list-rows">' + rows.join('') + '</div></div>';
    }
    return html;
  }

  function formatDurationMs(ms) {
    var n = Number(ms);
    if (!isFinite(n) || n < 0) return '—';
    if (n < 1000) return t('gui.ui.eval.duration_ms', Math.round(n));
    var sec = n / 1000;
    var txt = sec >= 100 ? sec.toFixed(0) : (sec >= 10 ? sec.toFixed(1) : sec.toFixed(2));
    txt = txt.replace(/0+$/, '').replace(/\.$/, '');
    return t('gui.ui.eval.duration_s', txt);
  }

  function verdictTone(v) {
    var s = String(v || '').toLowerCase();
    if (s === 'healthy') return 'green';
    if (s === 'degraded') return 'orange';
    if (s === 'suspicious') return 'red';
    return 'gray';
  }

  function outcomeTone(o) {
    var s = String(o || '').toLowerCase();
    if (s === 'pass' || s === 'ok') return 'green';
    if (s === 'fail' || s === 'error') return 'red';
    if (s === 'capacity' || s === 'unsupported') return 'orange';
    if (s === 'inconclusive') return 'gray';
    return 'gray';
  }

  function capabilitySummaryHtml(label, sum) {
    if (!sum || typeof sum !== 'object') return '';
    var html = '<div class="capability-card">' +
      '<div class="capability-title">' + esc(label) + (sum.model ? ' · ' + esc(sum.model) : '') + (sum.effort ? ' / ' + esc(sum.effort) : '') + '</div>' +
      '<div class="capability-metrics">' +
      '<span class="meta-pill">' + esc(t('gui.ui.eval.capability_valid')) + ': ' + esc(Number(sum.valid || 0)) + '</span>' +
      '<span class="meta-pill">' + esc(t('gui.ui.eval.capability_correct')) + ': ' + esc(Number(sum.correct || 0)) + '</span>' +
      (sum.outcome ? '<span class="badge badge-' + outcomeTone(sum.outcome) + '">' + esc(t('gui.ui.eval.capability_outcome')) + ': ' + esc(mappedLabel('gui.ui.eval.outcome.', sum.outcome, 'gui.ui.eval.outcome.unknown')) + '</span>' : '') +
      '</div>';
    var wrong = Array.isArray(sum.wrong) ? sum.wrong : [];
    var invalid = Array.isArray(sum.invalid) ? sum.invalid : [];
    if (wrong.length) html += '<div class="capability-list"><span class="field-label">' + esc(t('gui.ui.eval.capability_wrong')) + '</span>' + wrong.map(function (id) { return '<span class="meta-pill meta-mono">' + esc(id) + '</span>'; }).join('') + '</div>';
    if (invalid.length) html += '<div class="capability-list"><span class="field-label">' + esc(t('gui.ui.eval.capability_invalid')) + '</span>' + invalid.map(function (id) { return '<span class="meta-pill meta-mono">' + esc(id) + '</span>'; }).join('') + '</div>';
    html += '</div>';
    return html;
  }

  function probeErrorText(p) {
    var parts = [];
    if (p.error_code) parts.push(p.error_code);
    if (p.error_type) parts.push(p.error_type);
    if (p.error_message) parts.push(p.error_message);
    return parts.join(' · ');
  }

  function codexEvalReportHtml(report) {
    if (!report || typeof report !== 'object') {
      return noticeBoxHtml('info', t('gui.ui.eval.empty'));
    }
    var usage = (report.usage && typeof report.usage === 'object') ? report.usage : {};
    var verdict = report.verdict || '';
    var confidence = report.confidence || '';
    var reasons = Array.isArray(report.reasons) ? report.reasons : [];
    var probes = Array.isArray(report.probes) ? report.probes : [];
    var html = '<div class="report">' +
      '<div class="report-head">' +
      '<div class="report-verdict-wrap"><div class="report-verdict badge badge-' + verdictTone(verdict) + '">' + esc(mappedLabel('gui.ui.eval.verdict.', verdict, 'gui.ui.eval.verdict.unknown')) + '</div>' +
      '<div class="report-confidence">' + esc(t('gui.ui.eval.confidence')) + ': ' + esc(mappedLabel('gui.ui.eval.confidence.', confidence, 'gui.ui.eval.confidence.unknown')) + '</div></div>' +
      (report.capacity_flagged ? '<span class="badge badge-orange">' + esc(t('gui.ui.eval.capacity_flagged')) + '</span>' : '') +
      '</div>' +
      '<div class="metric-grid">' +
      metricCardHtml(t('gui.ui.eval.account'), '<span class="metric-text">' + esc(report.account || '—') + '</span>') +
      metricCardHtml(t('gui.ui.eval.model'), '<span class="metric-text">' + esc(report.model || '—') + '</span>') +
      metricCardHtml(t('gui.ui.eval.effort'), '<span class="metric-text">' + esc(report.effort || '—') + '</span>') +
      metricCardHtml(t('gui.ui.eval.deep_flag'), '<span class="metric-text">' + esc(t(report.deep ? 'gui.ui.eval.true' : 'gui.ui.eval.false')) + '</span>') +
      metricCardHtml(t('gui.ui.eval.requests'), esc(Number(report.requests || 0))) +
      metricCardHtml(t('gui.ui.eval.tokens'), esc(Number(usage.total_tokens || 0))) +
      metricCardHtml(t('gui.ui.eval.duration'), esc(formatDurationMs(report.duration_ms))) +
      '</div>' +
      '<div class="sub-card"><div class="sub-card-title">' + esc(t('gui.ui.eval.tokens')) + '</div><div class="list-rows">' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.eval.tokens_total')) + '</span><span class="list-value">' + esc(Number(usage.total_tokens || 0)) + '</span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.eval.tokens_input')) + '</span><span class="list-value">' + esc(Number(usage.input_tokens || 0)) + '</span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.eval.tokens_output')) + '</span><span class="list-value">' + esc(Number(usage.output_tokens || 0)) + '</span></div>' +
      '<div class="list-row"><span class="list-label">' + esc(t('gui.ui.eval.tokens_reasoning')) + '</span><span class="list-value">' + esc(Number(usage.reasoning_tokens || 0)) + '</span></div>' +
      '</div></div>';
    if (reasons.length) {
      html += '<div class="report-section"><div class="report-section-title">' + esc(t('gui.ui.eval.reasons')) + '</div><div class="reason-list">' +
        reasons.map(function (r) {
          return '<span class="reason-chip">' + esc(mappedLabel('gui.ui.eval.reason.', r, '')) + '</span>';
        }).join('') + '</div></div>';
    }
    var cap = report.capability;
    if (cap && typeof cap === 'object') {
      var targetHtml = capabilitySummaryHtml(t('gui.ui.eval.capability_target'), cap.target);
      var controlHtml = cap.control ? capabilitySummaryHtml(t('gui.ui.eval.capability_control'), cap.control) : '';
      var sameWrong = Array.isArray(cap.same_wrong) ? cap.same_wrong : [];
      html += '<div class="report-section"><div class="report-section-title">' + esc(t('gui.ui.eval.capability')) + (cap.questions ? ' · ' + esc(t('gui.ui.eval.capability_questions', Number(cap.questions))) : '') + '</div>' +
        '<div class="capability-grid">' + targetHtml + controlHtml + '</div>' +
        (sameWrong.length ? '<div class="capability-list"><span class="field-label">' + esc(t('gui.ui.eval.capability_same_wrong')) + '</span>' + sameWrong.map(function (id) { return '<span class="meta-pill meta-mono">' + esc(id) + '</span>'; }).join('') + '</div>' : '') +
        '</div>';
    }
    if (probes.length) {
      html += '<div class="report-section"><div class="report-section-title">' + esc(t('gui.ui.eval.probes')) + '</div>' +
        '<div class="probe-table-wrap"><table class="probe-table"><thead><tr>' +
        '<th>' + esc(t('gui.ui.eval.probe_name')) + '</th>' +
        '<th>' + esc(t('gui.ui.eval.probe_outcome')) + '</th>' +
        '<th>' + esc(t('gui.ui.eval.probe_model')) + '</th>' +
        '<th>' + esc(t('gui.ui.eval.probe_http')) + '</th>' +
        '<th>' + esc(t('gui.ui.eval.probe_status')) + '</th>' +
        '<th>' + esc(t('gui.ui.eval.probe_duration')) + '</th>' +
        '<th>' + esc(t('gui.ui.eval.probe_error')) + '</th>' +
        '</tr></thead><tbody>' + probes.map(function (p) {
          p = p || {};
          var pOutcome = p.outcome || '';
          var modelCell = '<div>' + esc(p.model || '—') + '</div>' +
            (p.effort ? '<div class="probe-sub">' + esc(p.effort) + '</div>' : '') +
            (p.served_model ? '<div class="probe-sub mono">' + esc(p.served_model) + '</div>' : '');
          var statusParts = [];
          if (p.stream_outcome) statusParts.push(mappedLabel('gui.ui.eval.outcome.', p.stream_outcome, 'gui.ui.eval.outcome.unknown'));
          if (typeof p.correct === 'boolean') statusParts.push(t(p.correct ? 'gui.ui.eval.correct_yes' : 'gui.ui.eval.correct_no'));
          if (p.safety_buffering_enabled) statusParts.push(t('gui.ui.eval.safety_buffering', String(p.safety_buffering_enabled)));
          var errText = probeErrorText(p);
          return '<tr>' +
            '<td><span class="probe-name">' + esc(mappedLabel('gui.ui.eval.probe.', p.name, 'gui.ui.eval.probe.unknown')) + '</span>' +
            (p.engine_ids && Array.isArray(p.engine_ids) && p.engine_ids.length ? '<div class="probe-sub mono">' + esc(p.engine_ids.join(', ')) + '</div>' : '') + '</td>' +
            '<td><span class="badge badge-' + outcomeTone(pOutcome) + '">' + esc(mappedLabel('gui.ui.eval.outcome.', pOutcome, 'gui.ui.eval.outcome.unknown')) + '</span></td>' +
            '<td>' + modelCell + '</td>' +
            '<td class="mono">' + esc(p.http_status ? String(p.http_status) : '—') + '</td>' +
            '<td>' + esc(statusParts.length ? statusParts.join(' · ') : '—') + '</td>' +
            '<td class="mono">' + esc(formatDurationMs(p.duration_ms)) + '</td>' +
            '<td class="probe-error">' + esc(errText || '—') + '</td>' +
            '</tr>';
        }).join('') + '</tbody></table></div></div>';
    }
    html += noticeBoxHtml('info', t('gui.ui.eval.boundary'));
    html += '<details class="raw-json"><summary>' + esc(t('gui.ui.eval.raw_json')) + '</summary><pre class="json-pre">' + esc(JSON.stringify(report, null, 2)) + '</pre></details>';
    html += '</div>';
    return html;
  }

  function jobSheetTitleKey(kind) {
    if (kind === 'codex_eval') return 'gui.ui.job.title_eval';
    if (kind === 'agy_login') return 'gui.ui.agy.login_title';
    return 'gui.ui.job.title_login';
  }

  function jobSheetBodyHtml() {
    var s = state.sheet || {};
    var job = s.job;
    var kindTitle = t(jobSheetTitleKey(s.kind));
    if (!job) {
      return '<div class="job-head"><div class="job-title">' + esc(kindTitle) + '</div>' + jobStateBadgeHtml('running') + '</div>' +
        '<div class="sheet-loading"><span class="spinner" aria-hidden="true"></span><span>' + esc(t('gui.ui.job.starting')) + '</span></div>';
    }
    var st = String(job.state || 'running').toLowerCase();
    var html = '<div class="job-head"><div class="job-title">' + esc(kindTitle) + '</div>' + jobStateBadgeHtml(st) + '</div>';
    if (s.kind === 'codex_login' || s.kind === 'agy_login') html += '<p class="field-hint">' + esc(t('gui.ui.job.output_hint')) + '</p>';
    if (s.error) html += noticeBoxHtml('danger', s.error);
    var output = Array.isArray(job.output) ? job.output.join('\n') : '';
    if (st === 'running' || st === 'failed' || st === 'canceled' || output) {
      html += '<div class="job-output-wrap">' +
        '<div class="job-output-head"><span class="field-label">' + esc(t('gui.ui.job.output')) + '</span>' +
        (output ? '<button type="button" class="btn btn-quiet btn-small" data-action="job-copy">' + icon('copy', 14) + '<span>' + esc(t('gui.ui.common.copy')) + '</span></button>' : '') +
        '</div>' +
        '<pre class="job-output" data-job-output>' + esc(output || (st === 'running' ? t('gui.ui.job.output_empty') : '')) + '</pre>' +
        '</div>';
    }
    if (s.kind === 'agy_login' && st === 'running') {
      html += '<div class="field">' +
        '<label class="field-label" for="job-input">' + esc(t('gui.ui.agy.login_code_label')) + '</label>' +
        '<input id="job-input" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-job-input value="' + esc(s.input || '') + '" placeholder="' + esc(t('gui.ui.agy.login_code_placeholder')) + '"' + (s.inputBusy ? ' disabled' : '') + '>' +
        '<p class="field-hint">' + esc(t('gui.ui.agy.login_code_hint')) + '</p>' +
        '</div>' +
        '<div class="inline-actions"><button type="button" class="btn btn-primary" data-action="job-send-input"' + (s.inputBusy ? ' disabled' : '') + '>' +
        (s.inputBusy ? '<span class="spinner" aria-hidden="true"></span>' : icon('check', 16)) +
        '<span>' + esc(t('gui.ui.agy.login_code_submit')) + '</span></button></div>';
    }
    if (st === 'failed') html += noticeBoxHtml('danger', job.message || t('gui.ui.job.failed_title'));
    if (st === 'canceled') html += noticeBoxHtml('info', job.message || t('gui.ui.job.canceled_title'));
    if (st === 'succeeded') {
      if (s.kind === 'codex_login' || s.kind === 'agy_login') html += jobLoginResultHtml(job.result);
      else html += codexEvalReportHtml(job.result || {});
      html += '<p class="field-hint">' + esc(t('gui.ui.job.finished_hint')) + '</p>';
    } else if (st === 'failed' || st === 'canceled') {
      html += '<p class="field-hint">' + esc(t('gui.ui.job.finished_hint')) + '</p>';
    }
    return html;
  }

  function jobSheetFooterHtml() {
    var s = state.sheet || {};
    var st = s.job ? String(s.job.state || 'running').toLowerCase() : 'running';
    var html = '';
    if (st === 'running') {
      html += '<button type="button" class="btn btn-danger-soft" data-action="job-cancel"' + (s.canceling ? ' disabled' : '') + '>' +
        (s.canceling ? '<span class="spinner" aria-hidden="true"></span>' : icon('x', 16)) +
        '<span>' + esc(t(s.canceling ? 'gui.ui.job.canceling' : 'gui.ui.job.cancel')) + '</span></button>';
    }
    html += '<button type="button" class="btn ' + (st === 'running' ? 'btn-secondary' : 'btn-primary') + '" data-action="sheet-close">' + esc(t('gui.ui.job.close')) + '</button>';
    return html;
  }

  function jobSheetHtml() {
    var s = state.sheet || {};
    return sheetFrameHtml({
      title: t(jobSheetTitleKey(s.kind)),
      wide: s.kind === 'codex_eval',
      body: '<div class="job-sheet-body" data-job-body>' + jobSheetBodyHtml() + '</div>',
      footer: '<div class="job-sheet-footer" data-job-footer>' + jobSheetFooterHtml() + '</div>'
    });
  }

  function updateJobSheetDom() {
    if (!sheetEl || !state.sheet || state.sheet.type !== 'job') return;
    var s = state.sheet;
    var job = s.job;
    var sig = [
      job ? (job.state || '') : 'none',
      job && job.message ? job.message : '',
      job && Array.isArray(job.output) ? job.output.join('\n') : '',
      job && job.result ? JSON.stringify(job.result) : '',
      s.error || '',
      s.canceling ? '1' : '0',
      s.inputBusy ? '1' : '0'
    ].join('|');
    if (s.lastRenderSig === sig) return;
    var bodyEl = sheetEl.querySelector('[data-job-body]');
    var footEl = sheetEl.querySelector('[data-job-footer]');
    if (!bodyEl || !footEl) return;
    var oldPre = sheetEl.querySelector('[data-job-output]');
    var keepBottom = oldPre ? (oldPre.scrollTop + oldPre.clientHeight >= oldPre.scrollHeight - 24) : true;
    var activeEl = document.activeElement;
    var keepInputFocus = !!(activeEl && activeEl.id === 'job-input');
    var selStart = keepInputFocus && typeof activeEl.selectionStart === 'number' ? activeEl.selectionStart : null;
    var selEnd = keepInputFocus && typeof activeEl.selectionEnd === 'number' ? activeEl.selectionEnd : null;
    s.lastRenderSig = sig;
    bodyEl.innerHTML = jobSheetBodyHtml();
    footEl.innerHTML = jobSheetFooterHtml();
    var newPre = sheetEl.querySelector('[data-job-output]');
    if (newPre && keepBottom) newPre.scrollTop = newPre.scrollHeight;
    if (keepInputFocus) {
      var newInput = sheetEl.querySelector('#job-input');
      if (newInput) {
        try {
          newInput.focus();
          if (selStart !== null) newInput.setSelectionRange(selStart, selEnd);
        } catch (e) {}
      }
    }
  }

  function handleJobTerminal(job) {
    var s = state.sheet;
    if (!s || s.type !== 'job' || s.terminalHandled) return;
    s.terminalHandled = true;
    var st = job && job.state;
    if (st === 'succeeded') {
      if (s.kind === 'codex_login') {
        showToast(t('gui.ui.job.login_success'), 'success');
        refreshAfterMutation();
      } else if (s.kind === 'agy_login') {
        showToast(t('gui.ui.agy.login_success'), 'success');
        refreshAfterMutation();
      } else {
        showToast(t('gui.ui.job.eval_success'), 'success');
      }
    } else if (st === 'failed') {
      showToast((job && job.message) || t('gui.ui.job.failed_title'), 'error');
    }
  }

  function pollJob(jobId) {
    var cur = state.sheet;
    if (!cur || cur.type !== 'job' || cur.jobId !== jobId) {
      stopJobPolling();
      return;
    }
    if (cur.polling) return;
    cur.polling = true;
    api('/jobs/' + encodeURIComponent(jobId)).then(function (job) {
      var s = state.sheet;
      if (!s || s.type !== 'job' || s.jobId !== jobId) return;
      s.polling = false;
      s.job = job || {};
      s.error = null;
      updateJobSheetDom();
      var st = String(s.job.state || 'running').toLowerCase();
      if (st === 'succeeded' || st === 'failed' || st === 'canceled') {
        stopJobPolling();
        handleJobTerminal(s.job);
        updateJobSheetDom();
      }
    }).catch(function (e) {
      var s = state.sheet;
      if (s && s.type === 'job' && s.jobId === jobId) s.polling = false;
      if (isAuthError(e)) {
        stopJobPolling();
        return;
      }
      if (!s || s.type !== 'job' || s.jobId !== jobId) return;
      s.error = (e && e.status === 404) ? t('gui.api.job_not_found') : errMessage(e);
      updateJobSheetDom();
      if (e && (e.status === 404 || e.status === 400)) stopJobPolling();
    });
  }

  function sessionResultHtml(res, isPreview) {
    res = res || {};
    var html = '<div class="session-result">';
    var stats = [];
    if (isPreview) stats.push({ label: t('gui.ui.sessions.would_change'), value: Number(res.would_change || 0) });
    else stats.push({ label: t('gui.ui.sessions.changed'), value: Number(res.changed || 0) });
    stats.push({ label: t('gui.ui.sessions.skipped'), value: Number(res.skipped || 0) });
    stats.push({ label: t('gui.ui.sessions.failed'), value: Number(res.failed || 0) });
    if (res.unsupported !== undefined || Number(res.unsupported || 0) > 0) {
      stats.push({ label: t('gui.ui.sessions.unsupported'), value: Number(res.unsupported || 0) });
    }
    html += '<div class="metric-grid metric-grid-compact">' + stats.map(function (m) {
      return metricCardHtml(m.label, esc(m.value));
    }).join('') + '</div>';
    if (res.blocked) {
      html += noticeBoxHtml('danger', t('gui.ui.sessions.blocked') + ': ' + (res.block_reason || '—'));
    }
    if (res.canceled) html += noticeBoxHtml('info', t('gui.ui.sessions.canceled'));
    var extraPills = [];
    if (res.backup_id) extraPills.push('<span class="meta-pill meta-mono">' + esc(t('gui.ui.sessions.backup_id')) + ': ' + esc(res.backup_id) + '</span>');
    if (Array.isArray(res.backup_ids) && res.backup_ids.length) extraPills.push('<span class="meta-pill meta-mono">' + esc(t('gui.ui.sessions.backup_ids')) + ': ' + esc(res.backup_ids.join(', ')) + '</span>');
    if (Number(res.sqlite_cleared || 0) > 0) extraPills.push('<span class="meta-pill">' + esc(t('gui.ui.sessions.sqlite_cleared', Number(res.sqlite_cleared))) + '</span>');
    if (Number(res.sqlite_restored || 0) > 0) extraPills.push('<span class="meta-pill">' + esc(t('gui.ui.sessions.sqlite_restored', Number(res.sqlite_restored))) + '</span>');
    if (Number(res.pending_recovery || 0) > 0) extraPills.push('<span class="meta-pill">' + esc(t('gui.ui.sessions.pending_recovery_value', Number(res.pending_recovery))) + '</span>');
    if (res.legacy_backup_detected) extraPills.push('<span class="meta-pill">' + esc(t('gui.ui.sessions.legacy_backup_detected')) + '</span>');
    if (extraPills.length) html += '<div class="meta-row">' + extraPills.join('') + '</div>';
    html += noticesHtml(res.notes, 'info');
    html += noticesHtml(res.warnings, 'warn');
    var files = Array.isArray(res.files) ? res.files : [];
    if (files.length) {
      html += '<div class="session-files">' + files.map(function (f) {
        f = f || {};
        var label = f.path || f.thread_id || f.rollout_id || '—';
        var status = String(f.status || '');
        var tone = (status === 'changed' || status === 'restored') ? 'green' : status === 'failed' ? 'red' : status === 'skipped' ? 'gray' : 'blue';
        return '<div class="session-file-row">' +
          '<div class="session-file-main"><span class="mono-path">' + esc(label) + '</span>' +
          (f.reason ? '<span class="session-file-reason">' + esc(f.reason) + '</span>' : '') + '</div>' +
          '<span class="badge badge-' + tone + '">' + esc(mappedLabel('gui.ui.sessions.fstatus.', status, 'gui.ui.sessions.fstatus.unknown')) + '</span>' +
          '</div>';
      }).join('') + '</div>';
    } else {
      html += '<p class="field-hint">' + esc(t('gui.ui.sessions.no_files')) + '</p>';
    }
    html += '</div>';
    return html;
  }

  function sessionOpSheetHtml() {
    var s = state.sheet;
    var op = s.op;
    var descKey = 'gui.ui.sessions.sheet_desc_' + op;
    var body = '<p class="sheet-desc">' + esc(hasMessage(descKey) ? t(descKey) : t('gui.ui.sessions.hint')) + '</p>' +
      noticeBoxHtml('warn', t('gui.ui.sessions.warning_privacy'));
    body += '<div class="field"><span class="field-label">' + esc(t('gui.ui.sessions.scope_label')) + '</span>' +
      '<div class="segmented" role="group" aria-label="' + esc(t('gui.ui.sessions.scope_label')) + '">' +
      '<button type="button" class="seg-btn' + (s.mode === 'all' ? ' is-active' : '') + '" data-action="session-mode" data-mode="all" aria-pressed="' + (s.mode === 'all' ? 'true' : 'false') + '">' + esc(t('gui.ui.sessions.scope_all')) + '</button>' +
      '<button type="button" class="seg-btn' + (s.mode === 'ids' ? ' is-active' : '') + '" data-action="session-mode" data-mode="ids" aria-pressed="' + (s.mode === 'ids' ? 'true' : 'false') + '">' + esc(t('gui.ui.sessions.scope_ids')) + '</button>' +
      '</div></div>';
    if (s.mode === 'ids') {
      body += '<div class="field">' +
        '<label class="field-label" for="session-ids">' + esc(t('gui.ui.sessions.ids_label')) + '</label>' +
        '<textarea id="session-ids" class="textarea input-mono" rows="4" spellcheck="false" data-session-field="sessionsText" placeholder="' + esc(t('gui.ui.sessions.ids_placeholder')) + '">' + esc(s.sessionsText || '') + '</textarea>' +
        '</div>';
    }
    if (op === 'restore') {
      var latest = s.latestBackupId || (state.codexSessions.data && state.codexSessions.data.backups ? state.codexSessions.data.backups.latest_backup_id : '') || '';
      body += '<div class="field">' +
        '<label class="field-label" for="session-backup-id">' + esc(t('gui.ui.sessions.backup_id_label')) + '</label>' +
        '<input id="session-backup-id" class="input input-mono" type="text" autocomplete="off" spellcheck="false" autocapitalize="off" data-session-field="backupId" value="' + esc(s.backupId || '') + '" placeholder="' + esc(t('gui.ui.sessions.backup_id_placeholder')) + '">' +
        '<div class="field-hint">' + esc((latest ? t('gui.ui.sessions.backup_latest', latest) + ' · ' : '') + t('gui.ui.sessions.backup_id_hint')) + '</div>' +
        '</div>';
    }
    body += '<div id="session-preview-box">' + (s.preview ? sessionResultHtml(s.preview, true) : (s.dirty ? noticeBoxHtml('info', t('gui.ui.sessions.preview_dirty')) : '')) + '</div>';
    body += '<div id="session-confirm-wrap"' + (s.preview ? '' : ' hidden') + '>' +
      '<button type="button" class="btn btn-danger btn-block" id="session-confirm-btn" data-submit data-action="session-confirm"' + (s.preview && s.preview.blocked ? ' disabled' : '') + '>' +
      icon('check', 16) + '<span>' + esc(t('gui.ui.sessions.confirm_run')) + '</span></button>' +
      (s.preview && s.preview.blocked ? '<div class="field-hint">' + esc(t('gui.ui.sessions.blocked_hint')) + '</div>' : '') +
      '</div>';
    body += '<div id="session-result-box">' + (s.result ? '<div class="sub-card"><div class="sub-card-title">' + esc(t('gui.ui.sessions.result_title')) + '</div>' + sessionResultHtml(s.result, false) + '</div>' : '') + '</div>';
    var previewLabel = s.preview ? t('gui.ui.sessions.preview_again') : t('gui.ui.sessions.dry_run');
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-primary" data-submit data-action="session-preview">' + icon('search', 16) + '<span>' + esc(previewLabel) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.sessions.op.' + op), subtitle: t('gui.ui.sessions.hint'), wide: true, body: body, footer: footer });
  }

  function evalConfirmSheetHtml() {
    var f = state.codexEvalForm || { model: '', deep: false };
    var model = String(f.model || '').trim();
    var modelLine = model ? t('gui.ui.eval.confirm_model', model) : t('gui.ui.eval.confirm_model_default');
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.eval.confirm_body')) + '</p>' +
      noticeBoxHtml('warn', t('gui.ui.eval.warning')) +
      '<div class="impact-list">' +
      '<div class="impact-item">' + icon('activity', 15) + '<span>' + esc(modelLine) + '</span></div>' +
      '<div class="impact-item">' + icon('sparkle', 15) + '<span>' + esc(t('gui.ui.eval.confirm_deep', t(f.deep ? 'gui.ui.eval.true' : 'gui.ui.eval.false'))) + '</span></div>' +
      '</div>' +
      '<label class="checkbox-row"><input type="checkbox" class="round-check" data-change="eval-confirm-check"' + (state.evalConfirmChecked ? ' checked' : '') + '><span>' + esc(t('gui.ui.eval.confirm_checkbox')) + '</span></label>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-danger" data-submit data-action="confirm-eval-start"' + (state.evalConfirmChecked ? '' : ' disabled') + '>' + icon('activity', 16) + '<span>' + esc(t('gui.ui.eval.confirm_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.eval.confirm_title'), body: body, footer: footer });
  }

  function updateInstallSheetHtml() {
    var d = state.update.data || {};
    var latest = String(d.latest || '').replace(/^v/, '') || '—';
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.update.install_confirm_body', latest)) + '</p>' +
      noticeBoxHtml('warn', t('gui.ui.update.restart'));
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-primary" data-submit data-action="confirm-update-install">' + icon('download', 16) + '<span>' + esc(t('gui.ui.update.install_confirm_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.update.install_confirm_title'), body: body, footer: footer });
  }

  function aliasInstallSheetHtml() {
    var d = state.alias.data || {};
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.cli_integration.install_confirm_body', d.rc_file || '—')) + '</p>' +
      noticeBoxHtml('info', t('gui.ui.cli_integration.alias_safety'));
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-primary" data-submit data-action="confirm-alias-install">' + icon('terminal', 16) + '<span>' + esc(t('gui.ui.cli_integration.install_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.cli_integration.install_confirm_title'), body: body, footer: footer });
  }

  function aliasUninstallSheetHtml() {
    var d = state.alias.data || {};
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.cli_integration.uninstall_confirm_body', d.rc_file || '—')) + '</p>' +
      noticeBoxHtml('info', t('gui.ui.cli_integration.alias_safety'));
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-danger" data-submit data-action="confirm-alias-uninstall">' + icon('trash', 16) + '<span>' + esc(t('gui.ui.cli_integration.uninstall_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.cli_integration.uninstall_confirm_title'), body: body, footer: footer });
  }

  function completionSheetHtml() {
    var s = state.sheet;
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.cli_integration.completion_note')) + '</p>' +
      '<div class="field">' +
      '<label class="field-label" for="completion-script">' + esc(t('gui.ui.cli_integration.completion_shell')) + '</label>' +
      '<textarea id="completion-script" class="textarea input-mono completion-script" rows="14" readonly spellcheck="false">' + esc(s.script || '') + '</textarea>' +
      '</div>';
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-secondary" data-action="completion-download">' + icon('download', 16) + '<span>' + esc(t('gui.ui.cli_integration.completion_download')) + '</span></button>' +
      '<button type="button" class="btn btn-primary" data-action="completion-copy">' + icon('copy', 16) + '<span>' + esc(t('gui.ui.cli_integration.completion_copy')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.cli_integration.completion_sheet_title', s.shell || ''), wide: true, body: body, footer: footer });
  }

  function backupImportSheetHtml() {
    var b = state.backup || {};
    var body = '<p class="sheet-desc">' + esc(t('gui.ui.backup.import_confirm_body', b.importFileName || '—')) + '</p>' +
      noticeBoxHtml('warn', t('gui.ui.backup.import_key_warning'));
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' +
      '<button type="button" class="btn btn-primary" data-submit data-action="confirm-backup-import">' + icon('upload', 16) + '<span>' + esc(t('gui.ui.backup.import_confirm_submit')) + '</span></button>';
    return sheetFrameHtml({ title: t('gui.ui.backup.import_confirm_title'), body: body, footer: footer });
  }

  function catalogSheetPlaceholder(inner, footerExtra) {
    var footer = '<button type="button" class="btn btn-secondary" data-action="sheet-close">' + esc(t('gui.ui.action.cancel')) + '</button>' + (footerExtra || '');
    return sheetFrameHtml({ title: t('gui.ui.add.title'), wide: true, body: inner, footer: footer });
  }

  function renderSheet(focus) {
    if (!state.sheet) {
      if (sheetEl) sheetEl.innerHTML = '';
      document.body.classList.remove('sheet-open');
      return;
    }
    document.body.classList.add('sheet-open');
    var html = '';
    if (state.sheet.type === 'unlock') {
      html = unlockSheetHtml();
    } else if (state.sheet.type === 'add') {
      if (state.catalog.loading || !state.addForm) {
        if (state.catalog.error) {
          html = catalogSheetPlaceholder(
            '<div class="info-box">' + icon('alert', 16) + '<span>' + esc(t('gui.ui.add.catalog_error')) + ' ' + esc(state.catalog.error) + '</span></div>',
            '<button type="button" class="btn btn-primary" data-submit data-action="add-catalog-retry">' + icon('refresh', 16) + '<span>' + esc(t('gui.ui.error.retry')) + '</span></button>'
          );
        } else {
          html = catalogSheetPlaceholder(
            '<div class="sheet-loading"><span class="spinner" aria-hidden="true"></span><span>' + esc(t('gui.ui.add.loading_catalog')) + '</span></div>',
            ''
          );
        }
      } else {
        html = addSheetHtml();
      }
    } else if (state.sheet.type === 'rename') {
      html = renameSheetHtml();
    } else if (state.sheet.type === 'remove-account') {
      html = removeAccountSheetHtml();
    } else if (state.sheet.type === 'remove-provider') {
      html = removeProviderSheetHtml();
    } else if (state.sheet.type === 'switch') {
      html = switchSheetHtml();
    } else if (state.sheet.type === 'binding-apply') {
      html = bindingApplySheetHtml();
    } else if (state.sheet.type === 'quit') {
      html = quitSheetHtml();
    } else if (state.sheet.type === 'skip-import') {
      html = skipImportSheetHtml();
    } else if (state.sheet.type === 'adopt') {
      html = adoptSheetHtml();
    } else if (state.sheet.type === 'codex-login') {
      html = codexLoginSheetHtml();
    } else if (state.sheet.type === 'agy-login') {
      html = agyLoginSheetHtml();
    } else if (state.sheet.type === 'job') {
      html = jobSheetHtml();
    } else if (state.sheet.type === 'session-op') {
      html = sessionOpSheetHtml();
    } else if (state.sheet.type === 'eval-confirm') {
      html = evalConfirmSheetHtml();
    } else if (state.sheet.type === 'update-install') {
      html = updateInstallSheetHtml();
    } else if (state.sheet.type === 'alias-install') {
      html = aliasInstallSheetHtml();
    } else if (state.sheet.type === 'alias-uninstall') {
      html = aliasUninstallSheetHtml();
    } else if (state.sheet.type === 'reset-credits') {
      html = resetCreditsSheetHtml();
    } else if (state.sheet.type === 'completion') {
      html = completionSheetHtml();
    } else if (state.sheet.type === 'backup-import') {
      html = backupImportSheetHtml();
    }
    sheetEl.innerHTML = html;
    if (state.sheet.type === 'add' && state.addForm) hydrateAddSheet();
    if (focus) {
      var autofocus = sheetEl.querySelector('[data-autofocus]');
      if (autofocus) {
        try {
          autofocus.focus();
          if (autofocus.tagName === 'INPUT' && autofocus.type !== 'checkbox') autofocus.select();
        } catch (e) {}
      }
    }
  }

  function closeSheet() {
    clearSheetDom();
  }

  function setSheet(sheet, focus) {
    if (state.sheet && state.sheet.type === 'add' && (!sheet || sheet.type !== 'add')) {
      state.addForm = null;
      state.catalog = { loading: false, data: null, error: null };
    }
    if (state.sheet && state.sheet.type === 'backup-import' && (!sheet || sheet.type !== 'backup-import') && state.backup) {
      state.backup.importData = '';
      state.backup.importFileName = '';
    }
    if (state.sheet && state.sheet.type === 'job' && (!sheet || sheet.type !== 'job')) {
      stopJobPolling();
    }
    state.sheet = sheet;
    state.sheetBusy = false;
    state.sheetDisabledByUs = null;
    renderSheet(focus !== false);
  }

  function openUnlockSheet() {
    var closable = !(state.meta && state.meta.locked);
    if (state.sheet && state.sheet.type === 'unlock') {
      if (state.sheet.closable !== closable) {
        state.sheet.closable = closable;
        renderSheet(false);
      }
      return;
    }
    setSheet({ type: 'unlock', closable: closable }, true);
  }

  function openAddSheet() {
    state.addForm = null;
    state.catalog = { loading: true, data: null, error: null };
    setSheet({ type: 'add' }, false);
    loadCatalog();
  }

  function loadCatalog() {
    state.catalog = { loading: true, data: null, error: null };
    if (state.sheet && state.sheet.type === 'add') renderSheet(false);
    api('/catalog').then(function (data) {
      state.catalog = { loading: false, data: data || {}, error: null };
      if (state.sheet && state.sheet.type === 'add') {
        state.addForm = initAddForm();
        renderSheet(false);
      }
    }).catch(function (e) {
      if (isAuthError(e)) return;
      state.catalog = { loading: false, data: null, error: errMessage(e) };
      if (state.sheet && state.sheet.type === 'add') renderSheet(false);
    });
  }

  function openRenameSheet(provider, account, opts) {
    opts = opts || {};
    var info = findAccountInfo(provider, account);
    setSheet({
      type: 'rename',
      provider: provider,
      account: account,
      providerDisplay: opts.providerDisplay || info.providerDisplay,
      accountDisplay: opts.display || info.accountDisplay,
      newName: account
    }, true);
  }

  function openRemoveAccountSheet(provider, account, opts) {
    opts = opts || {};
    var info = findAccountInfo(provider, account);
    var p = info.provider;
    var a = info.account;
    var managed = opts.managed ? true : !!(a && a.managed);
    var impacts = [];
    if (managed) impacts.push(t('gui.ui.remove_account.impact_managed'));
    if (a) {
      if (!a.managed && a.key_id) impacts.push(t('gui.ui.remove_account.impact_key'));
      if (p && p.custom && Array.isArray(p.accounts) && p.accounts.length <= 1) impacts.push(t('gui.ui.remove_account.impact_last_custom'));
      if (!a.managed && !a.key_id) impacts.push(t('gui.ui.remove_account.impact_local'));
    }
    if (!managed && impacts.length === 0) impacts.push(t('gui.ui.remove_account.impact_local'));
    setSheet({
      type: 'remove-account',
      provider: provider,
      account: account,
      providerDisplay: opts.providerDisplay || info.providerDisplay,
      accountDisplay: opts.display || info.accountDisplay,
      impacts: impacts
    }, false);
  }

  function openRemoveProviderSheet(provider) {
    var providers = (state.accounts.data && Array.isArray(state.accounts.data.providers)) ? state.accounts.data.providers : [];
    var p = providers.filter(function (x) { return x.id === provider; })[0] || null;
    if (!p) return;
    setSheet({
      type: 'remove-provider',
      provider: p.id,
      providerDisplay: p.display || p.id,
      custom: !!p.custom,
      accountCount: Array.isArray(p.accounts) ? p.accounts.length : 0
    }, false);
  }

  function openSwitchSheet(provider, account, opts) {
    opts = opts || {};
    var info = findAccountInfo(provider, account);
    setSheet({
      type: 'switch',
      provider: provider,
      account: account,
      providerDisplay: opts.providerDisplay || info.providerDisplay,
      accountDisplay: opts.display || info.accountDisplay
    }, false);
  }

  function openQuitSheet() {
    setSheet({ type: 'quit' }, false);
  }

  function openSkipImportSheet() {
    setSheet({ type: 'skip-import' }, false);
  }

  function openAdoptSheet(provider, path, providerDisplay) {
    var target = provider === 'antigravity' ? 'agy' : 'codex';
    var display = providerDisplay || (target === 'agy' ? 'Gemini (Antigravity)' : 'Codex');
    setSheet({
      type: 'adopt',
      target: target,
      providerDisplay: display,
      path: path || '',
      name: ''
    }, true);
  }

  function openCodexLoginSheet() {
    state.codexLoginForm = { name: '', device: false };
    setSheet({ type: 'codex-login' }, true);
  }

  function openAgyLoginSheet() {
    state.agyLoginForm = { name: '' };
    setSheet({ type: 'agy-login' }, true);
  }

  function openSessionOpSheet(op) {
    if (SESSION_OPS.indexOf(op) === -1) return;
    var latest = '';
    if (state.codexSessions.data && state.codexSessions.data.backups) {
      latest = state.codexSessions.data.backups.latest_backup_id || '';
    }
    setSheet({
      type: 'session-op',
      op: op,
      mode: 'all',
      sessionsText: '',
      backupId: '',
      latestBackupId: latest,
      preview: null,
      result: null,
      dirty: false
    }, false);
  }

  function openEvalConfirmSheet() {
    state.evalConfirmChecked = false;
    setSheet({ type: 'eval-confirm' }, false);
  }

  function startJobSheet(jobId, kind) {
    stopJobPolling();
    setSheet({
      type: 'job',
      jobId: jobId,
      kind: kind,
      job: null,
      error: null,
      canceling: false,
      input: '',
      inputBusy: false,
      terminalHandled: false,
      lastRenderSig: ''
    }, false);
    pollJob(jobId);
    state.jobTimer = setInterval(function () { pollJob(jobId); }, 1000);
  }

  // ---------- mutations ----------

  function handleProviderToggle(input) {
    var provider = input.getAttribute('data-provider');
    var enabled = !!input.checked;
    var busyKey = 'provider:' + provider;
    if (state.busy[busyKey]) return;
    state.busy[busyKey] = true;
    input.disabled = true;
    api('/actions/providers/enable', { method: 'POST', body: { provider: provider, enabled: enabled } }).then(function () {
      delete state.busy[busyKey];
      showToast(t(enabled ? 'gui.ui.toast.provider_enabled' : 'gui.ui.toast.provider_disabled'), 'success');
      refreshAfterMutation();
    }).catch(function (e) {
      delete state.busy[busyKey];
      if (!isAuthError(e)) {
        input.checked = !enabled;
        showToast(errMessage(e), 'error');
      }
      if (input.isConnected) input.disabled = false;
    });
  }

  function handleSetDefault(provider, account, btn) {
    var busyKey = 'default:' + provider + ':' + account;
    if (state.busy[busyKey]) return;
    state.busy[busyKey] = true;
    setButtonBusy(btn, true, t('gui.ui.common.working'));
    api('/actions/accounts/default', { method: 'POST', body: { provider: provider, account: account } }).then(function () {
      delete state.busy[busyKey];
      showToast(t('gui.ui.toast.default_set'), 'success');
      refreshAfterMutation();
    }).catch(function (e) {
      delete state.busy[busyKey];
      if (!isAuthError(e)) showToast(errMessage(e), 'error');
      if (btn.isConnected) setButtonBusy(btn, false);
    });
  }

  function handleAddManualSubmit(form) {
    if (state.sheetBusy || !state.addForm) return;
    var f = state.addForm;
    var inputs = sheetEl.querySelectorAll('[data-add-field]');
    for (var i = 0; i < inputs.length; i++) {
      var el = inputs[i];
      f[el.getAttribute('data-add-field')] = el.value;
    }
    var cat = getCatalog();
    var account = String(f.account || '').trim() || 'main';
    var apiKey = String(f.apiKey || '').trim();
    var payload = null;
    setSheetError('');
    if (f.target === 'existing' && String(f.opencodeEntry || '').trim()) {
      var ocEx = cat.existing.filter(function (e) { return e.id === f.existingId; })[0] || cat.existing[0];
      if (!ocEx || !ocEx.custom) { setSheetError(t('gui.ui.add.opencode_custom_only')); return; }
      var ocEntry = String(f.opencodeEntry || '').trim();
      var ocBtn = form.querySelector('button[type="submit"]');
      withSheetAction(ocBtn, t('gui.ui.add.verifying'), function (sheetRef) {
        return api('/actions/accounts/add-from-opencode', { method: 'POST', body: { provider_id: ocEx.id, account: account, opencode_entry: ocEntry } }).then(function () {
          if (state.sheet === sheetRef) closeSheet();
          showToast(t('gui.ui.add.success_opencode'), 'success');
          return refreshAfterMutation();
        });
      });
      return;
    }
    if (f.definitionOnly && f.target !== 'existing') {
      var defPayload = null;
      if (f.target === 'template') {
        var defTpl = cat.templates.filter(function (x) { return x.template_id === f.templateId; })[0] || cat.templates[0];
        if (!defTpl) { setSheetError(t('gui.ui.add.select_template')); return; }
        var defID = String(f.templateProviderId || '').trim() || defTpl.suggested_id || defTpl.template_id;
        defPayload = { provider_id: defID, query_type: defTpl.query_type, base_url: defTpl.base_url };
      } else {
        var defPID = String(f.providerId || '').trim();
        var defBase = String(f.baseUrl || '').trim();
        if (!defPID) { setSheetError(t('gui.api.provider_id_invalid')); return; }
        if (!defBase) { setSheetError(t('gui.ui.add.base_url_required')); return; }
        defPayload = {
          provider_id: defPID,
          query_type: (cat.custom && cat.custom.query_type) || 'openai-compatible',
          base_url: defBase
        };
      }
      var defBtn = form.querySelector('button[type="submit"]');
      withSheetAction(defBtn, t('gui.ui.add.creating_provider'), function (sheetRef) {
        return api('/actions/providers/add', { method: 'POST', body: defPayload }).then(function () {
          if (state.sheet === sheetRef) closeSheet();
          showToast(t('gui.ui.add.success_definition'), 'success');
          return refreshAfterMutation();
        });
      });
      return;
    }
    if (f.target === 'existing') {
      var ex = cat.existing.filter(function (e) { return e.id === f.existingId; })[0] || cat.existing[0];
      if (!ex) { setSheetError(t('gui.ui.add.select_provider')); return; }
      payload = { provider_id: ex.id, account: account, api_key: apiKey };
    } else if (f.target === 'template') {
      var tpl = cat.templates.filter(function (x) { return x.template_id === f.templateId; })[0] || cat.templates[0];
      if (!tpl) { setSheetError(t('gui.ui.add.select_template')); return; }
      payload = { template_id: tpl.template_id, account: account, api_key: apiKey };
      var override = String(f.templateProviderId || '').trim();
      if (override && override !== (tpl.suggested_id || '')) payload.provider_id = override;
    } else {
      var pid = String(f.providerId || '').trim();
      var baseUrl = String(f.baseUrl || '').trim();
      if (!pid) { setSheetError(t('gui.api.provider_id_invalid')); return; }
      if (!baseUrl) { setSheetError(t('gui.ui.add.base_url_required')); return; }
      payload = {
        provider_id: pid,
        query_type: (cat.custom && cat.custom.query_type) || 'openai-compatible',
        base_url: baseUrl,
        account: account,
        api_key: apiKey
      };
    }
    if (!apiKey) { setSheetError(t('gui.api.key_empty')); return; }
    var submitBtn = form.querySelector('button[type="submit"]');
    withSheetAction(submitBtn, t('gui.ui.add.verifying'), function (sheetRef) {
      return api('/actions/accounts/add-key', { method: 'POST', body: payload }).then(function () {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.add.success_key'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleAddCliSubmit(providerId, btn) {
    if (state.sheetBusy || !state.addForm) return;
    var cat = getCatalog();
    var entry = cat.cli.filter(function (c) { return c.id === providerId; })[0];
    if (!entry) return;
    if (!entry.available) {
      setSheetError(t('gui.ui.add.cli_hint', cliNameFor(entry.id)));
      return;
    }
    var payload = { provider_id: providerId };
    if (Array.isArray(entry.plans) && entry.plans.length > 0) {
      payload.plan = state.addForm.cliPlan[providerId] || entry.plans[0];
    }
    withSheetAction(btn, t('gui.ui.add.verifying'), function (sheetRef) {
      return api('/actions/accounts/add-cli', { method: 'POST', body: payload }).then(function () {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.add.success_cli'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleRenameSubmit(form) {
    var s = state.sheet;
    if (!s || s.type !== 'rename' || state.sheetBusy) return;
    var input = form.querySelector('#rename-input');
    var newName = input ? input.value.trim() : '';
    setSheetError('');
    if (!newName) {
      setSheetError(t('gui.ui.rename.empty'));
      if (input) input.focus();
      return;
    }
    if (newName === s.account) {
      closeSheet();
      return;
    }
    var submitBtn = form.querySelector('button[type="submit"]');
    withSheetAction(submitBtn, t('gui.ui.rename.saving'), function (sheetRef) {
      return api('/actions/accounts/rename', { method: 'POST', body: { provider: s.provider, account: s.account, new_name: newName } }).then(function () {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.rename.success'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleUnlockSubmit(form) {
    var s = state.sheet;
    if (!s || s.type !== 'unlock' || state.sheetBusy) return;
    var input = form.querySelector('#unlock-password');
    var password = input ? input.value : '';
    var btn = form.querySelector('button[type="submit"]');
    setSheetError('');
    if (!password.trim()) {
      setSheetError(t('gui.ui.unlock.empty'));
      if (input) input.focus();
      return;
    }
    var sheetRef = s;
    setSheetBusy(true, btn, t('gui.ui.unlock.loading'));
    api('/session/unlock', { method: 'POST', body: { password: password } }).then(function () {
      if (input) input.value = '';
      if (state.meta) state.meta.locked = false;
      if (state.sheet === sheetRef) closeSheet();
      showToast(t('gui.ui.unlock.success'), 'success');
      return Promise.allSettled([fetchMetaQuiet(), fetchAccounts(), fetchQuota(false)]).then(function () {
        if (state.screen === 'app') {
          renderChrome();
          renderCurrentPage();
        }
      });
    }).catch(function (e) {
      if (state.sheet === sheetRef && !isAuthError(e)) {
        setSheetError(errMessage(e));
        if (input) {
          try { input.focus(); input.select(); } catch (err) {}
        }
      }
      if (state.sheet === sheetRef) setSheetBusy(false, btn);
      else {
        state.sheetBusy = false;
        state.sheetDisabledByUs = null;
      }
    });
  }

  function handleConfirmRemoveAccount(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'remove-account') return;
    withSheetAction(btn, t('gui.ui.remove_account.removing'), function (sheetRef) {
      return api('/actions/accounts/remove', { method: 'POST', body: { provider: s.provider, account: s.account, confirm: true } }).then(function () {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.remove_account.success'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleConfirmRemoveProvider(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'remove-provider') return;
    withSheetAction(btn, t('gui.ui.remove_provider.removing'), function (sheetRef) {
      return api('/actions/providers/remove', { method: 'POST', body: { provider: s.provider, confirm: true } }).then(function (data) {
        if (state.sheet === sheetRef) closeSheet();
        var removed = !!(data && data.provider_removed);
        showToast(t(removed ? 'gui.ui.remove_provider.success_removed' : 'gui.ui.remove_provider.success_disabled'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleConfirmSwitch(btn, stopProcesses) {
    var s = state.sheet;
    if (!s || s.type !== 'switch') return;
    var payload = { provider: s.provider, account: s.account };
    if (stopProcesses) {
      payload.stop_processes = true;
      payload.confirm = true;
    }
    withSheetAction(btn, t('gui.ui.switch.working'), function (sheetRef) {
      return api('/actions/accounts/switch', { method: 'POST', body: payload }).then(function (data) {
        if (state.sheet === sheetRef) closeSheet();
        if (data && data.warning) showToast(data.warning, 'warning');
        else showToast(t('gui.ui.switch.success'), 'success');
        return refreshAfterMutation();
      }).catch(function (err) {
        if (err && err.code === 'processes_running' && err.body && Array.isArray(err.body.processes) && state.sheet === sheetRef) {
          sheetRef.blockingProcesses = err.body.processes;
          renderSheet(false);
          return;
        }
        throw err;
      });
    });
  }

  function handleConfirmQuit(btn) {
    if (state.sheetBusy) return;
    var s = state.sheet;
    if (!s || s.type !== 'quit') return;
    withSheetAction(btn, t('gui.ui.quit.working'), function (sheetRef) {
      return api('/actions/quit', { method: 'POST', body: {} }).then(function () {
        state.token = '';
        try { sessionStorage.removeItem(TOKEN_KEY); } catch (e) {}
        if (state.sheet === sheetRef) closeSheet();
        resetDataState();
        state.screen = 'ended';
        renderEndedScreen();
      });
    });
  }

  function handleConfirmSkipImport(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'skip-import') return;
    withSheetAction(btn, t('gui.ui.import.finishing'), function (sheetRef) {
      return api('/actions/import/apply', { method: 'POST', body: { include_windows: !!state.importState.includeWindows, ids: [], mark_done: true } }).then(function (data) {
        if (state.sheet === sheetRef) closeSheet();
        var imp = state.importState;
        imp.result = data || { added: 0, refreshed: 0, skipped: 0, failed: 0, results: [], done: true };
        imp.scanData = null;
        imp.selected = [];
        imp.scanError = null;
        imp.applyError = null;
        showToast(t('gui.ui.import.skip_success'), 'success');
        if (state.tab === 'import') renderImport();
        return refreshAfterMutation();
      });
    });
  }

  function handleAdoptSubmit(form) {
    var s = state.sheet;
    if (!s || s.type !== 'adopt' || state.sheetBusy) return;
    var pathInput = form.querySelector('#adopt-path');
    var nameInput = form.querySelector('#adopt-name');
    var path = pathInput ? pathInput.value.trim() : '';
    var name = nameInput ? nameInput.value.trim() : '';
    setSheetError('');
    if (!path) {
      setSheetError(t('gui.ui.adopt.path_required'));
      if (pathInput) pathInput.focus();
      return;
    }
    var endpoint = s.target === 'agy' ? '/actions/agy/adopt' : '/actions/codex/adopt';
    var submitBtn = form.querySelector('button[type="submit"]');
    withSheetAction(submitBtn, t('gui.ui.adopt.working'), function (sheetRef) {
      return api(endpoint, { method: 'POST', body: { path: path, name: name } }).then(function () {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.adopt.success'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleCodexLoginSubmit(form) {
    var s = state.sheet;
    if (!s || s.type !== 'codex-login' || state.sheetBusy) return;
    var nameEl = form.querySelector('#codex-login-name');
    var devEl = form.querySelector('[data-change="codex-device"]');
    var name = nameEl ? nameEl.value.trim() : '';
    var device = devEl ? !!devEl.checked : !!(state.codexLoginForm && state.codexLoginForm.device);
    state.codexLoginForm = { name: name, device: device };
    var submitBtn = form.querySelector('button[type="submit"]');
    withSheetAction(submitBtn, t('gui.ui.codex.login_working'), function (sheetRef) {
      return api('/actions/codex/login', { method: 'POST', body: { name: name, device_auth: device } }).then(function (data) {
        if (state.sheet !== sheetRef) return;
        var jobId = data && (data.job_id || (data.job && data.job.id));
        if (!jobId) throw new ApiError(t('gui.ui.error.request_failed'), 500, 'missing_job');
        startJobSheet(jobId, 'codex_login');
      });
    });
  }

  function handleAgyLoginSubmit(form) {
    var s = state.sheet;
    if (!s || s.type !== 'agy-login' || state.sheetBusy) return;
    var nameEl = form.querySelector('#agy-login-name');
    var name = nameEl ? nameEl.value.trim() : '';
    state.agyLoginForm = { name: name };
    var submitBtn = form.querySelector('button[type="submit"]');
    withSheetAction(submitBtn, t('gui.ui.agy.login_working'), function (sheetRef) {
      return api('/actions/agy/login', { method: 'POST', body: { name: name } }).then(function (data) {
        if (state.sheet !== sheetRef) return;
        var jobId = data && (data.job_id || (data.job && data.job.id));
        if (!jobId) throw new ApiError(t('gui.ui.error.request_failed'), 500, 'missing_job');
        startJobSheet(jobId, 'agy_login');
      });
    });
  }

  function handleJobSendInput(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'job' || s.kind !== 'agy_login' || !s.jobId || s.inputBusy) return;
    var el = sheetEl ? sheetEl.querySelector('[data-job-input]') : null;
    var value = String((el ? el.value : (s.input || '')) || '').trim();
    if (!value) {
      s.error = t('gui.ui.agy.login_code_required');
      updateJobSheetDom();
      return;
    }
    s.input = value;
    s.inputBusy = true;
    s.error = null;
    updateJobSheetDom();
    api('/jobs/' + encodeURIComponent(s.jobId) + '/input', { method: 'POST', body: { input: value } }).then(function () {
      if (state.sheet !== s) return;
      s.inputBusy = false;
      s.input = '';
      var inputEl = sheetEl ? sheetEl.querySelector('[data-job-input]') : null;
      if (inputEl) inputEl.value = '';
      showToast(t('gui.ui.agy.login_code_sent'), 'success');
      updateJobSheetDom();
    }).catch(function (e) {
      if (state.sheet !== s) return;
      s.inputBusy = false;
      if (!isAuthError(e)) s.error = errMessage(e);
      updateJobSheetDom();
    });
  }

  function handleJobCancel(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'job' || !s.jobId || s.canceling) return;
    s.canceling = true;
    updateJobSheetDom();
    api('/jobs/' + encodeURIComponent(s.jobId) + '/cancel', { method: 'POST', body: {} }).then(function (job) {
      if (state.sheet !== s) return;
      s.canceling = false;
      if (job && typeof job === 'object') s.job = job;
      updateJobSheetDom();
      var st = s.job ? String(s.job.state || 'running').toLowerCase() : 'running';
      if (st === 'succeeded' || st === 'failed' || st === 'canceled') {
        stopJobPolling();
        handleJobTerminal(s.job);
        updateJobSheetDom();
      }
    }).catch(function (e) {
      if (state.sheet !== s) return;
      s.canceling = false;
      if (!isAuthError(e)) s.error = errMessage(e);
      updateJobSheetDom();
    });
  }

  function handleJobCopy() {
    var s = state.sheet;
    var out = (s && s.job && Array.isArray(s.job.output)) ? s.job.output.join('\n') : '';
    copyTextToClipboard(out).then(function (ok) {
      showToast(t(ok ? 'gui.ui.common.copied' : 'gui.ui.common.copy_failed'), ok ? 'success' : 'error');
    });
  }

  function syncSessionSheetFields(s) {
    if (!sheetEl || !s) return;
    var idsEl = sheetEl.querySelector('[data-session-field="sessionsText"]');
    if (idsEl) s.sessionsText = idsEl.value;
    var bidEl = sheetEl.querySelector('[data-session-field="backupId"]');
    if (bidEl) s.backupId = bidEl.value;
  }

  function sessionRequestPayload(s, dryRun) {
    var sessions = [];
    if (s.mode === 'ids') {
      sessions = String(s.sessionsText || '').split(/[\s,]+/).map(function (x) { return x.trim(); }).filter(Boolean);
    }
    return {
      dry_run: !!dryRun,
      all: s.mode === 'all',
      sessions: sessions,
      backup_id: s.op === 'restore' ? String(s.backupId || '').trim() : '',
      confirm: !dryRun
    };
  }

  function markSessionSheetDirty() {
    var s = state.sheet;
    if (!s || s.type !== 'session-op') return;
    s.preview = null;
    s.result = null;
    s.dirty = true;
    var pb = document.getElementById('session-preview-box');
    if (pb) pb.innerHTML = noticeBoxHtml('info', t('gui.ui.sessions.preview_dirty'));
    var cw = document.getElementById('session-confirm-wrap');
    if (cw) cw.hidden = true;
    var rb = document.getElementById('session-result-box');
    if (rb) rb.innerHTML = '';
    var previewBtn = sheetEl ? sheetEl.querySelector('[data-action="session-preview"]') : null;
    if (previewBtn) {
      var span = previewBtn.querySelector('span');
      if (span) span.textContent = t('gui.ui.sessions.dry_run');
    }
  }

  function handleSessionPreview(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'session-op') return;
    syncSessionSheetFields(s);
    var payload = sessionRequestPayload(s, true);
    if (s.mode === 'ids' && payload.sessions.length === 0) {
      setSheetError(t('gui.ui.sessions.ids_required'));
      var el = document.getElementById('session-ids');
      if (el) el.focus();
      return;
    }
    setSheetError('');
    withSheetAction(btn, t('gui.ui.sessions.dry_running'), function (sheetRef) {
      return api('/actions/codex/sessions/' + s.op, { method: 'POST', body: payload }).then(function (data) {
        if (state.sheet !== sheetRef) return;
        sheetRef.preview = data || {};
        sheetRef.result = null;
        sheetRef.dirty = false;
        renderSheet(false);
      });
    });
  }

  function handleSessionConfirm(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'session-op' || !s.preview || s.preview.blocked) return;
    syncSessionSheetFields(s);
    var payload = sessionRequestPayload(s, false);
    if (s.mode === 'ids' && payload.sessions.length === 0) {
      setSheetError(t('gui.ui.sessions.ids_required'));
      return;
    }
    withSheetAction(btn, t('gui.ui.sessions.running'), function (sheetRef) {
      return api('/actions/codex/sessions/' + s.op, { method: 'POST', body: payload }).then(function (data) {
        if (state.sheet !== sheetRef) return;
        sheetRef.result = data || {};
        sheetRef.preview = null;
        sheetRef.dirty = false;
        renderSheet(false);
        showToast(t('gui.ui.sessions.success'), 'success');
        return refreshAfterMutation();
      });
    });
  }

  function handleEvalStart(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'eval-confirm') return;
    if (!state.evalConfirmChecked) {
      setSheetError(t('gui.ui.eval.confirm_required'));
      return;
    }
    var model = String((state.codexEvalForm && state.codexEvalForm.model) || '').trim();
    var deep = !!(state.codexEvalForm && state.codexEvalForm.deep);
    withSheetAction(btn, t('gui.ui.eval.starting'), function (sheetRef) {
      return api('/actions/codex/eval', { method: 'POST', body: { confirm: true, model: model, deep: deep } }).then(function (data) {
        if (state.sheet !== sheetRef) return;
        var jobId = data && (data.job_id || (data.job && data.job.id));
        if (!jobId) throw new ApiError(t('gui.ui.error.request_failed'), 500, 'missing_job');
        state.evalConfirmChecked = false;
        startJobSheet(jobId, 'codex_eval');
      });
    });
  }

  function runUpdateCheck() {
    if (state.update.loading) return;
    state.update.loading = true;
    state.update.error = null;
    state.update.installResult = null;
    if (state.tab === 'settings') renderSettings();
    api('/update/check').then(function (data) {
      state.update.data = data || {};
      state.update.error = null;
    }).catch(function (e) {
      if (!isAuthError(e)) state.update.error = errMessage(e);
    }).then(function () {
      state.update.loading = false;
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function handleConfirmUpdateInstall(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'update-install') return;
    withSheetAction(btn, t('gui.ui.update.installing'), function (sheetRef) {
      return api('/actions/update/install', { method: 'POST', body: { confirm: true } }).then(function (data) {
        state.update.installResult = data || {};
        state.update.error = null;
        if (data && data.updated) {
          var prev = state.update.data || {};
          state.update.data = {
            current: data.current || prev.current || '',
            latest: data.latest || prev.latest || '',
            update_available: false,
            up_to_date: true,
            skipped_newer: false,
            release_tag: prev.release_tag || ''
          };
        }
        if (state.sheet === sheetRef) closeSheet();
        var updated = !!(data && data.updated);
        showToast(t(updated ? 'gui.ui.update.installed' : 'gui.ui.update.installed_no_update'), updated ? 'success' : 'info');
        if (state.tab === 'settings') renderSettings();
      });
    });
  }

  function handleConfirmAliasInstall(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'alias-install') return;
    withSheetAction(btn, t('gui.ui.cli_integration.installing'), function (sheetRef) {
      return api('/actions/alias/install', { method: 'POST', body: { confirm: true } }).then(function (data) {
        if (state.sheet === sheetRef) closeSheet();
        showToast(t(data && data.overwritten ? 'gui.ui.cli_integration.install_overwritten' : 'gui.ui.cli_integration.install_success'), 'success');
        return fetchAlias(true);
      });
    });
  }

  function handleConfirmAliasUninstall(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'alias-uninstall') return;
    withSheetAction(btn, t('gui.ui.cli_integration.uninstalling'), function (sheetRef) {
      return api('/actions/alias/uninstall', { method: 'POST', body: { confirm: true } }).then(function (data) {
        if (state.sheet === sheetRef) closeSheet();
        var removed = !!(data && data.removed);
        showToast(t(removed ? 'gui.ui.cli_integration.uninstall_success' : 'gui.ui.cli_integration.uninstall_none'), removed ? 'success' : 'info');
        return fetchAlias(true);
      });
    });
  }

  function generateCompletion(btn) {
    if (state.completion.loading) return;
    var shell = state.completion.shell || 'bash';
    state.completion.loading = true;
    state.completion.error = null;
    if (state.tab === 'settings') renderSettings();
    api('/completion?shell=' + encodeURIComponent(shell)).then(function (data) {
      state.completion.loading = false;
      state.completion.error = null;
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
      setSheet({
        type: 'completion',
        shell: (data && data.shell) || shell,
        script: (data && data.script) || ''
      }, false);
    }).catch(function (e) {
      state.completion.loading = false;
      if (!isAuthError(e)) state.completion.error = errMessage(e);
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function handleCompletionCopy() {
    var ta = document.getElementById('completion-script');
    var script = ta ? ta.value : ((state.sheet && state.sheet.script) || '');
    copyTextToClipboard(script).then(function (ok) {
      showToast(t(ok ? 'gui.ui.common.copied' : 'gui.ui.common.copy_failed'), ok ? 'success' : 'error');
    });
  }

  function handleCompletionDownload() {
    var s = state.sheet;
    var ta = document.getElementById('completion-script');
    var script = ta ? ta.value : ((s && s.script) || '');
    var shell = (s && s.shell) || 'bash';
    var ext = shell === 'powershell' ? 'ps1' : shell;
    var ok = downloadTextFile('token-usage-completion.' + ext, script, 'text/plain');
    showToast(t(ok ? 'gui.ui.cli_integration.completion_downloaded' : 'gui.ui.cli_integration.completion_download_failed'), ok ? 'success' : 'error');
  }

  function handleBackupExport(btn) {
    if (state.backup.exportBusy) return;
    state.backup.exportBusy = true;
    state.backup.exportError = null;
    if (state.tab === 'settings') renderSettings();
    api('/accounts/export').then(function (data) {
      state.backup.exportBusy = false;
      var text = JSON.stringify(data == null ? { accounts: [] } : data, null, 2);
      downloadTextFile('token-usage-accounts.json', text, 'application/json');
      showToast(t('gui.ui.backup.export_done'), 'success');
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    }).catch(function (e) {
      state.backup.exportBusy = false;
      if (!isAuthError(e)) state.backup.exportError = errMessage(e);
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function handleBackupExportQuota() {
    if (state.backup.quotaBusy) return;
    state.backup.quotaBusy = true;
    if (state.tab === 'settings') renderSettings();
    api('/quota').then(function (data) {
      state.backup.quotaBusy = false;
      var text = JSON.stringify(data == null ? { version: '2', accounts: [] } : data, null, 2);
      downloadTextFile('token-usage-quota.json', text, 'application/json');
      showToast(t('gui.ui.backup.export_quota_done'), 'success');
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    }).catch(function (e) {
      state.backup.quotaBusy = false;
      if (!isAuthError(e)) showToast(errMessage(e), 'error');
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function acceptBackupImportText(name, text) {
    if (!String(text || '').trim()) {
      showToast(t('gui.ui.backup.import_empty_file'), 'error');
      return;
    }
    state.backup.importFileName = name || 'accounts.json';
    state.backup.importData = String(text);
    state.backup.importReadError = null;
    setSheet({ type: 'backup-import' }, false);
  }

  function handleBackupFileSelected(input) {
    var file = input.files && input.files[0];
    if (!file) return;
    var reset = function () { try { input.value = ''; } catch (e) {} };
    state.backup.importReadError = null;
    if (typeof file.text === 'function') {
      file.text().then(function (text) {
        reset();
        acceptBackupImportText(file.name, text);
      }).catch(function (e) {
        reset();
        state.backup.importReadError = errMessage(e) || t('gui.ui.backup.import_read_error');
        if (state.tab === 'settings') renderSettings();
      });
      return;
    }
    try {
      var reader = new FileReader();
      reader.onload = function () { reset(); acceptBackupImportText(file.name, String(reader.result || '')); };
      reader.onerror = function () {
        reset();
        state.backup.importReadError = t('gui.ui.backup.import_read_error');
        if (state.tab === 'settings') renderSettings();
      };
      reader.readAsText(file);
    } catch (e) {
      reset();
      state.backup.importReadError = t('gui.ui.backup.import_read_error');
      if (state.tab === 'settings') renderSettings();
    }
  }

  function handleConfirmBackupImport(btn) {
    var s = state.sheet;
    if (!s || s.type !== 'backup-import') return;
    var data = state.backup.importData;
    if (!data || !String(data).trim()) {
      setSheetError(t('gui.ui.backup.import_empty_file'));
      return;
    }
    withSheetAction(btn, t('gui.ui.backup.importing'), function (sheetRef) {
      return api('/actions/accounts/import-json', { method: 'POST', body: { data: data } }).then(function (res) {
        state.backup.importResult = res || { imported: 0, skipped: 0, results: [] };
        state.backup.importData = '';
        state.backup.importFileName = '';
        state.backup.importReadError = null;
        if (state.sheet === sheetRef) closeSheet();
        showToast(t('gui.ui.backup.import_success'), 'success');
        if (state.screen === 'app' && state.tab === 'settings') renderSettings();
        return refreshAfterMutation();
      });
    });
  }

  function runDoctor() {
    if (state.doctor.loading) return;
    state.doctor.loading = true;
    state.doctor.error = null;
    if (state.tab === 'settings') renderSettings();
    api('/doctor').then(function (data) {
      state.doctor.data = data || { ok: false, failed: 0, checks: [] };
      state.doctor.error = null;
    }).catch(function (e) {
      if (!isAuthError(e)) state.doctor.error = errMessage(e);
    }).then(function () {
      state.doctor.loading = false;
      if (state.screen === 'app' && state.tab === 'settings') renderSettings();
    });
  }

  function setLanguage(lang) {
    if (!lang) return;
    if (state.meta && state.meta.language === lang) return;
    var btns = document.querySelectorAll('.seg-btn[data-lang]');
    for (var i = 0; i < btns.length; i++) btns[i].disabled = true;
    api('/actions/settings/language', { method: 'POST', body: { language: lang } }).then(function () {
      try { location.reload(); } catch (e) {}
    }).catch(function (e) {
      for (var j = 0; j < btns.length; j++) {
        if (btns[j].isConnected) btns[j].disabled = false;
      }
      if (!isAuthError(e)) showToast(errMessage(e), 'error');
    });
  }

  function openTokenConnect(form) {
    var input = form.querySelector('#token-input');
    var errEl = form.querySelector('[data-auth-error]');
    var btn = form.querySelector('button[type="submit"]');
    var token = input ? input.value.trim() : '';
    if (errEl) { errEl.textContent = ''; errEl.hidden = true; }
    if (!token) {
      if (errEl) { errEl.textContent = t('gui.ui.auth.empty'); errEl.hidden = false; }
      if (input) input.focus();
      return;
    }
    if (state.tokenBusy) return;
    state.tokenBusy = true;
    setButtonBusy(btn, true, t('gui.ui.loading'));
    state.token = token;
    state.tokenError = '';
    try { sessionStorage.setItem(TOKEN_KEY, token); } catch (e) {}
    state.tokenBusy = false;
    state.screen = 'loading';
    renderSplash();
    loadMeta();
  }

  function triggerOnboardingScan() {
    switchTab('import');
    runImportScan();
  }

  function triggerGoAddAccount() {
    switchTab('accounts');
    openAddSheet();
  }

  // ---------- event delegation ----------

  document.addEventListener('click', function (ev) {
    var target = ev.target && ev.target.closest ? ev.target.closest('[data-action]') : null;
    if (!target) return;
    var action = target.getAttribute('data-action');
    if (!action) return;
    if (target.tagName === 'BUTTON' && target.disabled) return;
    if (action === 'tab') {
      switchTab(target.getAttribute('data-tab'));
    } else if (action === 'refresh-quota' || action === 'retry-quota') {
      fetchQuota(true);
    } else if (action === 'open-reset-credits') {
      openResetCreditsSheet(String(target.getAttribute('data-account') || ''));
    } else if (action === 'reset-credits-refresh') {
      refreshResetCreditsSheet();
    } else if (action === 'dismiss-reminder') {
      var reminderKey = target.getAttribute('data-reminder');
      if (reminderKey) {
        state.reminders.dismissed[reminderKey] = Date.now();
        updateQuotaDom();
      }
    } else if (action === 'dismiss-all-reminders') {
      collectReminders().forEach(function (r) {
        state.reminders.dismissed[r.key] = Date.now();
      });
      updateQuotaDom();
    } else if (action === 'set-theme') {
      setTheme(target.getAttribute('data-theme'));
    } else if (action === 'cycle-theme') {
      cycleTheme();
    } else if (action === 'toggle-compact') {
      toggleCompactMode();
    } else if (action === 'set-group-by') {
      setGroupBy(target.getAttribute('data-group-by'));
    } else if (action === 'bindings-retry') {
      state.bindings.error = null;
      fetchBindings(true);
    } else if (action === 'open-binding-apply') {
      var bPath = target.getAttribute('data-path');
      if (bPath) setSheet({ type: 'binding-apply', path: bPath }, false);
    } else if (action === 'confirm-binding-apply') {
      handleConfirmBindingApply(target, false);
    } else if (action === 'confirm-binding-apply-stop') {
      handleConfirmBindingApply(target, true);
    } else if (action === 'binding-remove') {
      handleBindingRemove(target.getAttribute('data-path'));
    } else if (action === 'reminders-enable') {
      enableBrowserReminders();
    } else if (action === 'reminders-test') {
      sendTestReminder();
    } else if (action === 'retry-accounts') {
      state.accounts.error = null;
      state.accounts.loading = !state.accounts.data;
      if (state.tab === 'accounts') renderAccounts();
      fetchAccounts();
    } else if (action === 'retry-meta') {
      state.screen = 'loading';
      state.fatalError = '';
      renderSplash();
      loadMeta();
    } else if (action === 'onboarding-scan') {
      triggerOnboardingScan();
    } else if (action === 'go-add-account') {
      triggerGoAddAccount();
    } else if (action === 'filter') {
      var f = target.getAttribute('data-filter');
      if (f) {
        state.overviewFilter = f;
        updateOverviewFilterDom();
      }
    } else if (action === 'open-add') {
      openAddSheet();
    } else if (action === 'open-rename') {
      openRenameSheet(target.getAttribute('data-provider'), target.getAttribute('data-account'), {
        providerDisplay: target.getAttribute('data-provider-display'),
        display: target.getAttribute('data-display')
      });
    } else if (action === 'set-default') {
      handleSetDefault(target.getAttribute('data-provider'), target.getAttribute('data-account'), target);
    } else if (action === 'open-remove-account') {
      openRemoveAccountSheet(target.getAttribute('data-provider'), target.getAttribute('data-account'), {
        providerDisplay: target.getAttribute('data-provider-display'),
        display: target.getAttribute('data-display'),
        managed: target.getAttribute('data-managed') === '1'
      });
    } else if (action === 'open-switch') {
      openSwitchSheet(target.getAttribute('data-provider'), target.getAttribute('data-account'), {
        providerDisplay: target.getAttribute('data-provider-display'),
        display: target.getAttribute('data-display')
      });
    } else if (action === 'toggle-pin') {
      handleToggleAccountPref(
        target.getAttribute('data-provider'),
        target.getAttribute('data-account'),
        'pinned',
        target.getAttribute('data-pinned') !== '1'
      );
    } else if (action === 'toggle-hide') {
      handleToggleAccountPref(
        target.getAttribute('data-provider'),
        target.getAttribute('data-account'),
        'hidden',
        target.getAttribute('data-hidden') !== '1'
      );
    } else if (action === 'toggle-show-hidden') {
      state.showHiddenAccounts = !state.showHiddenAccounts;
      updateQuotaDom();
    } else if (action === 'toggle-autostart') {
      handleToggleAutostart(!!target.checked);
    } else if (action === 'refresh-codex') {
      refreshCodexPage();
    } else if (action === 'retry-codex-sessions') {
      state.codexSessions.error = null;
      fetchCodexSessions(true);
    } else if (action === 'refresh-gemini') {
      refreshGeminiPage();
    } else if (action === 'open-codex-login') {
      openCodexLoginSheet();
    } else if (action === 'open-agy-login') {
      openAgyLoginSheet();
    } else if (action === 'open-adopt') {
      openAdoptSheet(target.getAttribute('data-provider'), target.getAttribute('data-path'), target.getAttribute('data-provider-display'));
    } else if (action === 'open-session-op') {
      openSessionOpSheet(target.getAttribute('data-op'));
    } else if (action === 'session-mode') {
      var sm = state.sheet;
      if (!sm || sm.type !== 'session-op' || state.sheetBusy) return;
      syncSessionSheetFields(sm);
      sm.mode = target.getAttribute('data-mode') === 'ids' ? 'ids' : 'all';
      if (sm.preview || sm.result) {
        sm.preview = null;
        sm.result = null;
        sm.dirty = true;
      }
      renderSheet(false);
    } else if (action === 'session-preview') {
      handleSessionPreview(target);
    } else if (action === 'session-confirm') {
      handleSessionConfirm(target);
    } else if (action === 'open-eval-confirm') {
      openEvalConfirmSheet();
    } else if (action === 'confirm-eval-start') {
      handleEvalStart(target);
    } else if (action === 'job-cancel') {
      handleJobCancel(target);
    } else if (action === 'job-send-input') {
      handleJobSendInput(target);
    } else if (action === 'job-copy') {
      handleJobCopy();
    } else if (action === 'update-check') {
      runUpdateCheck();
    } else if (action === 'open-update-install') {
      setSheet({ type: 'update-install' }, false);
    } else if (action === 'confirm-update-install') {
      handleConfirmUpdateInstall(target);
    } else if (action === 'alias-retry') {
      state.alias.error = null;
      fetchAlias(true);
    } else if (action === 'open-alias-install') {
      setSheet({ type: 'alias-install' }, false);
    } else if (action === 'open-alias-uninstall') {
      setSheet({ type: 'alias-uninstall' }, false);
    } else if (action === 'confirm-alias-install') {
      handleConfirmAliasInstall(target);
    } else if (action === 'confirm-alias-uninstall') {
      handleConfirmAliasUninstall(target);
    } else if (action === 'completion-generate') {
      generateCompletion(target);
    } else if (action === 'completion-copy') {
      handleCompletionCopy();
    } else if (action === 'completion-download') {
      handleCompletionDownload();
    } else if (action === 'backup-export') {
      handleBackupExport(target);
    } else if (action === 'backup-export-quota') {
      handleBackupExportQuota();
    } else if (action === 'backup-import-pick') {
      var fileInput = document.getElementById('backup-import-file');
      if (fileInput) {
        try { fileInput.click(); } catch (e) {}
      }
    } else if (action === 'confirm-backup-import') {
      handleConfirmBackupImport(target);
    } else if (action === 'open-remove-provider') {
      openRemoveProviderSheet(target.getAttribute('data-provider'));
    } else if (action === 'open-quit') {
      openQuitSheet();
    } else if (action === 'open-unlock') {
      openUnlockSheet();
    } else if (action === 'sheet-close') {
      if (state.sheetBusy) return;
      closeSheet();
    } else if (action === 'sheet-backdrop') {
      if (!state.sheet || state.sheetBusy) return;
      if (state.sheet.type === 'unlock' && state.meta && state.meta.locked) return;
      closeSheet();
    } else if (action === 'add-tab') {
      if (state.sheetBusy || !state.addForm) return;
      state.addForm.tab = target.getAttribute('data-tab') === 'cli' ? 'cli' : 'manual';
      renderSheet(false);
    } else if (action === 'add-target') {
      if (state.sheetBusy || !state.addForm) return;
      var tgt = target.getAttribute('data-target');
      if (['existing', 'template', 'custom'].indexOf(tgt) !== -1) {
        state.addForm.target = tgt;
        if (tgt === 'template') {
          var tpls = getCatalog().templates;
          if (state.addForm.templateId && !tpls.some(function (x) { return x.template_id === state.addForm.templateId; })) {
            state.addForm.templateId = tpls.length ? tpls[0].template_id : '';
          }
          var tpl = tpls.filter(function (x) { return x.template_id === state.addForm.templateId; })[0] || tpls[0];
          if (tpl) state.addForm.templateProviderId = tpl.suggested_id || '';
        }
        renderSheet(false);
      }
    } else if (action === 'add-plan') {
      if (state.sheetBusy || !state.addForm) return;
      var prov = target.getAttribute('data-provider');
      var plan = target.getAttribute('data-plan');
      if (prov && plan) {
        state.addForm.cliPlan[prov] = plan;
        renderSheet(false);
      }
    } else if (action === 'add-catalog-retry') {
      setButtonBusy(target, true, t('gui.ui.loading'));
      loadCatalog();
    } else if (action === 'add-cli-submit') {
      handleAddCliSubmit(target.getAttribute('data-provider'), target);
    } else if (action === 'confirm-remove-account') {
      handleConfirmRemoveAccount(target);
    } else if (action === 'confirm-remove-provider') {
      handleConfirmRemoveProvider(target);
    } else if (action === 'confirm-switch') {
      handleConfirmSwitch(target, false);
    } else if (action === 'confirm-switch-stop') {
      handleConfirmSwitch(target, true);
    } else if (action === 'confirm-quit') {
      handleConfirmQuit(target);
    } else if (action === 'confirm-skip-import') {
      handleConfirmSkipImport(target);
    } else if (action === 'import-scan') {
      runImportScan();
    } else if (action === 'import-select-all') {
      if (state.importState.loading || state.importState.applying) return;
      var cands = (state.importState.scanData && Array.isArray(state.importState.scanData.candidates)) ? state.importState.scanData.candidates : [];
      state.importState.selected = cands.filter(function (c) { return c.supported; }).map(function (c) { return c.id; });
      renderImport();
    } else if (action === 'import-select-none') {
      if (state.importState.loading || state.importState.applying) return;
      state.importState.selected = [];
      renderImport();
    } else if (action === 'import-apply') {
      applyImportSelection();
    } else if (action === 'import-skip') {
      openSkipImportSheet();
    } else if (action === 'import-view-overview') {
      switchTab('overview');
    } else if (action === 'doctor-run') {
      runDoctor();
    } else if (action === 'set-language') {
      setLanguage(target.getAttribute('data-lang'));
    }
  });

  document.addEventListener('change', function (ev) {
    var target = ev.target;
    if (!target || !target.getAttribute) return;
    var change = target.getAttribute('data-change');
    if (!change && !target.hasAttribute('data-add-field')) return;
    if (change === 'provider-toggle') {
      handleProviderToggle(target);
    } else if (change === 'import-include-windows') {
      if (state.importState.loading || state.importState.applying) return;
      state.importState.includeWindows = !!target.checked;
      state.importState.scanData = null;
      state.importState.selected = [];
      state.importState.scanError = null;
      state.importState.applyError = null;
      state.importState.result = null;
      if (state.tab === 'import') renderImport();
    } else if (change === 'import-candidate') {
      if (state.importState.applying || state.importState.loading) return;
      var id = target.getAttribute('data-id');
      var selected = state.importState.selected.slice();
      var idx = selected.indexOf(id);
      if (target.checked) {
        if (idx === -1) selected.push(id);
      } else {
        if (idx !== -1) selected.splice(idx, 1);
      }
      state.importState.selected = selected;
      updateImportSelectionUi();
    } else if (change === 'add-definition-only') {
      if (state.addForm && !state.sheetBusy) {
        state.addForm.definitionOnly = !!target.checked;
        renderSheet(false);
      }
    } else if (change === 'add-field' || target.hasAttribute('data-add-field')) {
      if (state.addForm) {
        var field = target.getAttribute('data-add-field');
        state.addForm[field] = target.value;
        if (field === 'templateId') {
          var tpls = getCatalog().templates;
          var tpl = tpls.filter(function (x) { return x.template_id === state.addForm.templateId; })[0];
          state.addForm.templateProviderId = tpl ? (tpl.suggested_id || '') : '';
          renderSheet(false);
        } else if (field === 'existingId') {
          var selectedExisting = getCatalog().existing.filter(function (e) { return e.id === state.addForm.existingId; })[0];
          if (!selectedExisting || !selectedExisting.custom) {
            state.addForm.opencodeEntry = '';
          }
          renderSheet(false);
        }
      }
    } else if (change === 'codex-device') {
      if (!state.codexLoginForm) state.codexLoginForm = { name: '', device: false };
      state.codexLoginForm.device = !!target.checked;
    } else if (change === 'eval-deep') {
      if (!state.codexEvalForm) state.codexEvalForm = { model: '', deep: false };
      state.codexEvalForm.deep = !!target.checked;
    } else if (change === 'eval-confirm-check') {
      state.evalConfirmChecked = !!target.checked;
      var evalBtn = sheetEl ? sheetEl.querySelector('[data-action="confirm-eval-start"]') : null;
      if (evalBtn) evalBtn.disabled = !target.checked;
      if (target.checked) setSheetError('');
    } else if (change === 'completion-shell') {
      state.completion.shell = target.value || 'bash';
      if (state.completion.error) {
        state.completion.error = null;
        if (state.tab === 'settings') renderSettings();
      }
    } else if (change === 'binding-provider') {
      var nextProv = target.value === 'antigravity' ? 'antigravity' : 'codex';
      state.bindings.form.provider = nextProv;
      var opts = (state.bindings.data && state.bindings.data.managed && state.bindings.data.managed[nextProv]) || [];
      state.bindings.form.account = opts.length ? opts[0].account : '';
      if (state.tab === 'settings') renderSettings();
    } else if (change === 'binding-account') {
      state.bindings.form.account = target.value || '';
    } else if (change === 'backup-import-file') {
      handleBackupFileSelected(target);
    }
  });

  document.addEventListener('input', function (ev) {
    var target = ev.target;
    if (!target) return;
    if (target.id === 'ov-search') {
      state.search = target.value || '';
      var results = document.getElementById('ov-results');
      if (results) results.innerHTML = quotaResultsHtml();
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-add-field')) {
      if (state.addForm) {
        state.addForm[target.getAttribute('data-add-field')] = target.value;
      }
      return;
    }
    if (target.getAttribute && target.getAttribute('data-codex-field') === 'name') {
      if (!state.codexLoginForm) state.codexLoginForm = { name: '', device: false };
      state.codexLoginForm.name = target.value;
      return;
    }
    if (target.getAttribute && target.getAttribute('data-agy-field') === 'name') {
      if (!state.agyLoginForm) state.agyLoginForm = { name: '' };
      state.agyLoginForm.name = target.value;
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-job-input')) {
      if (state.sheet && state.sheet.type === 'job') state.sheet.input = target.value;
      return;
    }
    if (target.id === 'eval-model') {
      if (!state.codexEvalForm) state.codexEvalForm = { model: '', deep: false };
      state.codexEvalForm.model = target.value;
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-threshold-field')) {
      state.thresholdsForm[target.getAttribute('data-threshold-field')] = target.value;
      state.thresholdsForm.error = '';
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-binding-field')) {
      state.bindings.form[target.getAttribute('data-binding-field')] = target.value;
      return;
    }
    if (target.hasAttribute && target.hasAttribute('data-session-field')) {
      var s = state.sheet;
      if (s && s.type === 'session-op') {
        var sfield = target.getAttribute('data-session-field');
        s[sfield] = target.value;
        if (s.preview || s.result) markSessionSheetDirty();
      }
    }
  });

  document.addEventListener('submit', function (ev) {
    var form = ev.target;
    if (!form || !form.getAttribute) return;
    var name = form.getAttribute('data-form');
    if (!name) return;
    ev.preventDefault();
    if (name === 'token') {
      openTokenConnect(form);
    } else if (name === 'unlock') {
      handleUnlockSubmit(form);
    } else if (name === 'rename') {
      handleRenameSubmit(form);
    } else if (name === 'add-manual') {
      handleAddManualSubmit(form);
    } else if (name === 'adopt') {
      handleAdoptSubmit(form);
    } else if (name === 'codex-login') {
      handleCodexLoginSubmit(form);
    } else if (name === 'agy-login') {
      handleAgyLoginSubmit(form);
    } else if (name === 'thresholds') {
      handleThresholdsSubmit();
    } else if (name === 'binding-add') {
      handleBindingAddSubmit();
    }
  });

  document.addEventListener('keydown', function (ev) {
    if (ev.key === 'Escape') {
      if (!state.sheet || state.sheetBusy) return;
      if (state.sheet.type === 'unlock' && state.meta && state.meta.locked) return;
      closeSheet();
    }
  });

  // Auto-refresh cached quota every 60s while visible, so reminders can be
  // evaluated from any page. Network requests still obey the backend TTL,
  // per-account minimum interval and cooldown.
  setInterval(function () {
    if (state.screen !== 'app' || !state.token) return;
    if (document.visibilityState !== 'visible') return;
    if (!state.meta || state.meta.locked) return;
    if (state.sheet) return;
    if (state.quota.inFlight || state.quota.loading) return;
    if (Number(state.meta.account_count) === 0) return;
    fetchQuota(false);
  }, 60000);

  // ---------- boot ----------

  function boot() {
    var hashToken = '';
    try {
      if (location.hash && location.hash.length > 1) {
        var params = new URLSearchParams(location.hash.slice(1));
        hashToken = (params.get('token') || '').trim();
        if (params.has('token')) {
          try { history.replaceState(null, '', location.pathname + location.search); } catch (e) { location.hash = ''; }
        }
      }
    } catch (e) {
      hashToken = '';
    }
    var stored = '';
    try { stored = (sessionStorage.getItem(TOKEN_KEY) || '').trim(); } catch (e) { stored = ''; }
    if (hashToken) {
      state.token = hashToken;
      try { sessionStorage.setItem(TOKEN_KEY, hashToken); } catch (e) {}
    } else {
      state.token = stored;
    }
    if (!state.token && window.go && window.go.main && window.go.main.App && typeof window.go.main.App.GetSessionToken === 'function') {
      if (state.compactMode) syncDesktopCompactWindow(true);
      state.screen = 'loading';
      renderSplash();
      window.go.main.App.GetSessionToken().then(function (desktopToken) {
        state.token = String(desktopToken || '').trim();
        if (!state.token) {
          state.screen = 'token';
          state.tokenError = '';
          renderTokenScreen();
          return;
        }
        try { sessionStorage.setItem(TOKEN_KEY, state.token); } catch (e) {}
        loadMeta();
      }).catch(function () {
        state.screen = 'token';
        state.tokenError = '';
        renderTokenScreen();
      });
      return;
    }
    if (!state.token) {
      state.screen = 'token';
      state.tokenError = '';
      renderTokenScreen();
      return;
    }
    state.screen = 'loading';
    renderSplash();
    loadMeta();
  }

  boot();
})();
