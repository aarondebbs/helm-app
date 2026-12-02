/* Archive: show one release at a time, chosen from the list. Without JavaScript every release is shown in turn. */
(function () {
  var main = document.querySelector('.archmain'); if (!main) return;
  document.documentElement.classList.add('arch-js');
  var arts = [].slice.call(main.querySelectorAll('.release')), links = [].slice.call(document.querySelectorAll('.vers a'));
  function pick() {
    var id = decodeURIComponent(location.hash.slice(1)), cur = arts.filter(function (a) { return a.id === id; })[0] || arts[0];
    arts.forEach(function (a) { a.classList.toggle('on', a === cur); });
    links.forEach(function (l) { var on = l.getAttribute('href') === '#' + cur.id; l.classList.toggle('on', on); if (on) l.setAttribute('aria-current', 'true'); else l.removeAttribute('aria-current'); });
    document.title = 'Helm ' + cur.id.slice(1) + ': Archive';
  }
  window.addEventListener('hashchange', function () { pick(); window.scrollTo({ top: 0 }); });
  pick();
})();
