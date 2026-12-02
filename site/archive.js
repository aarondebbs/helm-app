/* Archive: show one release at a time, chosen from the list. Without JavaScript every release is shown in turn. */
(function () {
  var main = document.querySelector('.archmain'); if (!main) return;
  document.documentElement.classList.add('arch-js');
  var arts = [].slice.call(main.querySelectorAll('.release')), links = [].slice.call(document.querySelectorAll('.vers a')), list = document.querySelector('.vers ul');
  function pick(scroll) {
    var id = decodeURIComponent(location.hash.slice(1)), cur = arts.filter(function (a) { return a.id === id; })[0] || arts[0], act = null;
    arts.forEach(function (a) { a.classList.toggle('on', a === cur); });
    links.forEach(function (l) { var on = l.getAttribute('href') === '#' + cur.id; l.classList.toggle('on', on); if (on) { l.setAttribute('aria-current', 'true'); act = l; } else l.removeAttribute('aria-current'); });
    document.title = 'Helm ' + cur.id.slice(1) + ': Archive';
    // keep the chosen version visible in the list, and the page at the top of the archive
    if (act) { if (list.scrollWidth > list.clientWidth + 2 && getComputedStyle(list).flexWrap === 'nowrap') list.scrollLeft = act.offsetLeft - 16; else list.scrollTop = Math.max(0, act.offsetTop - list.clientHeight / 2 + act.offsetHeight / 2); }
    if (scroll) window.scrollTo({ top: Math.max(0, document.querySelector('.archive').getBoundingClientRect().top + window.scrollY - 76) });
  }
  window.addEventListener('hashchange', function () { pick(true); });
  if ('scrollRestoration' in history) history.scrollRestoration = 'manual';
  pick(!!location.hash);
})();
