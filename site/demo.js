/* Interactive demo on the home page. Everything here is simulated in the browser; no data leaves the page. */
(function () {
  var root = document.getElementById('demo');
  if (!root) return;
  var reduce = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
  function h(tag, attrs, kids) {
    var n = document.createElement(tag);
    for (var k in (attrs || {})) { if (k === 'class') n.className = attrs[k]; else if (k === 'text') n.textContent = attrs[k]; else n.setAttribute(k, attrs[k]); }
    (kids || []).forEach(function (c) { if (c) n.appendChild(typeof c === 'string' ? document.createTextNode(c) : c); });
    return n;
  }
  var PCS = [
    { id: 'a', name: 'ACCOUNTS-02', kind: 'HP EliteDesk 800', os: 'Windows 11', cpu: 38, mem: 69, disk: 52, score: 92 },
    { id: 'b', name: 'BACKUP-NAS-PI', kind: 'Raspberry Pi 5', os: 'Linux', cpu: 5, mem: 13, disk: 41, score: 100 },
    { id: 'c', name: 'DANA-LAPTOP', kind: 'ThinkPad T14', os: 'Windows 11', cpu: 0, mem: 0, disk: 60, score: 94, off: true },
    { id: 'd', name: 'DESIGN-MBP', kind: 'MacBook Pro 16', os: 'macOS 14', cpu: 63, mem: 66, disk: 71, score: 94 },
    { id: 'e', name: 'MEETING-ROOM', kind: 'Intel NUC 12', os: 'Windows 11', cpu: 7, mem: 38, disk: 33, score: 90 },
    { id: 'f', name: 'RECEPTION-01', kind: 'Dell OptiPlex', os: 'Windows 10', cpu: 14, mem: 38, disk: 47, score: 100 },
    { id: 'g', name: 'STUDIO-IMAC', kind: 'iMac 24-inch', os: 'macOS 14', cpu: 22, mem: 56, disk: 58, score: 100 },
    { id: 'w', name: 'WAREHOUSE-PC', kind: 'Lenovo ThinkCentre', os: 'Windows 11', cpu: 91, mem: 88, disk: 87, score: 89, warn: true }
  ];
  var FINDINGS = [
    { id: 1, sev: 'High', text: 'Windows Firewall is off', pc: 'DESIGN-MBP', gain: 3, act: 'Fix' },
    { id: 2, sev: 'High', text: 'SMBv1 is enabled', pc: 'ACCOUNTS-02', gain: 2, act: 'Fix' },
    { id: 3, sev: 'Medium', text: 'Chrome is out of date, and one of its flaws is being actively exploited', pc: '3 PCs', gain: 2, act: 'Update' },
    { id: 4, sev: 'Medium', text: 'Disk encryption is off', pc: 'RECEPTION-01', gain: 1, act: 'Fix' }
  ];
  var APPS = [['G', 'Google Chrome', '#4c8bf5'], ['M', 'Mozilla Firefox', '#e8743b'], ['Z', 'Zoom', '#2d8cff'], ['7', '7-Zip', '#3a9b6e'], ['V', 'VS Code', '#2f80c9'], ['S', 'Slack', '#a24c8f'], ['T', 'Teams', '#6a5acd'], ['B', 'Brave', '#e0602d']];
  var score = 94, toastT;

  var toast = h('div', { class: 'd-toast', role: 'status', 'aria-live': 'polite' });
  function say(t) { toast.textContent = t; toast.classList.add('on'); clearTimeout(toastT); toastT = setTimeout(function () { toast.classList.remove('on'); }, 2400); }

  /* ---- Fleet ---- */
  var sel = null, rows = {}, detail = h('div', { class: 'd-detail', 'aria-live': 'polite' });
  var list = h('div', { class: 'd-list', role: 'list' });
  function bar(v) { var b = h('span', { class: 'd-bar' }, [h('i')]); setBar(b, v); return b; }
  function setBar(b, v) { b.firstChild.style.width = v + '%'; b.className = 'd-bar' + (v >= 85 ? ' bad' : v >= 70 ? ' warn' : ''); }
  PCS.forEach(function (p) {
    var r = h('button', { class: 'd-row' + (p.off ? ' off' : ''), type: 'button', role: 'listitem', 'data-id': p.id }, [
      h('span', { class: 'd-dot' }), h('span', { class: 'd-name', text: p.name }),
      p.off ? h('span', { class: 'd-offtxt', text: 'Offline' }) : h('span', { class: 'd-meters' }, [bar(p.cpu), bar(p.mem)]),
      h('span', { class: 'd-score ' + (p.score >= 90 ? 'ok' : 'warn'), text: String(p.score) })]);
    r.addEventListener('click', function () { select(p.id); });
    rows[p.id] = r; list.appendChild(r);
  });
  function meter(label, v, unit) {
    var b = bar(v);
    return h('div', { class: 'd-meter' }, [h('span', { class: 'd-ml', text: label }), h('strong', { text: v + '%' }), b, h('span', { class: 'd-mu', text: unit })]);
  }
  function select(id) {
    sel = id; var p = PCS.filter(function (x) { return x.id === id; })[0];
    for (var k in rows) rows[k].classList.toggle('sel', k === id);
    var kids = [h('div', { class: 'd-dh' }, [h('div', {}, [h('strong', { text: p.name }), h('small', { text: p.kind + ' · ' + p.os })]),
      h('button', { class: 'd-x', type: 'button', 'aria-label': 'Close', text: '×' })])];
    kids[0].lastChild.addEventListener('click', function () { sel = null; detail.className = 'd-detail'; detail.textContent = ''; for (var k in rows) rows[k].classList.remove('sel'); });
    if (p.off) {
      kids.push(h('p', { class: 'd-msg', text: 'This PC has been offline for 5 hours. Wake-on-LAN can start it from another PC on the same network.' }), btn('Wake it', 'Wake-on-LAN sent to ' + p.name));
    } else {
      kids.push(h('div', { class: 'd-meters4', 'data-m': '1' }, [meter('Processor', p.cpu, 'in use now'), meter('Memory', p.mem, 'in use'), meter('Drive C:', p.disk, 'full')]));
      if (p.warn) {
        var fix = h('div', { class: 'd-fix' }, [h('strong', { text: 'C: has 30 GB free (13%)' }), h('span', { text: 'Clearing temporary files usually frees several GB.' })]);
        var fb = h('button', { class: 'd-btn primary', type: 'button', text: 'Clean up temp files' });
        fb.addEventListener('click', function () {
          fb.disabled = true; fb.textContent = 'Cleaning…';
          setTimeout(function () { p.disk = 61; p.warn = false; fb.textContent = 'Done, 9.4 GB freed'; fb.classList.add('done'); say('Freed 9.4 GB on ' + p.name); select(id); }, 1100);
        });
        fix.appendChild(fb); kids.push(fix);
      }
      kids.push(h('div', { class: 'd-actions' }, [btn('Scan now', 'Security scan started on ' + p.name), btn('Open remote screen', 'Remote screen opens in its own tab'), btn('Restart', 'Restart sent to ' + p.name)]));
    }
    detail.className = 'd-detail on'; detail.textContent = ''; kids.forEach(function (c) { detail.appendChild(c); });
  }
  function btn(t, msg) { var b = h('button', { class: 'd-btn', type: 'button', text: t }); b.addEventListener('click', function () { say(msg); }); return b; }
  function tick() {
    PCS.forEach(function (p) {
      if (p.off) return;
      p.cpu = Math.max(2, Math.min(97, p.cpu + Math.round((Math.random() - .5) * (p.warn ? 6 : 12))));
      p.mem = Math.max(8, Math.min(95, p.mem + Math.round((Math.random() - .5) * 3)));
      var r = rows[p.id], m = r.querySelectorAll('.d-bar'); setBar(m[0], p.cpu); setBar(m[1], p.mem);
    });
    if (sel) { var p = PCS.filter(function (x) { return x.id === sel; })[0]; var ms = detail.querySelectorAll('.d-meter'); if (p && !p.off && ms.length) { [p.cpu, p.mem, p.disk].forEach(function (v, i) { setBar(ms[i].querySelector('.d-bar'), v); ms[i].querySelector('strong').textContent = v + '%'; }); } }
  }
  var fleet = h('div', { class: 'd-fleet' }, [list, detail]);

  /* ---- Security ---- */
  var scoreNum = h('strong', { class: 'd-bignum', text: String(score) });
  var secList = h('ul', { class: 'd-findings' });
  FINDINGS.forEach(function (f) {
    var b = h('button', { class: 'd-btn primary', type: 'button', text: f.act });
    var li = h('li', {}, [h('span', { class: 'd-sev ' + f.sev.toLowerCase(), text: f.sev }), h('span', { class: 'd-ft' }, [h('b', { text: f.text }), h('small', { text: f.pc })]), b]);
    b.addEventListener('click', function () {
      b.disabled = true; b.textContent = 'Working…';
      setTimeout(function () { b.textContent = 'Fixed'; b.classList.add('done'); li.classList.add('fixed'); bump(f.gain); say(f.act === 'Update' ? 'Chrome updated on 3 PCs' : 'Fixed: ' + f.text.toLowerCase()); }, 900);
    });
    secList.appendChild(li);
  });
  function bump(n) { var to = Math.min(100, score + n), from = score; score = to; var t0 = performance.now(); (function step(t) { var k = Math.min(1, (t - t0) / 500); scoreNum.textContent = String(Math.round(from + (to - from) * k)); if (k < 1 && !reduce) requestAnimationFrame(step); else scoreNum.textContent = String(to); })(t0); }
  var sec = h('div', { class: 'd-sec' }, [h('div', { class: 'd-scorebox' }, [h('span', { text: 'Fleet security score' }), scoreNum, h('small', { text: '8 PCs scanned' })]), secList]);

  /* ---- App store ---- */
  var picked = {}, tiles = h('div', { class: 'd-tiles' }), go = h('button', { class: 'd-btn primary', type: 'button', text: 'Pick some apps', disabled: 'disabled' });
  var prog = h('div', { class: 'd-prog' });
  function updateGo() { var n = Object.keys(picked).length; go.disabled = !n; go.textContent = n ? 'Install ' + n + (n === 1 ? ' app' : ' apps') + ' on 7 PCs' : 'Pick some apps'; }
  APPS.forEach(function (a) {
    var t = h('button', { class: 'd-tile', type: 'button', 'aria-pressed': 'false' }, [h('span', { class: 'd-logo', style: 'background:' + a[2], text: a[0] }), h('span', { text: a[1] })]);
    t.addEventListener('click', function () { var on = !picked[a[1]]; if (on) picked[a[1]] = 1; else delete picked[a[1]]; t.setAttribute('aria-pressed', on); t.classList.toggle('sel', on); updateGo(); });
    tiles.appendChild(t);
  });
  go.addEventListener('click', function () {
    go.disabled = true; go.textContent = 'Installing…'; prog.textContent = ''; prog.classList.add('on');
    var names = PCS.filter(function (p) { return !p.off; });
    names.forEach(function (p, i) {
      var f = h('i'), row = h('div', { class: 'd-pr' }, [h('span', { text: p.name }), h('span', { class: 'd-pbar' }, [f]), h('em', { text: '…' })]); prog.appendChild(row);
      var dur = 900 + i * 380, t0 = performance.now();
      (function step(t) { var k = Math.min(1, (t - t0) / dur); f.style.width = (k * 100) + '%'; if (k < 1 && !reduce) requestAnimationFrame(step); else { f.style.width = '100%'; row.classList.add('ok'); row.lastChild.textContent = 'Installed'; if (i === names.length - 1) { go.textContent = 'Done. Pick more apps'; go.disabled = false; say('Installed on ' + names.length + ' PCs'); picked = {}; [].forEach.call(tiles.children, function (x) { x.classList.remove('sel'); x.setAttribute('aria-pressed', 'false'); }); go.onclick = function () { prog.classList.remove('on'); prog.textContent = ''; go.onclick = null; updateGo(); }; } } })(t0);
    });
  });
  var store = h('div', { class: 'd-store' }, [h('div', { class: 'd-sl' }, [tiles, go]), prog]);

  /* ---- Frame ---- */
  var panels = { fleet: fleet, security: sec, store: store }, tabsEl = h('div', { class: 'd-tabs', role: 'tablist', 'aria-label': 'Demo screens' }), body = h('div', { class: 'd-body' });
  [['fleet', 'PCs'], ['security', 'Security'], ['store', 'App store']].forEach(function (t, i) {
    var b = h('button', { role: 'tab', type: 'button', id: 'dt-' + t[0], 'aria-selected': i ? 'false' : 'true', 'aria-controls': 'dp-' + t[0], text: t[1] });
    b.addEventListener('click', function () { show(t[0]); });
    tabsEl.appendChild(b);
  });
  function show(k) {
    [].forEach.call(tabsEl.children, function (b) { var on = b.id === 'dt-' + k; b.setAttribute('aria-selected', on); });
    for (var n in panels) { panels[n].hidden = n !== k; panels[n].id = 'dp-' + n; panels[n].setAttribute('role', 'tabpanel'); }
  }
  for (var n in panels) body.appendChild(panels[n]);
  root.textContent = '';
  root.appendChild(h('div', { class: 'd-top' }, [h('span', { class: 'd-dots', 'aria-hidden': 'true' }, [h('i'), h('i'), h('i')]), tabsEl, h('span', { class: 'd-note', text: 'Demo, simulated data' })]));
  root.appendChild(body); root.appendChild(toast);
  show('fleet'); select('w');
  if (!reduce) setInterval(tick, 1100);
  window.helmDemo = { show: show, select: select };
})();
