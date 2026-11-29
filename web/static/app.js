/* Pitwall admin panel — vanilla JS SPA */

'use strict';

const state = {
  status:        {},
  system:        {},
  modules:       [],
  activeSection: 'overview',
  previewOpen:   false,
  sliderDragging: false,
  automations: { enabled: false, rules: [] },
  automationStatus: {},
  f1Preset: [],
};

// ── API helpers ──────────────────────────────────────────────────────────

async function apiFetch(url, options = {}) {
  try {
    const r = await fetch(url, options);
    if (!r.ok) { console.warn('API', r.status, url); return null; }
    return await r.json();
  } catch (e) {
    console.error('fetch error', url, e);
    return null;
  }
}

async function apiPost(url, body = {}) {
  return apiFetch(url, {
    method:  'POST',
    headers: { 'Content-Type': 'application/json' },
    body:    JSON.stringify(body),
  });
}

// ── Polling ──────────────────────────────────────────────────────────────

async function pollStatus() {
  const s = await apiFetch('/api/status');
  if (!s) return;
  state.status = s;

  document.getElementById('tb-mode').textContent = s.mode.toUpperCase();
  document.getElementById('tb-fps').textContent  = s.fps + ' FPS';

  document.getElementById('power-btn').classList.toggle('active', !s.power);
  document.getElementById('preview-btn').hidden = !(s.preview_available ?? s.stub);
  document.getElementById('preview-meta').textContent =
    s.mode.toUpperCase() + ' · ' + s.fps + ' FPS';

  if (!state.sliderDragging) {
    document.getElementById('brightness-slider').value = s.brightness;
    document.getElementById('brightness-val').textContent = s.brightness;
  }

  if (state.activeSection === 'overview') { updateOverviewStats(); updateAutomationSummary(); }
  if (state.activeSection === 'display') updateModuleGrid();
  if (state.activeSection === 'automations') updateAutomationSummary();
}

async function pollSystem() {
  const sys = await apiFetch('/api/system');
  if (!sys) return;
  state.system = sys;
  if (state.activeSection === 'overview') updateOverviewStats();
}

async function loadModules() {
  const modules = await apiFetch('/api/modules');
  if (!modules) return;
  state.modules = modules;

  // Refresh module grid if visible
  if (state.activeSection === 'display') updateModuleGrid();

  // Populate module-settings select
  const sel = document.getElementById('mod-cfg-select');
  const prev = sel.value;
  sel.innerHTML = '';
  modules.forEach(m => {
    const opt = document.createElement('option');
    opt.value       = m.name;
    opt.textContent = m.name + (m.is_active ? ' (active)' : '');
    sel.appendChild(opt);
  });
  if (prev && modules.find(m => m.name === prev)) sel.value = prev;
}

// ── Overview ─────────────────────────────────────────────────────────────

function updateOverviewStats() {
  const s   = state.status;
  const sys = state.system;

  const cpuTemp = sys.cpu_temp_c;
  const cpuCls  = cpuTemp === null || cpuTemp === undefined
    ? 'dim' : cpuTemp > 80 ? 'err' : cpuTemp > 65 ? 'warn' : 'ok';
  const cpuPct  = cpuTemp != null ? Math.min(Math.round(cpuTemp), 100) : 0;

  const memPct = sys.mem_pct;
  const memCls = memPct == null ? 'dim' : memPct > 85 ? 'err' : memPct > 70 ? 'warn' : 'ok';

  document.getElementById('stats-grid').innerHTML = [
    statCard('CPU TEMP',
      cpuTemp != null ? cpuTemp + '°C' : '—', cpuCls,
      cpuTemp != null ? cpuPct : null, cpuCls),
    statCard('MEMORY',
      sys.mem_used_mb != null ? sys.mem_used_mb + ' MB' : '—', memCls,
      memPct != null ? memPct : null, memCls,
      sys.mem_total_mb ? sys.mem_used_mb + ' / ' + sys.mem_total_mb + ' MB' : null),
    statCard('UPTIME',   sys.uptime || '—', 'dim'),
    statCard('LAN IP',   sys.ip || '—', 'dim'),
    statCard('MODE',
      s.mode ? s.mode.toUpperCase() : '—',
      s.power === false ? 'warn' : 'ok', null, null,
      s.power === false ? 'display off' : 'display on'),
    statCard('FPS', s.fps != null ? String(s.fps) : '—', 'dim'),
  ].join('');
}

function escapeHTML(value) {
  return String(value ?? '').replace(/[&<>"']/g, ch => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[ch]));
}

function updateAutomationSummary() {
  const a = state.status.automation || state.automationStatus || {};
  const next = a.next_session;
  const nextText = next ? `${next.kind} · ${next.race} · ${new Date(next.start).toLocaleString([], {month:'short',day:'numeric',hour:'numeric',minute:'2-digit'})}` : 'No upcoming session loaded';
  const html = `<div class="summary-main"><span class="summary-kicker">AUTOMATION ${a.enabled ? 'ON' : 'OFF'}</span><strong>${escapeHTML(a.reason || 'Preferred display')}</strong><span>Showing ${escapeHTML(state.status.mode || a.preferred_mode || '—')} · Preferred ${escapeHTML(a.preferred_mode || '—')}</span></div><div class="summary-next"><span class="summary-kicker">NEXT F1 SESSION</span><strong>${escapeHTML(nextText)}</strong><span>${a.schedule_error ? 'Calendar unavailable; using cached data if present' : 'Device local time'}</span></div>`;
  for (const id of ['automation-summary', 'automation-detail']) {
    const el = document.getElementById(id);
    if (el) el.innerHTML = html;
  }
}

function statCard(label, value, valueCls, pct, pctCls, sub) {
  const bar = pct != null
    ? `<div class="progress-bar"><div class="progress-fill ${pctCls || ''}" style="width:${pct}%"></div></div>`
    : '';
  const subLine = sub ? `<div class="stat-sub">${sub}</div>` : '';
  return `<div class="stat-card">
    <div class="stat-label">${label}</div>
    <div class="stat-value ${valueCls || ''}">${value}</div>
    ${subLine}${bar}
  </div>`;
}

function buildDebugBar() {
  const ALERTS = [
    { kind: 'watch',       label: 'WATCH' },
    { kind: 'stsw',        label: 'STSW' },
    { kind: 'destructive', label: 'DESTRUCTIVE' },
    { kind: 'tornado',     label: 'TORNADO' },
    { kind: 'pds',         label: 'PDS TORNADO' },
    { kind: 'flood',       label: 'FLOOD' },
    { kind: 'clear',       label: 'CLEAR' },
  ];
  document.getElementById('debug-tools').innerHTML =
    '<div class="debug-row">' +
    ALERTS.map(a =>
      `<button class="btn-debug" data-kind="${a.kind}">${a.label}</button>`
    ).join('') +
    '</div>';

  document.querySelectorAll('.btn-debug').forEach(btn => {
    btn.addEventListener('click', () => apiPost('/api/debug/alert/' + btn.dataset.kind));
  });
}

// ── Modules ──────────────────────────────────────────────────────────────

function updateModuleGrid() {
  const active = state.status.mode;
  document.getElementById('module-grid').innerHTML = state.modules.map(m => `
    <div class="module-card ${m.name === active ? 'active' : ''}" data-name="${m.name}">
      <div class="module-name">
        ${m.name === active ? '<span class="module-dot"></span>' : ''}
        ${m.name.toUpperCase()}
      </div>
      <div class="module-desc">${m.description}</div>
      <div class="module-badge">${m.default_fps} FPS DEFAULT</div>
    </div>
  `).join('');

  document.querySelectorAll('.module-card').forEach(card => {
    card.addEventListener('click', async () => {
      await apiPost('/api/module/' + card.dataset.name + '/activate');
      await pollStatus();
      await loadModules();
    });
  });
}

// ── Module settings ───────────────────────────────────────────────────────

async function loadModuleConfig() {
  const sel  = document.getElementById('mod-cfg-select');
  const name = sel.value;
  if (!name) return;

  const cfg = await apiFetch('/api/module/' + name + '/config');
  if (!cfg) return;

  renderModuleConfigForm(name, cfg);
}

function renderModuleConfigForm(name, cfg) {
  const container = document.getElementById('mod-cfg-form');
  container.innerHTML = '';

  const schema = cfg.__schema__ || {};
  const form   = document.createElement('div');
  form.className = 'config-form';

  Object.entries(cfg).forEach(([key, val]) => {
    if (key === '__schema__') return;
    const fieldSchema = schema[key] || {};
    const group = document.createElement('div');
    group.className = 'form-group';

    const label = document.createElement('label');
    label.className   = 'form-label';
    label.textContent = (fieldSchema.label || key).toUpperCase().replace(/_/g, ' ');
    label.htmlFor     = 'mcfg-' + key;
    group.appendChild(label);

    if (fieldSchema.type === 'select') {
      const sel = document.createElement('select');
      sel.id        = 'mcfg-' + key;
      sel.className = 'form-select';
      (fieldSchema.options || []).forEach(opt => {
        const o = document.createElement('option');
        o.value       = opt.value;
        o.textContent = opt.label;
        if (opt.value === val) o.selected = true;
        sel.appendChild(o);
      });
      group.appendChild(sel);
    } else if (typeof val === 'boolean') {
      const wrap = document.createElement('label');
      wrap.className = 'form-toggle';
      const cb = document.createElement('input');
      cb.type    = 'checkbox';
      cb.checked = val;
      cb.id      = 'mcfg-' + key;
      const lbl = document.createElement('span');
      lbl.className   = 'form-toggle-lbl';
      lbl.textContent = val ? 'enabled' : 'disabled';
      cb.addEventListener('change', () => { lbl.textContent = cb.checked ? 'enabled' : 'disabled'; });
      wrap.appendChild(cb);
      wrap.appendChild(lbl);
      group.appendChild(wrap);
    } else {
      const input = document.createElement('input');
      input.id        = 'mcfg-' + key;
      input.className = 'form-input';
      if (typeof val === 'number' || fieldSchema.type === 'number') {
        input.type  = 'number';
        input.step  = fieldSchema.step || (Number.isInteger(val) ? '1' : 'any');
        input.value = val != null ? val : '';
      } else {
        input.type  = fieldSchema.type === 'password' ? 'password' : 'text';
        input.value = val != null ? val : '';
      }
      group.appendChild(input);
    }

    form.appendChild(group);
  });

  const btn = makeBtn('SAVE', async () => {
    const data = {};
    Object.entries(cfg).forEach(([key, orig]) => {
      if (key === '__schema__') return;
      const el = document.getElementById('mcfg-' + key);
      if (!el) return;
      const fieldSchema = schema[key] || {};
      if (fieldSchema.type === 'select') data[key] = el.value;
      else if (typeof orig === 'boolean')     data[key] = el.checked;
      else if (typeof orig === 'number' || fieldSchema.type === 'number') data[key] = el.value.trim() === '' ? null : Number(el.value);
      else                                    data[key] = el.value;
    });
    if (await apiPost('/api/module/' + name + '/config', data)) flashSaved(btn);
    else flashFailed(btn);
  });

  form.appendChild(btn);
  container.appendChild(form);
}

// ── Global config ─────────────────────────────────────────────────────────

async function loadGlobalConfig() {
  const cfg = await apiFetch('/api/config');
  if (!cfg) return;
  renderGlobalConfigForm(cfg);
}

function renderGlobalConfigForm(cfg) {
  const FIELDS = [
    { key: 'balldontlie_api_key', label: 'BALLDONTLIE API KEY', type: 'password' },
    { key: 'multiviewer_host',         label: 'MULTIVIEWER HOST',        type: 'text' },
    { key: 'gpio_slowdown',            label: 'GPIO SLOWDOWN',            type: 'int' },
    { key: 'brightness',               label: 'DEFAULT BRIGHTNESS (0-100)', type: 'int', min: 0, max: 100 },
  ];

  const container = document.getElementById('global-config-form');
  container.innerHTML = '';
  const form = document.createElement('div');
  form.className = 'config-form';

  FIELDS.forEach(f => {
    const val   = cfg[f.key];
    const group = document.createElement('div');
    group.className = 'form-group';

    const label = document.createElement('label');
    label.className   = 'form-label';
    label.textContent = f.label;
    group.appendChild(label);

    if (f.type === 'bool') {
      const wrap = document.createElement('label');
      wrap.className = 'form-toggle';
      const cb = document.createElement('input');
      cb.type    = 'checkbox';
      cb.id      = 'gcfg-' + f.key;
      cb.checked = !!val;
      const lbl = document.createElement('span');
      lbl.className   = 'form-toggle-lbl';
      lbl.textContent = val ? 'enabled' : 'disabled';
      cb.addEventListener('change', () => {
        lbl.textContent = cb.checked ? 'enabled' : 'disabled';
      });
      wrap.appendChild(cb);
      wrap.appendChild(lbl);
      group.appendChild(wrap);
    } else {
      const input = document.createElement('input');
      input.id        = 'gcfg-' + f.key;
      input.className = 'form-input';
      input.type      = f.type === 'int' ? 'number' : f.type === 'password' ? 'password' : 'text';
      if (f.type === 'password') { input.placeholder = cfg.balldontlie_key_configured ? 'Key saved — leave blank to keep it' : 'Enter API key'; input.autocomplete = 'new-password'; }
      if (f.type === 'int') input.step = '1';
      if (f.min !== undefined) input.min = f.min;
      if (f.max !== undefined) input.max = f.max;
      input.value = val != null ? val : '';
      group.appendChild(input);
    }

    form.appendChild(group);
  });

  function formData() {
    const data = {};
    FIELDS.forEach(f => {
      const el = document.getElementById('gcfg-' + f.key);
      if (!el) return;
      if (f.type === 'bool') data[f.key] = el.checked;
      else if (f.type === 'int') data[f.key] = parseInt(el.value);
      else if (f.type !== 'password' || el.value) data[f.key] = el.value;
    });
    return data;
  }

  const btn = makeBtn('SAVE', async () => {
    if (await apiPost('/api/config', formData())) flashSaved(btn);
    else flashFailed(btn);
  });
  const restartBtn = makeBtn('SAVE AND RESTART', async () => {
    btn.disabled = restartBtn.disabled = true;
    const result = await apiPost('/api/config/restart', formData());
    if (!result) {
      restartBtn.textContent = 'SAVE FAILED';
      btn.disabled = restartBtn.disabled = false;
      return;
    }
    restartBtn.textContent = 'RESTARTING…';
    const deadline = Date.now() + 30000;
    while (Date.now() < deadline) {
      await new Promise(resolve => setTimeout(resolve, 1000));
      const current = await apiFetch('/api/restart');
      if (current && current.instance !== result.instance) {
        location.reload();
        return;
      }
    }
    restartBtn.textContent = 'SAVED — RESTART NOT CONFIRMED';
    btn.disabled = restartBtn.disabled = false;
  });

  form.appendChild(btn);
  form.appendChild(restartBtn);
  container.appendChild(form);
}

// ── Automations ──────────────────────────────────────────────────────────

async function loadAutomations() {
  const data = await apiFetch('/api/automations');
  if (!data) return;
  state.automations = data.config || {enabled:false, rules:[]};
  state.automations.rules ||= [];
  state.automationStatus = data.status || {};
  state.f1Preset = data.preset || [];
  renderAutomations();
}

async function saveAutomations(config) {
  const response = await fetch('/api/automations', {
    method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(config),
  });
  const data = await response.json();
  if (!response.ok) {
    document.getElementById('automation-error').textContent = data.error || 'Could not save rules';
    return false;
  }
  state.automations = data.config;
  state.automationStatus = data.status;
  document.getElementById('automation-error').textContent = '';
  await pollStatus();
  renderAutomations();
  return true;
}

function renderAutomations() {
  const config = state.automations;
  document.getElementById('automations-enabled').checked = !!config.enabled;
  document.getElementById('rule-count').textContent = `(${config.rules.length})`;
  document.getElementById('f1-preset-btn').disabled = state.f1Preset.every(p => config.rules.some(r => r.id === p.id));
  const activeID = state.status.automation?.active_rule_id;
  document.getElementById('rules-list').innerHTML = config.rules.length ? config.rules.map(r => {
    const when = r.trigger === 'daily' ? `Daily · ${r.start_time}–${r.end_time}` : `F1 session · ${r.before_minutes} min before to ${r.after_minutes} min after`;
    const condition = r.trigger === 'f1_session' && r.feed !== 'any' ? ` · Feed ${r.feed}` : '';
    return `<article class="rule-card ${r.enabled ? '' : 'muted'}"><div class="rule-card-head"><div><span class="rule-state ${r.id === activeID ? 'running' : ''}">${r.id === activeID ? 'RUNNING' : r.enabled ? 'ENABLED' : 'PAUSED'}</span><h2>${escapeHTML(r.name)}</h2></div><label class="form-toggle"><input type="checkbox" data-toggle-rule="${escapeHTML(r.id)}" ${r.enabled ? 'checked' : ''} aria-label="Enable ${escapeHTML(r.name)}"></label></div><div class="rule-description">${escapeHTML(when + condition)}</div><div class="rule-result">SHOW <strong>${escapeHTML(r.mode.replaceAll('_',' ').toUpperCase())}</strong><span>PRIORITY ${r.priority}</span></div><div class="rule-actions"><button data-edit-rule="${escapeHTML(r.id)}">EDIT RULE</button><button data-delete-rule="${escapeHTML(r.id)}">DELETE</button></div></article>`;
  }).join('') : '<div class="empty-rules"><strong>No rules yet</strong><span>Add the F1 weekend preset or create a rule.</span></div>';
  document.getElementById('rules-list').querySelectorAll('[data-edit-rule]').forEach(btn => btn.addEventListener('click', () => openRuleEditor(config.rules.find(r => r.id === btn.dataset.editRule))));
  document.getElementById('rules-list').querySelectorAll('[data-delete-rule]').forEach(btn => btn.addEventListener('click', () => saveAutomations({...config, rules: config.rules.filter(r => r.id !== btn.dataset.deleteRule)})));
  document.getElementById('rules-list').querySelectorAll('[data-toggle-rule]').forEach(input => input.addEventListener('change', () => saveAutomations({...config, rules: config.rules.map(r => r.id === input.dataset.toggleRule ? {...r, enabled: input.checked} : r)})));
  updateAutomationSummary();
}

function openRuleEditor(existing) {
  if (!existing && location.hash !== '#automations/new') history.replaceState(null, '', '#automations/new');
  const r = existing || {id:'rule-' + Date.now().toString(36), name:'New rule', enabled:true, trigger:'f1_session', session_kinds:[], before_minutes:10, after_minutes:10, start_time:'18:00', end_time:'22:00', feed:'any', mode:'home', priority:40};
  const editor = document.getElementById('rule-editor');
  const modes = state.modules.map(m => `<option value="${escapeHTML(m.name)}" ${r.mode === m.name ? 'selected' : ''}>${escapeHTML(m.name.replaceAll('_',' ').toUpperCase())}</option>`).join('');
  const kinds = ['FP1','FP2','FP3','SPRINT QUAL','SPRINT','QUALIFYING','RACE'];
  editor.innerHTML = `<div class="rule-editor-head"><div><span class="eyebrow">RULE BUILDER</span><h2>${existing ? 'Edit rule' : 'New rule'}</h2></div><button class="editor-close" id="close-rule-editor" aria-label="Close editor">×</button></div><div class="rule-form-grid"><label class="form-group"><span class="form-label">RULE NAME</span><input id="ed-name" class="form-input" maxlength="80" value="${escapeHTML(r.name)}"></label><label class="form-group"><span class="form-label">WHEN</span><select id="ed-trigger" class="form-select"><option value="f1_session" ${r.trigger === 'f1_session' ? 'selected' : ''}>F1 session window</option><option value="daily" ${r.trigger === 'daily' ? 'selected' : ''}>Daily time window</option></select></label><div id="ed-f1-fields" class="rule-subform"><div class="rule-form-grid"><label class="form-group"><span class="form-label">MINUTES BEFORE START</span><input id="ed-before" class="form-input" type="number" min="0" max="120" value="${r.before_minutes || 0}"></label><label class="form-group"><span class="form-label">MINUTES AFTER FINISH</span><input id="ed-after" class="form-input" type="number" min="0" max="120" value="${r.after_minutes || 0}"></label><label class="form-group"><span class="form-label">IF TIMING FEED IS</span><select id="ed-feed" class="form-select"><option value="any">Any state</option><option value="healthy" ${r.feed === 'healthy' ? 'selected' : ''}>Healthy</option><option value="unavailable" ${r.feed === 'unavailable' ? 'selected' : ''}>Unavailable</option></select></label></div><div class="form-label">SESSION TYPES <span class="field-hint">Leave all unchecked for every session</span></div><div class="kind-grid">${kinds.map(k => `<label><input type="checkbox" value="${k}" ${r.session_kinds?.includes(k) ? 'checked' : ''}>${k}</label>`).join('')}</div></div><div id="ed-daily-fields" class="rule-subform"><div class="rule-form-grid"><label class="form-group"><span class="form-label">FROM · DEVICE LOCAL TIME</span><input id="ed-start" class="form-input" type="time" value="${r.start_time || '18:00'}"></label><label class="form-group"><span class="form-label">UNTIL · DEVICE LOCAL TIME</span><input id="ed-end" class="form-input" type="time" value="${r.end_time || '22:00'}"></label></div></div><label class="form-group"><span class="form-label">THEN SHOW</span><select id="ed-mode" class="form-select">${modes}</select></label><label class="form-group"><span class="form-label">PRIORITY · HIGHER RULE WINS</span><input id="ed-priority" class="form-input" type="number" min="0" max="100" value="${r.priority}"></label></div><div class="editor-footer"><button class="btn-save accent-btn" id="save-rule-btn">SAVE RULE</button><button class="btn-save" id="cancel-rule-btn">CANCEL</button></div>`;
  editor.hidden = false;
  editor.querySelector('.editor-footer').insertAdjacentHTML('beforeend', '<button class="btn-save" id="preview-rule-btn">TEST NOW</button><span class="preview-result" id="preview-result" aria-live="polite"></span>');
  editor.scrollIntoView({behavior:'instant', block:'start', inline:'nearest'});
  const toggleFields = () => { editor.querySelector('#ed-f1-fields').hidden = editor.querySelector('#ed-trigger').value !== 'f1_session'; editor.querySelector('#ed-daily-fields').hidden = editor.querySelector('#ed-trigger').value !== 'daily'; };
  toggleFields();
  editor.querySelector('#ed-trigger').addEventListener('change', toggleFields);
  const close = () => { editor.hidden = true; editor.innerHTML = ''; if (location.hash === '#automations/new') history.replaceState(null, '', '#automations'); };
  editor.querySelector('#close-rule-editor').addEventListener('click', close);
  editor.querySelector('#cancel-rule-btn').addEventListener('click', close);
  const draftConfig = () => {
    const trigger = editor.querySelector('#ed-trigger').value;
    const rule = {id:r.id, name:editor.querySelector('#ed-name').value.trim(), enabled:r.enabled, trigger, mode:editor.querySelector('#ed-mode').value, priority:Number(editor.querySelector('#ed-priority').value)};
    if (trigger === 'f1_session') Object.assign(rule, {before_minutes:Number(editor.querySelector('#ed-before').value), after_minutes:Number(editor.querySelector('#ed-after').value), feed:editor.querySelector('#ed-feed').value, session_kinds:[...editor.querySelectorAll('.kind-grid input:checked')].map(el => el.value)});
    else Object.assign(rule, {start_time:editor.querySelector('#ed-start').value, end_time:editor.querySelector('#ed-end').value});
    const rules = existing ? configReplaceRule(state.automations.rules, rule) : [...state.automations.rules, rule];
    return {...state.automations, rules};
  };
  editor.querySelector('#save-rule-btn').addEventListener('click', async () => {
    if (await saveAutomations(draftConfig())) close();
  });
  editor.querySelector('#preview-rule-btn').addEventListener('click', async () => {
    const response = await fetch('/api/automations/preview', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({...draftConfig(), enabled:true})});
    const data = await response.json();
    const result = editor.querySelector('#preview-result');
    if (!response.ok) { result.textContent = data.error || 'Cannot preview this rule'; return; }
    result.textContent = data.calendar_loaded ? `Now: ${data.decision.mode.replaceAll('_',' ')} · ${data.decision.reason}` : `Now: ${data.decision.mode.replaceAll('_',' ')} · calendar not loaded`;
  });
}

function configReplaceRule(rules, rule) { return rules.map(r => r.id === rule.id ? rule : r); }

// ── Network ───────────────────────────────────────────────────────────────

async function loadNetworkInfo() {
  const [status, sys, cfg] = await Promise.all([
    apiFetch('/api/status'),
    apiFetch('/api/system'),
    apiFetch('/api/config'),
  ]);

  const rows = [
    { key: 'LAN IP',        val: sys?.ip || '—' },
    { key: 'WIFI SSID',     val: cfg?.wifi_ssid || '(none)' },
    { key: 'PROVISIONED',   val: cfg?.provisioning_complete
        ? badge('YES', 'ok') : badge('NO', 'warn') },
    { key: 'STUB MODE',     val: status?.stub
        ? badge('YES — no LED hardware', 'warn')
        : badge('NO — hardware active', 'ok') },
    { key: 'UPTIME',        val: sys?.uptime || '—' },
    { key: 'API VERSION',   val: status?.version ? `pitwall/${status.version}` : '—' },
  ];

  document.getElementById('network-info').innerHTML =
    rows.map(r =>
      `<div class="network-row">
         <span class="network-key">${r.key}</span>
         <span class="network-val">${r.val}</span>
       </div>`
    ).join('');
}

function badge(text, cls) {
  return `<span class="badge badge-${cls}">${text}</span>`;
}

// ── Navigation ────────────────────────────────────────────────────────────

function switchSection(name) {
  const section = name.split('/')[0];
  if (!document.getElementById('section-' + section)) return;
  document.querySelectorAll('.nav-item').forEach(el => {
    el.classList.toggle('active', el.dataset.section === section);
  });
  document.querySelectorAll('.section').forEach(el => {
    el.classList.toggle('active', el.id === 'section-' + section);
  });
  state.activeSection = section;
  if (location.hash !== '#' + name) history.replaceState(null, '', '#' + name);

  switch (section) {
    case 'overview':        pollSystem(); updateOverviewStats(); break;
    case 'display':        loadModules().then(loadModuleConfig); break;
    case 'automations':    loadModules().then(loadAutomations).then(() => { if (name === 'automations/new') openRuleEditor(); }); break;
    case 'device':         loadGlobalConfig(); loadNetworkInfo(); break;
  }
}

// ── Preview toggle ────────────────────────────────────────────────────────

function togglePreview() {
  state.previewOpen = !state.previewOpen;

  document.getElementById('layout').classList.toggle('preview-open', state.previewOpen);
  document.getElementById('preview-btn').classList.toggle('active', state.previewOpen);

  const img = document.getElementById('preview-img');
  img.src = state.previewOpen ? '/preview/stream' : '';
}

// ── Top-bar controls ──────────────────────────────────────────────────────

async function togglePower() {
  const newState = !state.status.power;
  await apiPost('/api/power', { on: newState });
  await pollStatus();
}

function initBrightnessSlider() {
  const slider = document.getElementById('brightness-slider');
  const label  = document.getElementById('brightness-val');

  slider.addEventListener('mousedown',  () => { state.sliderDragging = true; });
  slider.addEventListener('touchstart', () => { state.sliderDragging = true; });
  slider.addEventListener('input', () => { label.textContent = slider.value; });

  const commit = async () => {
    state.sliderDragging = false;
    const val = parseInt(slider.value);
    label.textContent = val;
    await apiPost('/api/brightness', { brightness: val });
  };
  slider.addEventListener('mouseup',  commit);
  slider.addEventListener('touchend', commit);
}

// ── Helpers ───────────────────────────────────────────────────────────────

function makeBtn(text, onClick) {
  const btn = document.createElement('button');
  btn.className   = 'btn-save';
  btn.textContent = text;
  btn.addEventListener('click', onClick);
  return btn;
}

function flashSaved(btn) {
  btn.classList.add('saved');
  btn.textContent = 'SAVED';
  setTimeout(() => {
    btn.classList.remove('saved');
    btn.textContent = 'SAVE';
  }, 2000);
}

function flashFailed(btn) {
  btn.classList.remove('saved');
  btn.textContent = 'SAVE FAILED';
  setTimeout(() => { btn.textContent = 'SAVE'; }, 2000);
}

// ── Init ──────────────────────────────────────────────────────────────────

function init() {
  // Sidebar navigation
  document.querySelectorAll('.nav-item').forEach(el => {
    el.addEventListener('click', () => switchSection(el.dataset.section));
  });

  // Top-bar controls
  document.getElementById('power-btn').addEventListener('click', togglePower);
  document.getElementById('preview-btn').addEventListener('click', togglePreview);
  initBrightnessSlider();

  // Module-settings select
  document.getElementById('mod-cfg-select').addEventListener('change', loadModuleConfig);

  // Initial load
  document.getElementById('overview-display-btn').addEventListener('click', () => switchSection('display'));
  document.getElementById('new-rule-btn').addEventListener('click', () => openRuleEditor());
  document.getElementById('automations-enabled').addEventListener('change', e => saveAutomations({...state.automations, enabled:e.target.checked}));
  document.getElementById('f1-preset-btn').addEventListener('click', () => saveAutomations({enabled:true, rules:[...state.automations.rules, ...state.f1Preset.filter(p => !state.automations.rules.some(r => r.id === p.id))]}));
  pollStatus();
  pollSystem();
  loadModules();
  if (location.hash) switchSection(location.hash.slice(1));

  // Polling
  setInterval(pollStatus, 2000);
  setInterval(pollSystem, 12000);
}

document.addEventListener('DOMContentLoaded', init);
