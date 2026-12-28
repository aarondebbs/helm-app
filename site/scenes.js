/* The scenes of the home page, cut like the film. A scene stays on the screen while the page scrolls under it, and moves on at the
   points in data-scene, counted in screens from where it fills the window. Reaching point 3 gives it the classes s1, s2 and s3;
   things inside with data-on and data-off come and go with those points. data-steps names the step that each point leads to, and after
   them the last step; the steps in between play by themselves, one every data-play milliseconds. style.css does the moving. Without html.motion
   (reduced motion, or no JavaScript) every scene is an ordinary part of the page with everything in it. */
(function () {
  var root = document.documentElement; if (!root.classList.contains('motion')) return;
  var list = function (p, s) { return [].slice.call(p.querySelectorAll(s)); };
  var scenes = list(document, '[data-scene]').map(function (el) {
    var at = el.dataset.scene.split(',').map(Number), to = el.dataset.steps ? el.dataset.steps.split(',').map(Number) : at.map(function (x, i) { return i + 1; }).concat(at.length);
    return { el: el, at: at, to: to, last: to[to.length - 1], ms: +el.dataset.play || 0, base: -1, timer: 0, parts: list(el, '[data-on]').map(function (e) { return { e: e, on: +e.dataset.on, off: +(e.dataset.off || 99) }; }), step: -1, p: 0 };
  });
  function score(el) {
    var n = el.querySelector('[data-count]'); if (!n) return;
    var a = +n.dataset.from, b = +n.dataset.count, at = +n.dataset.at, start = 0, run = 0, text = n.textContent;
    return function (step) {
      var id = ++run; start = 0; if (step < at) { n.textContent = a; return; } if (n.textContent === text && step > at) return;
      requestAnimationFrame(function f(now) { if (id !== run) return; start = start || now; var k = Math.min(1, Math.max(0, (now - start - 350) / 1100)); n.textContent = Math.round(a + (b - a) * (1 - Math.pow(1 - k, 3))); if (k < 1) requestAnimationFrame(f); });
    };
  }
  scenes.forEach(function (s) { s.count = score(s.el); });
  function set(s, step) {
    s.step = step;
    for (var i = 1; i <= s.last; i++) s.el.classList.toggle('s' + i, i <= step);
    s.parts.forEach(function (q) { q.e.classList.toggle('on', step >= q.on); q.e.classList.toggle('off', step >= q.off); });
    if (s.count) s.count(step);
  }
  function play(s, up) { // on to the step before the next point
    clearTimeout(s.timer); if (s.step >= up) return;
    s.timer = setTimeout(function () { set(s, s.step + 1); play(s, up); }, s.ms);
  }
  var pin = document.querySelector('.pin'), tall = function () { return pin.offsetHeight || innerHeight || 800; }; // a full screen: unlike innerHeight it stays the same when a phone's browser hides its bars
  var busy = false, cards = list(document, '.card'), over = [];
  function frame() {
    var H = tall(), moving = false;
    cards.forEach(function (c, i) { // how far the next card has come over this one
      if (!i) return; var k = Math.max(0, Math.min(1, 1 - c.getBoundingClientRect().top / H)).toFixed(3); if (over[i] !== k) { over[i] = k; cards[i - 1].style.setProperty('--over', k); }
    });
    scenes.forEach(function (s) {
      var r = s.el.getBoundingClientRect(), t = -r.top / H, n = s.at.filter(function (x) { return t >= x; }).length;
      if (n !== s.base) {
        var back = n < s.base; s.base = n; clearTimeout(s.timer);
        var step = n ? s.to[n - 1] : 0, up = n === s.at.length ? s.last : n ? s.to[n] - 1 : 0;
        if (r.bottom < 0 || back && step < up) set(s, up); else { set(s, step); play(s, up); }
      }
      if (!s.warm && r.top < H * 2.5) { s.warm = true; list(s.el, 'img').forEach(function (m) { m.loading = 'eager'; if (m.decode) m.decode().catch(function () { /* it draws when it can */ }); }); } // ready before the scene is
      if (r.bottom < H * 0.97 && s.step < s.last) { clearTimeout(s.timer); set(s, s.last); } // it is leaving: show all of it
      if (r.top > H || r.bottom < 0) return;
      var goal = Math.max(0, Math.min(1, (t + 1) / (r.height / H + 1))), d = goal - s.p; // the camera follows the scroll softly
      s.p = Math.abs(d) < 0.0006 ? goal : s.p + d * 0.14; if (s.p !== goal) moving = true;
      s.el.style.setProperty('--p', s.p.toFixed(4));
    });
    if (moving) requestAnimationFrame(frame); else busy = false;
  }
  function on() { if (!busy) { busy = true; requestAnimationFrame(frame); } }
  addEventListener('scroll', on, { passive: true }); addEventListener('resize', on); on();

  var io = new IntersectionObserver(function (es) { es.forEach(function (e) { e.target.classList.toggle('on', e.isIntersecting); }); }, { threshold: 0.4 });
  cards.forEach(function (c) { io.observe(c); });
})();
