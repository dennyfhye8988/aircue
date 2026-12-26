import '@fontsource-variable/inter/wght.css';
import './style.css';
import { Player } from './player';

const player = new Player();
// For the tests in tests/.
if (new URLSearchParams(location.search).has('test')) Object.assign(window, { player });

// At the end of the page, what shows below it has the color of the disk. See style.css.
new IntersectionObserver((all) => document.documentElement.toggleAttribute('data-end', all[all.length - 1]!.isIntersecting))
  .observe(document.querySelector('footer')!);

const button = document.querySelector<HTMLButtonElement>('.copy')!, line = document.querySelector<HTMLElement>('.prompt code')!;
let wait = 0;
const copied = () => {
  button.textContent = 'Copied';
  clearTimeout(wait);
  wait = window.setTimeout(() => { button.textContent = 'Copy'; }, 2000);
};
/** For pages without https, where there is no clipboard. Leaves the text selected, so it can also be copied by hand. */
const mark = () => {
  const range = document.createRange(), all = getSelection();
  range.selectNodeContents(line);
  all?.removeAllRanges();
  all?.addRange(range);
  if (document.execCommand('copy')) copied();
};
button.addEventListener('click', () => {
  if (navigator.clipboard) navigator.clipboard.writeText(line.textContent).then(copied, mark);
  else mark();
});
