# The website

One page, made with Vite and TypeScript. The build is a folder of static files that any host can serve.

- `npm run dev` shows it while you change it.
- `npm run build` writes it to `dist/`. Set `SITE_URL=https://…` to the page's address, or link previews have no picture.
- `npm test` builds it and tries it in Chrome and WebKit. The first time, run `npx playwright install webkit`.
- `npm run media` makes the videos in `src/media` again from `../assets/demos/recordings`. Needs ffmpeg.
- `node scripts/preview.mjs` draws the picture for link previews.

`index.html` has all the text. `src/demos.ts` says what happens when in each demo, and `src/player.ts` plays them.
