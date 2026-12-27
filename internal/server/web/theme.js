'use strict';
/* Applies the saved look (mode, accent, density) before the page paints, to avoid a flash of the wrong theme. */
var HELM_ACCENTS = {
  brass:    { name: 'Brass',    l: ['#8a6200', '#6d4e00', '#f7ecd2', '#ffffff', '#e2c98a'], d: ['#e3b04b', '#f0c262', '#2b2412', '#1a1204', '#5c4a1c'] },
  teal:     { name: 'Teal',     l: ['#0d7a70', '#09605a', '#dcf1ee', '#ffffff', '#a6d8d1'], d: ['#5fd0c4', '#8be4da', '#11302e', '#04201c', '#1e5d57'] },
  blue:     { name: 'Blue',     l: ['#2563c9', '#1c4fa3', '#e0eafa', '#ffffff', '#b3caf0'], d: ['#7aa7ff', '#a3c2ff', '#14233f', '#06142e', '#264a85'] },
  violet:   { name: 'Violet',   l: ['#6d4fd6', '#573eb3', '#ece7fb', '#ffffff', '#cdc1f2'], d: ['#a89bff', '#c4baff', '#1f1a3d', '#10092e', '#40367f'] },
  rose:     { name: 'Rose',     l: ['#c2305a', '#a02449', '#fbe6ec', '#ffffff', '#efb4c5'], d: ['#ff8aa8', '#ffa8be', '#3a1520', '#2e0612', '#7a2d44'] },
  amber:    { name: 'Amber',    l: ['#a8620a', '#874f07', '#f9edd8', '#ffffff', '#e5c58f'], d: ['#f2b84b', '#f7cc78', '#352509', '#2a1a00', '#7a5a1f'] },
  graphite: { name: 'Graphite', l: ['#3d4a52', '#2b363d', '#e6eaec', '#ffffff', '#b9c3c8'], d: ['#b8c7d0', '#d3dee5', '#222b31', '#10181c', '#46555e'] },
  green:    { name: 'Green',    l: ['#1f7a3d', '#176031', '#dff3e5', '#ffffff', '#a9d9b8'], d: ['#6fd68b', '#95e4a8', '#12301c', '#04200e', '#25683a'] },
  lime:     { name: 'Lime',     l: ['#4d7c0f', '#3f6410', '#e9f3d8', '#ffffff', '#c3dd9a'], d: ['#b4e05a', '#c9ec82', '#26300e', '#1a2404', '#587a22'] },
  sky:      { name: 'Sky',      l: ['#0b6fa8', '#095887', '#dcedf8', '#ffffff', '#a8cfe8'], d: ['#6cc4f2', '#96d6f7', '#10293a', '#04202e', '#215b7c'] },
  indigo:   { name: 'Indigo',   l: ['#4338ca', '#352da3', '#e6e5fa', '#ffffff', '#bdb9ef'], d: ['#9a9cff', '#b8baff', '#1c1d44', '#0a0b30', '#3b3e8a'] },
  fuchsia:  { name: 'Fuchsia',  l: ['#a21caf', '#82158d', '#f7e4f9', '#ffffff', '#e2b0e8'], d: ['#f08cf5', '#f5aff8', '#361238', '#2a0630', '#7d2f85'] },
  red:      { name: 'Red',      l: ['#c42b2b', '#a12020', '#fbe5e5', '#ffffff', '#f0b3b3'], d: ['#ff8f8f', '#ffadad', '#3b1616', '#2e0808', '#7e3030'] },
  orange:   { name: 'Orange',   l: ['#b8520a', '#954108', '#fbe9dc', '#ffffff', '#ecc19e'], d: ['#ff9d57', '#ffb783', '#3a2010', '#2a1204', '#80481f'] },
  copper:   { name: 'Copper',   l: ['#8a5a3c', '#6f4830', '#f3e8e0', '#ffffff', '#d9bda8'], d: ['#e0a77f', '#ebbf9f', '#33241a', '#261406', '#7a5539'] },
};
/* Ready-made looks. Each sets all five choices at once; any of them can still be changed afterwards. */
var HELM_LOOKS = {
  helm:     { name: 'Helm',        note: 'The default. Dark navy, brass, rounded.',                mode: 'dark',  accent: 'brass',     density: 'comfortable', shape: 'round', nav: 'ink' },
  daylight: { name: 'Daylight',    note: 'Light and airy for bright rooms.',                       mode: 'light', accent: 'blue',     density: 'comfortable', shape: 'round', nav: 'ink' },
  ledger:   { name: 'Ledger',      note: 'Paper-white, square corners, tight rows. Built for long lists.', mode: 'light', accent: 'graphite', density: 'compact',     shape: 'sharp', nav: 'paper' },
  uptime:   { name: 'Uptime',      note: 'Light with a paper menu and a blue accent. Status strips stand out.', mode: 'light', accent: 'blue',     density: 'comfortable', shape: 'round', nav: 'paper' },
  watch:    { name: 'Night watch', note: 'Low glare, amber signals, small type for a second screen.', mode: 'dark',  accent: 'amber',    density: 'compact',     shape: 'sharp', nav: 'ink' },
};
/* The Christmas look runs from 1 December to 6 January by this device's clock and goes away by itself. */
function helmChristmas(d) { var m = d.getMonth(), day = d.getDate(); return m === 11 || (m === 0 && day <= 6); }
function helmLook() {
  var look = { mode: 'dark', accent: (window.HELM_BRAND_ACCENT && HELM_ACCENTS[window.HELM_BRAND_ACCENT]) ? window.HELM_BRAND_ACCENT : 'brass', density: 'comfortable', shape: 'round', nav: 'ink', motion: 'full', status: 'default', text: 'default', festive: 'on' };
  try {
    var t = JSON.parse(localStorage.getItem('helm.theme')); if (t === 'dark' || t === 'light' || t === 'system') look.mode = t;
    var l = JSON.parse(localStorage.getItem('helm.look')) || {};
    if (HELM_ACCENTS[l.accent]) look.accent = l.accent;
    if (l.density === 'compact' || l.density === 'comfortable') look.density = l.density;
    if (l.shape === 'round' || l.shape === 'sharp' || l.shape === 'soft') look.shape = l.shape;
    if (l.nav === 'ink' || l.nav === 'paper' || l.nav === 'tint') look.nav = l.nav;
    if (l.motion === 'full' || l.motion === 'reduced' || l.motion === 'off') look.motion = l.motion;
    if (l.festive === 'on' || l.festive === 'off') look.festive = l.festive;
    if (l.status === 'default' || l.status === 'safe') look.status = l.status;
    if (l.text === 'small' || l.text === 'default' || l.text === 'large' || l.text === 'larger') look.text = l.text;
  } catch (e) { /* no storage */ }
  return look;
}
function helmApplyLook() {
  var look = helmLook(), root = document.documentElement;
  var dark = look.mode === 'system' ? matchMedia('(prefers-color-scheme: dark)').matches : look.mode === 'dark';
  root.setAttribute('data-theme', dark ? 'dark' : 'light');
  root.setAttribute('data-density', look.density);
  root.setAttribute('data-shape', look.shape);
  root.setAttribute('data-nav', look.nav);
  root.setAttribute('data-motion', look.motion);
  root.setAttribute('data-status', look.status);
  root.setAttribute('data-text', look.text);
  if (look.festive === 'on' && helmChristmas(new Date())) root.setAttribute('data-festive', 'christmas'); else root.removeAttribute('data-festive');
  var v = HELM_ACCENTS[look.accent][dark ? 'd' : 'l'], names = ['--accent', '--accent-hover', '--accent-soft', '--accent-text', '--accent-line'];
  // The side pane is always ink-dark, so it takes the light variant of the accent in both modes.
  root.style.setProperty('--side-accent', HELM_ACCENTS[look.accent].d[0]);
  root.style.setProperty('--side-accent-soft', HELM_ACCENTS[look.accent].d[2]);
  for (var i = 0; i < names.length; i++) {
    if (look.accent === 'brass') root.style.removeProperty(names[i]); else root.style.setProperty(names[i], v[i]);
  }
}
helmApplyLook();
try { matchMedia('(prefers-color-scheme: dark)').addEventListener('change', helmApplyLook); } catch (e) { /* old browser */ }
setInterval(helmApplyLook, 600000); // a console that stays open follows the calendar too
