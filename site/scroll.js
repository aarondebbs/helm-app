/* Motion that follows the scroll. With reduced motion, or without JavaScript, the page is simply still and complete. */
(function () {
  var reduce = matchMedia('(prefers-reduced-motion: reduce)').matches, all = function (s) { return [].slice.call(document.querySelectorAll(s)); };
  var clamp = function (v) { return Math.max(0, Math.min(1, v)); };
  var top = document.querySelector('.top'), scale = all('[data-scale]');

  /* things rise into place once */
  var rise = all('.rv');
  if (reduce || !('IntersectionObserver' in window)) rise.forEach(function (e) { e.classList.add('in'); });
  else {
    var io = new IntersectionObserver(function (es) { es.forEach(function (e) { if (e.isIntersecting) { e.target.classList.add('in'); io.unobserve(e.target); } }); }, { threshold: 0.12, rootMargin: '0px 0px -6% 0px' });
    rise.forEach(function (e) { io.observe(e); });
  }

  /* the statement: its words light up as it passes the middle of the screen */
  var says = all('[data-words]').map(function (p) {
    var words = p.textContent.split(' '); p.textContent = '';
    return { el: p, w: words.map(function (t, i) { var s = document.createElement('span'); s.className = 'w'; s.textContent = t; p.append(s, i < words.length - 1 ? ' ' : ''); return s; }) };
  });
  /* Features: the picture follows the text next to it */
  var stories = all('.story').map(function (s) { return { steps: [].slice.call(s.querySelectorAll('.step')), layers: [].slice.call(s.querySelectorAll('.layer')), cur: 0 }; });

  function frame() {
    var H = innerHeight || 800;
    if (top) top.classList.toggle('scrolled', scrollY > 8);
    if (!reduce) scale.forEach(function (el) {
      var e = 1 - Math.pow(1 - clamp(1 - (el.parentNode.getBoundingClientRect().top - H * 0.1) / (H * 0.75)), 3);
      el.style.transform = 'rotateX(' + ((1 - e) * 16).toFixed(2) + 'deg) scale(' + (0.88 + 0.12 * e).toFixed(4) + ')';
    });
    says.forEach(function (s) {
      var r = s.el.getBoundingClientRect(), n = reduce ? s.w.length : Math.round(clamp((H * 0.82 - r.top) / (r.height + H * 0.3)) * s.w.length);
      s.w.forEach(function (w, i) { w.classList.toggle('on', i < n); });
    });
    stories.forEach(function (st) {
      var best = 0, bd = 1e9;
      st.steps.forEach(function (s, i) { var r = s.getBoundingClientRect(), d = Math.abs(r.top + r.height / 2 - H / 2); if (d < bd) { bd = d; best = i; } });
      if (best !== st.cur) { st.cur = best; [st.steps, st.layers].forEach(function (l) { l.forEach(function (x, i) { x.classList.toggle('on', i === best); }); }); }
    });
  }
  var wait = false;
  function on() { if (wait) return; wait = true; requestAnimationFrame(function () { wait = false; frame(); }); }
  addEventListener('scroll', on, { passive: true }); addEventListener('resize', on); frame();
})();
