import {host} from '/guesthost.js';
import {el, svg, attempt} from '/elements.js';
import {listed, relativesOf, emailOf} from '/directory.js';
import {answerFor as answerOnList} from '/guestlist.js';
import {standardWords} from '/themes.js';

export function copiesParents(rows) {
  const sending = new Set(rows.map(r => r.key));
  return rows.some(r => relativesOf({id: r.key}, 'parents').some(p => !sending.has(p.id) && emailOf(p)));
}

export function sendingWords(e, copied) {
  const each = e.start ? 'Each gets an email with the calendar invite.' : 'Each gets an email.';
  if (!copied) {
    return each;
  }
  const student = 'When a student’s parents aren’t being sent one too, they’re copied on the student’s';
  return e.start ? `${each} ${student}, which has no calendar invite. The calendar invite goes to the student alone, once they’re down as Yes.` : `${each} ${student}.`;
}

export function answerWords(holder) {
  return {...standardWords, ...holder.answerWords};
}

export function answerChoices(row, e) {
  const words = answerWords(e);
  return ['yes', 'maybe', 'no'].filter(word => word !== 'maybe' || (row.answerGroups && row.answerGroups.maybe)).map(word => [word, words[word]]);
}

export function answerLabel(row, view) {
  const words = answerWords(view);
  return row.answer ? words[row.answer] : view.host || row.mine ? words.none : 'Invited';
}

export function answerIcon(word) {
  return word === 'yes' ? 'check' : word === 'no' ? 'close' : word === 'maybe' ? 'clock' : 'info';
}

export async function answerFor(e, row, next) {
  if (row.key === host.me().id) {
    await host.answer(e, next);
    return;
  }
  await answerOnList(row, next);
}

export function answerButtons(row, e, onChange, {small = true} = {}) {
  const wrap = el('div', 'rsvp-mini' + (small ? ' is-small' : ''));
  const paint = () => {
    wrap.replaceChildren();
    for (const [word, label] of answerChoices(row, e)) {
      const b = el('button', 'rsvp-mini-choice rsvp-mini-' + word + (row.answer === word ? ' is-on' : ''));
      b.type = 'button';
      b.append(svg(answerIcon(word)), el('span', '', label));
      b.disabled = !row.mine;
      b.addEventListener('click', () => attempt(b, async () => {
        const next = row.answer === word ? '' : word;
        await answerFor(e, row, next);
        row.answer = next;
        paint();
        onChange(row, next);
      }));
      wrap.append(b);
    }
  };
  paint();
  return wrap;
}

export function ticketWords(ticket) {
  return ticket === 'ticket' ? 'Purchased ticket' : ticket === 'free' ? 'Free ticket' : 'No ticket';
}

export function ticketDetail(ticket) {
  return ticket === 'ticket' ? 'Their household bought a ticket on Helios Celebrate.'
    : ticket === 'free' ? 'A place the hosts gave at no charge.'
      : 'Invited, with no ticket to the party. Tickets are on the party page on Helios Celebrate.';
}

export function stamp(s) {
  const day = (s || '').slice(0, 10);
  const d = day ? new Date(day + 'T12:00:00') : null;
  return d && !isNaN(d) ? d.toLocaleDateString('en-US', {month: 'short', day: 'numeric'}) : '';
}

function moment(s) {
  const d = s && s.length >= 16 ? new Date(s.slice(0, 10) + 'T' + s.slice(11, 16) + ':00') : null;
  return d && !isNaN(d) ? d.toLocaleDateString('en-US', {month: 'short', day: 'numeric'}) + ' ' + d.toLocaleTimeString('en-US', {hour: 'numeric', minute: '2-digit'}) : stamp(s);
}

export function answeredWords(r) {
  if (!r.answer) {
    return '';
  }
  const bits = [];
  if (r.answeredBy) {
    bits.push(`by ${r.answeredBy}`);
  }
  if (r.answeredAt) {
    bits.push(moment(r.answeredAt));
  }
  return bits.join(' · ');
}

export function pickerPeople(keep) {
  return async () => (await listed()).filter(keep);
}
