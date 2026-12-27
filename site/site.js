/* menu on phones */
(function(){var t=document.querySelector('.top'),b=document.querySelector('.burger');if(!t||!b)return;
  function set(on){t.classList.toggle('open',on);b.setAttribute('aria-expanded',String(on));document.documentElement.style.overflow=on?'hidden':''}
  b.addEventListener('click',function(){set(!t.classList.contains('open'))});
  document.addEventListener('keydown',function(e){if(e.key==='Escape')set(false)});
  matchMedia('(min-width:761px)').addEventListener('change',function(){set(false)});
})();
(function(){
  document.querySelectorAll('.tabs').forEach(function(tabs){
    var btns=[].slice.call(tabs.querySelectorAll('[role=tab]'));
    function pick(b){btns.forEach(function(x){var on=x===b;x.setAttribute('aria-selected',on);x.tabIndex=on?0:-1;
      var p=document.getElementById(x.getAttribute('aria-controls'));if(p)p.hidden=!on;});}
    btns.forEach(function(b,i){b.addEventListener('click',function(){pick(b)});
      b.addEventListener('keydown',function(e){var n=e.key==='ArrowRight'?1:e.key==='ArrowLeft'?-1:0;if(!n)return;
        var t=btns[(i+n+btns.length)%btns.length];t.focus();pick(t);});});
  });
  document.querySelectorAll('.copy').forEach(function(b){b.addEventListener('click',function(){
    var code=document.getElementById(b.dataset.copy).querySelector('code').innerText;
    var done=function(){b.textContent='Copied';setTimeout(function(){b.textContent='Copy'},1600)};
    if(navigator.clipboard)navigator.clipboard.writeText(code).then(done,function(){});
  })});
})();

(function(){var u=navigator.userAgent,k=/Windows/.test(u)?'Install-HelmServer':/Android|Linux|CrOS/.test(u)&&!/Android/.test(u)?'helm-server-linux':null;
  if(!k)return;var a=document.querySelector('.dlcard[data-os=server] a[href*="'+k+'"]');if(a)a.classList.add('rec');
})();
