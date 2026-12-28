// airswipe.dev is the old address: its pages are at aircue.dev now. Installed copies of airswipe still get their updates
// through its /install.sh and /releases (public/_redirects), so those must keep working there.
//
// Safari only plays a video if it can ask for parts of it, which Cloudflare's static files can't do. Only the pages and
// videos come through here (wrangler.jsonc); everything else is served without code.
export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.hostname === 'airswipe.dev' && !url.pathname.startsWith('/assets/')) {
      url.hostname = 'aircue.dev';
      return Response.redirect(url.href, 301);
    }
    const range = /^bytes=(\d*)-(\d*)$/.exec(request.headers.get('Range') ?? '');
    const headers = new Headers(request.headers);
    headers.delete('Range');
    const file = await env.ASSETS.fetch(new Request(request, { headers }));
    if (file.status !== 200) return file;
    const answer = new Headers(file.headers);
    answer.set('Accept-Ranges', 'bytes');
    if (request.method !== 'GET' || !range || (!range[1] && !range[2])) return new Response(file.body, { headers: answer });

    const all = await file.arrayBuffer();
    const size = all.byteLength;
    // "-500" is the last 500 bytes.
    const from = range[1] ? Number(range[1]) : Math.max(0, size - Number(range[2]));
    const to = range[1] && range[2] ? Math.min(Number(range[2]), size - 1) : size - 1;
    if (from > to) return new Response(null, { status: 416, headers: { 'Content-Range': `bytes */${size}` } });
    answer.set('Content-Range', `bytes ${from}-${to}/${size}`);
    answer.set('Content-Length', String(to - from + 1));
    return new Response(all.slice(from, to + 1), { status: 206, headers: answer });
  },
};
