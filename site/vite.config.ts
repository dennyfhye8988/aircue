import { readFileSync } from 'node:fs';
import { defineConfig, type HtmlTagDescriptor } from 'vite';

// The page's address, such as https://example.com. Link previews need it: SITE_URL=https://example.com npm run build
const url = process.env.SITE_URL?.replace(/\/$/, '');

export default defineConfig({
  // Works at the top of a domain and in a folder, as on GitHub Pages.
  base: './',
  build: { assetsInlineLimit: 0 },
  preview: { allowedHosts: ['.ts.net'] },
  plugins: [{
    // Agents that are told to install airswipe.dev find this through the link on the page.
    name: 'guide',
    generateBundle() {
      this.emitFile({ type: 'asset', fileName: 'setup.md', source: readFileSync('../docs/guides/master.md') });
    },
  }, {
    name: 'address',
    transformIndexHtml(): HtmlTagDescriptor[] {
      if (!url) return [];
      const meta = (property: string, content: string): HtmlTagDescriptor => ({ tag: 'meta', attrs: { property, content }, injectTo: 'head' });
      return [
        { tag: 'link', attrs: { rel: 'canonical', href: `${url}/` }, injectTo: 'head' },
        meta('og:url', `${url}/`), meta('og:image', `${url}/preview.png`), meta('og:image:width', '1200'), meta('og:image:height', '630'),
        meta('og:image:alt', 'The Airswipe logo, and its disk swiping in to tap an app on an iPhone'),
      ];
    },
  }],
});
