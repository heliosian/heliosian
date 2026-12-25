import {el, button, say} from '/elements.js';
import {api} from '/api.js';

export function writeWithAI(box, path, ask) {
  const status = el('small', 'describe-status');
  const generate = button('Write with AI', 'sparkle', 'button button-small button-secondary', async () => {
    say(status, 'Writing…');
    const {description} = await api('POST', path, {...ask(), notes: box.value});
    box.value = description;
    box.dispatchEvent(new Event('input', {bubbles: true}));
    box.focus();
  }, status);
  const line = el('div', 'describe-line');
  line.append(generate, status);
  return line;
}

export function writeGuestWords(box, group, kind, heading) {
  return writeWithAI(box, '/api/do/describe-guest-words', () => ({group, kind, heading: heading()}));
}
