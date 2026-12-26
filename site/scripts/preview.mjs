// Draws the picture in link previews: node scripts/preview.mjs
//   public/preview.png             1200 by 630, for the website
//   ../assets/social-preview.png   1280 by 640, for GitHub (Settings > General > Social preview)
// Designed on the canvas "Airswipe social preview" in Claude Design.
import { readFileSync } from 'node:fs';
import { chromium } from '@playwright/test';

const file = (path) => new URL(path, import.meta.url);
const mark = readFileSync(file('../index.html'), 'utf8').match(/<h1>([\s\S]*?)<\/h1>/)[1];
const home = `data:image/jpeg;base64,${readFileSync(file('home.jpg'), 'base64')}`;

// The disk swipes in as in the app's Trail, and taps an app.
const REST = [[255, 154, 46], [255, 100, 64], [168, 116, 236], [63, 116, 255]];
const hue = (u) => { const f = Math.min(2.999, u * 3), i = Math.floor(f); return REST[i].map((v, k) => Math.round(v + (REST[i + 1][k] - v) * (f - i))); };
const path = [[-40, 470], [230, 650], [790, 690], [1021, 399]], [x, y] = path[3], r = 44;
const at = (u, k) => [(1 - u) ** 3, 3 * (1 - u) ** 2 * u, 3 * (1 - u) * u * u, u ** 3].reduce((sum, w, i) => sum + w * path[i][k], 0);
const rings = Array.from({ length: 50 }, (_, i) => i / 50).map((u) =>
  `<circle cx="${at(u, 0)}" cy="${at(u, 1)}" r="${9 + 33 * u ** 1.05}" stroke="rgb(${hue(1 - u)})" stroke-opacity="${0.28 + 0.6 * u}"/>`).join('');
const key = (left, top, height, color = '#5d6468') => `<div style="left: ${left}px; top: ${top}px; width: 12px; height: ${height}px; border-radius: 3px; background: ${color}"></div>`;

const html = `<style>
  body { margin: 0; overflow: hidden; background: #edf2f2; color: #0d1b20; font-family: Inter, system-ui, sans-serif; }
  .all { position: absolute; left: 50%; top: 0; width: 1280px; height: 640px; margin-left: -640px; transform-origin: 50% 0; }
  h1, p { position: absolute; left: 88px; margin: 0; } h1 { top: 152px; } h1 svg { display: block; width: 520px; height: 143px; }
  p { top: 321px; font-size: 36px; line-height: 44px; font-weight: 600; letter-spacing: -0.03em; }
  .phone { position: absolute; left: 816px; top: 62px; width: 455px; height: 950px; transform: scale(0.74); transform-origin: 0 0; }
  .phone div { position: absolute; }
  .phone .frame { inset: 0; box-sizing: border-box; padding: 10px; border: 5px solid #6a7176; border-radius: 75px; background: #000; }
  img { width: 425px; height: 920px; border-radius: 60px; display: block; } .swipe { position: absolute; left: 0; top: 0; }
</style>
<div class="all"><h1>${mark}</h1><p>Say what you want done<br>on your iPhone.</p>
<div class="phone">${key(-6, 175, 36, '#7c8388')}${key(-5, 247, 66)}${key(-5, 329, 66)}${key(448, 271, 104)}<div class="frame"><img src="${home}"></div></div>
<svg class="swipe" width="1280" height="640" fill="none"><g stroke-width="1.75">${rings}</g>
<g stroke="#fff"><circle cx="${x}" cy="${y}" r="${r + 13}" stroke-width="3" stroke-opacity=".75"/><circle cx="${x}" cy="${y}" r="${r + 29}" stroke-width="2.5" stroke-opacity=".4"/><circle cx="${x}" cy="${y}" r="${r + 46}" stroke-width="2" stroke-opacity=".18"/></g>
<circle cx="${x}" cy="${y}" r="${r}" fill="url(#wm)"/><circle cx="${x}" cy="${y}" r="${r}" fill="url(#wmp)"/></svg></div>`;

const browser = await chromium.launch({ channel: 'chrome' });
for (const [width, height, to] of [[1200, 630, '../public/preview.png'], [1280, 640, '../../assets/social-preview.png']]) {
  const page = await browser.newPage({ viewport: { width, height } });
  await page.setContent(html);
  await page.addStyleTag({ url: 'https://fonts.googleapis.com/css2?family=Inter:wght@600&display=block' });
  await page.addStyleTag({ content: `.all { transform: scale(${height / 640}); }` });
  await page.evaluate(() => document.fonts.load('600 36px Inter'));
  await page.screenshot({ path: file(to).pathname });
}
await browser.close();
