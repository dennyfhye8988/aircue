import { expect, test, type Page } from '@playwright/test';
import type { Player } from '../src/player';

declare const player: Player;
const now = (page: Page) => page.evaluate(() => player.now);
const until = (page: Page, t: number) => page.waitForFunction((t) => player.now.t > t, t);
const jump = async (page: Page, demo: number, t: number) => {
  await page.evaluate((demo) => player.pick(demo), demo);
  await until(page, 1.2);
  await page.evaluate((t) => player.seek(t), t);
  await until(page, t + 0.2);
};

let errors: string[];
test.beforeEach(async ({ page }) => {
  errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
  page.on('request', (r) => { if (!/^(http:\/\/127\.0\.0\.1:4179|data:|blob:)/.test(r.url())) errors.push(`asks another site: ${r.url()}`); });
});
test.afterEach(() => expect(errors).toEqual([]));

test('starts by itself, rests out of sight, and goes on', async ({ page }) => {
  await page.goto('/?test');
  expect((await now(page)).t).toBeGreaterThan(1); // skips the wait in the recording
  await until(page, 1.9);
  await expect(page.locator('.toggle')).toHaveText('Pause');
  await expect(page.locator('.hint')).toBeHidden();
  await page.locator('footer').scrollIntoViewIfNeeded();
  await expect.poll(async () => (await now(page)).paused).toBe(true);
  const { t } = await now(page);
  await page.waitForTimeout(500);
  expect((await now(page)).t).toBeCloseTo(t, 1);
  await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
  await until(page, t + 0.2);
  expect((await now(page)).demo).toBe(0);
});

test('plays each demo, then the next one, and starts over', async ({ page }) => {
  await page.goto('/?test');
  for (const [demo, end] of [[0, 28.5], [1, 27], [2, 34.5], [3, 79]] as const) {
    await jump(page, demo, end - 3);
    await page.waitForFunction((next) => player.now.demo === next && player.now.t > 1.25, (demo + 1) % 4, { timeout: 15000 });
  }
});

test('the rings keep their speed when the next demo starts by itself', async ({ page }) => {
  await page.goto('/?test');
  for (const [demo, end] of [[0, 28.5], [1, 27], [2, 34.5]] as const) {
    await jump(page, demo, end - 1);
    await page.waitForFunction((next) => player.now.demo === next && player.now.t > 1.25, demo + 1);
  }
  const speed = await page.evaluate(async () => {
    const from = player.now.clock, at = performance.now();
    await new Promise((done) => setTimeout(done, 1500));
    return (player.now.clock - from) / ((performance.now() - at) / 1000);
  });
  expect(speed).toBeGreaterThan(0.5);
  expect(speed).toBeLessThan(1.2);
});

test('waits in the ramen demo play at 1.5×, and the page says so', async ({ page }) => {
  await page.goto('/?test');
  for (const [t, rate, text] of [[12, 1.5, '1.5× speed'], [38, 1, 'Real speed'], [45, 1.5, '1.5× speed'], [63, 1.5, '1.5× speed']] as const) {
    await jump(page, 3, t);
    await expect(page.locator('.speed')).toHaveText(text);
    expect((await now(page)).rate).toBe(rate);
  }
});

test('words fly into the phone', async ({ page }) => {
  await page.goto('/?test');
  await jump(page, 0, 6);
  for (const word of await page.locator('.say').first().locator('.flies').all()) await expect(word).toHaveCSS('opacity', '0');
  await jump(page, 3, 61.5);
  await expect(page.locator('.note')).toContainText('DanDan Ramen');
  await expect(page.locator('.note span').last()).toHaveCSS('opacity', '1');
});

test('buttons: demos, pause, play and the Action button', async ({ page }) => {
  await page.goto('/?test');
  await until(page, 1.25);
  await page.getByRole('button', { name: 'What plant is this?' }).click();
  await until(page, 1.25);
  expect((await now(page)).demo).toBe(2);
  await expect(page.getByRole('button', { name: 'What plant is this?' })).toHaveAttribute('aria-pressed', 'true');
  await page.locator('.toggle').click();
  await expect(page.locator('.toggle')).toHaveText('Play');
  expect((await now(page)).paused).toBe(true);
  await page.evaluate(() => scrollTo({ top: 9999, behavior: 'instant' }));
  await page.waitForTimeout(200);
  await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
  await page.waitForTimeout(300);
  expect((await now(page)).playing).toBe(false);
  await page.locator('.tap').click();
  await until(page, 1.25);
  expect((await now(page)).t).toBeLessThan(3);
});

test('asks for a press when the browser blocks the video', async ({ page }) => {
  await page.addInitScript(() => {
    const play = HTMLMediaElement.prototype.play;
    HTMLMediaElement.prototype.play = function () { return navigator.userActivation?.hasBeenActive || (window as any).pressed ? play.call(this) : Promise.reject(new DOMException('no', 'NotAllowedError')); };
    addEventListener('click', () => { (window as any).pressed = true; }, true);
  });
  await page.goto('/?test');
  await page.locator('.press:visible').last().click();
  await until(page, 1.5);
});

test('waits for a press with reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto('/?test');
  await page.waitForTimeout(600);
  expect(await now(page)).toMatchObject({ playing: false, begun: false, t: expect.closeTo(1.12) });
  await page.locator('.press:visible').last().click();
  await until(page, 1.5);
});

test('goes on without the video', async ({ page }) => {
  await page.route('**/*.mp4', (r) => r.fulfill({ status: 200, contentType: 'video/mp4', body: 'no' }));
  await page.goto('/?test');
  await until(page, 2);
});

test('copies the line, also without a clipboard', async ({ page, context, browserName }) => {
  if (browserName === 'chromium') await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto('/');
  await page.locator('.copy').click();
  await expect(page.locator('.copy')).toHaveText('Copied');
  if (browserName === 'chromium') expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('install airswipe.dev');
  await expect(page.locator('.copy')).toHaveText('Copy', { timeout: 4000 });
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }));
  await page.locator('.copy').click();
  await expect(page.locator('.copy')).toHaveText('Copied');
  expect(await page.evaluate(() => getSelection()?.toString())).toBe('install airswipe.dev');
});

test('fits every width, and is always light', async ({ page }, info) => {
  await page.goto('/?test');
  for (const width of info.project.name.endsWith('phone') ? [320, 390, 430, 768] : [800, 1119, 1120, 1280, 1440, 2200]) {
    await page.setViewportSize({ width, height: 900 });
    const out = await page.evaluate(() => [...document.querySelectorAll('h1, h2, p, button, a, code, dt, dd, li, footer')]
      .filter((el) => { const r = el.getBoundingClientRect(); return r.width && (r.right > innerWidth + 1 || r.left < -1) && !el.closest('.say, .tap'); }).map((el) => el.outerHTML.slice(0, 80)));
    expect(out, `at ${width}`).toEqual([]);
    // The line to copy stays on one line, inside the card.
    expect(await page.locator('.card').evaluate((el) => { const c = el.querySelector('code')!, r = document.createRange(); r.selectNodeContents(c); return r.getClientRects().length === 1 && r.getBoundingClientRect().right < el.getBoundingClientRect().right - 16; }), `line at ${width}`).toBe(true);
    expect(await page.locator('.prompt').evaluate((el) => el.scrollWidth <= el.clientWidth), `button at ${width}`).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
  const back = () => page.locator('.page').evaluate((el) => getComputedStyle(el).backgroundColor);
  await page.emulateMedia({ colorScheme: 'light' });
  expect(await back()).toBe('rgb(237, 242, 242)');
  await page.emulateMedia({ colorScheme: 'dark' });
  expect(await back()).toBe('rgb(237, 242, 242)');
});

test('on phones, the color of the disk goes on below the page, but only at its end', async ({ page }, info) => {
  await page.goto('/');
  const below = page.locator('html'), plain = 'rgb(237, 242, 242)';
  await expect(below).toHaveCSS('background-color', plain);
  await page.evaluate(() => scrollTo({ top: 99999, behavior: 'instant' }));
  await expect(below).toHaveAttribute('data-end');
  await expect(below).toHaveCSS('background-color', info.project.name.endsWith('phone') ? 'rgb(255, 144, 56)' : plain);
  await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
  await expect(below).toHaveCSS('background-color', plain);
});

test('pause stops the rings, and play moves them again', async ({ page }) => {
  await page.goto('/?test');
  await jump(page, 0, 8);
  const rings = () => page.locator('.rings').evaluate((el) => (el as HTMLCanvasElement).toDataURL());
  await page.locator('.toggle').click();
  await page.waitForTimeout(100);
  const paused = await rings();
  expect(paused).not.toBe(await page.evaluate(() => { const c = document.createElement('canvas'), r = document.querySelector<HTMLCanvasElement>('.rings')!; c.width = r.width; c.height = r.height; return c.toDataURL(); }));
  await page.waitForTimeout(500);
  expect(await rings()).toBe(paused);
  await page.locator('.toggle').click();
  await expect.poll(rings).not.toBe(paused);
});
