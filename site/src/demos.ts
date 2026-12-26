import band from './media/band.mp4';
import bandFirst from './media/band.jpg';
import groceries from './media/groceries.mp4';
import groceriesFirst from './media/groceries.jpg';
import plant from './media/plant.mp4';
import plantFirst from './media/plant.jpg';
import ramen from './media/ramen.mp4';
import ramenFirst from './media/ramen.jpg';

export type Mode = 'rest' | 'listen' | 'work' | 'sound';
/** When a word shows up in Airswipe, in seconds, and where, in the recording's 720 by 1560. */
export type Heard = [at: number, x: number, y: number];

export interface Say {
  text: string;
  /** One for each word. */
  at: Heard[];
  /** When it appears, makes room for the next one, and leaves. */
  come?: number;
  up?: number;
  gone?: number;
  /** Goes under the note. */
  below?: boolean;
}

export interface Demo {
  film: string;
  first: string;
  about: string;
  /** Where the recording ends, and how long its last picture stays. */
  stop: number;
  end: number;
  /** Text size on wide and narrow screens. */
  size: [number, number];
  /** When the Action button is pressed. */
  press: number;
  says: Say[];
  modes: [number, Mode][];
  /** What Airswipe wrote, in English. */
  note?: { lead: string; lines: string[]; at: number[] };
  /** Waiting parts that play faster: from, to, speed. The page says so. */
  fast?: [number, number, number][];
}

/** Later requests go to the microphone in the Dynamic Island. */
const mic = (...times: number[]): Heard[] => times.map((t) => [t, 228, 53]);

// In the same order as the buttons in index.html.
export const DEMOS: Demo[] = [
  {
    film: band, first: bandFirst,
    about: 'Screen recording: Airswipe finds the band Lordi in Apple Music and plays its top song',
    stop: 26.5, end: 28.5, size: [66, 36], press: 1.42,
    says: [
      { text: 'Find me this band on Apple Music', up: 18.3, at: [[3.8, 319, 271], [3.8, 408, 271], [4.3, 446, 271], [4.5, 487, 271], [5.0, 538, 271], [5.3, 576, 271], [5.4, 425, 330]] },
      { text: 'Start playing the top song', come: 18.6, at: mic(20.1, 20.45, 20.8, 20.95, 21.2) },
    ],
    modes: [[2.5, 'listen'], [6, 'work'], [18.8, 'listen'], [21.6, 'work'], [23.7, 'sound']],
  },
  {
    film: groceries, first: groceriesFirst,
    about: 'Screen recording: Airswipe looks at groceries through the camera and adds them to the Groceries list',
    stop: 24.9, end: 27, size: [66, 36], press: 1.42,
    says: [
      { text: 'Add these items to my grocery list', at: [[3.5, 360, 271], [3.8, 403, 271], [4.0, 461, 271], [4.2, 526, 271], [4.5, 547, 271], [4.7, 583, 271], [5.0, 442, 330]] },
    ],
    modes: [[2.5, 'listen'], [5.8, 'work'], [22.5, 'rest']],
  },
  {
    film: plant, first: plantFirst,
    about: 'Screen recording: Airswipe looks at a plant through the camera and adds a weekly reminder to check it',
    stop: 32.5, end: 34.5, size: [58, 32], press: 1.46,
    says: [
      {
        text: 'What plant is this? Remind me to water it as often as it needs.',
        at: [[3.2, 360, 271], [3.6, 413, 271], [4.2, 475, 271], [4.3, 497, 271], [5.1, 514, 271], [5.1, 629, 271], [5.3, 394, 330], [5.7, 384, 330], [6.4, 362, 330], [6.4, 403, 330], [6.6, 492, 330], [7.3, 535, 330], [7.3, 576, 330], [7.6, 605, 330]],
      },
    ],
    modes: [[2.5, 'listen'], [8.6, 'work'], [30, 'rest']],
  },
  {
    film: ramen, first: ramenFirst,
    about: 'Screen recording: Airswipe finds a ramen place in Google Maps, then writes and sends a message about it to Elsa in Swedish',
    stop: 75, end: 79, size: [46, 28], press: 1.42,
    says: [
      {
        text: 'Use Google Maps to find me the top rated ramen place in Odenplan in Stockholm', up: 35.7, gone: 56.2,
        at: [[3.85, 360, 271], [4.25, 408, 271], [4.55, 473, 271], [5.05, 540, 271], [5.25, 564, 271], [5.55, 605, 271], [5.75, 394, 330], [5.95, 391, 330], [6.25, 432, 330], [7.15, 492, 330], [7.65, 564, 330], [8.35, 624, 330], [8.75, 360, 388], [9.05, 494, 388], [9.35, 511, 388]],
      },
      {
        text: 'Open my favorites and start preparing a message to Elsa with details of the restaurant', come: 36, up: 56.4,
        at: mic(38.0, 38.2, 38.6, 39.1, 39.4, 39.9, 40.15, 40.5, 40.7, 41.0, 41.3, 41.7, 41.9, 42.05, 42.5),
      },
      { text: 'Send', come: 68.7, below: true, at: mic(70.65) },
    ],
    note: {
      lead: 'Airswipe writes in Swedish, like the rest of the chat. It says:',
      lines: ['My vote is DanDan Ramen at Odenplan!', 'They have 4.7 out of 5 on Google from 561 reviews.', 'It costs around 100–200 kr per person, and they open at 12.', 'Shall we try it this weekend?'],
      at: [57.6, 58.5, 59.1, 59.9, 60.8],
    },
    fast: [[10.5, 35, 1.5], [44, 56, 1.5], [62.5, 68.2, 1.5]],
    modes: [[2.6, 'listen'], [10, 'work'], [36.5, 'listen'], [43, 'work'], [62.5, 'rest'], [69.5, 'listen'], [71, 'work'], [72.5, 'rest']],
  },
];
