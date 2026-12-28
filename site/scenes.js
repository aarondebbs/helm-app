/* The scenes of the home page, cut like the film. A scene stays on the screen while the page scrolls under it, and moves on at the
   points in data-scene, counted in screens from where it fills the window. Reaching point 3 gives it the classes s1, s2 and s3;
   things inside with data-on and data-off come and go with those points. style.css does the moving. Without html.motion
   (reduced motion, or no JavaScript) every scene is an ordinary part of the page with everything in it. */
(function () {
  var root = document.documentElement; if (!root.classList.contains('motion')) return;
  var list = function (p, s) { return [].slice.call(p.querySelectorAll(s)); };
  var scenes = list(document, '[data-scene]').map(function (el) {
    return { el: el, at: el.dataset.scene.split(',').map(Number), parts: list(el, '[data-on]').map(function (e) { return { e: e, on: +e.dataset.on, off: +(e.dataset.off || 99) }; }), step: -1, p: 0 };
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
  var busy = false;
  function frame() {
    var H = innerHeight || 800, moving = false;
    scenes.forEach(function (s) {
      var r = s.el.getBoundingClientRect(), t = -r.top / H, step = s.at.filter(function (x) { return t >= x; }).length;
      if (step !== s.step) {
        s.step = step;
        s.at.forEach(function (x, i) { s.el.classList.toggle('s' + (i + 1), i < step); });
        s.parts.forEach(function (q) { q.e.classList.toggle('on', step >= q.on); q.e.classList.toggle('off', step >= q.off); });
        if (s.count) s.count(step);
      }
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
  list(document, '.card').forEach(function (c) { io.observe(c); });
})();
