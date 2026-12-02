/* "Make it yours": a live preview of the console's appearance choices. Colours match Settings, Appearance. */
(function () {
  var pv = document.getElementById('pv'); if (!pv) return;
  var ACC = {
    brass: { n: 'Brass', l: ['#8a6200', '#f7ecd2', '#ffffff'], d: ['#e3b04b', '#2b2412', '#1a1204'] },
    teal: { n: 'Teal', l: ['#8a6200', '#f7ecd2', '#ffffff'], d: ['#e3b04b', '#2b2412', '#1a1204'] },
    blue: { n: 'Blue', l: ['#2563c9', '#e0eafa', '#ffffff'], d: ['#7aa7ff', '#14233f', '#06142e'] },
    violet: { n: 'Violet', l: ['#6d4fd6', '#ece7fb', '#ffffff'], d: ['#a89bff', '#1f1a3d', '#10092e'] },
    rose: { n: 'Rose', l: ['#c2305a', '#fbe6ec', '#ffffff'], d: ['#ff8aa8', '#3a1520', '#2e0612'] },
    amber: { n: 'Amber', l: ['#a8620a', '#f9edd8', '#ffffff'], d: ['#f2b84b', '#352509', '#2a1a00'] },
    green: { n: 'Green', l: ['#1f7a3d', '#dff3e5', '#ffffff'], d: ['#6fd68b', '#12301c', '#04200e'] },
    graphite: { n: 'Graphite', l: ['#3d4a52', '#e6eaec', '#ffffff'], d: ['#b8c7d0', '#222b31', '#10181c'] }
  };
  var LOOKS = {
    helm: { n: 'Helm', mode: 'dark', accent: 'brass', density: 'comfortable', shape: 'round' },
    daylight: { n: 'Daylight', mode: 'light', accent: 'blue', density: 'comfortable', shape: 'round' },
    ledger: { n: 'Ledger', mode: 'light', accent: 'graphite', density: 'compact', shape: 'sharp' },
    watch: { n: 'Night watch', mode: 'dark', accent: 'amber', density: 'compact', shape: 'sharp' }
  };
  var BASE = {
    dark: { bg: '#0b1b2b', panel: '#12263a', side: '#0d2033', text: '#eaf0f6', muted: '#8da2b8', line: '#1f3650' },
    light: { bg: '#f3f6fa', panel: '#ffffff', side: '#ffffff', text: '#0b1b2b', muted: '#66788b', line: '#dbe3ec' }
  };
  var st = { look: 'helm', mode: 'dark', accent: 'brass', density: 'comfortable', shape: 'round' };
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
  apply();
})();
