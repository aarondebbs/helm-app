package agent

// chatPage is the chat for computers where the native window cannot run (a Linux desktop without GTK, for example). It has no external files: the agent serves it on the loopback address.
const chatPage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Chat with support</title>
<style>
:root{--bg:#0b1b2b;--panel:#12263a;--line:#1f3650;--ink:#eaf0f6;--mute:#8da2b8;--accent:#e3b04b;--accent-ink:#1a1204;--me:#3a2f12}
@media (prefers-color-scheme:light){:root{--bg:#f3f6fa;--panel:#fff;--line:#dbe3ec;--ink:#0b1b2b;--mute:#66788b;--accent:#8a6200;--accent-ink:#fff;--me:#dff3f0}}
*{box-sizing:border-box}html,body{height:100%;margin:0}
body{display:flex;flex-direction:column;background:var(--bg);color:var(--ink);font:14px/1.45 "Segoe UI",system-ui,-apple-system,sans-serif}
header{padding:12px 16px;border-bottom:1px solid var(--line);display:flex;align-items:center;gap:10px;background:var(--panel)}
header b{font-weight:600;font-size:15px}#logo{height:24px;max-width:96px;object-fit:contain}
#dot{width:8px;height:8px;border-radius:50%;background:var(--mute)}#dot.on{background:var(--accent)}
#state{color:var(--mute);font-size:12px;margin-left:auto}
#log{flex:1;overflow-y:auto;padding:16px;display:flex;flex-direction:column;gap:10px}
.m{max-width:86%;padding:8px 12px;border-radius:12px;white-space:pre-wrap;word-wrap:break-word;overflow-wrap:anywhere}
.m.admin{align-self:flex-start;background:var(--panel);border:1px solid var(--line);border-bottom-left-radius:4px}
.m.user{align-self:flex-end;background:var(--me);border-bottom-right-radius:4px}
.t{display:block;margin-top:2px;font-size:11px;color:var(--mute)}
#note{align-self:center;text-align:center;white-space:pre-line;font-size:12px;line-height:1.5;color:var(--mute);max-width:30em}
#who{font-size:12px;color:var(--accent);padding:0 4px}
#empty{margin:auto;text-align:center;color:var(--mute);max-width:24em}
form{display:flex;gap:8px;padding:12px;border-top:1px solid var(--line);background:var(--panel)}
textarea{flex:1;resize:none;height:42px;max-height:110px;padding:9px 11px;border:1px solid var(--line);border-radius:10px;background:var(--bg);color:var(--ink);font:inherit}
textarea:focus{outline:2px solid var(--accent);outline-offset:-1px}
button{border:0;border-radius:10px;padding:0 16px;background:var(--accent);color:var(--accent-ink);font:600 14px inherit;cursor:pointer}
button:disabled,textarea:disabled{opacity:.5;cursor:not-allowed}
.m img{display:block;max-width:100%;height:auto;max-height:260px;border-radius:8px;margin:2px 0 4px}
.m a.f{display:block;color:inherit;font-weight:600;overflow-wrap:anywhere}.m a.f small{display:block;font-weight:400;color:var(--mute)}
#c{background:none;color:var(--mute);padding:0 6px;font-size:20px}#c:hover{color:var(--ink)}
#err{color:#e5736a;font-size:12px;padding:0 16px 8px;min-height:0}
</style></head><body>
<header><a id="back" href="#" hidden title="Back" style="color:var(--mute);text-decoration:none;font-size:20px;line-height:1;margin-right:2px">&#8592;</a><img id="logo" alt="" hidden><span id="dot"></span><b id="title">Chat with support</b><span id="state">Connecting…</span></header>
<div id="log"><div id="empty">Write to the person who looks after this PC. They will see your message in Helm.</div></div>
<div id="err"></div>
<form id="f"><input id="p" type="file" hidden><button id="c" type="button" title="Send a file or picture" aria-label="Send a file or picture" hidden>&#128206;</button><textarea id="t" rows="1" maxlength="2000" placeholder="Write a message" autofocus></textarea><button id="s" type="submit">Send</button></form>
<script>
var base=location.pathname.replace(/\/$/,''),log=document.getElementById('log'),t=document.getElementById('t'),s=document.getElementById('s'),err=document.getElementById('err'),c=document.getElementById('c'),p=document.getElementById('p'),last='',max=0,pin=true;
log.onscroll=function(){pin=log.scrollHeight-log.scrollTop-log.clientHeight<80};
log.addEventListener('load',function(){if(pin)log.scrollTop=log.scrollHeight},true); // a picture arrived and made the page longer

function esc(x){return String(x).replace(/[&<>]/g,function(c){return{'&':'&amp;','<':'&lt;','>':'&gt;'}[c]})}
function file(m){var f=m.file;if(!f)return '';var u=base+'/file/'+f.id,n=esc(f.name).replace(/"/g,'&quot;');
  return f.image?'<a href="'+u+'" target="_blank" rel="noopener"><img alt="'+n+'" src="'+u+'"></a>':'<a class="f" href="'+u+'?save=1" download="'+n+'">'+n+'<small>'+(f.size>1048575?(f.size/1048576).toFixed(1)+' MB':Math.max(1,Math.round(f.size/1024))+' KB')+' · Save</small></a>'}
function hm(iso){var d=new Date(iso);return d.toLocaleTimeString([],{hour:'2-digit',minute:'2-digit'})}
function draw(d){
  var who=d.online&&d.typing?(d.typer||'Support')+' is typing…':'';document.getElementById('dot').className=d.online?'on':'';
  document.getElementById('state').textContent=d.enabled===false?'Chat is turned off':d.online?(who||'Connected'):'Not connected';
  if(d.logo){var lg=document.getElementById('logo');if(lg.hidden){lg.src=base+'/logo';lg.hidden=false}}
  if(/^#[0-9a-fA-F]{6}$/.test(d.accent||'')){var a=d.accent,r=parseInt(a.substr(1,2),16),g=parseInt(a.substr(3,2),16),b=parseInt(a.substr(5,2),16),st=document.documentElement.style;st.setProperty('--accent',a);st.setProperty('--accent-ink',(0.299*r+0.587*g+0.114*b)>150?'#10181a':'#ffffff')}
  if(d.org)document.getElementById('title').textContent=d.org+' support';
  t.disabled=s.disabled=!d.online||d.enabled===false;max=d.maxFile||0;c.hidden=!max;c.disabled=t.disabled;
  var sig=JSON.stringify([d.messages,d.note,who]),top=d.note?'<div id="note">'+esc(d.note)+'</div>':'';if(sig===last)return;last=sig;
  var near=log.scrollHeight-log.scrollTop-log.clientHeight<80;
  if(!d.messages.length){log.innerHTML=top+'<div id="empty">Write to the person who looks after this PC. They will see your message in Helm.</div>';return}
  log.innerHTML=top+d.messages.map(function(m){return '<div class="m '+m.from+'">'+file(m)+esc(m.text)+'<span class="t">'+(m.from==='admin'?'Support · ':'')+hm(m.at)+(m.from!=='user'?'':m.read?' · Seen':m.wait?' · Waiting':'')+'</span></div>'}).join('')+(who?'<div id="who">'+esc(who)+'</div>':'');
  if(near||!log.dataset.seen){pin=true;log.scrollTop=log.scrollHeight;log.dataset.seen=1}
}
function send(f){if(!f||!max)return;err.textContent='';if(f.size>max){err.textContent='The file is too large (at most '+(max>>20)+' MB)';return}
  c.disabled=true;var v=t.value.trim();fetch(base+'/file?name='+encodeURIComponent(f.name||'Picture.png')+'&text='+encodeURIComponent(v),{method:'POST',headers:{'X-Helm-Chat':'1','Content-Type':'application/octet-stream'},body:f}).then(function(r){
    if(r.status===204){t.value='';poll()}else return r.text().then(function(x){err.textContent=x.trim()||'Could not send'})
  }).catch(function(){err.textContent='Could not reach the Helm agent'}).then(function(){c.disabled=false})}
c.onclick=function(){p.click()};p.onchange=function(){send(p.files[0]);p.value=''};
addEventListener('paste',function(e){var f=e.clipboardData&&e.clipboardData.files[0];if(f&&max){e.preventDefault();send(f)}});
addEventListener('dragover',function(e){e.preventDefault()});addEventListener('drop',function(e){e.preventDefault();send(e.dataTransfer.files[0])});
function poll(){fetch(base+'/m'+(document.hasFocus()?'':'?peek=1'),{cache:'no-store'}).then(function(r){return r.json()}).then(draw).catch(function(){document.getElementById('state').textContent='Not connected'})}
document.getElementById('f').onsubmit=function(e){e.preventDefault();var v=t.value.trim();if(!v)return;s.disabled=true;err.textContent='';
  fetch(base+'/send',{method:'POST',headers:{'X-Helm-Chat':'1','Content-Type':'application/json'},body:JSON.stringify({text:v})}).then(function(r){
    if(r.status===204){t.value='';t.style.height='';poll()}else return r.text().then(function(x){err.textContent=x.trim()||'Could not send'})
  }).catch(function(){err.textContent='Could not reach the Helm agent'}).then(function(){s.disabled=false;t.focus()})};
t.onkeydown=function(e){if(e.key==='Enter'&&!e.shiftKey){e.preventDefault();document.getElementById('f').requestSubmit()}};
var told=0;t.oninput=function(){if(t.value&&Date.now()-told>3000){told=Date.now();fetch(base+'/typing',{method:'POST',headers:{'X-Helm-Chat':'1'}}).catch(function(){})}t.style.height='42px';t.style.height=Math.min(110,t.scrollHeight)+'px'};
if(/\/panel\//.test(document.referrer)){var bk=document.getElementById('back');bk.hidden=false;bk.href=document.referrer}
addEventListener('focus',poll);poll();setInterval(poll,2000);
</script></body></html>`
