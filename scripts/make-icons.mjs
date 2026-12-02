// Draws the Helm Cloud mark and writes every icon PNG (console, site, tray). Needs google-chrome and ffmpeg.
//   node scripts/make-icons.mjs
import { execSync } from 'node:child_process'; import fs from 'node:fs'; import path from 'node:path';
const ROOT = path.dirname(path.dirname(new URL(import.meta.url).pathname));
const BRASS = '#e3b04b', PALE = '#fff1cf', NAVY = '#0b1b2b', WARN = '#ff9f43', GREY = '#7f93a8';

// The mark: a hub, eight spokes and eight PC tiles around it. One tile is lit, one is hollow (offline).
// half = how far the mark reaches from the centre, in the 80-unit space the tile is drawn in.
function mark(c, lit, { detail = true } = {}) {
  let s = `<circle r="${detail ? 6.5 : 7}" fill="${c}"/>`;
  for (let k = 0; k < 8; k++) {
    const node = k === 5 ? `<rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="none" stroke="${c}" stroke-width="1.8"/>`
      : `<rect x="24.5" y="-4" width="8" height="8" rx="2.2" fill="${k === 1 && lit ? lit : c}"/>`;
    const spoke = detail ? `<line x1="10" y1="0" x2="22" y2="0" stroke="${c}" stroke-width="2" stroke-linecap="round" opacity=".55"/>` : '';
    s += `<g transform="rotate(${k * 45})">${spoke}${node}</g>`;
  }
  return s;
}
export const markSvg = (c = BRASS, lit = PALE) => mark(c, lit);

function page(svg, size) {
  return `<!doctype html><meta charset=utf-8><style>html,body{margin:0;background:transparent}svg{display:block}</style>${svg}`;
}
function render(svgBody, vb, outPx, file, { opaque }) {
  const tmp = `/tmp/icon-${path.basename(file)}.html`, big = `/tmp/icon-${path.basename(file)}.big.png`;
  const S = 512;
  fs.writeFileSync(tmp, page(`<svg xmlns="http://www.w3.org/2000/svg" width="${S}" height="${S}" viewBox="${vb}">${svgBody}</svg>`));
  execSync(`google-chrome --headless=new --no-sandbox --disable-gpu --hide-scrollbars --default-background-color=00000000 --window-size=${S},${S} --screenshot=${big} file://${tmp}`, { stdio: 'ignore' });
  const fmt = opaque ? '-pix_fmt rgb24' : '-pix_fmt rgba';
  execSync(`ffmpeg -y -loglevel error -i ${big} -vf "scale=${outPx}:${outPx}:flags=lanczos" ${fmt} ${path.join(ROOT, file)}`);
}
const square = (extent) => `<rect x="-${extent}" y="-${extent}" width="${extent * 2}" height="${extent * 2}" fill="${NAVY}"/>`;
const full = (extent, scale = 1) => square(extent) + `<g transform="scale(${scale})">${mark(BRASS, PALE)}</g>`;

// Console and site icons: full-bleed navy squares (the phone rounds the corners itself).
render(full(48), '-48 -48 96 96', 192, 'internal/server/web/icon-192.png', { opaque: true });
render(full(48), '-48 -48 96 96', 512, 'internal/server/web/icon-512.png', { opaque: true });
render(full(48), '-48 -48 96 96', 180, 'internal/server/web/apple-touch-icon.png', { opaque: true });
render(full(58), '-58 -58 116 116', 512, 'internal/server/web/icon-maskable.png', { opaque: true });   // mark inside the safe circle
render(full(48), '-48 -48 96 96', 192, 'site/icon-192.png', { opaque: true });
render(full(48), '-48 -48 96 96', 180, 'site/apple-touch-icon.png', { opaque: true });

// Tray icons: small, so no spokes. ok = brass, warn = brass with an orange badge, off = grey.
const tray = (c, badge) => `<g transform="scale(1.25)">${mark(c, null, { detail: false })}</g>` +
  (badge ? `<circle cx="30" cy="30" r="13" fill="${badge}" stroke="#ffffff" stroke-width="3"/>` : '');
render(tray(BRASS), '-40 -40 80 80', 32, 'internal/agent/trayicons/ok.png', { opaque: false });
render(tray(BRASS, WARN), '-40 -40 80 80', 32, 'internal/agent/trayicons/warn.png', { opaque: false });
render(tray(GREY), '-40 -40 80 80', 32, 'internal/agent/trayicons/off.png', { opaque: false });
console.log('icons written');
