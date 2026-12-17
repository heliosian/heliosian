import {el} from '/elements.js';
import {amountOk, centsOf, money} from '/addons.js';
import {unpaidNotice} from '/visitortickets.js';

function googleButton(clientId, endpoint, status, signedIn) {
  const holder = el('div', 'seat-sign-in');
  const script = el('script');
  script.src = 'https://accounts.google.com/gsi/client';
  script.async = true;
  script.addEventListener('load', () => {
    window.google.accounts.id.initialize({
      client_id: clientId,
      callback: async ({credential}) => {
        try {
          const response = await fetch(endpoint + '/sign-in', {
            method: 'POST',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({credential}),
          });
          if (!response.ok) {
            throw new Error((await response.text()).trim());
          }
          await signedIn();
        } catch (err) {
          status.textContent = err.message;
        }
      },
    });
    window.google.accounts.id.renderButton(holder, {type: 'standard', size: 'large', shape: 'pill', text: 'continue_with'});
  });
  script.addEventListener('error', () => {
    status.textContent = 'Google sign-in could not load. Reload the invitation to try again.';
  });
  holder.append(script);
  return holder;
}

function choices(label, options, selected, changed) {
  const group = el('div', 'visitor-choices seat-choices');
  group.setAttribute('role', 'group');
  group.setAttribute('aria-label', label);
  for (const [value, words, extra] of options) {
    const pick = extra ? el('div', 'seat-choice seat-other', words) : el('button', 'seat-choice', words);
    if (extra) {
      pick.setAttribute('role', 'button');
      pick.tabIndex = 0;
      pick.append(extra);
      pick.addEventListener('keydown', ev => {
        if (ev.target === pick && (ev.key === 'Enter' || ev.key === ' ')) {
          ev.preventDefault();
          pick.click();
        }
      });
    } else {
      pick.type = 'button';
    }
    pick.setAttribute('aria-pressed', String(value === selected));
    pick.addEventListener('click', () => {
      for (const button of group.children) {
        button.setAttribute('aria-pressed', String(button === pick));
      }
      changed(value);
    });
    group.append(pick);
  }
  return group;
}

export function seatRsvp(endpoint, closed, preview, gated) {
  const panel = el('section', 'visitor-rsvp');
  const status = el('p', 'visitor-note seat-rsvp-status');
  status.setAttribute('role', 'status');
  panel.append(status);

  async function request(body) {
    const response = await fetch(endpoint, body ? {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(body),
    } : {cache: 'no-store'});
    if (!response.ok) {
      const error = (await response.text()).trim();
      throw new Error(error || 'Could not load or save your RSVP. Try again.');
    }
    return response.json();
  }

  function render(state, message = '', fromCheckout = false) {
    status.textContent = message;
    const manage = state.manage ? el('a', 'visitor-link', 'Manage invitation') : null;
    if (manage) {
      manage.href = state.manage;
    }
    if (state.readOnly) {
      const answer = state.seats === null ? 'No RSVP yet.' : `RSVP for ${state.seats} ${state.seats === 1 ? 'seat' : 'seats'}.`;
      panel.replaceChildren(
        el('h2', 'visitor-title', 'RSVP'),
        el('p', 'visitor-note', 'Read-only in Spoof Mode.'),
        el('p', 'visitor-note', answer),
        ...(state.donated ? [el('p', 'visitor-note', `Donated ${money(state.donated)}.`)] : []),
        ...(manage ? [manage] : []),
      );
      return;
    }
    if (closed) {
      panel.replaceChildren(el('p', 'visitor-note', closed), ...(manage ? [manage] : []));
      return;
    }
    if (state.clientId) {
      panel.replaceChildren(el('h2', 'visitor-title', 'RSVP'), googleButton(state.clientId, endpoint, status, async () => render(await request())), status);
      return;
    }
    const returning = state.seats !== null || state.donated > 0;
    let seats = state.seats ?? 1;
    let donation = returning ? 0 : state.donation?.default || 0;
    const form = el('form', 'seat-rsvp-form');
    const seatLabel = 'How many people are coming?';
    form.append(el('h3', 'visitor-subtitle', seatLabel), choices(seatLabel,
      Array.from({length: state.limit + 1}, (_, i) => [i, String(i)]), seats, value => {
        seats = value;
      }));
    const custom = el('input', 'seat-other-amount');
    custom.inputMode = 'decimal';
    custom.value = '100';
    custom.setAttribute('aria-label', 'Other donation amount in dollars');
    const field = el('span', 'seat-other-field', '$');
    field.append(custom);
    if (state.donation) {
      const donationLabel = state.donated ? 'Make an additional donation?' : 'Would you like to donate?';
      form.append(el('h3', 'visitor-subtitle', donationLabel));
      if (state.donation.about) {
        form.append(el('p', 'visitor-note', state.donation.about));
      }
      const group = choices(donationLabel, [...state.donation.amounts.map(cents => [cents, money(cents)]), ['other', 'Other', field], [0, 'Maybe later']], donation, value => {
        donation = value;
        if (value === 'other' && document.activeElement !== custom) {
          custom.focus();
          custom.select();
        }
      });
      group.classList.add('seat-donation');
      custom.addEventListener('input', () => {
        if (donation !== 'other') {
          custom.closest('.seat-other').click();
        }
      });
      form.append(group);
    }
    const send = el('button', 'visitor-send', returning ? 'Update RSVP' : 'Submit RSVP');
    send.type = 'submit';
    form.append(send);
    const unpaid = unpaidNotice('Your donation is still unpaid. You can pay now or use the link in your donation email.');
    const compact = state.donated > 0 || (fromCheckout && state.seats !== null);
    let title = 'Reserve your seats';
    if (state.seats > 0) {
      title = `You’re on the list for ${state.seats}`;
    } else if (compact && state.seats === 0) {
      title = 'Your RSVP is for 0 seats';
    }
    panel.replaceChildren(el('h2', 'visitor-title', title));
    if (state.donated > 0) {
      panel.append(el('p', 'visitor-note', `You’ve donated ${money(state.donated)}. Thank you!`));
    }
    if (fromCheckout) {
      const checkout = state.donated > 0
        ? 'Your latest donation may take a moment to appear in your total.'
        : 'Your donation is being processed.';
      panel.append(el('p', 'visitor-note', checkout));
    }
    if (unpaid) {
      panel.append(unpaid);
    }
    let edit;
    if (compact) {
      edit = el('button', 'visitor-link seat-edit', state.donation ? 'Edit RSVP or donate again' : 'Edit RSVP');
      edit.type = 'button';
      form.hidden = true;
      edit.setAttribute('aria-expanded', 'false');
      edit.addEventListener('click', () => {
        form.hidden = !form.hidden;
        edit.setAttribute('aria-expanded', String(!form.hidden));
      });
      panel.append(edit);
    }
    panel.append(form, status, ...(manage ? [manage] : []));
    if (message) {
      edit?.focus();
    }
    form.addEventListener('submit', async event => {
      event.preventDefault();
      const amount = donation === 'other' ? centsOf(custom.value) : donation;
      if (donation === 'other' && (!amountOk(custom.value) || !Number.isSafeInteger(amount) || amount < 50)) {
        status.textContent = 'Enter a donation of at least $0.50, or choose Maybe later.';
        return;
      }
      if (preview) {
        render({...state, seats}, amount ? `This would open Checkout for ${money(amount)}.` : 'This would save your RSVP.');
        return;
      }
      send.disabled = true;
      try {
        const order = await request({seats, donationCents: amount});
        if (order.pay) {
          location.assign(order.pay);
          return;
        }
        const confirmed = seats ? `RSVP confirmed for ${seats}.` : 'RSVP updated to 0 seats.';
        render({...state, seats}, confirmed);
      } catch (err) {
        status.textContent = err.message;
        send.disabled = false;
      }
    });
  }

  if (preview) {
    render(preview);
    return panel;
  }
  if (gated) {
    fetch('/auth/client').then(res => res.json()).then(({clientId}) => {
      panel.replaceChildren(el('h2', 'visitor-title', 'Sign in to see the invitation and RSVP'), googleButton(clientId, endpoint, status, async () => location.reload()), status);
    }).catch(err => {
      status.textContent = err.message;
    });
    return panel;
  }
  request().then(state => {
    const fromCheckout = new URLSearchParams(location.search).has('paid');
    render(state, '', fromCheckout);
    if (fromCheckout) {
      history.replaceState(null, '', location.pathname);
    }
  }).catch(err => {
    status.textContent = err.message;
  });
  return panel;
}
