/* The film on the home page. It loads only when someone plays it. Without JavaScript the browser's own controls are there from the start. */
(function () {
  var box = document.querySelector('.filmbox'); if (!box) return;
  var v = box.querySelector('video'), b = box.querySelector('button');
  function rest() { v.controls = false; box.classList.remove('on'); }
  function play() {
    v.controls = true; box.classList.add('on');
    var p = v.play(); if (p) p.catch(function () { /* the browser's own controls are there to try again */ });
  }
  rest();
  b.addEventListener('click', function () { play(); v.focus({ preventScroll: true }); });
  v.addEventListener('ended', function () { rest(); v.load(); }); // back to the picture it started with
  document.querySelectorAll('a[data-film]').forEach(function (a) { a.addEventListener('click', function (e) {
    e.preventDefault(); box.scrollIntoView({ block: 'center' }); play();
  }); });
})();
