/* "Make it yours": a live preview of the console's appearance choices. Colours match Settings, Appearance. */
(function () {
  var pv = document.getElementById('pv'); if (!pv) return;
  var ACC = {
    teal: { n: 'Teal', l: ['#0d7a70', '#dcf1ee', '#ffffff'], d: ['#5fd0c4', '#11302e', '#04201c'] },
    blue: { n: 'Blue', l: ['#2563c9', '#e0eafa', '#ffffff'], d: ['#7aa7ff', '#14233f', '#06142e'] },
    violet: { n: 'Violet', l: ['#6d4fd6', '#ece7fb', '#ffffff'], d: ['#a89bff', '#1f1a3d', '#10092e'] },
    rose: { n: 'Rose', l: ['#c2305a', '#fbe6ec', '#ffffff'], d: ['#ff8aa8', '#3a1520', '#2e0612'] },
    amber: { n: 'Amber', l: ['#a8620a', '#f9edd8', '#ffffff'], d: ['#f2b84b', '#352509', '#2a1a00'] },
    green: { n: 'Green', l: ['#1f7a3d', '#dff3e5', '#ffffff'], d: ['#6fd68b', '#12301c', '#04200e'] },
    graphite: { n: 'Graphite', l: ['#3d4a52', '#e6eaec', '#ffffff'], d: ['#b8c7d0', '#222b31', '#10181c'] }
  };
  var LOOKS = {
    helm: { n: 'Helm', mode: 'dark', accent: 'teal', density: 'comfortable', shape: 'round' },
    daylight: { n: 'Daylight', mode: 'light', accent: 'blue', density: 'comfortable', shape: 'round' },
    ledger: { n: 'Ledger', mode: 'light', accent: 'graphite', density: 'compact', shape: 'sharp' },
    watch: { n: 'Night watch', mode: 'dark', accent: 'amber', density: 'compact', shape: 'sharp' }
  };
  var BASE = {
    dark: { bg: '#0a0e13', panel: '#11171e', side: '#0d1218', text: '#e8eef0', muted: '#8798a0', line: '#1d262f' },
    light: { bg: '#f0f4f4', panel: '#ffffff', side: '#ffffff', text: '#17201e', muted: '#66756f', line: '#dae1de' }
  };
  var st = { look: 'helm', mode: 'dark', accent: 'teal', density: 'comfortable', shape: 'round' };
  var $ = function (s) { return document.querySelector('[data-ctl="' + s + '"]'); };
  function btn(parent, label, key, val, extra) {
    var b = document.createElement('button'); b.type = 'button'; b.textContent = extra && extra.swatch ? '' : label; b.setAttribute('aria-pressed', 'false'); b.dataset.key = key; b.dataset.val = val;
    if (extra && extra.swatch) { b.className = 'sw'; b.setAttribute('aria-label', label); b.title = label; b.style.setProperty('--c', extra.swatch); }
    b.addEventListener('click', function () { if (key === 'look') { var l = LOOKS[val]; st.look = val; st.mode = l.mode; st.accent = l.accent; st.density = l.density; st.shape = l.shape; } else { st[key] = val; st.look = ''; } apply(); });
    parent.appendChild(b);
  }
  Object.keys(LOOKS).forEach(function (k) { btn($('look'), LOOKS[k].n, 'look', k); });
  Object.keys(ACC).forEach(function (k) { btn($('accent'), ACC[k].n, 'accent', k, { swatch: ACC[k].d[0] }); });
  [['dark', 'Dark'], ['light', 'Light']].forEach(function (x) { btn($('mode'), x[1], 'mode', x[0]); });
  [['comfortable', 'Comfortable'], ['compact', 'Compact']].forEach(function (x) { btn($('density'), x[1], 'density', x[0]); });
  [['round', 'Round'], ['sharp', 'Sharp']].forEach(function (x) { btn($('shape'), x[1], 'shape', x[0]); });
  function apply() {
    var b = BASE[st.mode], a = ACC[st.accent][st.mode === 'dark' ? 'd' : 'l'], s = pv.style;
    s.setProperty('--pv-bg', b.bg); s.setProperty('--pv-panel', b.panel); s.setProperty('--pv-side', b.side); s.setProperty('--pv-text', b.text); s.setProperty('--pv-muted', b.muted); s.setProperty('--pv-line', b.line);
    s.setProperty('--pv-accent', a[0]); s.setProperty('--pv-soft', a[1]); s.setProperty('--pv-ink', a[2]);
    s.setProperty('--pv-r', st.shape === 'round' ? '12px' : '2px'); s.setProperty('--pv-r2', st.shape === 'round' ? '16px' : '4px');
    s.setProperty('--pv-pad', st.density === 'compact' ? '6px' : '12px'); s.setProperty('--pv-fs', st.density === 'compact' ? '12.5px' : '14px');
    [].forEach.call(document.querySelectorAll('.controls button'), function (x) { var k = x.dataset.key; x.setAttribute('aria-pressed', String(st[k] === x.dataset.val)); });
  }
  var inp = document.getElementById('brandname'), nm = document.getElementById('pv-name'), lg = document.getElementById('pv-logo');
  inp.addEventListener('input', function () { var v = inp.value.trim() || 'Helm'; nm.textContent = v; lg.textContent = v.charAt(0).toUpperCase(); });
  apply();
})();
