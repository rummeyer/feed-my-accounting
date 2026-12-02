'use strict';

// The login: an employee and their password — and, from outside with an authenticator set up,
// its code, once the server asks for it. Without anyone having a password, or logged in already,
// straight on to the page.
const $ = (id) => document.getElementById(id);
const LANG = document.documentElement.dataset.lang === 'en' ? 'en' : 'de';

if (LANG === 'en') document.title = 'Login · feed-my-accounting';

(async () => {
  const session = await fetch('/api/session', { headers: { 'X-Lang': LANG } }).then((r) => r.json()).catch(() => null);
  if (session && (!session.required || session.user)) {
    location.replace('/');
    return;
  }
  // The email, everywhere — no list of employees; the one typed here last filled in. The
  // password: from outside always; at home for an employee who has one, else left empty.
  let last = '';
  try { last = localStorage.getItem('fma-login') || ''; } catch { /* none kept */ }
  $('name').value = last;
  const outside = session?.password !== false;
  $('password').required = outside;
  if (!outside) $('password').placeholder = LANG === 'en' ? 'if you have one' : 'falls vorhanden';
  (last ? $('password') : $('name')).focus();
})();

// codeStep shows the screen for the code, or back the one for email and password. Both stay as
// typed: sent again with the code.
function codeStep(on) {
  $('step-password').hidden = on;
  $('step-code').hidden = !on;
  $('code').required = on;
  $('code').value = '';
  $('error').hidden = true;
  (on ? $('code') : $('password')).focus();
}
$('back').addEventListener('click', (e) => { e.preventDefault(); codeStep(false); });

$('login').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('error').hidden = true;
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Lang': LANG },
    body: JSON.stringify({ name: $('name').value, password: $('password').value, code: $('code').value }),
  });
  if (res.ok) {
    try { localStorage.setItem('fma-login', $('name').value.trim()); } catch { /* not kept then */ }
    location.replace('/');
    return;
  }
  const data = await res.json().catch(() => ({}));
  // The password was right; the authenticator's code is asked for, on the next screen.
  if (data.code && $('step-code').hidden) {
    codeStep(true);
    return;
  }
  $('error').textContent = data.error || (LANG === 'en' ? `Login failed: HTTP ${res.status}` : `Anmelden ging nicht: HTTP ${res.status}`);
  $('error').hidden = false;
  (data.code ? $('code') : $('password')).select();
});
