package agent

import (
	"strings"
	"time"
)

// The Christmas look of the tray icon, the status card, the panel and the chat page. It runs from 1 December to
// 6 January by this computer's clock, and everything goes back to normal by itself. The console follows the same dates
// (internal/server/web/theme.js), and so does the Mac menu-bar app (installer/macos/HelmMenu.swift).
func festive(t time.Time) bool {
	return t.Month() == time.December || (t.Month() == time.January && t.Day() <= 6)
}

// festiveLights are the colours of the string of lights, as RGB.
var festiveLights = [4][3]int{{0xe5, 0x48, 0x4d}, {0xf2, 0xb8, 0x4b}, {0x3f, 0xb2, 0x7f}, {0x5a, 0xa9, 0xf0}}

// festivePage adds the lights and the snow to a page the agent serves. The page checks the date itself every few minutes,
// so one that stays open changes back too.
func festivePage(page string) string {
	return strings.Replace(page, "</head>", festiveHead+"</head>", 1)
}

const festiveHead = `<style>
header{position:relative}
#xl,#xs{display:none;pointer-events:none}
.xmas #xl{display:block;position:absolute;left:0;right:0;top:100%;height:12px;z-index:2;background:radial-gradient(circle at 10px 5px,#e5484d 3px,transparent 3.6px),radial-gradient(circle at 34px 5px,#f2b84b 3px,transparent 3.6px),radial-gradient(circle at 58px 5px,#3fb27f 3px,transparent 3.6px),radial-gradient(circle at 82px 5px,#5aa9f0 3px,transparent 3.6px);background-size:96px 12px;animation:xt 3s ease-in-out infinite}
.xmas #xs{display:block;position:fixed;inset:0;overflow:hidden;opacity:.5}
#xs:before{content:"";position:absolute;left:0;right:0;top:-200px;bottom:0;background:radial-gradient(circle at 30px 40px,#a9c1d8 1.5px,transparent 2.1px),radial-gradient(circle at 120px 90px,#a9c1d8 1.1px,transparent 1.7px),radial-gradient(circle at 75px 150px,#a9c1d8 1.8px,transparent 2.4px),radial-gradient(circle at 160px 180px,#a9c1d8 1.2px,transparent 1.8px);background-size:180px 200px;animation:xf 18s linear infinite}
@keyframes xt{50%{opacity:.6}}@keyframes xf{to{transform:translateY(200px)}}
@media (prefers-reduced-motion:reduce){#xl,#xs:before{animation:none!important}}
</style><script>
addEventListener('DOMContentLoaded',function(){
  var l=document.createElement('div'),s=document.createElement('div');l.id='xl';s.id='xs';
  document.querySelector('header').appendChild(l);document.body.appendChild(s);
  function on(){var d=new Date(),m=d.getMonth();document.documentElement.classList.toggle('xmas',m===11||(m===0&&d.getDate()<=6))}
  on();setInterval(on,300000)});
</script>`
