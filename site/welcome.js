/* The welcome on the home page: one PC, then eight with their troubles, which turn into the Helm mark and settle into the page.
   The small script in the page's head decides whether it plays: once for each session, never with reduced motion or a link to a part of the page.
   It takes five seconds. A click, a key or a scroll skips to the end. */
(function () {
  var root = document.documentElement, box = document.getElementById('welcome');
  if (!box || !root.classList.contains('welcome')) return;
  try { sessionStorage.setItem('helm-welcome', '1'); } catch (e) { /* it plays again next time */ }
  var NS = 'http://www.w3.org/2000/svg', svg = box.querySelector('svg'), veil = box.querySelector('.wveil'), says = box.querySelectorAll('.wsay'), target = null; // the mark on the page, which comes after this script
  var clamp = function (v) { return Math.max(0, Math.min(1, v)); }, lin = function (t, a, b) { return clamp((t - a) / (b - a)); }, mix = function (a, b, k) { return a + (b - a) * k; };
  var out = function (k) { return 1 - Math.pow(1 - k, 4); }, into = function (k) { return k * k * k; }, io = function (k) { return k < 0.5 ? 8 * k * k * k * k : 1 - Math.pow(-2 * k + 2, 4) / 2; };
  var back = function (k) { return 1 + 2.5 * Math.pow(k - 1, 3) + 1.5 * Math.pow(k - 1, 2); };
  var GATHER = 3.3, WHOLE = 4.2, LIFT = 4.4, END = 5.15;
  var ICON = {
    desktop: '<rect x="-18" y="-16" width="36" height="24" rx="2.5"/><path d="M-5 14H5M0 8v6"/><circle cy="-4" r="2.2" class="f"/>',
    laptop: '<rect x="-15" y="-14" width="30" height="20" rx="2.5"/><path d="M-19 11h38l-3 3.5h-32z"/><circle cy="-4" r="2.2" class="f"/>',
    server: '<rect x="-16" y="-16" width="32" height="13" rx="2.5"/><rect x="-16" y="3" width="32" height="13" rx="2.5"/><circle cx="-10" cy="-9.5" r="1.4" class="f"/><circle cx="-10" cy="9.5" r="1.4" class="f"/><path d="M-2-9.5h13M-2 9.5h13" opacity=".6"/>'
  };
  var KIND = ['desktop', 'laptop', 'server', 'desktop', 'laptop', 'desktop', 'server', 'laptop'];
  function g(cls, html) { var e = document.createElementNS(NS, 'g'); e.setAttribute('class', cls); e.innerHTML = html; svg.appendChild(e); return e; }
  function put(e, x, y, r, s, o) { e.setAttribute('transform', 'translate(' + x.toFixed(2) + ' ' + y.toFixed(2) + ') rotate(' + r.toFixed(2) + ') scale(' + Math.max(0, s).toFixed(4) + ')'); e.setAttribute('opacity', clamp(o).toFixed(3)); }
  var ring = g('wring', '<circle r="100"/>'), spokes = [], nodes = [], pcs = [], marks = [], i;
  for (i = 0; i < 8; i++) spokes.push(g('wspoke', '<path d="M10 0H22"/>'));
  for (i = 0; i < 8; i++) {
    pcs.push(g('wpc', ICON[KIND[i]]));
    nodes.push(g('wnode', i === 2 ? '<rect x="-4" y="-4" width="8" height="8" rx="2.2" class="full"/><rect x="-4" y="-4" width="8" height="8" rx="2.2" class="hollow"/>' : '<rect x="-4" y="-4" width="8" height="8" rx="2.2"/>'));
    marks.push(g('wbad' + (i % 3 === 1 ? ' red' : ''), '<circle r="6.5"/><path d="M0-3v3.6M0 3.1v.1"/>'));
  }
  var hub = g('wnode', '<circle r="6.5"/>'), full = svg.querySelector('.full'), hollow = svg.querySelector('.hollow');

  function say(el, t, starts, gone) {
    [].forEach.call(el.querySelectorAll('i'), function (w, n) {
      w.style.transform = 'translateY(' + (mix(130, 0, out(lin(t, starts[n], starts[n] + 0.6))) - 130 * into(lin(t, gone + n * 0.03, gone + 0.3 + n * 0.03))).toFixed(1) + '%)';
    });
  }
  function draw(t) {
    var W = innerWidth, H = innerHeight, tall = W < H, R = tall ? Math.min(W * 0.38, H * 0.3) : H * 0.34, wide = tall ? 1 : Math.min(1.42, W * 0.42 / R);
    var size = tall ? R / 148 * 1.25 : R / 306 * 2.1, u = Math.min(W, H) / (tall ? 260 : 210), cx = W / 2, cy = H / 2;
    var fly = io(lin(t, LIFT, END)), pull = into(lin(t, GATHER, WHOLE));
    if (fly > 0 && target) { var b = target.getBoundingClientRect(); cx = mix(cx, b.left + b.width / 2, fly); cy = mix(cy, b.top + b.height / 2, fly); u = mix(u, b.width / 70, fly); }
    var spin = 225 * pull - 12 * (1 - lin(t, 1.4, GATHER));
    for (var i = 0; i < 8; i++) {
      var at = i ? 1.6 + i * 0.09 : 0.05, pop = back(lin(t, at, at + 0.4)), a = i * 45 - 90 + spin, rad = a * Math.PI / 180, r = mix(R, 28.5 * u, pull);
      var x = Math.cos(rad) * r * mix(wide, 1, io(lin(t, GATHER - 0.1, WHOLE - 0.05))), y = Math.sin(rad) * r, s = size * pop, m = 1;
      if (i === 0) { m = io(lin(t, 1.35, 1.9)); x *= m; y = mix(-R * (tall ? 0.5 : 0.42), y, m); s *= mix(2, 1, m); }
      var hit = 2.4 + ((i * 5) % 8) * 0.085, d = t - hit, shake = d > 0 ? Math.sin(d * 42) * 7 * Math.exp(-d * 5) : 0, turn = lin(t, WHOLE - 0.42, WHOLE - 0.12);
      put(pcs[i], cx + x, cy + y, shake, s * mix(1, 0.4, pull), lin(t, at, at + 0.1) * (1 - turn));
      put(marks[i], cx + x + 17 * s, cy + y - 16 * s, 0, s * back(lin(t, hit, hit + 0.25)), d > 0 ? 1 - lin(t, WHOLE - 0.5, WHOLE - 0.3) : 0);
      put(nodes[i], cx + x, cy + y, a, u, turn);
      var grow = out(lin(t, WHOLE - 0.1, WHOLE + 0.2)); put(spokes[i], cx, cy, a, u * grow, grow * 0.55);
    }
    full.setAttribute('opacity', 1 - fly); hollow.setAttribute('opacity', fly);
    put(hub, cx, cy, 0, u * back(lin(t, WHOLE - 0.2, WHOLE + 0.15)), lin(t, WHOLE - 0.2, WHOLE - 0.1));
    put(ring, W / 2, H / 2, 0, mix(0.2, 1.7, out(lin(t, WHOLE - 0.05, WHOLE + 0.9))) * H / 216, t < WHOLE - 0.05 ? 0 : 0.8 * (1 - lin(t, WHOLE, WHOLE + 0.7)));
    say(says[0], t, [0.12, 0.24, 0.5, 0.6], 1.3); say(says[1], t, [1.9, 2.15, 2.25], GATHER - 0.15);
    veil.style.opacity = 1 - lin(t, LIFT + 0.05, END - 0.05);
    if (t >= LIFT + 0.1) { root.classList.add('lift'); }
  }

  var t = 0, last = 0, over = false, EV = ['pointerdown', 'keydown', 'wheel', 'touchmove'];
  function skip(e) { if (e.type === 'keydown' && /^(Shift|Control|Alt|Meta)/.test(e.key)) return; t = Math.max(t, LIFT); }
  function end() { if (over) return; over = true; EV.forEach(function (n) { removeEventListener(n, skip); }); root.classList.remove('welcome', 'lift'); box.remove(); }
  function step(now) {
    if (over) return;
    t += last ? Math.min((now - last) / 1000, 0.05) : 0; last = now; // a slow moment slows it down and never cuts it short
    if (t >= LIFT && !target) { target = document.querySelector('.heromark svg'); if (target && !target.getBoundingClientRect().width) target = document.querySelector('.brand svg'); /* a low window has no mark above the words */ if (!target || document.readyState === 'loading') { target = null; t = LIFT; } }
    if (t >= END) return end();
    try { draw(t); } catch (e) { return end(); }
    requestAnimationFrame(step);
  }
  EV.forEach(function (n) { addEventListener(n, skip, { passive: true }); });
  draw(0); requestAnimationFrame(step);
})();
