/* The scroll guide on the home page: a small helm at the foot of the window. It turns as the page scrolls, its eight knobs light up along
   the way, and it asks to scroll at the top and whenever nothing has moved for a while. A press goes on to the next moment of the page:
   the points in data-go of a scene, in screens from where it fills the window, each card, and each plain section. */
(function () {
  var g = document.querySelector('.guide'); if (!g) return;
  var wheel = g.querySelector('g'), knobs = [].slice.call(g.querySelectorAll('rect')), moves = document.documentElement.classList.contains('motion');
  function stops() {
    var H = moves ? document.querySelector('.pin').offsetHeight : innerHeight, out = []; // the same screen as in scenes.js
    document.querySelectorAll('main>section').forEach(function (s) {
      var y = s.getBoundingClientRect().top + scrollY;
      if (moves && s.dataset.go) s.dataset.go.split(',').forEach(function (x) { out.push(y + x * H); });
      else if (moves && s.classList.contains('cards')) [].forEach.call(s.children, function (c, i) { out.push(y + i * c.offsetHeight); });
      else if (s.classList.contains('cards')) [].forEach.call(s.children, function (c) { out.push(c.getBoundingClientRect().top + scrollY); });
      else out.push(y);
    });
    return out;
  }
  var last = document.querySelector('.last'), goal = -1, still = 0, rest = 0;
  g.addEventListener('click', function () {
    var from = goal >= 0 ? goal : scrollY, end = document.documentElement.scrollHeight - innerHeight, next = stops().filter(function (y) { return y > from + 12; })[0];
    goal = Math.min(end, next === undefined ? end : next); scrollTo(0, goal); // style.css makes it glide
  });
  function ask() { g.classList.add('ask'); }
  function turn() {
    var k = Math.max(0, Math.min(1, scrollY / Math.max(1, document.documentElement.scrollHeight - innerHeight)));
    if (moves) wheel.setAttribute('transform', 'rotate(' + (scrollY / innerHeight * 45).toFixed(1) + ')');
    knobs.forEach(function (n, i) { n.classList.toggle('lit', k * 8 >= i + 0.5); });
    g.classList.toggle('away', k > 0.985 || last.getBoundingClientRect().top < innerHeight * 0.4);
    if (scrollY > innerHeight * 0.15) g.classList.remove('ask'); else ask();
    clearTimeout(still); still = setTimeout(ask, 5000); clearTimeout(rest); rest = setTimeout(function () { goal = -1; }, 160);
  }
  addEventListener('scroll', turn, { passive: true }); addEventListener('resize', turn); turn();
})();
