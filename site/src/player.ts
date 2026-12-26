import { DEMOS, type Mode, type Say } from './demos';
import { Rings } from './rings';

const clamp = (v: number) => Math.max(0, Math.min(1, v));
const part = (t: number, from: number, to: number) => clamp((t - from) / (to - from));
const soft = (p: number) => p * p * (3 - 2 * p);

const find = <T extends HTMLElement>(selector: string) => {
  const el = document.querySelector<T>(selector);
  if (!el) throw new Error(`The page has no ${selector}`);
  return el;
};
const make = (tag: string, name = '', text = '') => {
  const el = document.createElement(tag);
  if (name) el.className = name;
  el.textContent = text;
  return el;
};

interface Block {
  el: HTMLElement; say: Say; low: number; height: number;
  ways: { el: HTMLElement; at: number; scale: number; dx: number; dy: number }[];
}

/** Plays the demos one after another. What was said stands beside the phone, and each word flies into it when it is heard. */
export class Player {
  private page = find('.page');
  private words = find('.words');
  private phone = find('.demos .phone');
  private film = find<HTMLVideoElement>('.screen video');
  private first = find<HTMLImageElement>('.screen img');
  private button = find('.action');
  private ripples = [...document.querySelectorAll<HTMLElement>('.ripple')];
  private ear = find('.ear');
  private speed = find('.speed');
  private toggle = find('.toggle');
  private tabs = [...document.querySelectorAll<HTMLElement>('.tabs button')];
  private bars = [...document.querySelectorAll<HTMLElement>('.bar')];
  private rings = new Rings(find<HTMLCanvasElement>('.rings'));
  private still = matchMedia('(prefers-reduced-motion: reduce)');
  private narrow = matchMedia('(max-width: 1119.98px)');

  private index = 0;
  private playing: boolean;
  /** False while the Action button asks to be pressed. */
  private begun: boolean;
  /** True after the first demo, so the next ones fade in. */
  private turned = false;
  private seen = false;
  /** The recording can't be loaded. Then the clock sets the time. */
  private lost = false;
  private t = 0;
  private clock = 0;
  private frame = 0;
  private blocks: Block[] = [];
  private lines: HTMLElement[] = [];

  constructor() {
    // The demos start by themselves, unless the visitor asked for less motion.
    this.playing = this.begun = !this.still.matches;
    this.film.muted = true;
    this.film.addEventListener('error', () => { this.lost = true; this.wake(); });
    for (const el of document.querySelectorAll('.press')) el.addEventListener('click', () => this.play(1.25));
    this.toggle.addEventListener('click', () => (this.playing ? this.pause() : this.play()));
    this.tabs.forEach((el, i) => el.addEventListener('click', () => this.pick(i)));
    this.load();
    this.show();

    const again = () => { this.measure(); this.draw(0); this.wake(); };
    this.still.addEventListener('change', again);
    this.narrow.addEventListener('change', () => { this.write(); again(); });
    new ResizeObserver(again).observe(this.page);
    void document.fonts.ready.then(again);
    // Rests while the phone can't be seen.
    new IntersectionObserver((all) => {
      this.seen = all[all.length - 1]!.isIntersecting;
      if (!this.seen) this.film.pause();
      else if (this.playing) this.roll();
      this.wake();
    }, { threshold: 0.2 }).observe(this.phone);
  }

  /** For tests. */
  get now() {
    return { demo: this.index, t: this.t, clock: this.clock, playing: this.playing, begun: this.begun, paused: this.film.paused, rate: this.film.playbackRate };
  }

  private get demo() { return DEMOS[this.index]!; }
  /** Just before the Action button is pressed. The recordings show the home screen for longer. */
  private get start() { return this.demo.press - 0.3; }

  /** Shows the current demo from its start. */
  private load() {
    this.t = this.start;
    this.lost = false;
    this.first.src = this.demo.first;
    this.film.setAttribute('aria-label', this.demo.about);
    this.film.preload = this.playing ? 'auto' : 'metadata';
    this.film.src = `${this.demo.film}#t=${this.start.toFixed(2)}`;
    this.write();
  }

  private write() {
    const { says, note, size } = this.demo;
    this.words.replaceChildren(...says.map((say) => {
      const p = make('p', 'say');
      p.style.fontSize = `${size[this.narrow.matches ? 1 : 0]}px`;
      for (const text of say.text.split(' ')) {
        const word = make('span', 'word', text), flies = make('span', 'flies', text);
        flies.ariaHidden = 'true';
        word.append(flies);
        p.append(word, ' ');
      }
      return p;
    }));
    this.lines = [];
    if (!note) return;
    const el = make('div', 'note'), body = make('p'), lead = make('p', 'lead', note.lead);
    this.lines = [lead, ...note.lines.map((line) => make('span', '', `${line} `))];
    body.append(...this.lines.slice(1));
    el.append(lead, body);
    this.words.append(el);
  }

  /** What doesn't change from frame to frame. */
  private show() {
    this.page.toggleAttribute('data-begun', this.begun);
    this.toggle.textContent = this.playing ? 'Pause' : 'Play';
    this.tabs.forEach((el, i) => el.setAttribute('aria-pressed', String(i === this.index)));
  }

  /** Where each word is and has to go. Offsets don't change with transforms. */
  private measure() {
    const place = (el: Element | null): [number, number] => {
      let x = 0, y = 0;
      for (let n = el as HTMLElement | null; n && n !== this.page; n = n.offsetParent as HTMLElement | null) { x += n.offsetLeft; y += n.offsetTop; }
      return [x, y];
    };
    const [ox, oy] = place(this.phone), s = this.phone.offsetWidth / 455, d = this.demo, font = d.size[this.narrow.matches ? 1 : 0];
    const note = this.words.querySelector<HTMLElement>('.note');
    this.blocks = [...this.words.querySelectorAll<HTMLElement>('.say')].map((el, i) => {
      const say = d.says[i]!, low = say.below && note ? note.offsetHeight + 24 : 0;
      const ways = [...el.querySelectorAll<HTMLElement>('.flies')].map((w, k) => {
        const [x, y] = place(w.offsetParent), [at, px, py] = say.at[k]!;
        return {
          el: w, at, scale: ((i ? 9 : 30) * s) / font,
          dx: ox + (15 + (px * 425) / 720) * s - x - w.offsetWidth / 2,
          dy: oy + (15 + (py * 920) / 1560) * s - y - low - w.offsetHeight / 2,
        };
      });
      return { el, say, low, height: el.offsetHeight, ways };
    });
  }

  private mode(): Mode {
    let m: Mode = 'rest';
    if (this.begun) for (const [at, name] of this.demo.modes) if (this.t >= at) m = name;
    return this.t >= this.demo.end - 0.6 ? 'rest' : m;
  }

  private loud(t: number, mode: Mode) {
    if (mode === 'sound') return t < 23.7 ? 0 : 0.45 + 0.55 * Math.abs(Math.sin(t * 6.4)) ** 3;
    let v = 0;
    for (const say of this.demo.says) for (const [at] of say.at) {
      const by = t - at + 0.1;
      v = Math.max(v, Math.exp(by > 0 ? -by * 5 : by * 16));
    }
    return v;
  }

  private rate() {
    for (const [from, to, by] of this.demo.fast ?? []) if (this.t >= from && this.t < to) return by;
    return 1;
  }

  private draw(dt: number) {
    const t = this.t, d = this.demo, calm = this.still.matches, s = this.phone.offsetWidth / 455;
    const fresh = this.playing && this.turned ? part(t, this.start, this.start + 0.4) : 1;
    for (const { el, say, low, height, ways } of this.blocks) {
      const come = say.come ? soft(part(t, say.come, say.come + 0.5)) : fresh, up = say.up ? soft(part(t, say.up, say.up + 0.6)) : 0;
      const y = low + (say.come && !calm ? 28 * (1 - come) : 0) - up * (height * 0.42 + 20);
      el.style.transform = `translateY(${y.toFixed(1)}px) scale(${(1 - 0.58 * up).toFixed(3)})`;
      el.style.opacity = String(come * (say.gone ? 1 - part(t, say.gone, say.gone + 0.4) : 1));
      for (const w of ways) {
        const p = part(t, w.at - 0.55, w.at), e = soft(p);
        w.el.style.color = t > w.at - 0.69 ? 'var(--live)' : '';
        w.el.style.opacity = String(1 - part(p, 0.8, 1));
        w.el.style.transform = calm ? 'none'
          : `translate(${(w.dx * e).toFixed(1)}px,${(w.dy * e - 70 * s * Math.sin(Math.PI * p)).toFixed(1)}px) scale(${(1 + (w.scale - 1) * e).toFixed(3)})`;
      }
    }
    this.lines.forEach((el, i) => { const at = d.note!.at[i]!; el.style.opacity = String(soft(part(t, at, at + 0.5))); });

    // The Action button. Before the first demo, it asks to be pressed.
    const invite = !this.begun, at = d.press;
    const push = soft(part(t, at - 0.14, at)) * (1 - soft(part(t, at + 0.16, at + 0.4)));
    this.button.style.transform = `translateX(${(5 * push).toFixed(1)}px)`;
    this.button.style.background = invite || (t > at - 0.14 && t < at + 0.4) ? 'var(--live)' : '';
    this.ripples.forEach((el, i) => {
      const p = invite ? (calm ? (i ? 0 : 0.35) : (this.clock / 2.4 + i * 0.5) % 1) : part(t, at + i * 0.18, at + 0.9 + i * 0.18);
      el.style.opacity = String(p > 0 && p < 1 ? 0.9 * (1 - p) : 0);
      el.style.transform = `scale(${(calm ? 0.8 : 0.2 + (invite ? 0.9 : 1.5) * (1 - (1 - p) ** 2)).toFixed(3)})`;
    });

    // The microphone in the island hears each word of the later requests.
    let heard = 0;
    for (const say of d.says.slice(1)) for (const [w] of say.at) if (t >= w - 0.06) heard = w;
    const h = heard ? part(t, heard - 0.06, heard + 0.45) : 1;
    this.ear.style.opacity = String(h < 1 ? 1 - h : 0);
    this.ear.style.transform = `scale(${(calm ? 1 : 0.7 + 0.9 * h).toFixed(3)})`;

    this.bars.forEach((el, i) => { el.style.transform = `scaleX(${(i < this.index ? 1 : i > this.index ? 0 : clamp((t - this.start) / (d.end - this.start))).toFixed(4)})`; });
    const rate = this.rate(), text = rate > 1 ? `${rate}× speed` : 'Real speed';
    if (this.speed.textContent !== text) this.speed.textContent = text;
    const mode = this.mode();
    this.rings.draw({ dt, clock: this.clock, scale: s, calm, mode, loud: (ago) => this.loud(t - ago, mode) });
  }

  /** Moves while there is something to move, and only when it can be seen. */
  private wake() {
    if (this.frame || !this.seen) return;
    let last = performance.now();
    const tick = (now: number) => {
      const dt = Math.min(0.05, Math.max(0, (now - last) / 1000));
      last = now;
      this.clock += dt;
      if (this.playing) this.go(dt);
      this.draw(dt);
      // Pause also stops the rings.
      const busy = this.playing || (!this.still.matches && !this.begun);
      // Set only here: the next demo starts during a tick, and calls wake. That must not start a second loop.
      this.frame = this.seen && busy ? requestAnimationFrame(tick) : 0;
    };
    this.frame = requestAnimationFrame(tick);
  }

  private go(dt: number) {
    const d = this.demo, rate = this.rate(), film = this.film;
    // The recording sets the time. After it, and without it, the clock does.
    if (!this.lost && this.t < d.stop) {
      if (film.playbackRate !== rate) film.playbackRate = rate;
      if (film.readyState > 0) this.t = film.ended || film.currentTime >= d.stop - 0.05 ? d.stop : Math.max(this.t, film.currentTime);
    } else this.t += dt * rate;
    if (this.t >= d.end) this.pick((this.index + 1) % DEMOS.length);
  }

  pick(index: number) {
    this.index = index;
    this.turned = this.playing = this.begun = true;
    this.load();
    this.show();
    this.measure();
    this.roll();
  }

  seek(t: number) {
    this.t = t;
    if (!this.lost) this.film.currentTime = t;
  }

  private play(from?: number) {
    if (from !== undefined) this.seek(from);
    this.playing = this.begun = true;
    this.show();
    this.roll();
  }

  private pause() {
    this.playing = false;
    this.film.pause();
    this.show();
  }

  private roll() {
    if (this.seen && !this.lost && this.t < this.demo.stop) {
      this.film.play().catch((e: unknown) => {
        // Some browsers don't let a video start by itself, for example to save power. Then the Action button asks to be pressed.
        if (!(e instanceof DOMException) || e.name !== 'NotAllowedError') return;
        this.playing = false;
        this.begun = this.t > this.start + 0.05;
        this.show();
        this.draw(0);
      });
    }
    this.wake();
  }
}
