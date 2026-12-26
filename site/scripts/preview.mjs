// Draws public/preview.png, the picture in link previews: node scripts/preview.mjs
import { readFileSync } from 'node:fs';
import { chromium } from '@playwright/test';

const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8');
const mark = html.match(/<h1>([\s\S]*?)<\/h1>/)[1], rise = html.match(/<svg[^>]*class="rise"[\s\S]*?<\/svg>/)[0];
const browser = await chromium.launch({ channel: 'chrome' });
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
await page.setContent(`<style>
  body { margin: 0; height: 630px; overflow: hidden; position: relative; background: #edf2f2; color: #0d1b20; font-family: system-ui, sans-serif; text-align: center; }
  h1 { margin: 0; padding-top: 104px; } h1 svg { width: 560px; height: auto; margin: 0 auto; display: block; }
  p { margin: 20px 0 0; font-size: 40px; font-weight: 600; letter-spacing: -0.03em; position: relative; }
  .rise > circle:nth-of-type(-n+5), .tall { display: none; }
  .rise { position: absolute; left: 0; bottom: -90px; width: 100%; height: 350px; overflow: visible; }
</style>${rise}<h1>${mark}</h1><p>Say what you want done on your iPhone.</p>`);
await page.screenshot({ path: new URL('../public/preview.png', import.meta.url).pathname });
await browser.close();
