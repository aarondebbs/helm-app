/* Scroll-linked motion and small live touches. Everything degrades to a still page when the visitor prefers reduced motion. */
(function () {
  var reduce = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
  var vh = function () { return window.innerHeight || 800; };
  var clamp = function (v, a, b) { return Math.max(a, Math.min(b, v)); };

  /* header gets a hairline once the page moves */
  var top = document.querySelector('.top');

  /* big screenshot: tilts back and grows into place as it scrolls in */
  var scaleEls = [].slice.call(document.querySelectorAll('[data-scale]'));
  /* story: a sticky picture that follows the steps */
  var stories = [].slice.call(document.querySelectorAll('.story')).map(function (s) {
    return { el: s, steps: [].slice.call(s.querySelectorAll('.step')), layers: [].slice.call(s.querySelectorAll('.layer')), dots: [].slice.call(s.querySelectorAll('.dots i')), cur: 0 };
  });

  function frame() {
    if (top) top.classList.toggle('scrolled', window.scrollY > 8);
    var H = vh();
    scaleEls.forEach(function (el) {
      var r = el.getBoundingClientRect();
      var p = reduce ? 1 : clamp(1 - (r.top - H * 0.12) / (H * 0.75), 0, 1);
      var e = 1 - Math.pow(1 - p, 3);
      el.style.transform = 'perspective(1600px) rotateX(' + ((1 - e) * 14).toFixed(2) + 'deg) scale(' + (0.84 + 0.16 * e).toFixed(4) + ')';
      el.style.opacity = (0.35 + 0.65 * e).toFixed(3);
    });
    stories.forEach(function (st) {
      var mid = H * 0.5, best = 0, bd = 1e9;
      st.steps.forEach(function (s, i) { var r = s.getBoundingClientRect(), d = Math.abs(r.top + r.height / 2 - mid); if (d < bd) { bd = d; best = i; } });
      if (best !== st.cur) {
        st.cur = best;
        st.steps.forEach(function (s, i) { s.classList.toggle('on', i === best); });
        st.layers.forEach(function (s, i) { s.classList.toggle('on', i === best); if (i === best && s.loading === 'lazy') s.loading = 'eager'; });
        st.dots.forEach(function (s, i) { s.classList.toggle('on', i === best); });
      }
    });
  }
  var ticking = false;
  function onScroll() { if (ticking) return; ticking = true; requestAnimationFrame(function () { ticking = false; frame(); }); }
  window.addEventListener('scroll', onScroll, { passive: true });
  window.addEventListener('resize', onScroll);
  frame();

  /* clips play only while on screen, and only the visible one */
  var vids = [].slice.call(document.querySelectorAll('video'));
  var onScreen = new Set();
  function sync() { vids.forEach(function (v) { var hidden = v.closest('[hidden]'); if (!hidden && onScreen.has(v) && !reduce) { v.play().catch(function () {}); } else { v.pause(); } }); }
  if (vids.length) {
    if (reduce || !('IntersectionObserver' in window)) { vids.forEach(function (v) { v.controls = true; v.preload = 'metadata'; }); }
    else {
      var io = new IntersectionObserver(function (es) { es.forEach(function (e) { if (e.isIntersecting) onScreen.add(e.target); else onScreen.delete(e.target); }); sync(); }, { threshold: 0.35 });
      vids.forEach(function (v) { io.observe(v); });
    }
  }
  [].forEach.call(document.querySelectorAll('.vtabs'), function (tabs) {
    var btns = [].slice.call(tabs.querySelectorAll('[role=tab]'));
    function pick(b) { btns.forEach(function (x) { var on = x === b; x.setAttribute('aria-selected', on); x.tabIndex = on ? 0 : -1; var p = document.getElementById(x.getAttribute('aria-controls')); if (p) { p.hidden = !on; if (on) { var v = p.querySelector('video'); if (v) { v.preload = 'auto'; v.currentTime = 0; } } } }); setTimeout(sync, 30); }
    btns.forEach(function (b, i) { b.addEventListener('click', function () { pick(b); }); b.addEventListener('keydown', function (e) { var n = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0; if (!n) return; var t = btns[(i + n + btns.length) % btns.length]; t.focus(); pick(t); }); });
  });

  /* hero map: scores drift, and now and then one PC goes red and is fixed */
  var cells = [].slice.call(document.querySelectorAll('.cells .cell:not(.off)'));
  var NAMES = ['ACCOUNTS-02', 'BACKUP-NAS-PI', 'DESIGN-MBP', 'MEETING-ROOM', 'RECEPTION-01', 'STUDIO-IMAC', 'WAREHOUSE-PC', 'FRONT-DESK', 'LAB-07', 'SALES-LAPTOP', 'HR-01', 'KIOSK-3', 'DEV-MBP', 'PRINT-SRV', 'CAFE-PC', 'STOCK-02'];
  var cellsBox = document.querySelector('.cells');
  if (cellsBox) {
    var tip = document.createElement('div'); tip.className = 'celltip'; tip.setAttribute('aria-hidden', 'true'); cellsBox.parentNode.appendChild(tip);
    [].forEach.call(cellsBox.children, function (c, i) { c.dataset.n = NAMES[i % NAMES.length] + (i >= NAMES.length ? '-' + (1 + Math.floor(i / NAMES.length)) : ''); });
    cellsBox.addEventListener('mousemove', function (e) {
      var c = e.target.closest('.cell'); if (!c) { tip.classList.remove('on'); return; }
      var rb = cellsBox.parentNode.getBoundingClientRect(), rc = c.getBoundingClientRect();
      tip.textContent = c.dataset.n + (c.classList.contains('off') ? ': offline' : ': score ' + c.textContent);
      tip.style.left = (rc.left - rb.left + rc.width / 2) + 'px'; tip.style.top = (rc.top - rb.top - 6) + 'px'; tip.classList.add('on');
    });
    cellsBox.addEventListener('mouseleave', function () { tip.classList.remove('on'); });
    function cls(c, s) { c.textContent = s; c.className = 'cell ' + (s >= 90 ? 'ok' : s >= 80 ? 'warn' : 'bad'); }
    if (!reduce) {
      setInterval(function () {
        var c = cells[Math.floor(Math.random() * cells.length)]; if (!c || c.classList.contains('hot')) return;
        var s = parseInt(c.textContent, 10) || 95;
        if (Math.random() < 0.28) {
          c.classList.add('hot'); var back = Math.min(100, s + 6 + Math.floor(Math.random() * 5));
          cls(c, 72 + Math.floor(Math.random() * 6)); c.classList.add('hot', 'pulse');
          setTimeout(function () { c.classList.remove('pulse'); cls(c, back); c.classList.remove('hot'); c.classList.add('fixed'); setTimeout(function () { c.classList.remove('fixed'); }, 900); }, 2400);
        } else { cls(c, clamp(s + (Math.random() < 0.5 ? -1 : 1) * (1 + Math.floor(Math.random() * 3)), 86, 100)); }
      }, 1300);
    }
  }
})();
