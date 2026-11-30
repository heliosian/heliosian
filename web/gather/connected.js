const words = document.getElementById('words');
const answer = new URLSearchParams(location.hash.slice(1));
history.replaceState(null, '', location.pathname);
const group = answer.get('state') || '';
const token = answer.get('access_token') || '';

async function open() {
  if (!token) {
    words.textContent = 'Google sign-in was cancelled, so nothing was picked. You can close this window.';
    return;
  }
  const res = await fetch('/api/do/highlights-pick', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({group, token})});
  if (!res.ok) {
    words.textContent = 'Couldn’t open Google Photos: ' + (await res.text());
    return;
  }
  const {picker} = await res.json();
  location.replace(picker.replace(/\/$/, '') + '/autoclose');
}

open().catch(err => {
  words.textContent = 'Couldn’t open Google Photos: ' + err.message;
});
