# The website

One page, made with Vite and TypeScript. The build is a folder of static files that any host can serve.

- `npm run dev` shows it while you change it.
- `npm run build` writes it to `dist/`. Set `SITE_URL=https://…` to the page's address, or link previews have no picture.
- `npm test` builds it and tries it in Chrome and WebKit. The first time, run `npx playwright install webkit`.
- `../site-tests.sh` does that too, on a Mac, and notes in `.github/site-tested` that this version passed. Commit that file
  with your change, or GitHub tests it again on one of its Macs, which can take hours to get.
- `npm run deploy` builds it and puts it on airswipe.dev, which is on Cloudflare (`wrangler.jsonc`). Only GitHub does this,
  when the site or the setup guide changes on main (`.github/workflows/site.yml`).
- `npm run media` makes the videos in `src/media` again from `../assets/demos/recordings`. Needs ffmpeg.
- `node scripts/preview.mjs` draws the picture for link previews.

`public/_redirects` sends `airswipe.dev/install.sh` and `airswipe.dev/releases/…` to GitHub's releases. Every installed airswipe
uses those for its updates, so keep them working.

`index.html` has all the text. `src/demos.ts` says what happens when in each demo, and `src/player.ts` plays them.
