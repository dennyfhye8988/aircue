# The website

One page, made with Vite and TypeScript. The build is a folder of static files that any host can serve.

- `npm run dev` shows it while you change it.
- `npm run build` writes it to `dist/`. Set `SITE_URL=https://…` to the page's address, or link previews have no picture.
- `npm run deploy` builds it and puts it on airswipe.dev, which is on Cloudflare (`wrangler.jsonc`). GitHub does this when
  the site changes on main (`.github/workflows/site.yml`). By hand, it asks you to sign in.
- `npm test` builds it and tries it in Chrome and WebKit. The first time, run `npx playwright install webkit`.
- `npm run media` makes the videos in `src/media` again from `../assets/demos/recordings`. Needs ffmpeg.
- `node scripts/preview.mjs` draws the picture for link previews.

`public/_redirects` sends `airswipe.dev/install.sh` and `airswipe.dev/releases/…` to GitHub's releases. Every installed airswipe
uses those for its updates, so keep them working.

`index.html` has all the text. `src/demos.ts` says what happens when in each demo, and `src/player.ts` plays them.
