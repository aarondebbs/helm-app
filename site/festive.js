/* The Christmas look, from 1 December to 6 January by the visitor's own calendar, the same days as in the console.
   It adds everything it needs and takes it away again, so for the rest of the year the pages are untouched. */
(function () {
  var root = document.documentElement;
  function season(d) { var m = d.getMonth(), day = d.getDate(); return m === 11 || (m === 0 && day <= 6); }
  function greeting(d) {
    if (d.getMonth() === 0) return 'Happy New Year. May every PC start it well.';
    return d.getDate() <= 26 ? 'Merry Christmas. May every PC stay quiet.' : 'Happy holidays. May every PC stay quiet.';
  }
  var HAT = '<g class="xhat" transform="translate(3 -20) rotate(14)"><path d="M-17 0C-15-15-4-23 9-19C17-17 21-10 23-3C18-8 15-8 14 0Z" fill="#d8323c"/><rect x="-20" y="-3" width="37" height="9" rx="4.5" fill="#fff"/><circle cx="23" cy="-1" r="5" fill="#fff"/></g>';
  function add(parent, cls, first) {
    var e = document.createElement('div'); e.className = cls + ' xmas'; e.setAttribute('aria-hidden', 'true'); e.innerHTML = '<i></i><i></i>';
    if (first) parent.insertBefore(e, parent.firstChild); else parent.appendChild(e);
  }
  function dress(now) {
    if (document.querySelector('.xmas')) return;
    document.querySelectorAll('.brand svg, .heromark svg, .pv-logo svg').forEach(function (s) { s.insertAdjacentHTML('beforeend', HAT); });
    var top = document.querySelector('.top'); if (top) add(top, 'xlights');
    document.querySelectorAll('.hero, .pagehead').forEach(function (s) { add(s, 'xsnow', true); });
    var h1 = document.querySelector('.hero h1');
    if (h1) { var p = document.createElement('p'); p.className = 'xgreet xmas'; p.textContent = greeting(now); h1.parentNode.insertBefore(p, h1); }
  }
  function undress() { document.querySelectorAll('.xmas, .xhat').forEach(function (e) { e.remove(); }); }
  function apply() {
    var now = new Date(), on = season(now);
    if (on) root.setAttribute('data-festive', 'christmas'); else root.removeAttribute('data-festive');
    if (document.readyState === 'loading') return; // the pieces follow once the page is there
    if (on) dress(now); else undress();
  }
  apply(); document.addEventListener('DOMContentLoaded', apply);
  setInterval(apply, 600000); document.addEventListener('visibilitychange', apply); // a page that stays open follows the calendar too
})();
