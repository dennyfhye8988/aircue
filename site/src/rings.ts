import type { Mode } from './demos';

// The rings behind the phone, as in the app: they hide at rest, are warm while it listens, and blue and swiping while it works.
// Distance between rings, reaction to the voice, swiping, warmth, coolness.
const SHAPES: Record<Mode, number[]> = { rest: [0, 0, 0, 0, 0], listen: [15, 1, 0, 1, 0], work: [-3, 0, 1, 0, 1], sound: [15, 1, 0, 0, 0] };
type Color = [number, number, number];
const REST: Color[] = [[255, 154, 46], [255, 100, 64], [168, 116, 236], [63, 116, 255]];
const WARM: Color[] = [[255, 138, 36], [255, 81, 40], [255, 79, 120], [154, 116, 242]];
const COOL: Color[] = [[154, 124, 245], [91, 120, 255], [42, 92, 240], [56, 160, 255]];

const hue = (list: Color[], u: number) => {
  const f = Math.min(2.999, u * 3), i = Math.floor(f);
  return list[i]!.map((v, k) => v + (list[i + 1]![k]! - v) * (f - i));
};

export class Rings {
  private shape = [0, 0, 0, 0, 0];
  /** Nothing to see and nothing to move. */
  idle = true;

  constructor(private canvas: HTMLCanvasElement) {}

  /** loud: how loud it was some seconds ago, from 0 to 1. */
  draw(o: { dt: number; clock: number; scale: number; calm: boolean; mode: Mode; loud: (ago: number) => number }) {
    const { dt, clock, scale: s, calm, mode, loud } = o, el = this.canvas, g = el.getContext('2d');
    if (!g) return;
    const to = SHAPES[mode], k = calm ? 1 : 1 - Math.exp(-dt * 6);
    this.shape = this.shape.map((v, i) => v + (to[i]! - v) * k);
    this.idle = mode === 'rest' && this.shape.every((v) => Math.abs(v) < 0.01);
    const [gap, voice, sweep, warm, cool] = this.shape as [number, number, number, number, number];
    const dpr = Math.min(2, devicePixelRatio || 1), w = el.offsetWidth, h = el.offsetHeight;
    const pw = Math.round(w * dpr), ph = Math.round(h * dpr);
    if (el.width !== pw || el.height !== ph) { el.width = pw; el.height = ph; }
    g.setTransform(dpr, 0, 0, dpr, pw / 2, ph / 2);
    g.clearRect(-w / 2, -h / 2, w, h);
    if (this.idle) return;
    for (let i = 11; i > 0; i--) {
      const u = (i - 1) / 10, v = voice * (calm ? 0.4 : loud(i * 0.05)), a = clock * 1.7 - i * 0.12;
      const x = calm ? 0 : sweep * 210 * s * Math.sin(a), y = calm ? 0 : -sweep * 90 * s * Math.cos(2 * a);
      const r = (218 + 30 * sweep + i * (gap + 9 * v)) * s;
      const hot = hue(WARM, u), cold = hue(COOL, u);
      const color = hue(REST, u).map((q, n) => Math.round(q + (hot[n]! - q) * warm + (cold[n]! - q) * cool));
      g.strokeStyle = `rgba(${color.join(',')},${(0.83 - 0.66 * u).toFixed(2)})`;
      g.lineWidth = 1.75;
      g.beginPath();
      for (let n = 0; n <= 72; n++) {
        const b = (n / 36) * Math.PI;
        const q = r * (1 + ((0.03 * v * i) / 11) * (Math.sin(3 * b + clock + i * 0.2) + Math.sin(5 * b - clock * 0.8)));
        g.lineTo(x + q * Math.cos(b), y + q * Math.sin(b));
      }
      g.stroke();
    }
  }
}
