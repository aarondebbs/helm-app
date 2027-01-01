// Draws the icon of Helm Viewer from cmd/helm-viewer/art: icon.ico for Windows and icon.png.   node scripts/make-viewer-icon.mjs
// Small sizes have drawings of their own. All but the largest are stored as bitmaps, which every part of Windows can read.
import { createRequire } from 'node:module'; import fs from 'node:fs'; import path from 'node:path';
const { chromium } = createRequire(import.meta.url)('playwright');
const DIR = path.join(path.dirname(path.dirname(new URL(import.meta.url).pathname)), 'cmd', 'helm-viewer');
const art = n => 'data:image/svg+xml;base64,' + fs.readFileSync(path.join(DIR, 'art', `icon-${n}.svg`)).toString('base64');
const browser = await chromium.launch(), page = await browser.newPage(), pics = [];
for (const size of [256, 128, 64, 48, 40, 32, 24, 20, 16]) {
  const { rgba, png } = await page.evaluate(async ({ src, size }) => {
    const i = new Image(); i.width = i.height = size; i.src = src; await i.decode();
    const c = Object.assign(document.createElement('canvas'), { width: size, height: size }), g = c.getContext('2d');
    g.drawImage(i, 0, 0, size, size);
    return { rgba: [...g.getImageData(0, 0, size, size).data], png: c.toDataURL('image/png').split(',')[1] };
  }, { src: art(size < 32 ? 'small' : size < 64 ? 'medium' : 'large'), size });
  if (size === 256) {
    const b = Buffer.from(png, 'base64'); fs.writeFileSync(path.join(DIR, 'icon.png'), b); pics.push([size, b]); continue;
  }
  const mask = Math.ceil(size / 32) * 4 * size, b = Buffer.alloc(40 + size * size * 4 + mask);
  b.writeUInt32LE(40, 0); b.writeInt32LE(size, 4); b.writeInt32LE(size * 2, 8); b.writeUInt16LE(1, 12); b.writeUInt16LE(32, 14); b.writeUInt32LE(size * size * 4 + mask, 20);
  for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) { // from the bottom up, blue first
    const s = (y * size + x) * 4, d = 40 + ((size - 1 - y) * size + x) * 4;
    b[d] = rgba[s + 2]; b[d + 1] = rgba[s + 1]; b[d + 2] = rgba[s]; b[d + 3] = rgba[s + 3];
  }
  pics.push([size, b]);
}
await browser.close();
const head = Buffer.alloc(6 + 16 * pics.length); head.writeUInt16LE(1, 2); head.writeUInt16LE(pics.length, 4);
let at = head.length;
pics.forEach(([size, b], i) => {
  const o = 6 + 16 * i; head[o] = head[o + 1] = size % 256; head.writeUInt16LE(1, o + 4); head.writeUInt16LE(32, o + 6); head.writeUInt32LE(b.length, o + 8); head.writeUInt32LE(at, o + 12); at += b.length;
});
fs.writeFileSync(path.join(DIR, 'icon.ico'), Buffer.concat([head, ...pics.map(p => p[1])]));
