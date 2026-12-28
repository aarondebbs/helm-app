/* The film: the button at the side of the home page and the link at the top open it large, with sound. It loads only then.
   An address that ends in #film opens it too. */
(function () {
  var box = document.querySelector('dialog.film'), tab = document.querySelector('.filmtab'); if (!box || !box.showModal) return;
  var v = box.querySelector('video');
  function open(play) { if (!box.open) box.showModal(); if (play) { var p = v.play(); if (p) p.catch(function () { /* its own controls are there */ }); } }
  document.querySelectorAll('a[data-film]').forEach(function (a) { a.addEventListener('click', function (e) { e.preventDefault(); open(true); }); });
  box.querySelector('button').addEventListener('click', function () { box.close(); });
  box.addEventListener('click', function (e) { if (e.target === box) box.close(); }); // next to the film
  box.addEventListener('close', function () { v.pause(); if (location.hash === '#film') history.replaceState(null, '', location.pathname); });
  v.addEventListener('ended', function () { v.load(); }); // back to the picture it started with
  function hash() { if (location.hash === '#film') open(false); }
  addEventListener('hashchange', hash); hash();

  /* after the top of the page the button shrinks, and it leaves room for the footer */
  function size() { tab.classList.toggle('small', scrollY > innerHeight * 0.5); }
  addEventListener('scroll', size, { passive: true }); size();
  if ('IntersectionObserver' in window) new IntersectionObserver(function (es) { tab.classList.toggle('away', es[es.length - 1].isIntersecting); }).observe(document.querySelector('.foot'));
})();
