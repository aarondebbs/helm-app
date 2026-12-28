'use strict';
/* Plans: named bundles of modules and settings, the Plans page, the settings editor used by plans and by single PCs,
   and the plan choice during onboarding. Loaded after modules.js. */

const PLAN_DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
const SECTION_LABEL = { modules: 'Modules', patch: 'Updates', av: 'Antivirus schedule', fixes: 'Automatic fixes', pc: 'PC and agent', self: 'Self management', control: 'USB and programs' };
const USB_MODES = [['allow', 'Allowed'], ['read', 'Read only'], ['block', 'Blocked']];
const hourLabel = i => String(i).padStart(2, '0') + ':00';

const clonePlanSettings = s => JSON.parse(JSON.stringify(s));
function emptyPlanSettings() {
  return {
    patch: { useGlobal: true, enabled: false, days: [], startHour: 3, hours: 4, allowReboot: false, securityOnly: false, programs: false },
    av: { quickDaily: true, fullWeekly: true, from: 1, to: 6, realtime: false },
    fixes: { auto: false, ids: [] },
    pc: { fastStartupOff: false, encrypt: false, hideTray: false, noSupportBtn: false, supportText: '', tellFailing: false },
    self: { enabled: false, mode: 'local', updates: false, fixes: false, threats: false, upkeep: false },
    control: { usb: 'allow', apps: [] },
  };
}

// A settings row: text on the left, a switch on the right.
function setRow(title, hint, control) {
  return h('label', { class: 'setrow' }, h('span', null, h('b', null, title), hint ? h('span', { class: 'muted small-text' }, hint) : null), control);
}

/* The editor for everything a plan decides apart from its modules.
   opt.fixes     the catalogue of one-click fixes, from /api/plans
   opt.modules   () => the module keys of the plan or PC being edited (warns when a step needs a module that is off)
   opt.os        for a single PC: its system, so settings that do nothing there are left out
   opt.perPC     for a single PC: { plan: the plan's own settings, over: Set of sections this PC sets itself }
   Returns { node, get(): settings, over(): the overridden sections }. */
function planSettingsEditor(initial, opt) {
  opt = opt || {};
  const st = clonePlanSettings(Object.assign(emptyPlanSettings(), initial || {}));
  for (const k of Object.keys(emptyPlanSettings())) st[k] = Object.assign(emptyPlanSettings()[k], st[k] || {});
  // the server sends an empty list as null; the editor needs real lists
  st.patch.days = st.patch.days || []; st.fixes.ids = st.fixes.ids || [];
  for (const c of [st.control].concat(opt.perPC ? [opt.perPC.plan.control = opt.perPC.plan.control || {}] : [])) { c.usb = c.usb || 'allow'; c.apps = c.apps || []; }
  const planSet = opt.perPC ? clonePlanSettings(opt.perPC.plan) : null;
  const over = opt.perPC ? new Set(opt.perPC.over) : null;
  const root = h('div', { class: 'stack planedit' });
  const mods = () => (opt.modules ? opt.modules() : ['rmm', 'av', 'edr']);

  // what applies to the PC or plan being edited: its own settings for a section it sets itself, otherwise the plan's
  const effective = () => { const e = {}; for (const k of Object.keys(st)) e[k] = (!over || over.has(k)) ? st[k] : planSet[k]; return e; };
  const section = (key, title, sub, build) => {
    // on a single PC every section either follows the plan or is set for this PC alone
    const own = !over || over.has(key);
    const all = effective();
    const head = h('div', { class: 'row spread' }, h('div', null, h('h3', { style: { margin: 0 } }, title), sub ? h('div', { class: 'muted small-text' }, sub) : null),
      over ? h('label', { class: 'row tight' }, h('span', { class: 'muted small-text' }, 'Different for this PC'),
        toggle(own, v => { if (v) { st[key] = clonePlanSettings(planSet[key]); over.add(key); } else over.delete(key); draw(); })) : null);
    const body = h('fieldset', { class: 'setbody', disabled: !own }, build(all[key], all));
    return h('div', { class: 'panel stack setsec' + (own ? '' : ' inherited') }, head, body);
  };
  const sw = (obj, k, then) => toggle(obj[k], v => { obj[k] = v; if (then) then(v); draw(); });
  const hours = (obj, k) => h('select', { onchange: e => { obj[k] = +e.target.value; } }, Array.from({ length: 24 }, (_, i) => h('option', { value: i, selected: i === obj[k] }, hourLabel(i))));

  const selfOn = d => d.self.enabled && d.self.updates;

  const patchSec = () => section('patch', 'Updates', 'When updates install on their own.', (p, d) => {
    const forced = selfOn(d);
    const rows = [];
    if (forced) rows.push(h('div', { class: 'notice' }, 'Self management installs updates in the window below.'));
    else rows.push(setRow('Follow the server-wide window', 'The window under Settings applies to these PCs.', sw(p, 'useGlobal')));
    if (forced || !p.useGlobal) {
      const dayRow = h('div', { class: 'pills' }, PLAN_DAYS.map((nm, i) => {
        const on = p.days.includes(i);
        return h('button', { type: 'button', class: 'pill' + (on ? ' on' : ''), 'aria-pressed': String(on), onclick: () => { p.days = on ? p.days.filter(x => x !== i) : p.days.concat(i).sort(); draw(); } }, nm);
      }));
      rows.push(
        forced ? null : setRow('Install updates automatically in the window', 'One PC at a time, at most once a day each.', sw(p, 'enabled')),
        h('div', { class: 'field' }, h('span', null, 'Days'), dayRow),
        h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Starts at'), hours(p, 'startHour')),
          h('label', { class: 'field' }, h('span', null, 'Window length'), h('select', { onchange: e => { p.hours = +e.target.value; } }, [1, 2, 3, 4, 5, 6, 8, 10, 12].map(n => h('option', { value: n, selected: n === p.hours }, n + (n === 1 ? ' hour' : ' hours')))))),
        setRow('Only security updates', null, sw(p, 'securityOnly')),
        setRow('Also update programs with known vulnerabilities', null, sw(p, 'programs')),
        setRow('Restart when an update needs it', null, sw(p, 'allowReboot')),
        h('p', { class: 'muted small-text', style: { margin: 0 } }, forced ? 'Times are the PC’s own clock.' : 'Times are the server’s clock.'));
    }
    return rows;
  });

  const avSec = () => section('av', 'Antivirus schedule', 'Scans for PCs without real-time protection, started in quiet hours.', a => [
    setRow('Quick scan every day', null, sw(a, 'quickDaily')),
    setRow('Full scan every week', null, sw(a, 'fullWeekly')),
    h('div', { class: 'row' }, h('label', { class: 'field' }, h('span', null, 'Scans may start from'), hours(a, 'from')), h('label', { class: 'field' }, h('span', null, 'until'), hours(a, 'to'))),
    setRow('Real-time protection on Linux (ClamAV on-access)', 'Uses about 1 GB of memory, so leave it off on small PCs.', sw(a, 'realtime')),
    mods().includes('av') ? null : h('div', { class: 'notice warn' }, 'Antivirus is not part of these modules, so these settings are not used.')]);

  const fixSec = () => section('fixes', 'Automatic fixes', 'Repair failed configuration checks as soon as a scan finds them.', (f, d) => {
    const all = !f.ids.length, cat = opt.fixes || [];
    const list = h('div', { class: 'fixlist' }, cat.map(c => h('label', { class: 'row tight' },
      h('input', { type: 'checkbox', checked: f.ids.includes(c.id), onchange: e => { f.ids = e.target.checked ? f.ids.concat(c.id) : f.ids.filter(x => x !== c.id); } }),
      h('span', null, c.title, h('span', { class: 'muted small-text' }, '  ' + c.os.map(o => ({ windows: 'Windows', linux: 'Linux', darwin: 'macOS' }[o] || o)).join(', '))))));
    const auto = f.auto || (d.self.enabled && d.self.fixes);
    return [
      d.self.enabled && d.self.fixes ? h('div', { class: 'notice' }, 'Self management fixes problems automatically, using the choice below.') : setRow('Fix problems automatically', 'Only the fixed one-click repairs ever run. Never anything that could lock you out.', sw(f, 'auto')),
      auto ? setRow('Allow every fix Helm offers', 'Turn off to pick which fixes may run on their own.', toggle(all, v => { f.ids = v ? [] : cat.map(c => c.id); draw(); })) : null,
      auto && !all ? list : null,
      mods().includes('rmm') ? null : h('div', { class: 'notice warn' }, 'Fixes need the Remote management module.')];
  });

  const pcSec = () => section('pc', 'PC and agent', 'How the PC itself is set up.', p => [
    opt.os && opt.os !== 'windows' ? null : setRow('Turn Windows Fast Startup off', 'Lets Wake-on-LAN wake the PC from a full shutdown. Start-up can be a little slower.', sw(p, 'fastStartupOff')),
    opt.os === 'linux' ? null : setRow('Encrypt the system drive', (opt.os === 'darwin' ? 'Turns on FileVault. The person at the Mac confirms it with their password.' : opt.os ? 'Turns on BitLocker, which starts after the next restart.' : 'Turns on BitLocker or FileVault. Windows starts after the next restart, and on a Mac the person confirms it with their password.') + ' Helm stores the recovery key. Servers are left out.', sw(p, 'encrypt')),
    setRow('Show the Helm icon in the tray', 'The icon next to the clock, with the connection status and the support contact.', toggle(!p.hideTray, v => { p.hideTray = !v; })),
    setRow('Show the Request support button', 'Lets the person at the PC ask you for help.', toggle(!p.noSupportBtn, v => { p.noSupportBtn = !v; })),
    setRow('Tell the person at the PC when a disk is failing', 'A message on the screen asks them to save their work and contact you. You always get the alert yourself.', sw(p, 'tellFailing')),
    h('label', { class: 'field' }, h('span', null, 'Support contact'), h('input', { type: 'text', maxLength: 200, value: p.supportText || '', placeholder: 'e.g. IT desk: it@example.com, ext 4400', oninput: e => { p.supportText = e.target.value; } }))]);

  const selfSec = () => section('self', 'Self management', 'Let the agent take care of the PC on its own.', (s, d) => {
    const m = mods();
    const need = (mod, label) => (s.enabled && !m.includes(mod) ? h('span', { class: 'chip warn' }, 'needs ' + label) : null);
    const rows = [setRow('Agent looks after this PC on its own', 'Updates, fixes, threats and upkeep, reported in the PC’s history.', sw(s, 'enabled'))];
    if (s.enabled) rows.push(
      h('label', { class: 'field' }, h('span', null, 'When the server cannot be reached'),
        h('select', { onchange: e => { s.mode = e.target.value; } },
          h('option', { value: 'local', selected: s.mode === 'local' }, 'Keep working: the agent follows these rules on its own'),
          h('option', { value: 'connected', selected: s.mode === 'connected' }, 'Pause: only act while the PC is connected'))),
      setRow('Install updates and restart', 'Inside the update window (Remote management tab), on the PC’s own clock.', h('span', { class: 'row tight' }, need('rmm', 'Remote management'), sw(s, 'updates'))),
      setRow('Fix security findings', 'Applies the safe one-click fixes as soon as a check fails (list under Automatic fixes).', h('span', { class: 'row tight' }, need('rmm', 'Remote management'), sw(s, 'fixes'))),
      setRow('Handle threats', 'Removes active malware, quarantines what scans find and cuts the PC off the network for 2 hours on a strong sign of an attack.', h('span', { class: 'row tight' }, !m.includes('av') && !m.includes('edr') ? h('span', { class: 'chip warn' }, 'needs Antivirus or Threat detection') : null, sw(s, 'threats'))),
      setRow('Keep apps and services healthy', 'Updates apps, restarts key services that stopped, clears old temporary files. Runs once a night.', h('span', { class: 'row tight' }, need('rmm', 'Remote management'), sw(s, 'upkeep'))),
      h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Runs inside the agent on the PC. An out-of-date agent is updated and fixed from the server instead until it is updated.'));
    return rows;
  });

  const ctlSec = () => section('control', 'USB drives and programs', 'What cannot be used on the PC. Approve single drives, or unlock a PC for a while, on the PC’s own page.', c => {
    const name = h('input', { type: 'text', maxLength: 80, placeholder: opt.os === 'darwin' ? 'e.g. Steam' : opt.os === 'linux' ? 'e.g. steam' : 'e.g. Steam or steam.exe', 'aria-label': 'Program to block' });
    const add = () => { const v = name.value.trim(); if (!v) return; if (!c.apps.some(x => x.toLowerCase() === v.toLowerCase())) c.apps = c.apps.concat(v); draw(); const n = root.querySelector('.appadd input'); if (n) n.focus(); };
    name.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); add(); } });
    return [
      h('div', { class: 'field' }, h('span', null, 'USB drives'), h('div', { class: 'pills' }, USB_MODES.map(([k, l]) => h('button', { type: 'button', class: 'pill' + (c.usb === k ? ' on' : ''), 'aria-pressed': String(c.usb === k), onclick: () => { c.usb = k; draw(); } }, l))),
        h('span', { class: 'hint' }, { allow: 'Every USB drive works.', read: 'Files can be opened and copied from a USB drive, but nothing can be saved to it.', block: 'USB sticks and disks do not open. Keyboards, mice, printers and charging keep working.' }[c.usb])),
      c.usb === 'allow' ? null : h('div', { class: 'notice warn' }, 'This includes USB disks used for backups. Approve those first on the PC’s USB and programs page.'),
      h('div', { class: 'field' }, h('span', null, 'Programs that may not run'),
        c.apps.length ? h('div', { class: 'row tight' }, c.apps.map(a => h('span', { class: 'chip plain' }, a, h('button', { type: 'button', class: 'ghost small', 'aria-label': 'Allow ' + a, title: 'Allow ' + a, onclick: () => { c.apps = c.apps.filter(x => x !== a); draw(); } }, '×')))) : null,
        h('div', { class: 'row appadd' }, name, h('button', { type: 'button', onclick: add }, 'Block')),
        h('span', { class: 'hint' }, 'Helm closes a listed program as soon as it opens and tells the person why. One that is open when you save stays until it is closed.'))];
  });

  const edrInfo = () => h('div', { class: 'panel stack setsec' }, h('h3', { style: { margin: 0 } }, 'Threat detection'),
    h('p', { class: 'muted', style: { margin: 0 } }, 'Watches programs, connections and start-up items, flags what looks suspicious, and can cut a PC off the network with one click. There is nothing to set per plan: isolation releases itself after the time you pick when you isolate a PC.'),
    h('p', { class: 'muted small-text', style: { margin: 0 } }, 'With Self management on, a strong sign of an attack isolates the PC for 2 hours by itself.'));
  const TABS = [['general', 'General'], ['rmm', 'Remote management', 'rmm'], ['av', 'Antivirus', 'av'], ['edr', 'Threat detection', 'edr'], ['control', 'USB and programs'], ['self', 'Self management']];
  let tab = 'general';
  function draw() {
    if (!opt.tabs) { clear(root).append(selfSec(), patchSec(), fixSec(), avSec(), ctlSec(), pcSec()); return; }
    const m = mods(), off = k => { const t = TABS.find(x => x[0] === k); return !!(t[2] && !m.includes(t[2])); };
    if (off(tab)) tab = 'general';
    const bar = h('div', { class: 'plantabs', role: 'tablist' }, TABS.map(([k, label]) => h('button', { type: 'button', role: 'tab', 'aria-selected': String(k === tab), class: k === tab ? 'on' : '', disabled: off(k),
      title: off(k) ? 'Add this module under General to change its settings' : null, onclick: () => { tab = k; draw(); } }, label)));
    const body = tab === 'general' ? [opt.general] : tab === 'rmm' ? [patchSec(), fixSec(), pcSec()] : tab === 'av' ? [avSec()] : tab === 'edr' ? [edrInfo()] : tab === 'control' ? [ctlSec()] : [selfSec()];
    clear(root).append(bar, ...body);
  }
  draw();
  return { node: root, get: () => st, over: () => (over ? [...over] : []), refresh: draw };
}

// ---------- the Plans page ----------
route(/^\/plans$/, viewPlans);
async function viewPlans() {
  const host = h('div', null, h('span', { class: 'spinner' }));
  shell('plans', [pageHead('Plans', 'What each PC gets and how it is looked after. Change a plan and every PC on it follows.', h('button', { class: 'primary', onclick: () => editPlan(null) }, 'New plan')), host]);
  const my = routeToken;
  let data;
  const load = async () => {
    try { data = await api('GET', '/api/plans'); } catch (e) { clear(host).append(h('div', { class: 'notice bad' }, e.message)); return; }
    if (my !== routeToken) return;
    S.fixCatalog = data.fixes;
    draw();
  };
  const summary = p => {
    const s = p.settings, bits = [];
    if (s.self.enabled) bits.push('Self management' + (s.self.mode === 'local' ? ' (works offline)' : ''));
    if (s.patch.enabled && !s.patch.useGlobal) bits.push('updates ' + (s.patch.days || []).map(d => PLAN_DAYS[d]).join(' ') + ' from ' + hourLabel(s.patch.startHour));
    else if (s.patch.useGlobal) bits.push('server-wide update window');
    if (s.fixes.auto || (s.self.enabled && s.self.fixes)) bits.push('automatic fixes');
    const c = s.control || {};
    if (c.usb === 'block' || c.usb === 'read') bits.push('USB drives ' + (c.usb === 'block' ? 'blocked' : 'read only'));
    if ((c.apps || []).length) bits.push(c.apps.length + (c.apps.length === 1 ? ' program' : ' programs') + ' blocked');
    if (s.pc.encrypt) bits.push('disk encryption');
    return bits.join(' · ');
  };
  const card = p => h('div', { class: 'panel stack plancard' + (p.settings.self.enabled ? ' selfplan' : '') },
    h('div', { class: 'row spread' }, h('h3', { style: { margin: 0 } }, p.name), h('span', { class: 'muted small-text' }, p.pcs + (p.pcs === 1 ? ' PC' : ' PCs'))),
    h('div', { class: 'row tight' }, p.modules.map(m => h('span', { class: 'chip plain mod-' + m }, modName(m)))),
    h('p', { class: 'muted', style: { margin: 0 } }, p.desc || ''),
    h('div', { class: 'muted small-text' }, summary(p)),
    h('div', { class: 'row', style: { marginTop: 'auto' } },
      p.builtin ? [h('button', { onclick: () => editPlan(p, 'view') }, 'View settings'), h('button', { class: 'ghost', onclick: () => editPlan(p, 'copy') }, 'Customise')]
        : [h('button', { onclick: () => editPlan(p) }, 'Edit settings'), h('button', { class: 'ghost', onclick: () => editPlan(p, 'copy') }, 'Duplicate'),
          actionButton('Delete', async () => {
            if (!(await confirmDialog('Delete the plan "' + p.name + '"?', 'Delete', true))) return;
            await api('DELETE', '/api/plans/' + p.id); toast('Plan deleted', 'ok'); load();
          }, 'ghost danger')]));
  const draw = () => {
    const mine = data.plans.filter(p => !p.builtin), dflt = data.plans.filter(p => p.builtin);
    clear(host).append(
      h('h2', { class: 'plansec' }, 'Your plans'),
      h('p', { class: 'muted', style: { margin: '0 0 12px' } }, 'Plans you made. Edit one and every PC on it follows.'),
      h('div', { class: 'plangrid' }, mine.map(card), h('button', { class: 'plancard newplan', onclick: () => editPlan(null) }, h('b', null, 'New plan'), h('span', { class: 'muted' }, mine.length ? 'Start from scratch' : 'You have not made a plan yet. Start from scratch, or customise a default one below.'))),
      h('h2', { class: 'plansec' }, 'Default plans'),
      h('p', { class: 'muted', style: { margin: '0 0 12px' } }, 'Ready to use and always the same. To change one, customise a copy.'),
      h('div', { class: 'plangrid' }, dflt.map(card)));
  };

  async function editPlan(p, mode) {
    const view = mode === 'view', copy = mode === 'copy', creating = !p || copy || mode === 'create';
    const name = h('input', { type: 'text', maxLength: 60, value: p ? (copy ? p.name + (p.builtin ? ' (custom)' : ' copy') : p.name) : '', placeholder: 'e.g. Front desk' });
    const desc = h('input', { type: 'text', maxLength: 240, value: p ? p.desc : '', placeholder: 'What this plan is for' });
    const pick = modulePicker(p ? p.modules : ['rmm']);
    const general = h('div', { class: 'stack' },
      h('div', { class: 'row' }, h('label', { class: 'field', style: { flex: 1 } }, h('span', null, 'Name'), name), h('label', { class: 'field', style: { flex: 2 } }, h('span', null, 'Description'), desc)),
      h('h3', { style: { margin: '6px 0 0' } }, 'Modules'), pick.node,
      h('p', { class: 'muted small-text', style: { margin: 0 } }, 'Each module has its own tab for its settings. A tab is greyed out until its module is ticked.'));
    const ed = planSettingsEditor(p ? p.settings : null, { fixes: data.fixes, modules: () => pick.get(), tabs: true, general });
    // the editor re-draws when a module is ticked, so its tabs and warnings stay right
    pick.node.addEventListener('change', () => ed.refresh());
    pick.node.addEventListener('click', () => setTimeout(ed.refresh, 0));
    const body = view ? h('fieldset', { class: 'setbody', style: { border: 0, padding: 0, margin: 0 }, disabled: true }, ed.node) : ed.node;
    const title = view ? 'Default plan: ' + p.name : !creating ? 'Edit plan: ' + p.name : copy ? 'New plan from ' + p.name : 'New plan';
    const res = await modal(title, view ? h('div', { class: 'stack' }, h('div', { class: 'notice' }, 'Default plans are always the same. Customise a copy to change them.'), body) : body,
      view ? [{ label: 'Close', value: false }, { label: 'Customise', value: true, cls: 'primary' }] : [{ label: 'Cancel', value: false }, { label: !creating ? 'Save plan' : 'Create plan', value: true, cls: 'primary' }], { wide: true });
    if (!res) return;
    if (view) { editPlan(p, 'copy'); return; }
    const req = { name: name.value, desc: desc.value, modules: pick.get(), settings: ed.get() };
    try {
      if (!creating) await api('PUT', '/api/plans/' + p.id, req); else await api('POST', '/api/plans', req);
      toast('Plan saved', 'ok'); load();
    } catch (e) { toast(e.message, 'bad'); editPlanAgain(req, p, creating); }
  }
  // keep what was typed when the server refuses it
  async function editPlanAgain(req, p, creating) { const keep = Object.assign({}, p || {}, { name: req.name, desc: req.desc, modules: req.modules, settings: req.settings, builtin: false }); editPlan(keep, creating ? 'create' : undefined); }
  load();
}

// ---------- choosing a plan (onboarding and a PC's Plan tab) ----------
function planPicker(plans, selected, onpick) {
  const wrap = h('div', { class: 'modgrid' });
  const draw = () => clear(wrap).append(plans.map(p => h('label', { class: 'modcard' + (p.id === selected ? ' on' : '') + (p.settings.self.enabled ? ' selfplan' : '') },
    h('input', { type: 'radio', name: 'plan', checked: p.id === selected, onchange: () => { selected = p.id; onpick(p); draw(); } }),
    h('span', { class: 'modname' }, h('b', null, p.name), p.modules.map(modName).join(' + ') === p.name ? null : h('span', { class: 'muted small-text' }, p.modules.map(modName).join(' + '))),
    h('span', { class: 'modtext' }, p.desc || ''), h('span', { class: 'modtick', 'aria-hidden': 'true' }, p.id === selected ? '✓' : ''))));
  draw();
  return wrap;
}

// ---------- activity-log wording for self management ----------
const SELF_KIND = { updates: 'Updates', fixes: 'Fixes', threats: 'Threats', upkeep: 'Upkeep', usb: 'USB drives', apps: 'Programs' };
function selfLogView(log) {
  if (!log || !log.length) return h('p', { class: 'muted', style: { margin: 0 } }, 'Nothing yet. What the agent does on its own shows up here.');
  return h('div', { class: 'work' }, log.slice().reverse().slice(0, 30).map(r => h('div', { class: 'wrow' }, h('span', { class: 'edge', style: { background: r.ok ? 'var(--accent)' : 'var(--bad, #d6504f)' } }),
    h('div', null, h('b', null, SELF_KIND[r.kind] || r.kind), h('div', { class: 'muted small-text' }, r.detail)), h('span', { class: 'muted small-text nowrap' }, fmtAgo(r.at)))));
}
