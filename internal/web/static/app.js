'use strict';

// A fault in this script shown on the page, not only in a console a phone does not have: else
// the page stops half drawn — the closing empty — and says nothing.
function showFault(text) {
  let bar = document.getElementById('fault');
  if (!bar) {
    bar = document.createElement('p');
    bar.id = 'fault';
    bar.className = 'fault';
    document.body.prepend(bar);
  }
  bar.textContent = `${document.documentElement.dataset.lang === 'en' ? 'Fault in the page' : 'Fehler in der Seite'}: ${text}`;
}
window.addEventListener('error', (e) => showFault(`${e.message} (${(e.filename || '').split('/').pop()}:${e.lineno}:${e.colno})`));
window.addEventListener('unhandledrejection', (e) => showFault(String(e.reason?.stack || e.reason)));

// Times in the server's zone, the schedule's — 7:00 stays 7:00 on a phone abroad. zone.js says
// which; without it, the browser's own.
if (window.ZONE) {
  for (const name of ['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString']) {
    const own = Date.prototype[name];
    Date.prototype[name] = function (locale, opts) { return own.call(this, locale, { timeZone: window.ZONE, ...opts }); };
  }
}

const $ = (id) => document.getElementById(id);

// The language lang.js chose, German or English: T(de, en) is the text in it. The page's own
// texts are there in both, the other hidden; what is made here goes through T.
const LANG = document.documentElement.dataset.lang === 'en' ? 'en' : 'de';
/** The text in the page's language: German, or English. */
const T = (de, en) => (LANG === 'en' ? en : de);
const LOCALE = T('de-DE', 'en-GB');

// The page's attributes in English: data-en-title, data-en-placeholder, data-en-aria-label.
if (LANG === 'en') {
  for (const name of ['title', 'placeholder', 'aria-label']) {
    for (const node of document.querySelectorAll(`[data-en-${name}]`)) node.setAttribute(name, node.getAttribute(`data-en-${name}`));
  }
}

/** Makes an element: el('li', 'row', child, 'text', …); falsy children are left out. */
function el(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  for (const child of children) {
    if (child !== null && child !== undefined && child !== false && child !== '') node.append(child);
  }
  return node;
}

/** A button of type button, calling onClick with itself. */
function button(text, className, onClick) {
  const b = el('button', className, text);
  b.type = 'button';
  b.addEventListener('click', () => onClick(b));
  return b;
}

/** (×): a row's removal, the same on every page — what it removes said on hovering. */
function removeX(label, onClick, className = '') {
  const b = button('×', `link row-x ${className}`.trim(), onClick);
  b.title = label;
  b.setAttribute('aria-label', label);
  return b;
}

/**
 * A row's grip, first in it, to move the row in its list: dragged by mouse or finger, or with the
 * arrow keys. The list's order is items' order: moved there too, then changed.
 */
function dragHandle(items, item, changed) {
  const h = el('span', 'grip', '⠿');
  h.tabIndex = 0;
  h.title = T('Ziehen, um die Reihenfolge zu ändern', 'Drag to reorder');
  h.setAttribute('aria-label', T('Position ändern (Pfeiltasten)', 'Move (arrow keys)'));
  const moveTo = (to) => {
    const from = items.indexOf(item);
    if (to < 0 || to >= items.length || to === from) return;
    items.splice(to, 0, ...items.splice(from, 1));
    changed();
  };
  h.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
    e.preventDefault();
    moveTo(items.indexOf(item) + (e.key === 'ArrowUp' ? -1 : 1));
    // The list is drawn anew: the grip of the row moved keeps the focus.
    document.querySelector(`.grip[data-list="${h.dataset.list}"][data-at="${items.indexOf(item)}"]`)?.focus();
  });
  // Picked up: a copy of the row floats under the pointer — in a list of the same kind on the
  // page itself, as a parent's transform would shift a fixed one — and the row stays as the gap
  // where it would land; dropped, it goes there. Followed on the document: moving the row in the
  // page ends a pointer capture.
  h.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const li = h.closest('li');
    const ul = li.parentElement;
    const box = li.getBoundingClientRect();
    const dy = e.clientY - box.top;
    const ghost = el('ul', `${ul.className} drag-ghost`, li.cloneNode(true));
    ghost.style.width = `${box.width}px`;
    document.body.append(ghost);
    // The page's zoom (90 %) scales what is set in px: measured, and taken out.
    const k = ghost.getBoundingClientRect().width / box.width || 1;
    Object.assign(ghost.style, { left: `${box.left / k}px`, top: `${box.top / k}px`, width: `${box.width / k}px` });
    li.classList.add('drop-gap');
    const move = (ev) => {
      ghost.style.top = `${(ev.clientY - dy) / k}px`;
      // The gap goes before the first other row whose middle is below the pointer.
      const next = [...ul.children].find((c) => {
        if (c === li) return false;
        const r = c.getBoundingClientRect();
        return ev.clientY < r.top + r.height / 2;
      }) ?? null;
      if (li.nextElementSibling !== next) ul.insertBefore(li, next);
    };
    const up = () => {
      document.removeEventListener('pointermove', move);
      document.removeEventListener('pointerup', up);
      document.removeEventListener('pointercancel', up);
      ghost.remove();
      li.classList.remove('drop-gap');
      moveTo([...ul.children].indexOf(li));
    };
    document.addEventListener('pointermove', move);
    document.addEventListener('pointerup', up);
    document.addEventListener('pointercancel', up);
  });
  return h;
}

/** Calls the API: JSON in and out, a form as it is; its error as the thrown message. */
async function api(method, path, body) {
  const isForm = body instanceof FormData;
  const res = await fetch(path, {
    method,
    // The server answers in the page's language: its messages, that is.
    headers: { 'X-Lang': LANG, ...(body && !isForm ? { 'Content-Type': 'application/json' } : {}) },
    body: isForm ? body : body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => null);
  // The session gone — expired, or ended elsewhere: back to the login.
  if (res.status === 401) location.href = '/login';
  if (!res.ok) throw Object.assign(new Error(data?.error || `HTTP ${res.status}`), { data: data ?? {} });
  // Every answer is JSON: one that is not came broken — a phone's connection dropping halfway —
  // and is an error, not an empty answer for the caller to stumble over.
  if (data === null) throw new Error(T('Antwort unvollständig – Verbindung unterbrochen?', 'Answer incomplete – connection lost?'));
  return data;
}

// ── The page's own question and notice, in its look rather than the browser's ──

/** Asks text, the answer yes or no: resolves true on yes, false on no or Escape. */
function ask(text, { yes = T('OK', 'OK'), no = T('Abbrechen', 'Cancel') } = {}) {
  const dialog = $('ask');
  $('ask-text').textContent = text;
  $('ask-yes').textContent = yes;
  $('ask-no').textContent = no ?? '';
  $('ask-no').hidden = no === null;
  return new Promise((resolve) => {
    const done = (answer) => {
      dialog.removeEventListener('cancel', escape);
      $('ask-yes').onclick = $('ask-no').onclick = null;
      dialog.close();
      resolve(answer);
    };
    const escape = (e) => { e.preventDefault(); done(false); };
    dialog.addEventListener('cancel', escape);
    $('ask-yes').onclick = () => done(true);
    $('ask-no').onclick = () => done(false);
    dialog.showModal();
    $('ask-yes').focus();
  });
}

/** Tells text, with OK only. */
const tell = (text) => ask(text, { no: null });

// Abmelden, once logged in: the session ends here, the login comes again.
(async () => {
  const session = await api('GET', '/api/session').catch(() => null);
  if (!session?.user) return;
  $('logout').hidden = false;
  $('logout').title = T(`Angemeldet als ${session.user}`, `Logged in as ${session.user}`);
  $('logout').addEventListener('click', async () => {
    await api('POST', '/api/logout').catch(() => {});
    location.href = '/login';
  });
})();

/** An amount in euros as German write it: 14,00 €. */
/** The invoice's hours come from Zeiterfassung, not from Harvest. */
const fromTimesheet = (cfg) => cfg?.HarvestInvoice?.Source === 'timesheet';
/** An amount in euro, as the page's language writes it: 88.375,00 € — €88,375.00 in English. */
const EURO = new Intl.NumberFormat(LOCALE, { style: 'currency', currency: 'EUR' });
const euro = (v) => EURO.format(v ?? 0);
/** Hours as the page writes them: 41,25 in German, 41.25 in English. */
const hoursText = (h) => T(String(h).replace('.', ','), String(h));

/** A drop target for a file: dragged over, it lights up; dropped, take gets the file. */
function dropZone(target, take) {
  target.addEventListener('dragover', (e) => { e.preventDefault(); target.classList.add('over'); });
  target.addEventListener('dragleave', () => target.classList.remove('over'));
  target.addEventListener('drop', (e) => {
    e.preventDefault();
    target.classList.remove('over');
    if (e.dataTransfer.files[0]) take(e.dataTransfer.files[0]);
  });
}
/** A day 2026-11-30 as 30.11.2026. */
const dmy = (iso) => (iso ? iso.split('-').reverse().join('.') : '');
const MONTHS = T(['Januar', 'Februar', 'März', 'April', 'Mai', 'Juni', 'Juli', 'August', 'September', 'Oktober', 'November', 'Dezember'],
  ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']);
/** Whether a time is none: empty, or Go's zero time. */
const never = (iso) => !iso || iso.startsWith('0001');
// dateOnly is a day as the page says it: 07.12.2026.
const dateOnly = (t) => new Date(t).toLocaleDateString(LOCALE, { day: '2-digit', month: '2-digit', year: 'numeric' });

/** How long ago a time was: "vor 2 h", or the day if longer. */
function ago(iso) {
  if (never(iso)) return '';
  const s = Math.round((Date.now() - new Date(iso)) / 1000);
  if (s < 60) return T('gerade eben', 'just now');
  if (s < 3600) return T(`vor ${Math.round(s / 60)} min`, `${Math.round(s / 60)} min ago`);
  if (s < 86400) return T(`vor ${Math.round(s / 3600)} h`, `${Math.round(s / 3600)} h ago`);
  return new Date(iso).toLocaleString(LOCALE, { dateStyle: 'short', timeStyle: 'short' });
}

// ── Theme and language, as on rummeyer.com ─────────────────────────────────

// Three states in a ring, the first click always away from what is on screen: on a light system
// auto → dark → light → auto, on a dark one auto → light → dark → auto.
function nextTheme(pref) {
  const systemDark = window.matchMedia?.('(prefers-color-scheme: dark)').matches;
  const away = systemDark ? 'light' : 'dark';
  if (pref === 'auto') return away;
  if (pref === away) return systemDark ? 'dark' : 'light';
  return 'auto';
}

/** Names the theme switch by the theme chosen: light, dark or the system's. */
function labelTheme() {
  const pref = document.documentElement.dataset.themePref || 'auto';
  const name = T({ light: 'Hell-Modus', dark: 'Dunkel-Modus', auto: 'System-Modus' }, { light: 'light mode', dark: 'dark mode', auto: 'system mode' })[pref];
  $('theme').title = name;
  $('theme').setAttribute('aria-label', T(`Zwischen hell, dunkel und System wechseln (aktuell ${name})`, `Switch between light, dark and system mode (currently ${name})`));
}

$('theme').addEventListener('click', () => {
  const root = document.documentElement;
  const next = nextTheme(root.dataset.themePref || 'auto');
  root.dataset.themePref = next;
  // Auto is the key's absence: following the system, not a snapshot of what it said that day.
  try {
    if (next === 'auto') localStorage.removeItem('theme');
    else localStorage.setItem('theme', next);
  } catch { /* private window */ }
  if (next === 'auto') delete root.dataset.theme;
  else root.dataset.theme = next;
  labelTheme();
});
labelTheme();

// The language switch is lang.js's, the login's as well.

// ── Tabs ───────────────────────────────────────────────────────────────────

const TABS = ['closing', 'cron', 'times', 'travel', 'receipts', 'invoice', 'customers', 'log', 'settings'];
const loaders = {};

/** Shows the tab the address names — the closing first — and loads what it shows. */
let shownTab = '';
function showTab() {
  // The closing first: the overview.
  const name = TABS.includes(location.hash.slice(1)) ? location.hash.slice(1) : 'closing';
  // The settings opened anew: at their first part, not the one last looked at.
  if (name === 'settings' && shownTab !== 'settings') showSetPage('');
  shownTab = name;
  for (const t of TABS) $(`tab-${t}`).hidden = t !== name;
  // The Protokoll has nothing to save: its button empties it instead.
  for (const id of ['save-all', 'save-note', 'discard-all']) $(id).hidden = name === 'log';
  for (const id of ['clear-log', 'clear-note']) $(id).hidden = name !== 'log';
  for (const a of document.querySelectorAll('.tabs a')) a.classList.toggle('on', a.getAttribute('href') === `#${name}`);
  loaders[name]?.();
}
window.addEventListener('hashchange', showTab);

// The settings: one part at a time, picked on the left (on a phone, in a row above) — the first
// each time they are opened. The save bar stays beneath, for all parts alike.
function showSetPage(name) {
  const pages = [...document.querySelectorAll('#tab-settings .set-page')];
  if (!pages.some((p) => p.dataset.page === name)) name = pages[0].dataset.page;
  for (const p of pages) p.hidden = p.dataset.page !== name;
  for (const b of document.querySelectorAll('#set-nav button')) b.classList.toggle('on', b.dataset.page === name);
}
$('set-nav').addEventListener('click', (e) => {
  const b = e.target.closest('button[data-page]');
  if (!b) return;
  showSetPage(b.dataset.page);
  if (innerWidth <= 720) b.scrollIntoView({ block: 'nearest', inline: 'center' });
});
// The part kept by earlier versions, no longer read.
try { localStorage.removeItem('fma-settings-page'); } catch { /* none kept */ }

// ── Flaps ──────────────────────────────────────────────────────────────────

// Each flap opened or closed stays so over a reload, in this browser: by its card and what it
// holds — its form's part, its id, else its title; a client's by its number. Those drawn later,
// the settings' cards, as they come.
const FLAPS = 'fma-flaps';
let flaps = {};
try { flaps = JSON.parse(localStorage.getItem(FLAPS) || '{}'); } catch { flaps = {}; }

/** A flap's name to keep its state by; empty for one that has none yet — a new client. */
function flapKey(d) {
  if (d.dataset.flap !== undefined) return d.dataset.flap;
  const summary = d.querySelector(':scope > summary');
  const what = d.querySelector(':scope > form[data-part]')?.dataset.part || d.id
    || (summary?.querySelector('[lang="de"]') || summary)?.textContent.trim() || '';
  return what && `${d.closest('section')?.id || ''}:${what}`;
}

/** Opens or closes the flap as it was left. */
function restoreFlap(d) {
  const key = flapKey(d);
  if (key && key in flaps && d.open !== flaps[key]) d.open = flaps[key];
}

document.addEventListener('toggle', (e) => {
  const d = e.target;
  if (!(d instanceof HTMLDetailsElement)) return;
  const key = flapKey(d);
  if (!key || flaps[key] === d.open) return;
  flaps[key] = d.open;
  try { localStorage.setItem(FLAPS, JSON.stringify(flaps)); } catch { /* not kept */ }
}, true);
document.querySelectorAll('details').forEach(restoreFlap);
new MutationObserver((changes) => {
  for (const c of changes) {
    for (const n of c.addedNodes) {
      if (!(n instanceof Element)) continue;
      if (n instanceof HTMLDetailsElement) restoreFlap(n);
      n.querySelectorAll('details').forEach(restoreFlap);
    }
  }
}).observe(document.body, { childList: true, subtree: true });

// ── Overview and status ────────────────────────────────────────────────────

let overview = null;

async function loadOverview() {
  try {
    overview = await api('GET', '/api/overview');
  } catch (err) {
    $('status').textContent = T('nicht erreichbar', 'not reachable');
    return;
  }
  $('version').textContent = overview.version;
  const status = $('status');
  status.classList.toggle('busy', !!overview.running);
  status.textContent = overview.running ? title(overview.running.title) : nextText(overview.next);
  $('userbar').hidden = !overview.employee;
  $('employee').textContent = `${T('Mitarbeiter', 'Employee')}: ${overview.employee}`;
  for (const p of document.querySelectorAll('[data-last]')) p.textContent = lastText(overview.last[p.dataset.last]);
  for (const p of document.querySelectorAll('[data-last]')) unreadLine(p);
  for (const span of document.querySelectorAll('[data-mail-to]')) span.textContent = mailTo();
  // With sevDesk's API and a booking account set, the receipts are drafts there, not mails: all
  // of a source's, or the further senders' with an account only.
  for (const span of document.querySelectorAll('[data-drafts-to]')) span.textContent = deliveryTo(span.dataset.draftsTo);
  // The send buttons by whose books it is: "An sevDesk senden", "An DATEV senden".
  const books = overview.mail?.books;
  if (books) for (const span of document.querySelectorAll('[data-send-to]')) span.textContent = span.dataset.sendTo === 'en' ? `Send to ${books}` : `An ${books} senden`;
  showStorage(overview.storage);
  showAmazon(overview.amazon);
  showVodafone(overview.vodafone);
}

/** Vodafone's invoices of the month in the books already, by contract: said, and with both the
 *  button off — a run would not even log in. */
function showVodafone(have) {
  const line = document.querySelector('[data-vodafone-have]');
  const button = document.querySelector('[data-send="vodafone"]');
  const names = { Mobilfunk: T('Mobilfunk', 'Mobile'), Kabel: T('Kabel', 'Cable') };
  const done = Object.keys(have ?? {}).filter((c) => names[c]);
  const month = monthOf('vodafone');
  const both = done.length === 2;
  line.hidden = done.length === 0;
  if (both) {
    line.textContent = T(`Mobilfunk und Kabel ${month} sind schon in den Büchern – kein Abruf nötig.`, `Mobile and cable ${month} are in the books already – nothing to fetch.`);
  } else if (done.length === 1) {
    const other = Object.keys(names).find((c) => c !== done[0]);
    line.textContent = T(`${names[done[0]]} ${month} ist schon in den Büchern – abgerufen wird nur ${names[other]}.`, `${names[done[0]]} ${month} is in the books already – only ${names[other].toLowerCase()} is fetched.`);
  }
  button.disabled = both;
  button.title = both ? line.textContent : '';
}

/** What Amazon's next login will want, as far as it can be told without one: the warning and
 *  why on hovering it, beneath its buttons and at its schedule entry; the last sign-in beside. */
const AMAZON_ASKED = {
  otp: ['Code nötig.', 'Code needed.', 'Der letzte Lauf blieb beim Einmal-Code stehen. Den nächsten Lauf selbst starten und den Code in der Live-Ansicht eingeben – „In diesem Browser kein Code erforderlich“ wird dabei angehakt.', 'The last run stopped at the one-time code. Start the next run yourself and type the code in the live view – "no code required in this browser" gets ticked.'],
  captcha: ['Captcha nötig.', 'Captcha needed.', 'Der letzte Lauf blieb bei einem Captcha stehen. Den nächsten Lauf selbst starten und es in der Live-Ansicht lösen.', 'The last run stopped at a captcha. Start the next run yourself and solve it in the live view.'],
  refused: ['Anmeldung abgelehnt.', 'Login refused.', 'Amazon hat die letzte Anmeldung abgelehnt. Passwort unter Einstellungen Amazon prüfen – nicht mehrfach probieren, sonst sperrt Amazon.', 'Amazon refused the last login. Check the password under Amazon settings – do not try repeatedly, or Amazon blocks it.'],
  'no-password': ['Passwort fehlt.', 'Password missing.', 'Amazon wollte das Passwort, es ist keins gespeichert: unter Einstellungen Amazon eintragen.', 'Amazon wanted the password and none is stored: enter it under Amazon settings.'],
  asks: ['Anmeldung hängt.', 'Login stuck.', 'Der letzte Lauf kam bei der Anmeldung nicht weiter (unbekannte Seite). Den nächsten Lauf selbst starten und in der Live-Ansicht weitermachen.', 'The last run got stuck at the login (an unknown page). Start the next run yourself and go on in the live view.'],
};

function amazonWarning(a = overview?.amazon) {
  if (!a || a.ok) return null;
  const at = dateOnly;
  if (!a.cookie) {
    return [T('Anmeldung abgelaufen.', 'Login expired.'),
      T('Im Browser-Profil ist keine Amazon-Anmeldung mehr gespeichert: der nächste Lauf meldet sich neu an, mit Passwort und vielleicht einem Code. Am besten den Lauf selbst starten und in der Live-Ansicht dabei sein.',
        'The browser profile holds no Amazon login any more: the next run signs in anew, with the password and perhaps a code. Best start the run yourself and be there in the live view.')];
  }
  const [de, en, whyDe, whyEn] = AMAZON_ASKED[a.asked] || AMAZON_ASKED.asks;
  const when = a.checked ? T(` (Lauf vom ${at(a.checked)})`, ` (run of ${at(a.checked)})`) : '';
  return [T(de, en), T(whyDe, whyEn) + when];
}

function showAmazon(a) {
  const line = document.querySelector('[data-amazon-line]');
  line.hidden = !a;
  if (!a) return;
  const warn = line.querySelector('[data-amazon-warn]');
  const w = amazonWarning(a);
  warn.hidden = !w;
  if (w) {
    warn.textContent = `⚠ ${w[0]}`;
    warn.title = w[1];
  }
  const signIn = line.querySelector('[data-amazon-signin]');
  const day = never(a.signIn) ? '' : dateOnly(a.signIn);
  signIn.textContent = day ? `${w ? ' · ' : ''}${T('angemeldet', 'signed in')} ${day}` : '';
  line.hidden = !w && !day;
  for (const s of document.querySelectorAll('[data-amazon-cron]')) {
    s.hidden = !w;
    s.title = w ? `${w[0]} ${w[1]}` : '';
  }
}

/** The warning while the storage did not answer at its last try — on Settings › Storage: what,
 *  and what to do, on hovering it; a click tries it again. */
function showStorage(st) {
  for (const warn of document.querySelectorAll('[data-storage-warn]')) storageWarn(warn, st);
}

function storageWarn(warn, st = overview?.storage) {
  warn.hidden = !st || st.ok;
  if (warn.hidden) return warn;
  const at = new Date(st.checked).toLocaleString(LOCALE, { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });
  const cmd = `rclone config reconnect ${st.remote}:`;
  const waiting = st.waiting ? T(`\n${st.waiting} Kopie(n) warten darauf.`, `\n${st.waiting} copy/copies waiting for it.`) : '';
  const text = T(
    `Ablage „${st.remote}“ nicht erreichbar (geprüft ${at}).\nMeist will sie eine neue Anmeldung: auf dem Pi ${cmd}\nBelege gehen trotzdem raus.${waiting}\nKlicken: jetzt prüfen.`,
    `Storage "${st.remote}" not reachable (checked ${at}).\nAs a rule it wants a new login: on the Pi ${cmd}\nReceipts go out all the same.${waiting}\nClick: check now.`);
  warn.title = text;
  warn.setAttribute('aria-label', text);
  return warn;
}

document.addEventListener('click', async (ev) => {
  const warn = ev.target.closest?.('[data-storage-warn]');
  if (!warn) return;
  ev.preventDefault();
  for (const w of document.querySelectorAll('[data-storage-warn]')) w.disabled = true;
  try {
    await api('POST', '/api/storage/check');
  } catch { /* shown by the overview */ }
  for (const w of document.querySelectorAll('[data-storage-warn]')) w.disabled = false;
  await loadOverview();
});

// The ledger's own sources by their names on the page: kept in German in the ledger, shown in
// the page's language. The rules' names are the person's own, as they are.
const SOURCE_NAMES = { Reisekosten: T('Reisekosten', 'Travel expenses'), Kundenrechnung: T('Kundenrechnung', 'Customer invoice') };
const sourceName = (source) => SOURCE_NAMES[source] ?? source;
const SHORT = { 'travel-expense': T('Reisekosten', 'Travel'), 'amazon-invoice': 'Amazon', 'anthropic-invoice': 'Anthropic', 'apple-invoice': 'Apple', 'vodafone-invoice': 'Vodafone', 'harvest-invoice': T('Kundenrechnung', 'Invoice'), 'mail-receipts': T('Sonstige', 'Others'), 'invoice-mails': T('Kundenrechnungen', 'Invoices'), 'bank-bookings': T('Wiederkehrende Buchungen', 'Recurring bookings') };

/** "nächster Lauf: Vodafone · Sa., 21.11. 07:30", from the schedule. */
function nextText(next) {
  if (!next) return T('kein Lauf geplant', 'no run planned');
  const at = new Date(next.at).toLocaleString(LOCALE, { weekday: 'short', day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });
  return `${T('nächster Lauf', 'next run')}: ${SHORT[next.job] || next.job} · ${at}`;
}

/** Beneath a box's last run, the receipts meant for sevDesk's API it mailed to the Autobox,
 *  not read: a warning each, until sent again and booked, or marked done. */
function unreadLine(last) {
  const list = (overview.unread ?? []).filter((u) => u.job === last.dataset.last);
  let line = last.nextElementSibling?.classList.contains('unread') ? last.nextElementSibling : null;
  if (!list.length) { line?.remove(); return; }
  if (!line) { line = el('p', 'unread'); last.after(line); }
  line.replaceChildren(...list.map((u) => el('span', 'unread-item',
    el('span', 'storage-warn', '⚠'),
    ` ${u.name}: ${T('Summen nicht erkannt – an die Autobox geschickt, in sevDesk prüfen.', 'sums not read – mailed to the Autobox, check it in sevDesk.')}`,
    button(T('erledigt', 'done'), 'link', async () => {
      try { await api('POST', '/api/unread/dismiss', { name: u.name }); loadOverview(); } catch (err) { tell(err.message); }
    }))));
}

/** Where the receipts go: Settings › Accounting, the Autobox or DATEV's address, and any copy. */
/** Where a source's receipts go: sevDesk as vouchers, by its API with booking accounts set, or mailed. */
function deliveryTo(source) {
  const drafts = overview?.mail?.drafts?.[source];
  return drafts === 'all' ? T('sevDesk, als Beleg gebucht', 'sevDesk, booked as vouchers')
    : drafts === 'some' ? T(`sevDesk als Beleg gebucht, wo ein Buchungskonto steht, sonst ${mailTo()}`, `sevDesk booked as vouchers where a booking account is set, else ${mailTo()}`)
      : mailTo();
}

/** What sending a source's receipts does, for the questions asked before: "in sevDesk buchen",
 *  "an die sevDesk-Autobox senden"; a receipt uploaded by hand has no source. */
function sendAction(source) {
  const m = overview?.mail ?? {};
  const mailed = m.api ? T('zu DATEV hochladen', 'upload to DATEV')
    : !m.to ? T('senden – noch keine Adresse unter Einstellungen › Buchhaltung', 'send – no address under Settings › Accounting yet')
      : m.books === 'DATEV' ? T('an DATEV senden', 'send to DATEV')
        : T('an die sevDesk-Autobox senden', "send to sevDesk's Autobox");
  const drafts = source && m.drafts?.[source];
  return drafts === 'all' ? T('in sevDesk buchen', 'book in sevDesk')
    : drafts === 'some' ? T('in sevDesk buchen (ohne Buchungskonto: an die Autobox)', 'book in sevDesk (without a booking account: to the Autobox)')
      : mailed;
}

/** The yes of such a question: booking or sending. */
const sendYes = (source) => (overview?.mail?.drafts?.[source] === 'all' ? T('Buchen', 'Book') : T('Senden', 'Send'));

function mailTo() {
  const m = overview?.mail;
  // DATEV by its API: uploaded, not mailed.
  if (m?.api) return m.cc ? `DATEV (API) (${T('Kopie', 'copy')} ${m.cc})` : 'DATEV (API)';
  if (!m?.to) return T('die Adresse aus Einstellungen › Buchhaltung (noch keine eingetragen)', 'the address from Settings › Accounting (none entered yet)');
  return m.cc ? `${m.to} (${T('Kopie', 'copy')} ${m.cc})` : m.to;
}

/** A run's state in words. */
const STATUS = () => T({ running: 'läuft', ok: 'erledigt', failed: 'fehlgeschlagen' }, { running: 'running', ok: 'done', failed: 'failed' });

/** A job's last run in a line: what, how it ended, when, and its error. */
function lastText(job) {
  if (!job) return '';
  const how = STATUS()[job.status] || job.status;
  return `${title(job.title)} — ${how}, ${ago(job.ended || job.started)}${job.error ? `: ${job.error}` : ''}`;
}

// The server names runs in German, kept so in the log: in English, the names it gives.
const TITLES = [
  [/^Reisekosten erstellen \(laufender Monat\)/, 'Create travel expenses (current month)'],
  [/^Buchungen anlegen/, 'Create bookings'],
  [/^Reisekosten senden \(laufender Monat\)/, 'Send travel expenses (current month)'],
  [/^Belege abrufen – Sonstige/, 'Fetch receipts – Others'],
  [/^Belege abrufen – (\S+)/, 'Fetch receipts – $1'],
  [/^Sonstige (\S+) ansehen/, 'Others $1, view'],
  [/^Sonstige (\S+) senden/, 'Others $1, send'],
  // the names before 2.6
  [/^Amazon-Rechnungen abholen/, 'Fetch Amazon invoices'],
  [/^Anthropic-Belege abholen/, 'Fetch Anthropic receipts'],
  [/^Apple-Rechnungen abholen/, 'Fetch Apple invoices'],
  [/^Vodafone-Rechnungen abholen/, 'Fetch Vodafone invoices'],
  [/^Weitere Rechnungen abholen/, 'Fetch further invoices'],
  [/^Wiederkehrende Buchungen anlegen/, 'Create recurring bookings'],
  [/^Neue Absender suchen/, 'Look for new senders'],
  [/^Weitere Rechnungen (\S+) ansehen/, 'Further invoices $1, view'],
  [/^Weitere Rechnungen (\S+) senden/, 'Further invoices $1, send'],
  [/^Weitere Absender abholen/, 'Fetch further senders'], // its name before 1.27
  [/^Weitere Absender (\S+) ansehen/, 'Further senders $1, view'],
  [/^Weitere Absender (\S+) senden/, 'Further senders $1, send'],
  [/^Kundenrechnung aus Harvest \(laufender Monat\)/, 'Invoice from Harvest (current month)'],
  [/^Kundenrechnung: Entwurf aus Harvest \(laufender Monat\)/, 'Invoice: draft from Harvest (current month)'],
  [/^Kundenrechnungen \(laufender Monat\)/, 'Customer invoices (current month)'],
  [/^Kundenrechnung Entwurf \(laufender Monat\)/, 'Customer invoice draft (current month)'],
  [/^Kundenrechnungen ablegen/, 'Store customer invoices'],
  [/^Kundenrechnungen aus dem Postfach ablegen/, 'Store invoices from the mailbox'],
  [/^Kundenrechnungen (\S+) ansehen/, 'Invoices $1, view'],
  [/^Kundenrechnungen (\S+) ablegen/, 'Invoices $1, store'],
  [/^Reisekosten (\S+) erzeugen/, 'Travel expenses $1, view'],
  [/^Reisekosten (\S+) senden/, 'Travel expenses $1, send'],
  [/^Anthropic-Belege (\S+) ansehen/, 'Anthropic receipts $1, view'],
  [/^Anthropic-Belege (\S+) senden/, 'Anthropic receipts $1, send'],
  [/^(Amazon|Apple|Vodafone)-Rechnungen (\S+) ansehen/, '$1 invoices $2, view'],
  [/^(Amazon|Apple|Vodafone)-Rechnungen (\S+) senden/, '$1 invoices $2, send'],
  [/^Kundenrechnung (\S+) aus Harvest/, 'Invoice $1 from Harvest'],
  [/^Zeitnachweis (\S+) aus Harvest/, 'Work log $1 from Harvest'],
  [/^Kundenrechnung (\S+) aus der Zeiterfassung/, 'Invoice $1 from time tracking'],
  [/^Zeitnachweis (\S+) aus der Zeiterfassung/, 'Work log $1 from time tracking'],
  [/^Stundenbericht (\S+) aus Harvest/, 'Work log $1 from Harvest'], // its name before 1.10
  [/^Rechnungsentwurf /, 'Invoice draft '],
  [/ · Zeitplan$/, ' · schedule'],
];
/** A run's title in the page's language: the server's are German. */
function title(t) {
  if (LANG !== 'en' || !t) return t;
  for (const [de, en] of TITLES) t = t.replace(de, en);
  return t;
}

// ── Cron ───────────────────────────────────────────────────────────────────

let schedule = null;

/** The schedule's entries as saved: to tell whether they changed. */
const scheduleJSON = () => JSON.stringify(schedule.entries.map(({ job, cron, enabled }) => ({ job, cron, enabled })));

/** Loads the schedule and shows it. */
async function loadCron() {
  if (schedule && scheduleJSON() !== schedule.saved) return; // changes not saved yet: kept
  try {
    schedule = await api('GET', '/api/schedule');
    // By when each runs next, as loaded — one added stays where it is put until then. None
    // coming last.
    const next = (e) => (e.next?.length ? Date.parse(e.next[0]) : Infinity);
    schedule.entries.sort((a, b) => next(a) - next(b) || a.job.localeCompare(b.job));
    schedule.saved = scheduleJSON();
  } catch (err) {
    $('schedule').replaceChildren(el('p', 'badge failed', err.message));
    return;
  }
  renderSchedule();
}
loaders.cron = loadCron;

/** A time with its weekday: Mo., 30.11.2026, 07:00. */
const when = (iso) => new Date(iso).toLocaleString(LOCALE, { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });

/** Shows the schedule's entries, each with its job, cron expression, last and next runs. */
/** Amazon's triangle for its schedule entry: shown while its next login looks to want someone. */
function amazonCronWarn() {
  const warn = el('span', 'storage-warn', '⚠');
  warn.dataset.amazonCron = '';
  const w = amazonWarning();
  warn.hidden = !w;
  warn.title = w ? `${w[0]} ${w[1]}` : '';
  return warn;
}

function renderSchedule() {
  const rows = schedule.entries.map((e, i) => {
    const job = el('select');
    // By name, the receipts together — "Belege abrufen – Amazon", … —, the others last of them.
    const sortKey = (t) => title(t).replace(/(Sonstige|Others)$/, '\uffff');
    const byName = Object.entries(schedule.jobs).sort(([, a], [, b]) => sortKey(a).localeCompare(sortKey(b), LOCALE));
    job.append(...byName.map(([name, jobTitle]) => {
      const o = el('option', '', title(jobTitle));
      o.value = name;
      return o;
    }));
    job.value = e.job;
    job.addEventListener('change', () => { e.job = job.value; });
    const cron = el('input');
    cron.value = e.cron;
    cron.spellcheck = false;
    cron.addEventListener('input', () => { e.cron = cron.value; });
    const on = el('input');
    on.type = 'checkbox';
    on.checked = e.enabled;
    on.addEventListener('change', () => { e.enabled = on.checked; });
    // One line: when it ran last and how, then the next runs, as many as fit.
    const last = el('span', 'muted', `${T('zuletzt', 'last')}: ${e.last ? lastRun(e.last) : T('noch nie', 'never')}`);
    const next = e.error ? el('span', 'badge failed', e.error)
      : el('span', `runs${e.enabled ? '' : ' muted'}`, e.enabled ? T('nächste: ', 'next: ') : T('aus — nächste wären: ', 'off — next would be: '),
        ...(e.next.length ? e.next.map((at, k) => el('span', 'run', `${k ? ' · ' : ''}${when(at)}`)) : ['—']));
    return el('div', `entry ${e.enabled ? '' : 'off'}`,
      el('div', 'entry-head',
        el('label', 'check', on, T('an', 'on')), job, cron,
        removeX(T('Zeitplan entfernen', 'Remove schedule'), () => { schedule.entries.splice(i, 1); renderSchedule(); refreshSave(); })),
      el('div', 'entry-line small', last, ' – ', next, ...(e.job === 'amazon-invoice' ? [' ', amazonCronWarn()] : [])));
  });
  const output = el('div', 'console');
  output.dataset.console = 'cron';
  output.hidden = true;
  $('schedule').replaceChildren(...rows, output);
  fitRuns();
}

/** "Mo., 30.11.2026, 07:32 (manuell)"; the same day "vor 2 h (zeitgesteuert)". A failed run says so. */
function lastRun(job) {
  const at = never(job.ended) ? job.started : job.ended;
  const today = new Date(at).toDateString() === new Date().toDateString();
  const how = / · Zeitplan$/.test(job.title) ? T('zeitgesteuert', 'scheduled') : T('manuell', 'manual');
  return `${today ? ago(at) : when(at)} (${how})${job.status === 'failed' ? ` — ${STATUS().failed}` : ''}`;
}

/** The next runs on each entry's line: as many as fit whole, the rest left out. */
function fitRuns() {
  requestAnimationFrame(() => {
    for (const line of document.querySelectorAll('.entry-line')) {
      const runs = [...line.querySelectorAll('.run')];
      for (const run of runs) run.hidden = false;
      for (let k = runs.length - 1; k > 0 && line.scrollWidth > line.clientWidth; k--) runs[k].hidden = true;
    }
  });
}
window.addEventListener('resize', fitRuns);

$('schedule-add').addEventListener('click', () => {
  schedule.entries.push({ job: 'travel-expense', cron: '0 7 1 * *', enabled: false, next: [] });
  renderSchedule();
  refreshSave();
});

// ── Live view: a page a run hands over — Vodafone's login with a captcha ────

// Asked or not, every two seconds: a scheduled run may ask too, with this page open. While it
// asks, the picture anew a little more often than once a second.
let liveTimer = null;
/** Why a run hands its page over, by the key it sends. */
const LIVE_REASONS = () => ({
  'no-password': T('Vodafone: kein Passwort gespeichert – bitte hier anmelden.', 'Vodafone: no password stored – please log in here.'),
  'no-form': T('Vodafone zeigt kein Login-Formular – bitte hier anmelden.', 'Vodafone shows no login form – please log in here.'),
  asks: T('Vodafone fragt nach – bitte hier beantworten.', 'Vodafone is asking something – please answer it here.'),
  refused: T('Vodafone lehnt die Anmeldung ab – bitte hier selbst anmelden, mit „Eingeloggt bleiben“; danach bleibt der Login für die nächsten Läufe.', 'Vodafone refuses the login – please log in here yourself, with “Eingeloggt bleiben”; the login then stays for the next runs.'),
  'amazon-password': T('Amazon will das Passwort: unten „Passwort“ drücken (das gespeicherte) oder eintippen und „Eintragen“.', 'Amazon wants the password: press “Password” below (the stored one) or type it and “Enter text”.'),
  'amazon-otp': T('Amazon will den Code aus der Authenticator-App: unten eintippen und „Eintragen“ – er wird gesendet. „Kein Code erforderlich“ ist schon angehakt.', 'Amazon wants the code from the authenticator app: type it below and “Enter text” – it is sent. “No code required” is ticked already.'),
  'amazon-captcha': T('Amazon will ein Rätsel oder die Zeichen aus dem Bild gelöst haben – bitte im Bild lösen.', 'Amazon wants a puzzle or the characters from the picture solved – please solve it in the picture.'),
  'amazon-refused': T('Amazon lehnt die Anmeldung ab – bitte im Bild selbst anmelden.', 'Amazon refuses the login – please log in yourself in the picture.'),
  'amazon-no-password': T('Amazon: kein Passwort gespeichert – bitte im Bild anmelden.', 'Amazon: no password stored – please log in in the picture.'),
  'amazon-asks': T('Amazon fragt nach – bitte im Bild beantworten.', 'Amazon is asking something – please answer it in the picture.'),
  captcha: T('Vodafone will einen Sicherheitscode – bitte den Code aus dem Bild ins Feld eintippen und „Weiter“ klicken.', 'Vodafone wants a security code – please type the code from the picture into the field and click “Weiter”.'),
});
/** Opens the live view while a run asks someone to take over a page, and closes it after. */
async function checkLive() {
  const state = await api('GET', '/api/live').catch(() => null);
  const dialog = $('live');
  if (state?.asking) {
    $('live-reason').textContent = LIVE_REASONS()[state.reason] ?? state.reason;
    $('live-fill').hidden = !state.fill;
    if (!dialog.open) {
      dialog.showModal();
      liveReset();
      refreshShot();
      liveTimer = setInterval(refreshShot, 800);
    }
  } else if (dialog.open) {
    clearInterval(liveTimer);
    dialog.close();
  }
}
setInterval(checkLive, 2000);
checkLive();

/** Shows the live view's page anew, the new picture swapped in once loaded. */
function refreshShot() {
  const next = new Image();
  next.onload = () => { $('live-shot').src = next.src; };
  next.src = `/api/live/shot?t=${Date.now()}`;
}

// One after the other, in the order sent: keys typed fast stay in order.
let liveQueue = Promise.resolve();
const liveSend = (path, body) => {
  liveQueue = liveQueue.then(() => api('POST', path, body)).then(refreshShot).catch((err) => { $('live-reason').textContent = err.message; });
  return liveQueue;
};

// A click on the picture is a click on the page, at the same spot of it.
$('live-shot').addEventListener('click', (e) => {
  const img = e.currentTarget;
  if (!img.naturalWidth) return;
  // Where in the picture, as a share of its box on the screen: the mouse and the box measured
  // alike, under the page's zoom of 90 % — offsetX and clientWidth are not.
  const box = img.getBoundingClientRect();
  const x = ((e.clientX - box.left) / box.width) * img.naturalWidth;
  const y = ((e.clientY - box.top) / box.height) * img.naturalHeight;
  liveSend('/api/live/click', { x, y });
  $('live-keys').focus({ preventScroll: true });
});
// The mouse wheel over the picture scrolls the page, at the same spot: what turned in the last
// moment at once — a touchpad's stream of small turns goes on as it comes, not at its end.
let wheel = 0;
let wheelTimer = null;
$('live-shot').addEventListener('wheel', (e) => {
  e.preventDefault();
  wheel += e.deltaY;
  const img = e.currentTarget;
  const box = img.getBoundingClientRect();
  const x = ((e.clientX - box.left) / box.width) * img.naturalWidth;
  const y = ((e.clientY - box.top) / box.height) * img.naturalHeight;
  if (wheelTimer) return;
  wheelTimer = setTimeout(() => {
    const dy = wheel;
    wheel = 0;
    wheelTimer = null;
    if (img.naturalWidth && dy) {
      liveSend('/api/live/scroll', { x, y, dy });
      setTimeout(refreshShot, 150);
    }
  }, 80);
}, { passive: false });
// The keyboard types into the page: the keys that do something there go on as keys, what they
// write as text — a phone's keyboard, which tells no keys, through the input's events.
const LIVE_KEYS = new Set(['Enter', 'Tab', 'Backspace', 'Delete', 'ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End', 'PageUp', 'PageDown']);
// Safari on an iPad names the arrows its own way; some keyboards tell Backspace by its code only.
const LIVE_ALIASES = { UIKeyInputLeftArrow: 'ArrowLeft', UIKeyInputRightArrow: 'ArrowRight', UIKeyInputUpArrow: 'ArrowUp', UIKeyInputDownArrow: 'ArrowDown' };
$('live-keys').addEventListener('keydown', (e) => {
  const key = LIVE_ALIASES[e.key] ?? (e.keyCode === 8 ? 'Backspace' : e.key);
  if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey || !LIVE_KEYS.has(key)) return;
  e.preventDefault();
  liveSend('/api/live/key', { key });
});
// The input keeps one character out of sight, so that a phone's backspace has something to
// delete — on an empty input it tells nothing. Whatever else is in it went on to the page.
const LIVE_KEPT = '\u200b';
function liveReset() {
  const box = $('live-keys');
  box.value = LIVE_KEPT;
  box.setSelectionRange(1, 1);
}
function liveTyped() {
  const value = $('live-keys').value;
  liveReset();
  if (!value.startsWith(LIVE_KEPT)) liveSend('/api/live/key', { key: 'Backspace' });
  else if (value.length > LIVE_KEPT.length) liveSend('/api/live/type', { text: value.slice(LIVE_KEPT.length) });
}
$('live-keys').addEventListener('input', (e) => { if (!e.isComposing) liveTyped(); });
// A phone's keyboard writing a word at once: when it is done.
$('live-keys').addEventListener('compositionend', liveTyped);
$('live-keys').addEventListener('focus', liveReset);
// Pasted, as a whole: a password from a password manager.
$('live-keys').addEventListener('paste', (e) => {
  e.preventDefault();
  const text = e.clipboardData?.getData('text') ?? '';
  if (text) liveSend('/api/live/type', { text });
});
// The text field below the page: into the page's field — the one with the cursor, or the first — then emptied.
$('live-text-form').addEventListener('submit', (e) => {
  e.preventDefault();
  // Typed into the page's field, then sent there as Enter does: a code, a password, done.
  const text = $('live-text').value;
  if (text) {
    liveSend('/api/live/type', { text });
    liveSend('/api/live/key', { key: 'Enter' });
  }
  $('live-text').value = '';
});
$('live-clear').addEventListener('click', () => { liveSend('/api/live/clear'); $('live-keys').focus({ preventScroll: true }); });
for (const b of document.querySelectorAll('[data-live-key]')) {
  b.addEventListener('click', () => { liveSend('/api/live/key', { key: b.dataset.liveKey }); $('live-keys').focus({ preventScroll: true }); });
}
// The stored password into the field clicked last: the person's say when, never shown.
$('live-fill').addEventListener('click', () => { liveSend('/api/live/fill'); $('live-keys').focus({ preventScroll: true }); });
$('live-cancel').addEventListener('click', () => liveSend('/api/live/cancel'));
// Escape would close the dialog with the run still waiting: cancel it instead, asked.
$('live').addEventListener('cancel', async (e) => {
  e.preventDefault();
  if (await ask(T('Lauf abbrechen?', 'Cancel the run?'), { yes: T('Lauf abbrechen', 'Cancel the run'), no: T('Weiter warten', 'Keep waiting') })) liveSend('/api/live/cancel');
});

// ── Consoles: a job's live output where it was started ─────────────────────

/** Shows a job in a console box and follows it until it is done. */
async function follow(name, job, onDone) {
  const box = document.querySelector(`[data-console="${name}"]`);
  box.hidden = false;
  for (;;) {
    try {
      job = await api('GET', `/api/jobs/${job.id}`);
    } catch (err) {
      box.replaceChildren(el('p', 'badge failed', err.message));
      return;
    }
    renderJob(box, job);
    if (job.status !== 'running') break;
    await new Promise((r) => setTimeout(r, 1000));
  }
  loadOverview();
  onDone?.(job);
}

/** The text with its web addresses as links: Harvest's, for one, in a warning. */
function linked(text) {
  return text.split(/(https:\/\/[^\s,;)]+)/).map((part, i) => {
    if (i % 2 === 0) return part;
    const a = el('a', '', part);
    a.href = part;
    a.target = '_blank';
    a.rel = 'noopener';
    return a;
  });
}

/** Shows a run in box: its output, its web addresses as links, and its PDFs to download. */
function renderJob(box, job) {
  const pre = el('pre', '', ...linked((job.output ?? []).join('\n') || '…'));
  const files = (job.files ?? []).map((f) => {
    if (f.gone) return el('span', 'muted', `${f.name} (${T('nicht mehr verfügbar', 'no longer available')})`);
    const a = el('a', '', `${f.name} (${Math.round(f.size / 1024)} KB)`);
    a.href = `/api/jobs/${job.id}/files/${encodeURIComponent(f.name)}`;
    a.target = '_blank';
    return a;
  });
  box.replaceChildren(...[
    el('div', 'head', el('span', 'title', title(job.title)), el('span', `badge ${job.status}`, STATUS()[job.status] || job.status)),
    pre,
    job.error && el('p', 'badge failed', job.error),
    files.length > 0 && el('div', 'files', ...files),
  ].filter(Boolean));
  pre.scrollTop = pre.scrollHeight;
}

// A page left open across a restart of the server: its file links lead nowhere, so plain text.
document.addEventListener('visibilitychange', async () => {
  if (document.hidden) return;
  for (const a of document.querySelectorAll('.console .files a')) {
    const ok = await fetch(a.href, { method: 'HEAD' }).then((r) => r.ok, () => true);
    if (!ok) a.replaceWith(el('span', 'muted', `${a.textContent.replace(/ \(\d+ KB\)$/, '')} (${T('nicht mehr verfügbar', 'no longer available')})`));
  }
});

/** Starts a run and follows its output in the console of name; onDone after it ended. */
async function start(name, method, path, body, onDone) {
  try {
    const job = await api(method, path, body);
    loadOverview();
    follow(name, job, onDone);
  } catch (err) {
    tell(err.message);
  }
}

// Apple's and the further senders' receipts by month: to look at, or sent after asking. The month as on
// the command line, the current one at first.
const NAMES = T({ amazon: 'Amazon-Rechnungen', apple: 'Apple-Rechnungen', vodafone: 'Vodafone-Rechnungen', mail: 'Sonstige Belege' },
  { amazon: 'Amazon invoices', apple: 'Apple invoices', vodafone: 'Vodafone invoices', mail: 'other receipts' });
/** The month chosen for a kind of receipts: 11/2026. */
const monthOf = (kind) => document.querySelector(`.receipt-month[data-for="${kind}"]`).value;
{
  const now = new Date();
  for (const input of document.querySelectorAll('.receipt-month')) {
    input.value = input.placeholder = `${now.getMonth() + 1}/${now.getFullYear()}`;
  }
  // Amazon: the month it fetches — on a month's last day its own, the books closed, else the one before.
  const lastDay = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getDate() === 1;
  const last = new Date(now.getFullYear(), now.getMonth() - (lastDay ? 0 : 1), 1);
  for (const input of document.querySelectorAll('[data-last-month]')) input.value = input.placeholder = `${last.getMonth() + 1}/${last.getFullYear()}`;
}
for (const b of document.querySelectorAll('[data-view]')) {
  b.addEventListener('click', () => start(b.dataset.view, 'POST', `/api/${b.dataset.view}/view`, { month: monthOf(b.dataset.view) }));
}
for (const b of document.querySelectorAll('[data-store]')) {
  b.addEventListener('click', () => start(b.dataset.store, 'POST', `/api/${b.dataset.store}/store`, { month: monthOf(b.dataset.store) }));
}
for (const b of document.querySelectorAll('[data-send]')) {
  b.addEventListener('click', async () => {
    const kind = b.dataset.send;
    // Fetched, then booked by sevDesk's API or mailed, as the text above the button says.
    const source = kind === 'mail' ? 'mail-receipts' : kind;
    if (!(await ask(T(`${NAMES[kind]} ${monthOf(kind)} abrufen und ${sendAction(source)}?`, `Fetch ${NAMES[kind]} ${monthOf(kind)} and ${sendAction(source)}?`),
      { yes: sendYes(source) }))) return;
    start(kind, 'POST', `/api/${kind}/send`, { month: monthOf(kind) });
  });
}

// The month the Harvest API is asked for, as on the command line: the current one, or an
// earlier one after the fact.
// Not restored by the browser on reloading — an emptied field came back empty over it — and the
// hint the same month, should it be emptied.
{
  const now = new Date();
  const month = `${now.getMonth() + 1}/${now.getFullYear()}`;
  $('harvest-month').value = month;
  $('harvest-month').placeholder = month;
}
$('bank-book').addEventListener('click', async () => {
  if (!(await ask(T('Offene Umsätze der letzten 45 Tage nach den Regeln in sevDesk buchen?', 'Book the open transactions of the last 45 days in sevDesk by the rules?'), { yes: T('Buchen', 'Book') }))) return;
  start('bank', 'POST', '/api/bank/book', {});
});
$('harvest-run').addEventListener('click', () =>
  start('harvest', 'POST', '/api/harvest/run', { month: $('harvest-month').value }));
$('harvest-worklog').addEventListener('click', () =>
  start('harvest', 'POST', '/api/harvest/worklog', { month: $('harvest-month').value }));

// ── Travel expenses ────────────────────────────────────────────────────────

let month = new Date();
month = new Date(month.getFullYear(), month.getMonth(), 1);
let plan = null;

/** The travel month shown as the API has it: 2026-11. */
/** A month as every run and the command line take it: "11/2026". */
const slashMonth = (d) => `${String(d.getMonth() + 1).padStart(2, '0')}/${d.getFullYear()}`;
const monthKey = () => slashMonth(month);

$('prev-month').addEventListener('click', () => { month.setMonth(month.getMonth() - 1); loadTravel(); });
$('next-month').addEventListener('click', () => { month.setMonth(month.getMonth() + 1); loadTravel(); });

/** Loads the travel month shown, with the assignments and blocked days, and shows it. */
async function loadTravel() {
  $('month-title').textContent = `${MONTHS[month.getMonth()]} ${month.getFullYear()}`;
  try {
    plan = await api('GET', `/api/travel/plan?month=${encodeURIComponent(monthKey())}`);
  } catch (err) {
    $('calendar').replaceChildren(el('p', 'badge failed', err.message));
    return;
  }
  if (!overview) await loadOverview();
  takeLists();
  renderCalendar();
  renderTotals();
  renderRanges();
}
// Opened, the tab shows the current month — not the one looked at last.
loaders.travel = () => { month = thisMonth(); loadTravel(); loadSettings(); };

const KIND_TEXT = T({ weekend: '', holiday: 'Feiertag', christmas: 'Weihnachten', blocked: 'gesperrt', home: 'kein Kunde' },
  { weekend: '', holiday: 'holiday', christmas: 'Christmas', blocked: 'blocked', home: 'no client' });

// Pixel icons, 16 × 16, each centred in its square: what an amount is for — fork and knife, a
// car, a bed. Drawn by pixel,
// '#' the outline, '+' the shade, '.' the light: shades of the text's colour, so that they turn
// light on dark with the theme.
const GRIDS = {
  meal: [
    '                ',
    '   # # #   ##   ',
    '   #.#.#  #.#   ',
    '   #.#.# #..#   ',
    '   #.#.# #..#   ',
    '   #...# #..#   ',
    '    #+#  #..#   ',
    '    #+#  #..#   ',
    '    #+#  ##+#   ',
    '    #+#   #+#   ',
    '    #+#   #+#   ',
    '    #+#   #+#   ',
    '    #+#   #+#   ',
    '    #+#   #+#   ',
    '     ##    ##   ',
    '                ',
  ],
  car: [
    '                ',
    '                ',
    '                ',
    '     ######     ',
    '    ##..#.##    ',
    '    #...#..##   ',
    '  ###...#...##  ',
    '.#++++++++++++#.',
    '#+++++++++++++.#',
    '#.+###++++###+.#',
    '#+##..#++#..##+#',
    ' ###..####..### ',
    '   ###    ###   ',
    '                ',
    '                ',
    '                ',
  ],
  bed: [
    '                ',
    '                ',
    '                ',
    '##              ',
    '##              ',
    '#####           ',
    '##...#          ',
    '##...######## ##',
    '##+++++++++++###',
    '##++++++++++++##',
    '################',
    '################',
    '##            ##',
    '                ',
    '                ',
    '                ',
  ],
  // The night flight home: a plane seen from above, nose to the right.
  plane: [
    '                ',
    '      #         ',
    '      ##        ',
    '       ##       ',
    '       ###      ',
    '##      ###     ',
    '###     ####    ',
    ' ##############.',
    ' ##############.',
    '###     ####    ',
    '##      ###     ',
    '       ###      ',
    '       ##       ',
    '      ##        ',
    '      #         ',
    '                ',
  ],
};
const SHADES = { '#': 1, '+': 0.55, '.': 0.28 };

// Markers in a corner, solid, as their width and height and rectangles x y width height: the moon
// on a day away, 8 × 8; the padlock on a day of a locked week, 8 × 12, its keyhole left out.
const SMALL = {
  moon: [8, 8, [[2, 0, 4, 1], [1, 1, 3, 1], [0, 2, 3, 4], [1, 6, 3, 1], [2, 7, 4, 1], [6, 6, 1, 1]]],
  lock: [8, 12, [[2, 0, 4, 1], [1, 1, 1, 4], [6, 1, 1, 4], [0, 5, 8, 2], [0, 7, 3, 2], [5, 7, 3, 2], [0, 9, 8, 3]]],
};

/** A pixel icon, its meaning as its title: meal, car, bed and plane of GRIDS, or moon and lock of SMALL. */
function icon(name, title) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  const rect = (x, y, w, h, shade) => {
    const r = document.createElementNS(ns, 'rect');
    for (const [k, v] of Object.entries({ x, y, width: w, height: h })) r.setAttribute(k, v);
    if (shade < 1) r.setAttribute('fill-opacity', shade);
    svg.append(r);
  };
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', title);
  const t = document.createElementNS(ns, 'title');
  t.textContent = title;
  svg.append(t);
  if (SMALL[name]) {
    const [width, height, rects] = SMALL[name];
    svg.setAttribute('viewBox', `0 0 ${width} ${height}`);
    svg.setAttribute('class', `px px-${name}`);
    for (const [x, y, w, h] of rects) rect(x, y, w, h, 1);
    return svg;
  }
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('class', `px px16 px-${name}`);
  // A run of pixels of one shade in a row is one rectangle.
  GRIDS[name].forEach((row, y) => {
    for (let x = 0; x < row.length;) {
      const c = row[x];
      let end = x + 1;
      while (end < row.length && row[end] === c) end++;
      if (SHADES[c]) rect(x, y, end - x, 1, SHADES[c]);
      x = end;
    }
  });
  return svg;
}

// The page's own icons, as the Zuordnungen' checkboxes have them: <span data-icon="moon" title="…">.
for (const s of document.querySelectorAll('[data-icon]')) s.replaceWith(icon(s.dataset.icon, s.title));

/** An amount after its icon: "🍴 44,00 €". */
const amount = (name, title, eur) => el('span', 'amount', icon(name, title), euro(eur));

/** Shows the travel month as a calendar: each day's client, kind and amounts. */
function renderCalendar() {
  const cells = T(['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So'], ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']).map((d) => el('div', 'wd', d));
  const first = (new Date(`${plan.month}-01T00:00:00`).getDay() + 6) % 7;
  for (let i = 0; i < first; i++) cells.push(el('div', 'day pad'));
  const today = new Date().toISOString().slice(0, 10);
  for (const d of plan.days || []) {
    const classes = ['day', d.kind, d.clientNo && colourOf(d.clientNo), d.assigned && 'assigned', d.date === today && 'today', (d.missing || d.lodgingMissing) && 'fallback'].filter(Boolean).join(' ');
    const who = d.client ? el('span', 'who', d.client) : el('span', 'note', d.note || KIND_TEXT[d.kind] || '');
    // What the day is worth, each amount after its icon: meals, the drive, the night.
    const eur = d.meal || d.mileage || d.lodging ? el('span', 'eur',
      d.meal && amount('meal', W.meals, d.meal),
      d.mileage && amount('car', W.mileage, d.mileage),
      d.lodging && amount('bed', W.night, d.lodging)) : null;
    const cell = el('div', classes, el('span', 'n', String(Number(d.date.slice(8)))), d.kind === 'away' && el('span', 'moon', icon('moon', W.overnight)), who,
      d.client && d.note && el('span', 'note muted', d.note), eur);
    cell.title = [dmy(d.date), d.client, d.mealText && `${W.meals} ${mealText(d.mealText)}`, d.lodging && `${W.night} ${euro(d.lodging)}`, d.note,
      d.missing && T(`Satz „${RATE_NAMES[d.missing]}“ des Kunden fehlt — Inlandssatz ${euro(d.meal)}`, `The client's rate “${RATE_NAMES[d.missing]}” is missing — inland rate ${euro(d.meal)}`),
      d.lodgingMissing && T(`Satz „${RATE_NAMES.lodging}“ des Kunden fehlt — Inlandssatz ${euro(d.lodging)}`, `The client's rate “${RATE_NAMES.lodging}” is missing — inland rate ${euro(d.lodging)}`)].filter(Boolean).join(' · ');
    cells.push(cell);
  }
  $('calendar').replaceChildren(...cells);
  // The legend: each client in its colour.
  $('legend-clients').replaceChildren(...(plan.clients ?? []).map((name, i) => el('span', `k ${colourOf(i + 1)}`, name)));
  $('legend-icons').replaceChildren(
    el('span', '', icon('moon', W.overnight), W.overnight),
    el('span', '', icon('meal', W.meals), W.meals),
    el('span', '', icon('car', W.mileage), W.mileage),
    el('span', '', icon('bed', W.allowance), W.allowance));
}

/** The words for what a travel day is worth, and how it is spent. */
const W = T(
  { overnight: 'Übernachtung', meals: 'Verpflegung', mileage: 'Kilometergeld', night: 'Übernachtung', allowance: 'Übernachtungspauschale', days: 'Tagesreisen' },
  { overnight: 'Overnight', meals: 'Meals', mileage: 'Mileage', night: 'Night', allowance: 'Overnight allowance', days: 'Day trips' });

/** The day's meal rate as the server names it: "8h - 24h", "24h", "An-/Abreisetag". */
const mealText = (text) => (text === 'An-/Abreisetag' ? T(text, 'arrival/departure day') : text);

/** A client's colour class, by its place in the list from 1: six colours, then again. */
const colourOf = (no) => `c${((no - 1) % 6) + 1}`;

const RATE_NAMES = T({ mealDay: 'Tagesreise > 8 h', mealFullDay: 'Ganzer Tag', mealTravelDay: 'An-/Abreisetag', lodging: 'Übernachtung' },
  { mealDay: 'Day trip > 8 h', mealFullDay: 'Full day', mealTravelDay: 'Arrival/departure day', lodging: 'Night' });

/** What the month's expenses come to: meals, mileage and nights. */
const totalOf = (t) => (t.meals ?? 0) + (t.mileage ?? 0) + (t.lodging ?? 0);

/** Shows the travel month's totals, and the days per client. */
function renderTotals() {
  const t = plan.totals;
  // Clients abroad falling back to the inland rate: named once each, under the totals.
  const missing = new Map();
  for (const d of plan.days || []) {
    if (d.missing) missing.set(`${d.client}|${d.missing}`, T(`${d.client}: Satz „${RATE_NAMES[d.missing]}“ fehlt — es gilt der Inlandssatz ${euro(d.meal)}`, `${d.client}: rate “${RATE_NAMES[d.missing]}” missing — the inland rate applies, ${euro(d.meal)}`));
    if (d.lodgingMissing) missing.set(`${d.client}|lodging`, T(`${d.client}: Satz „${RATE_NAMES.lodging}“ fehlt — es gilt der Inlandssatz ${euro(d.lodging)}`, `${d.client}: rate “${RATE_NAMES.lodging}” missing — the inland rate applies, ${euro(d.lodging)}`));
  }
  const per = Object.entries(plan.perClient).map(([name, n]) => `${name} ${n}`).join(' · ');
  $('travel-totals').replaceChildren(...[
    el('div', '', el('dt', '', T('Reisetage', 'Travel days')), el('dd', '', String(t.days ?? 0))),
    el('div', '', el('dt', '', icon('meal', W.meals), W.meals), el('dd', '', euro(t.meals))),
    el('div', '', el('dt', '', icon('car', W.mileage), T('Kilometer', 'Mileage')), el('dd', '', euro(t.mileage))),
    t.nights > 0 && el('div', '', el('dt', '', icon('bed', W.night), T('Übernachtung', 'Nights')), el('dd', '', euro(t.lodging))),
    el('div', '', el('dt', '', T('Gesamt', 'Total')), el('dd', '', euro(totalOf(t)))),
    per && el('div', 'whole', el('dt', '', T('Je Kunde', 'Per client')), el('dd', 'muted', per)),
    missing.size > 0 && el('div', 'whole warn', el('dt', '', T('Satz fehlt', 'Rate missing')),
      el('dd', '', ...[...missing.values()].flatMap((text, i) => (i ? [el('br'), text] : [text])), el('br'),
        T('Beim Kunden eintragen: ', 'Enter it with the client: '), bmfLink())),
  ].filter(Boolean));
}

/** Fills the assignment form's client list, keeping the one chosen. */
function renderRanges() {
  const clients = overview?.clients ?? [];
  const select = $('a-client');
  const chosen = select.value;
  // No client chosen to begin with: an assignment is made on purpose, not by default.
  const none = el('option', '', T('Kunde wählen…', 'Choose client…'));
  none.value = '';
  select.replaceChildren(none, ...clients.map((c) => {
    const o = el('option', '', c.name);
    o.value = c.id || c.name;
    return o;
  }));
  select.value = chosen;
  renderLists();
}

// Zuordnungen and gesperrte Tage are edited as drafts: adding, changing and removing touch only
// the list, the Speichern button at the bottom saves it. Each list: its draft, the entry being
// edited in the form, and whether the draft differs from what is saved.
const lists = {
  assignments: { draft: null, editing: -1, dirty: false, path: '/api/travel/assignments', form: 'assignment-form', add: T('Zuordnen', 'Assign') },
  blocked: { draft: null, editing: -1, dirty: false, path: '/api/travel/blocked', form: 'blocked-form', add: T('Sperren', 'Block') },
};

/** Takes the saved lists as drafts, unless one has changes not saved yet. */
function takeLists() {
  for (const [name, list] of Object.entries(lists)) {
    if (!list.dirty) list.draft = structuredClone(plan[name]);
  }
}

/** Shows the assignments and blocked days, each to edit or remove. */
function renderLists() {
  const clients = overview?.clients ?? [];
  const nameOf = (key) => clients.find((c) => c.id === key || c.name === key)?.name ?? key;
  const span = (r) => (r.to && r.to !== r.from ? `${dmy(r.from)} – ${dmy(r.to)}` : dmy(r.from));
  const what = {
    // With the form's icons: moon, bed, plane; the car for day trips.
    assignments: (a) => [nameOf(a.client),
      // Overnight with a hotel invoice: Hotel says it, Übernachtung beside it would say it twice.
      ...(!a.overnight ? [' · ', icon('car', W.days), W.days]
        : a.hotel ? [' · ', icon('bed', 'Hotel'), 'Hotel']
          : [' · ', icon('moon', W.overnight), W.overnight]),
      ...(a.overnight && a.nightFlight ? [' · ', icon('plane', T('Nachtflug', 'Night flight')), T('Nachtflug', 'Night flight')] : []),
      a.note ? ` · ${a.note}` : ''],
    blocked: (b) => [b.note || ''],
  };
  for (const [name, list] of Object.entries(lists)) {
    const saved = JSON.stringify(plan[name]);
    list.dirty = JSON.stringify(list.draft) !== saved;
    $(name).replaceChildren(...list.draft.map((entry, i) => el('li', [
      list.editing === i && 'editing',
      !plan[name].some((s) => JSON.stringify(s) === JSON.stringify(entry)) && 'changed',
    ].filter(Boolean).join(' '),
      el('span', 'when', span(entry)),
      el('span', 'grow', ...what[name](entry)),
      button(T('bearbeiten', 'edit'), 'link', () => editEntry(name, i)),
      removeX(T('Eintrag entfernen', 'Remove entry'), () => {
        list.draft.splice(i, 1);
        if (list.editing === i) stopEditing(name);
        else if (list.editing > i) list.editing--;
        renderLists();
      }))));
    const form = $(list.form);
    form.querySelector('button[type=submit]').textContent = list.editing >= 0 ? T('Übernehmen', 'Apply') : list.add;
    form.querySelector('.cancel').hidden = list.editing < 0;
  }
  refreshSave();
}

/** Puts an entry back into its form, to change it and take it over. */
function editEntry(name, i) {
  const list = lists[name];
  const e = list.draft[i];
  list.editing = i;
  if (name === 'assignments') {
    $('a-client').value = e.client;
    $('a-from').value = e.from;
    $('a-to').value = e.to || '';
    $('a-overnight').checked = !!e.overnight;
    $('a-hotel').checked = !!e.hotel;
    $('a-flight').checked = !!e.nightFlight;
    syncHotel();
    $('a-note').value = e.note || '';
  } else {
    $('b-from').value = e.from;
    $('b-to').value = e.to || '';
    $('b-note').value = e.note || '';
  }
  for (const id of ['a-from', 'b-from']) $(id).dispatchEvent(new Event('change'));
  renderLists();
  $(list.form).scrollIntoView({ block: 'center', behavior: 'smooth' });
}

/** Ends editing an entry of a list: its form empty again. */
function stopEditing(name) {
  lists[name].editing = -1;
  $(lists[name].form).reset();
  if (name === 'assignments') syncHotel();
}

/** The form's entry, added to the draft or taking the place of the one being edited. */
function takeForm(name, entry) {
  const list = lists[name];
  if (list.editing >= 0) list.draft[list.editing] = entry;
  else list.draft.push(entry);
  stopEditing(name);
  renderLists();
}

$('assignment-form').addEventListener('submit', (e) => {
  e.preventDefault();
  takeForm('assignments', {
    client: $('a-client').value, from: $('a-from').value, to: $('a-to').value,
    overnight: $('a-overnight').checked, hotel: $('a-overnight').checked && $('a-hotel').checked,
    nightFlight: $('a-overnight').checked && $('a-flight').checked,
    note: $('a-note').value.trim(),
  });
  syncHotel();
});

/**
 * "Hotelrechnung" and "Nachtflug" are for overnight trips only: their nights at
 * the flat rate, but for a hotel invoice, and for the night on the plane home.
 */
function syncHotel() {
  for (const id of ['a-hotel-label', 'a-flight-label']) $(id).hidden = !$('a-overnight').checked;
}
$('a-overnight').addEventListener('change', syncHotel);
syncHotel();

$('blocked-form').addEventListener('submit', (e) => {
  e.preventDefault();
  takeForm('blocked', { from: $('b-from').value, to: $('b-to').value, note: $('b-note').value.trim() });
});

for (const name of Object.keys(lists)) {
  $(lists[name].form).querySelector('.cancel').addEventListener('click', () => { stopEditing(name); renderLists(); });
}

// Date ranges: "von" starts at today, "bis" only from the day after "von" on — empty for a
// single day. Kept so after every reset of the form.
const isoDay = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
for (const [from, to] of [['a-from', 'a-to'], ['b-from', 'b-to']]) {
  const follow = () => {
    if (!$(from).value) return;
    const next = new Date(`${$(from).value}T12:00:00`);
    next.setDate(next.getDate() + 1);
    $(to).min = isoDay(next);
    if ($(to).value && $(to).value < $(to).min) $(to).value = '';
  };
  $(from).defaultValue = isoDay(new Date());
  $(from).value = $(from).defaultValue;
  $(from).addEventListener('change', follow);
  $(from).form.addEventListener('reset', () => setTimeout(follow));
  follow();
}

// Leaving with changes not saved: the browser asks first.
window.addEventListener('beforeunload', (e) => {
  if (unsaved().length) e.preventDefault();
});

$('travel-generate').addEventListener('click', () =>
  start('travel', 'POST', '/api/travel/generate', { month: monthKey() }));
$('travel-send').addEventListener('click', async () => {
  const t = plan?.totals ?? {};
  if (!(await ask(T(`Reisekosten ${MONTHS[month.getMonth()]} ${month.getFullYear()} ${sendAction('travel')}?\n${t.days ?? 0} Reisetage, ${euro(totalOf(t))}`,
    `Travel expenses of ${MONTHS[month.getMonth()]} ${month.getFullYear()}: ${sendAction('travel')}?\n${t.days ?? 0} travel days, ${euro(totalOf(t))}`), { yes: sendYes('travel') }))) return;
  start('travel', 'POST', '/api/travel/send', { month: monthKey() });
});

// ── A receipt brought by hand ──────────────────────────────────────────────

/**
 * Posts form to path as api() does, the progress window showing the upload's share and then the
 * server's work; it stays open with the answer, or the error, until OK.
 */
function sendWithProgress(path, form, working) {
  const dialog = $('progress'), bar = $('progress-bar'), text = $('progress-text'), ok = $('progress-ok');
  const show = (t, v) => { text.textContent = t; if (v === undefined) bar.removeAttribute('value'); else bar.value = v; };
  ok.hidden = true;
  show(T('Hochladen … 0 %', 'Uploading … 0 %'), 0);
  dialog.showModal();
  const cancel = (e) => e.preventDefault(); // no Escape while it runs
  dialog.addEventListener('cancel', cancel);
  const finish = (t, done) => new Promise((resolve) => {
    dialog.removeEventListener('cancel', cancel);
    show(t, done ? 100 : 0);
    bar.hidden = !done;
    ok.hidden = false;
    ok.focus();
    const close = () => { dialog.removeEventListener('cancel', close); dialog.close(); bar.hidden = false; resolve(); };
    ok.onclick = close;
    dialog.addEventListener('cancel', close);
  });
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', path);
    xhr.setRequestHeader('X-Lang', LANG);
    xhr.upload.onprogress = (e) => {
      if (!e.lengthComputable) return;
      const pct = Math.round(e.loaded * 100 / e.total);
      show(T(`Hochladen … ${pct} %`, `Uploading … ${pct} %`), pct);
    };
    xhr.upload.onload = () => show(working);
    xhr.onload = async () => {
      if (xhr.status === 401) { location.href = '/login'; return; }
      let data = {};
      try { data = JSON.parse(xhr.responseText); } catch { /* no JSON */ }
      if (xhr.status >= 200 && xhr.status < 300) { await finish(T(`Gesendet: ${data.name}`, `Sent: ${data.name}`), true); resolve(data); }
      else { const err = new Error(data.error || `HTTP ${xhr.status}`); await finish(err.message, false); reject(err); }
    };
    xhr.onerror = async () => { const err = new Error(T('Keine Verbindung zum Server', 'No connection to the server')); await finish(err.message, false); reject(err); };
    xhr.send(form);
  });
}

// Uploaded: a PDF or a photo, who issued it and its date; sent the other receipts' ways at Senden.
let receiptFile = null;
function takeReceipt(file) {
  receiptFile = file;
  $('receipt-drop-text').textContent = file.name;
}
dropZone($('receipt-drop'), takeReceipt);
$('receipt-file').addEventListener('change', () => { if ($('receipt-file').files[0]) takeReceipt($('receipt-file').files[0]); });
$('receipt-camera').addEventListener('change', () => { if ($('receipt-camera').files[0]) takeReceipt($('receipt-camera').files[0]); });
$('receipt-date').value = isoDay(new Date());
$('receipt-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  if (!receiptFile) { tell(T('Erst einen Beleg auswählen', 'Choose a receipt first')); return; }
  const issuer = $('receipt-issuer').value.trim();
  if (!(await ask(T(`Beleg von ${issuer} (${dmy($('receipt-date').value)}) ${sendAction()}?`,
    `Receipt from ${issuer} (${dmy($('receipt-date').value)}): ${sendAction()}?`), { yes: T('Senden', 'Send') }))) return;
  const form = new FormData();
  form.append('file', receiptFile);
  form.append('issuer', issuer);
  form.append('date', $('receipt-date').value);
  const button = e.submitter;
  button.disabled = true;
  try {
    await sendWithProgress('/api/receipts/upload', form, T(`Umwandeln und ${sendAction()} …`, `Converting, then: ${sendAction()} …`));
    receiptFile = null;
    $('receipt-file').value = '';
    $('receipt-camera').value = '';
    $('receipt-issuer').value = '';
    $('receipt-date').value = isoDay(new Date());
    $('receipt-drop-text').textContent = T('PDF oder Foto hierher ziehen oder auswählen', 'Drop a PDF or photo here or choose it');
  } catch {
    // shown in the progress window
  } finally {
    button.disabled = false;
  }
});

// ── Customer invoice ───────────────────────────────────────────────────────

// Manuelle Eingabe: the period and the hours typed, or filled from a dropped PDF; the draft is for
// the client, article and reference of the settings, beneath on the same card.
dropZone($('upload-form'), sendReport);
$('report').addEventListener('change', () => { if ($('report').files[0]) sendReport($('report').files[0]); });

/** The current month, until something else is entered. */
function draftDefaults() {
  const now = new Date();
  if (!$('d-from').value) $('d-from').value = isoDay(new Date(now.getFullYear(), now.getMonth(), 1));
  if (!$('d-to').value) $('d-to').value = isoDay(new Date(now.getFullYear(), now.getMonth() + 1, 0));
}
draftDefaults();

/** The clients and projects on Kunden, as saved: for Manuelle Eingabe's choice. */
function draftSaved() {
  return settings?.saved ? JSON.parse(settings.saved) : {};
}

/** Fills Manuelle Eingabe's client choice — the invoice client first chosen — and its projects. */
function fillDraftChoice() {
  const saved = draftSaved();
  const clients = saved.TravelExpense?.Clients ?? [];
  const sel = $('d-client');
  const had = sel.value || (saved.HarvestInvoice?.ClientID ?? '').trim();
  sel.replaceChildren(...clients.filter((c) => c.ID && c.Name).map((c) => new Option(c.Name, c.ID)));
  if (clients.some((c) => c.ID === had)) sel.value = had;
  fillDraftProjects();
}

/** The chosen client's projects: none chosen takes the client's article and order number. */
function fillDraftProjects() {
  const saved = draftSaved();
  const id = $('d-client').value;
  const sel = $('d-project');
  const had = sel.value;
  const projects = (saved.Projects ?? []).filter((p) => p.Client === id && !p.Archived);
  sel.replaceChildren(new Option(T('– wie beim Kunden –', '– as for the client –'), ''),
    ...projects.map((p) => new Option(p.OrderRef ? `${p.Name} (${p.OrderRef})` : p.Name, p.ID)));
  if (projects.some((p) => p.ID === had)) sel.value = had;
  sel.closest('label').hidden = projects.length < 2;
}
$('d-client').addEventListener('change', fillDraftProjects);

/** The sevDesk client the draft is for: the one chosen, else as saved in the settings. */
function draftClient() {
  const saved = draftSaved();
  const id = $('d-client').value || (saved.HarvestInvoice?.ClientID ?? '').trim();
  const c = (saved.TravelExpense?.Clients ?? []).find((x) => id && x.ID === id);
  return (c?.Name ?? saved.HarvestInvoice?.SevDesk?.ClientName ?? '').trim();
}

/** Reads a work log PDF into the manual draft's fields. */
async function sendReport(file) {
  $('drop-text').textContent = T(`${file.name} wird gelesen…`, `Reading ${file.name}…`);
  const form = new FormData();
  form.append('report', file);
  let read;
  try {
    read = await api('POST', '/api/harvest/upload', form);
  } catch (err) {
    $('drop-text').textContent = err.message;
    return;
  }
  // What the PDF has, into the fields; a period it lacks stays as entered.
  if (read.from) $('d-from').value = read.from;
  if (read.to) $('d-to').value = read.to;
  $('d-hours').value = read.hours;
  $('drop-text').textContent = T(`${file.name}: ${hoursText(read.hours)} Stunden gelesen — bitte prüfen`, `${file.name}: ${hoursText(read.hours)} hours read — please check`);
}

$('draft-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const hours = Number($('d-hours').value);
  const from = $('d-from').value;
  const to = $('d-to').value;
  if (to < from) {
    tell(T('„Leistung bis“ liegt vor „Leistung von“.', '“Service to” is before “Service from”.'));
    return;
  }
  const client = draftClient();
  if (!client) {
    tell(T('Kein Kunde: unter Kunden › Monatsrechnung wählen und speichern.', "No client: choose one under Clients › The month's invoice and save."));
    return;
  }
  if (!(await ask(T(`Rechnungsentwurf in sevDesk anlegen?\n${client}: ${dmy(from)} – ${dmy(to)}, ${hoursText(hours)} Stunden`,
    `Create the invoice draft in sevDesk?\n${client}: ${dmy(from)} – ${dmy(to)}, ${hoursText(hours)} hours`), { yes: T('Anlegen', 'Create') }))) return;
  start('invoice', 'POST', '/api/harvest/draft', { from, to, hours, client: $('d-client').value, project: $('d-project').value });
});

// ── Log ────────────────────────────────────────────────────────────────────

// The open run's output, under its entry; a second click closes it.
const logConsole = el('div', 'console');
logConsole.dataset.console = 'log';
let openJob = null;

/** Loads the runs and shows them, newest first. */
async function loadLog() {
  const jobs = await api('GET', '/api/jobs').catch(() => []);
  $('no-jobs').hidden = jobs.length > 0;
  $('clear-log').disabled = jobs.length === 0;
  $('jobs').replaceChildren(...jobs.flatMap((job) => {
    const li = el('li', '',
      el('span', 'when', new Date(job.started).toLocaleString(LOCALE, { dateStyle: 'short', timeStyle: 'short' })),
      el('span', 'grow title', title(job.title)),
      el('span', `badge ${job.status}`, STATUS()[job.status] || job.status));
    li.addEventListener('click', () => {
      $('jobs').querySelector('li.detail')?.remove();
      for (const other of $('jobs').children) other.classList.remove('on');
      if (openJob === job.id) {
        openJob = null;
        return;
      }
      openJob = job.id;
      li.classList.add('on');
      li.after(el('li', 'detail', logConsole));
      follow('log', job, () => {});
    });
    if (job.id !== openJob) return [li];
    li.classList.add('on');
    return [li, el('li', 'detail', logConsole)];
  }));
}
loaders.log = loadLog;

// Löschen: the runs gone, their files with them — asked once more, as Speichern asks.
let clearArmed = null;
function disarmClear() {
  clearTimeout(clearArmed);
  clearArmed = null;
  $('clear-log').classList.remove('armed');
  $('clear-log').replaceChildren(T('Löschen', 'Delete'));
}
$('clear-log').addEventListener('click', async () => {
  if (!clearArmed) {
    $('clear-log').classList.add('armed');
    $('clear-log').textContent = T('Sicher?', 'Sure?');
    clearArmed = setTimeout(disarmClear, 4000);
    return;
  }
  disarmClear();
  try {
    await api('DELETE', '/api/jobs');
  } catch (err) {
    tell(err.message);
    return;
  }
  openJob = null;
  loadLog();
  loadOverview();
});

// ── Settings ───────────────────────────────────────────────────────────────

/**
 * The BMF's table of meal and overnight rates abroad, for the year of the month shown: the
 * server finds that year's in the Lohnsteuer-Handbuch, or the year before's while it is not out
 * yet — no link to move on each year.
 */
function bmfLink() {
  const year = plan?.month ? Number(plan.month.slice(0, 4)) : new Date().getFullYear();
  const a = el('a', '', T('BMF-Ländertabelle', "BMF's table of countries"));
  a.href = `/api/bmf-table?year=${year}`;
  a.target = '_blank';
  a.rel = 'noopener';
  return a;
}

const PROVINCES = ['BW', 'BY', 'BE', 'BB', 'HB', 'HH', 'HE', 'MV', 'NI', 'NW', 'RP', 'SL', 'SN', 'ST', 'SH', 'TH'];
// A new line in a form's grid: what follows starts on the left.
const BREAK = ['', '', 'break'];

// Section titles the code looks for, and labels used twice.
const CLIENTS = T('Kunden', 'Clients');
const INLAND = T('Pauschalen Inland', 'Inland rates');
const SCAN = T('Maximale Mail-Anzahl (je Ordner)', 'Maximum number of mails (per folder)');
const FOLDERS = T('Ordner, der Reihe nach', 'Folders, in order');
const DEFAULT = T('Standard', 'default');
// The mail part's second group: where the receipts are mailed.
const SIGNATURE = T('Signatur', 'Signature');

// The settings as the config file has them, each where it is used: per part of the page, its
// sections with field path, label, type. Only what all of them share is under Einstellungen.
/** Fields shown only while the tick at path is on: a storage's, Paperless's, Pushover's own. */
/** With sevDesk's API: the booking accounts by the receipts. */
const SEVDESK_API = (cfg) => cfg.Accounting?.Provider === 'sevdesk-api';

function onlyIf(path, fields) {
  return fields.map((f) => {
    const [p, label, type, extra, opts = {}] = f;
    return [p, label, type, extra, { ...opts, onlyIf: path }];
  });
}

const PARTS = {
  company: [[T('Firma', 'Company'), [['Company.Name', T('Firmenname', 'Company name')],
    // What the customer invoices say of the company: letterhead, footer, XRechnung.
    ['Company.Street', T('Straße', 'Street')], ['Company.Zip', T('PLZ', 'Postcode')], ['Company.City', T('Ort', 'City')],
    ['Company.Contact', T('Ansprechpartner', 'Contact')], ['Company.Phone', T('Telefon', 'Phone')], ['Company.Mobile', T('Mobil (Mail-Signatur)', 'Mobile (mail signature)')], ['Company.MailPhone', T('Telefon in der Mail-Signatur', 'Phone in the mail signature'), 'text', T('wie Telefon', 'as Phone')], ['Company.Email', T('E-Mail', 'Email')],
    ['Company.Web', T('Web', 'Web')], ['Company.VATID', T('USt-IdNr.', 'VAT ID')], ['Company.TaxNo', T('Steuernummer', 'Tax number')],
    ['Company.Register', T('Registergericht und -nummer', 'Register court and number')], ['Company.Managers', T('Geschäftsführung', 'Managing directors')],
    BREAK,
    ['Company.BankName', T('Bank', 'Bank')], ['Company.IBAN', 'IBAN'], ['Company.BIC', 'BIC'],
  ]], [SIGNATURE, [
    // Its placeholder, the default, comes with the settings: sevDesk's signature.
    ['Company.SignatureText', T('Signatur der Mails', "The mails' signature"), 'textarea', '', { rows: 16, defaultFrom: 'defaultSignature' }],
  ]]],
  staff: [[T('Mitarbeiter', 'Employees'), []]],
  mail: [[T('E-Mail', 'E-mail'), [
    ['Mail.SMTPHost', 'SMTP-Server'], ['Mail.SMTPPort', 'SMTP-Port', 'number'],
    ['Mail.IMAPHost', 'IMAP-Server'], ['Mail.IMAPPort', 'IMAP-Port', 'number'],
    ['Mail.Username', T('Benutzer', 'User')], ['Mail.Password', T('Passwort', 'Password'), 'secret', 0],
    ['Mail.From', T('Absender', 'Sender')],
  ]]],
  // How the files made here are named, by kind: empty, as always.
  naming: [[T('Dateinamen', 'File names'), [
    ['Naming.Receipt', T('Belege', 'Receipts'), 'text', '{MM}_{YYYY}_Rechnung_{Quelle}_{Nr}'],
    ['Naming.Travel', T('Reisekosten', 'Travel expenses'), 'text', '{MM}_{YYYY}_Reisekosten_{Art}'],
    ['Naming.Invoice', T('Kundenrechnung', 'Customer invoice'), 'text', '{MM}_{YYYY}_Rechnung_{Nr}'],
    ['Naming.WorkLog', T('Zeitnachweis', 'Work log'), 'text', '{MM}_{YYYY}_Rechnung_{Nr}_Zeitnachweis'],
  ]]],
  // Where the bookkeeping is done: sevDesk or DATEV, with what each needs to be reached.
  accounting: [[T('Buchhaltung', 'Accounting'), [
    ['Accounting.Provider', T('Anbieter', 'Provider'), 'choice', [['sevdesk', 'sevDesk'], ['sevdesk-api', 'sevDesk (API)'], ['datev-mail', T('DATEV (E-Mail)', 'DATEV (e-mail)')], ['datev', T('DATEV (API, experimentell)', 'DATEV (API, experimental)'), { experimental: true }]]],
  ]], ['sevdesk', [
    ['Accounting.Autobox', T('Adresse der Autobox', "The Autobox's address")],
    BREAK, ['Accounting.ReceiptsCopy', T('Belege in Kopie an mich', 'Receipts in copy to me'), 'bool', false],
  ]], ['sevdesk-api', [
    ['Accounting.Sevdesk.Token', T('API-Token', 'API token'), 'secret', 10],
    ['Accounting.Autobox', T('Adresse der Autobox', "The Autobox's address")],
    // The customer invoice's draft by the API: only with it.
    BREAK, ['HarvestInvoice.SkipExisting', T('Entwurf nicht doppelt anlegen', 'No duplicate drafts'), 'bool', true],
    BREAK, ['Accounting.ReceiptsCopy', T('Belege in Kopie an mich', 'Receipts in copy to me'), 'bool', false],
  ]], ['datev-mail', [
    ['Accounting.DatevMail.Incoming', T('Adresse Rechnungseingang', 'Address for invoices received')],
    ['Accounting.DatevMail.Outgoing', T('Adresse Rechnungsausgang', 'Address for invoices sent')],
    BREAK, ['Accounting.ReceiptsCopy', T('Belege in Kopie an mich', 'Receipts in copy to me'), 'bool', false], ['Accounting.InvoiceCopy', T('Rechnungen in Kopie an mich', 'Invoices in copy to me'), 'bool', true],
  ]], ['datev', [
    ['Datev.Sandbox', T('Testumgebung (Sandbox)', 'Test environment (sandbox)'), 'bool', true],
    BREAK,
    ['Datev.ClientID', 'Client-ID'], ['Datev.ClientSecret', 'Client-Secret', 'secret', 9],
    ['Datev.RedirectURI', T('Weiterleitungs-URL (wie im Portal)', 'Redirect URI (as in the portal)')],
    ['Datev.Scopes', T('Scopes', 'Scopes'), 'text', 'openid profile offline_access accounting:clients:read accounting:documents'],
    BREAK, ['Accounting.ReceiptsCopy', T('Belege in Kopie an mich', 'Receipts in copy to me'), 'bool', false], ['Accounting.InvoiceCopy', T('Rechnungen in Kopie an mich', 'Invoices in copy to me'), 'bool', true],
  ]]],
  // Receipts mailed, copied to a storage too, by rclone set up on the Pi: iCloud Drive, Google Drive, …
  archive: [[T('Ablage (rclone)', 'Storage (rclone)'), [
    ['Archive.Enabled', T('rclone aktiviert', 'rclone enabled'), 'bool', false, { rerender: true }],
    ...onlyIf('Archive.Enabled', [
      ['Archive.Remote', T('rclone-Remote', 'rclone remote')],
      ['Archive.Folder', T('Ordner für Belege', 'Folder for receipts'), 'text', 'Belege/{YYYY}/{MM}'],
      ['Archive.InvoiceFolder', T('Ordner für Rechnungen', 'Folder for invoices'), 'text', T('keiner', 'none')],
    ]),
  ]]],
  // Receipts mailed and customers' invoices, uploaded to Paperless-ngx too — waiting on the Pi while it is off.
  paperless: [['Paperless', [
    ['Paperless.Enabled', T('Paperless aktiviert', 'Paperless enabled'), 'bool', false, { rerender: true }],
    ...onlyIf('Paperless.Enabled', [
      ['Paperless.URL', T('Adresse', 'Address')],
      ['Paperless.Token', T('API-Token', 'API token'), 'secret', 8],
      BREAK,
      ['Paperless.Tags', T('Tags für Belege', 'Tags for receipts'), 'list', T('keine', 'none')],
      ['Paperless.InvoiceTags', T('Tags für Rechnungen', 'Tags for invoices'), 'list', T('keine', 'none')],
    ]),
  ]]],
  web: [[T('Oberfläche', 'Web interface'), [
    ['Web.Listen', T('Adresse (Neustart nötig)', 'Address (needs a restart)'), 'text', T('localhost:8595, auch im Netz (:8595)', 'localhost:8595, on the network too (:8595)')],
    ['Web.HomeOnly', T('Nur im Heimnetz erreichbar', 'Home network only'), 'bool', true],
    ['Web.ProxyToken', T('Proxy-Token (Caddy in Docker)', 'Proxy token (Caddy in Docker)'), 'secret', 4],
  ]]],
  // The mail the invoice written here goes to the customer with: the invoice and its work log
  // attached.
  invoicemail: [['', [
    ['InvoiceMail.Subject', T('Betreff', 'Subject'), 'text', 'Rechnung Nr. {Nr} von {Firma}[ zur Bestellung Nr. {Bestellung}]'],
    ['InvoiceMail.Text', T('Text', 'Text'), 'textarea', 'Sehr geehrte Damen und Herren,\n\nIm Anhang befindet sich eine PDF-Datei meiner Rechnung sowie des Zeitnachweises. Bei Überweisung geben Sie bitte die Rechnungsnummer an. Vielen Dank.\n\n{Signatur}', { rows: 10 }],
  ]]],
  // What is not tried with real data yet: shown only when asked for.
  advanced: [[T('Erweitert', 'Advanced'), [
    ['Experimental', T('Experimentelle Funktionen aktivieren', 'Enable experimental features'), 'bool', false, { rerender: true }],
  ]]],
  christmas: [['', [
    ['TravelExpense.ChristmasWeekOff', T('Weihnachtswoche frei (24. und 27.–31.12.)', 'Christmas week off (Dec 24 and 27–31)'), 'bool', true],
  ]]],
  // The month's invoice: for which client — its data make sevDesk's draft and the
  // invoice written here — and the next number.
  customers: [[T('Monatsrechnung', "The month's invoice"), [
    ['HarvestInvoice.ClientID', T('Kunde', 'Client'), 'client'],
    ['Company.NextInvoice', T('Nächste Rechnungsnummer', 'Next invoice number')],
  ]], [CLIENTS, []]],
  // Where the hours come from, for all clients alike: Harvest, by its token, or the time tracking
  // built in, its tab shown then.
  timetracking: [['', [
    ['HarvestInvoice.Source', T('Zeiterfassung', 'Time tracking'), 'choice', [['', 'Harvest'], ['timesheet', T('Zeiterfassung (integriert)', 'Time tracking (built in)')]], { rerender: true }],
    ...onlyIf((cfg) => !cfg.HarvestInvoice?.Source, [
      ['HarvestInvoice.Harvest.Token', T('Harvest-API-Token', 'Harvest API token'), 'secret', 3],
    ]),
  ]]],
  // What the invoice says of the work, with the hours from Harvest; from Zeiterfassung the project's.
  invoiceitems: [['', [
    ['HarvestInvoice.Harvest.Client', T('Kunde in Harvest', 'Client in Harvest'), 'text', T('der Name beim Kunden', "the client's name")],
    ['HarvestInvoice.Item', T('Position', 'Item')],
    ['HarvestInvoice.ArticleNo', T('Artikelnummer', 'Article number')],
    ['HarvestInvoice.Rate', T('Stundensatz netto (€)', 'Hourly rate net (€)'), 'money'],
    ['HarvestInvoice.OrderRef', T('Bestellnummer', 'Order number')],
    ['HarvestInvoice.ItemText', T('Text darunter', 'Text beneath'), 'textarea', undefined, { rows: 3 }],
  ]]],
  projects: [['', []]],
  tasks: [[T('Tätigkeiten', 'Tasks'), []]],
  travel: [[INLAND, [
    ['TravelExpense.MealRates.Day', `${RATE_NAMES.mealDay} (€)`, 'money', 14],
    ['TravelExpense.MealRates.FullDay', `${RATE_NAMES.mealFullDay} (€)`, 'money', 28],
    ['TravelExpense.MealRates.TravelDay', `${RATE_NAMES.mealTravelDay} (€)`, 'money', 14],
    ['TravelExpense.LodgingRate', `${RATE_NAMES.lodging} (€)`, 'money', 20],
    // With sevDesk's API, the booking accounts the PDFs are booked on, their totals known.
    ...onlyIf(SEVDESK_API, [
      BREAK,
      ['Accounting.Sevdesk.Mileage', T('Buchungskonto Kilometergeld', 'Booking account mileage'), 'text', T('keins – per Mail', 'none – by mail')],
      ['Accounting.Sevdesk.Meals', T('Buchungskonto Verpflegung', 'Booking account meals'), 'text', T('keins – per Mail', 'none – by mail')],
      ['Accounting.Sevdesk.Lodging', T('Buchungskonto Übernachtung', 'Booking account overnight'), 'text', T('keins – per Mail', 'none – by mail')],
    ]),
  ]]],
  amazon: [['', [
    ['AmazonInvoice.Username', T('E-Mail-Adresse (Amazon Business)', 'Email address (Amazon Business)')], ['AmazonInvoice.Password', T('Passwort', 'Password'), 'secret', 5],
    ...onlyIf(SEVDESK_API, [BREAK, ['Accounting.Sevdesk.Amazon', T('Buchungskonto', 'Booking account'), 'text', T('keins – per Mail', 'none – by mail')]]),
  ]]],
  apple: [['', [
    ['AppleInvoice.Filter.Count', SCAN, 'number', 1000],
    ['AppleInvoice.Filter.From', T('Absender-Domain', 'Sender domain'), 'text', 'apple.com'],
    ['AppleInvoice.Filter.Subject', T('Betreff', 'Subject'), 'text', 'Deine Rechnung von Apple'],
    ['AppleInvoice.Filter.Folders', FOLDERS, 'list', 'INBOX, Rechnungen'],
    ...onlyIf(SEVDESK_API, [['Accounting.Sevdesk.Apple', T('Buchungskonto', 'Booking account'), 'text', T('keins – per Mail', 'none – by mail')]]),
  ]]],
  advisor: [[T('Steuerberater', 'Tax adviser'), [
    ['Advisor.From', T('Absender', 'Sender'), 'text', T('der aus E-Mail', 'the one of Email')],
    ['Advisor.To', T('An', 'To')],
    ['Advisor.Subject', T('Betreff', 'Subject'), 'text', 'Belege {MM}/{YYYY}'],
    ['Advisor.ReplyTo', T('Antwort an (Reply-To)', 'Reply to (Reply-To)'), 'text', T('der Absender', 'the sender')],
    ['Advisor.Cc', T('Kopie (CC) an', 'Copy (CC) to'), 'text', T('keine', 'none')],
    ['Advisor.Bcc', T('Blindkopie (BCC) an', 'Blind copy (BCC) to'), 'text', T('keine', 'none')],
    // Its default by the provider chosen: the server's, sevDesk's books or DATEV's.
    ['Advisor.Text', T('Text', 'Text'), 'textarea', '', { rows: 6, defaultFrom: (st) => st.defaultAdvisorText?.[(st.config.Accounting?.Provider || '').startsWith('datev') ? 'datev' : 'sevdesk'] }],
  ]]],
  bankrules: [['', []]],
  mailrules: [['', [
    ['MailReceipts.Count', SCAN, 'number', 1000],
    ['MailReceipts.Folders', FOLDERS, 'list', 'INBOX, Rechnungen'],
  ]]],
  invoicerules: [['', [
    ['InvoiceMails.Count', SCAN, 'number', 1000],
    ['InvoiceMails.Folders', FOLDERS, 'list', 'INBOX'],
  ]]],
  notify: [[T('Benachrichtigung (Pushover)', 'Notifications (Pushover)'), [
    ['Notify.Pushover.Enabled', T('Pushover aktiviert', 'Pushover enabled'), 'bool', false, { rerender: true }],
    ...onlyIf('Notify.Pushover.Enabled', [
      ['Notify.Pushover.Token', T('API-Token der Anwendung', "The application's API token"), 'secret', 6],
      ['Notify.Pushover.User', T('User-Key', 'User key'), 'secret', 7],
      ['Notify.Pushover.Device', T('Gerät', 'Device'), 'text', T('alle', 'all')],
      BREAK,
      // The month's closing is told by a push alone.
      ['Notify.Closing', T('Monatsabschluss: melden, was im Vormonat fehlt', 'Closing: tell what last month is missing'), 'bool', true],
      ['Notify.ClosingDay', T('Am Tag des Monats (9:00)', 'On the day of the month (9:00)'), 'number', 5],
      BREAK,
      // The schedule's new invoice draft, sevDesk's or the one written here.
      ['HarvestInvoice.DraftPush', T('Neuer Rechnungsentwurf aus dem Zeitplan', 'New invoice draft from the schedule'), 'bool', true],
    ]),
  ]]],
  vodafone: [['', [
    ['VodafoneInvoice.Username', T('Benutzer', 'User')], ['VodafoneInvoice.Password', T('Passwort', 'Password'), 'secret', 1],
    ['VodafoneInvoice.StayLoggedIn', T('Eingeloggt bleiben (bis 180 Tage)', 'Stay logged in (up to 180 days)'), 'bool', true],
    // With sevDesk's API, the booking accounts the invoices are booked on.
    ...onlyIf(SEVDESK_API, [
      BREAK,
      ['Accounting.Sevdesk.VodafoneMobile', T('Buchungskonto Mobilfunk', 'Booking account mobile'), 'text', T('keins – per Mail', 'none – by mail')],
      ['Accounting.Sevdesk.VodafoneCable', T('Buchungskonto Kabel', 'Booking account cable'), 'text', T('keins – per Mail', 'none – by mail')],
    ]),
  ]]],
};
const CLIENT_FIELDS = [
  ['ID', T('Nr.', 'No.')], ['Name', 'Name'], ['From', T('Von', 'From')], ['To', T('Nach', 'To')], ['Reason', T('Grund', 'Purpose')],
  ['Distance', T('Entfernung (km, einfach)', 'Distance (km, one way)'), 'number'], ['Country', T('Land', 'Country'), 'country'], ['Province', T('Bundesland', 'State'), 'province'],
  ['MealDay', `${RATE_NAMES.mealDay} (€)`, 'money', 14], ['MealFullDay', `${RATE_NAMES.mealFullDay} (€)`, 'money', 28],
  ['MealTravelDay', `${RATE_NAMES.mealTravelDay} (€)`, 'money', 14], ['Lodging', `${RATE_NAMES.lodging} (€)`, 'money', 20],
];

let settings = null;

const getPath = (obj, path) => path.split('.').reduce((o, k) => o?.[k], obj);
/** Sets a dotted path of obj — Mail.From — making the objects on the way. */
function setPath(obj, path, value) {
  const keys = path.split('.');
  const last = keys.pop();
  keys.reduce((o, k) => (o[k] ??= {}), obj)[last] = value;
}

/** A settings field for a dotted path of obj: its label, its input of type, bound to it. */
// A field: its path in the configuration, label, type, what the type takes, and options —
// rerender, the page shown anew on a change; rows, a text area's height. A choice's option may
// be { experimental: true }: offered with the experimental features on, or chosen already.
function field(obj, [path, label, type, extra, opts = {}]) {
  // A default the server knows, not the page: taken from the settings it sent.
  if (opts.defaultFrom) extra = (typeof opts.defaultFrom === 'function' ? opts.defaultFrom(settings) : settings?.[opts.defaultFrom]) ?? extra;
  if (opts.onlyIf && !(typeof opts.onlyIf === 'function' ? opts.onlyIf(obj) : getPath(obj, opts.onlyIf))) return null;
  if (type === 'break') return el('div', 'break');
  const value = getPath(obj, path);
  let input;
  if (type === 'bool') {
    input = el('input');
    input.type = 'checkbox';
    input.checked = value ?? extra;
    bind(input, () => setPath(obj, path, input.checked));
    if (opts.rerender) input.addEventListener('change', () => renderSettings());
    return el('label', 'check span', input, label);
  }
  if (type === 'choice') {
    // One of a few, the rest of the part shown for it.
    input = el('select');
    const options = extra.filter(([v, , o]) => !o?.experimental || settings.config.Experimental || v === value);
    input.append(...options.map(([v, text]) => {
      const o = el('option', '', text);
      o.value = v;
      return o;
    }));
    input.value = value || extra[0][0];
    input.addEventListener('change', () => {
      setPath(obj, path, input.value);
      renderSettings();
    });
    return el('label', '', label, input);
  }
  if (type === 'client') {
    // One of the clients on Kunden, by its number.
    input = el('select');
    const none = el('option', '', T('– keiner –', '– none –'));
    none.value = '';
    input.append(none, ...(settings.config.TravelExpense?.Clients || []).filter((c) => c.ID).map((c) => {
      const o = el('option', '', `${c.Name || '–'} (${c.ID})`);
      o.value = c.ID;
      return o;
    }));
    input.value = value || '';
    input.addEventListener('change', () => { setPath(obj, path, input.value); refreshSave(); });
    return el('label', '', label, input);
  }
  if (type === 'province') {
    input = el('select');
    input.append(...PROVINCES.map((p) => el('option', '', p)));
    input.value = value || 'BW';
  } else if (type === 'country') {
    input = el('select');
    // In English the countries' English names, from the browser.
    const english = LANG === 'en' && typeof Intl.DisplayNames === 'function' ? new Intl.DisplayNames(['en'], { type: 'region' }) : null;
    const names = Object.entries(settings.countries).map(([code, name]) => [code, english?.of(code) ?? name]).sort((a, b) => a[1].localeCompare(b[1], LANG));
    input.append(...names.map(([code, name]) => {
      const o = el('option', '', `${name} (${code})`);
      o.value = code;
      return o;
    }));
    input.value = (value || 'DE').toUpperCase();
    // Germany has states, other countries their national holidays and their own rates.
    input.addEventListener('change', () => {
      setPath(obj, path, input.value === 'DE' ? '' : input.value);
      if (input.value !== 'DE') obj.Province = '';
      renderSettings();
    });
    return el('label', '', label, input);
  } else {
    // A text of several lines — the mail to the tax adviser — in a box of its own.
    input = el(type === 'textarea' ? 'textarea' : 'input');
    if (type === 'textarea') input.rows = opts.rows ?? 6;
    else input.type = type === 'secret' ? 'password' : type === 'number' || type === 'money' ? 'number' : type === 'date' ? 'date' : 'text';
    input.dataset.path = path;
    if (type === 'money') {
      input.step = '0.01';
      // Abroad, an empty rate falls back to the inland one: marked.
      const stand = { MealDay: 'MealTravelDay', MealTravelDay: 'MealDay' }[path];
      const client = path.startsWith('Meal') || path === 'Lodging';
      if (client && (obj.Country || 'DE').toUpperCase() !== 'DE' && !value && !(stand && obj[stand])) input.classList.add('missing');
      if (path === 'Lodging') {
        // A night without a hotel invoice: the client's rate, else the inland one — abroad the
        // country's from the BMF's table is wanted.
        const inland = getPath(settings.config, 'TravelExpense.LodgingRate') || extra;
        input.placeholder = (obj.Country || 'DE').toUpperCase() === 'DE' ? T(`leer: ${inland} (Inland)`, `empty: ${inland} (inland)`) : T('Satz des Landes', "the country's rate");
      } else if (path.startsWith('Meal')) {
        // A client's own rate: else the inland one — abroad that is wrong, the country's is wanted.
        const inland = getPath(settings.config, `TravelExpense.MealRates.${path.slice(4)}`) || extra;
        // Abroad, the day trip and travel day rates are one in the BMF's table: each stands in
        // for the other.
        const other = { MealDay: 'MealTravelDay', MealTravelDay: 'MealDay' }[path];
        input.placeholder = (obj.Country || 'DE').toUpperCase() === 'DE' ? T(`leer: ${inland} (Inland)`, `empty: ${inland} (inland)`)
          : other && obj[other] ? T(`leer: ${obj[other]} (wie ${path === 'MealDay' ? 'An-/Abreisetag' : 'Tagesreise'})`, `empty: ${obj[other]} (as ${path === 'MealDay' ? 'arrival/departure day' : 'day trip'})`)
          : T('Satz des Landes', "the country's rate");
      } else {
        if (extra !== undefined) input.placeholder = T(`Standard: ${extra} (gesetzlich)`, `default: ${extra} (legal)`);
      }
    }
    input.value = type === 'secret' ? '' : type === 'list' ? (value ?? []).join(', ')
      : value || (type === 'number' || type === 'money' ? '' : value ?? '');
    if (type === 'secret') input.placeholder = settings.secretsSet[extra] ? T('gespeichert — zum Ändern eingeben', 'saved — type to change') : '';
    // Left empty, the default applies: shown as the hint.
    if ((type === 'text' || type === 'number' || type === 'list' || type === 'textarea') && extra !== undefined) input.placeholder = `${DEFAULT}: ${extra}`;
    // Left empty, another field's value applies: shown as the hint, as it is typed there.
    if (type === 'shadow') {
      input.dataset.shadowOf = extra;
      input.placeholder = getPath(obj, extra) ? `${DEFAULT}: ${getPath(obj, extra)}` : '';
    }
    input.autocomplete = 'off';
  }
  // A list is written with commas between: "INBOX, Rechnungen".
  const valueOf = () => (type === 'number' || type === 'money' ? Number(input.value) || 0
    : type === 'list' ? input.value.split(',').map((s) => s.trim()).filter(Boolean) : input.value);
  bind(input, () => setPath(obj, path, valueOf()));
  return el('label', '', label, input);
}

document.addEventListener('input', (e) => {
  const path = e.target.dataset && e.target.dataset.path;
  if (!path) return;
  for (const shadow of document.querySelectorAll(`[data-shadow-of="${path}"]`)) shadow.placeholder = e.target.value ? `${DEFAULT}: ${e.target.value}` : '';
});

/** Calls update on every change of input, typed or chosen; input itself. */
function bind(input, update) {
  input.addEventListener('input', update);
  input.addEventListener('change', update);
  return input;
}

/** Loads the settings and fills every settings part on the page. */
async function loadSettings() {
  if (settings && JSON.stringify(settings.config) !== settings.saved) return; // changes not saved yet: kept
  try {
    settings = await api('GET', '/api/settings');
    // As the page edits them: no mailboxes are an empty list — else the first edit anywhere
    // would count the settings as changed.
    if (settings.config.Mail) settings.config.Mail.Mailboxes ??= [];
    settings.saved = JSON.stringify(settings.config);
    // Where the invoice's hours come from, as saved: the Zeiterfassung tab only with it.
    settings.timesheet = fromTimesheet(settings.config);
  } catch (err) {
    for (const form of document.querySelectorAll('form.part')) form.replaceChildren(el('p', 'badge failed', err.message));
    return;
  }
  renderSettings();
  fillDraftChoice();
  // Taken again once drawn: what the drawing fills in — an empty list for none — is no change.
  settings.saved = JSON.stringify(settings.config);
  refreshSave();
}
for (const tab of ['settings', 'invoice']) loaders[tab] = loadSettings;
loaders.customers = () => { loadSettings(); loadNextInvoice(); };
loaders.receipts = () => { loadSettings(); loadProposals(); };
$('proposals-scan').addEventListener('click', () => start('mail-proposals', 'POST', '/api/proposals/scan', {}, () => loadProposals()));

/** The notes beneath a settings part: what it does, in German and English. */
const NOTES = {
  // By the provider chosen: only its own.
  accounting: {
    sevdesk: ['Belege (Apple, Amazon, Vodafone, Sonstige, Reisekosten) gehen per Mail an die Autobox. Rechnungsentwürfe nur mit sevDesk (API). Kopie an mich: an die E-Mail unter Firma.',
      'Receipts (Apple, Amazon, Vodafone, others, travel expenses) are mailed to the Autobox. Invoice drafts only with sevDesk (API). Copy to me: to the e-mail under Company.'],
    'sevdesk-api': ['API-Token aus sevDesk (Einstellungen › Benutzer, Tarif Pro). Belege mit Buchungskonto werden direkt gebucht, mit PDF; der Rest geht an die Autobox. Die Kundenrechnung entsteht als Entwurf – den Zeitnachweis hängst du beim Senden an.',
      'API token from sevDesk (Settings › Users, Pro plan). Receipts with a booking account are booked directly, PDF attached; the rest goes to the Autobox. The customer invoice is drafted – attach the work log on sending.'],
    'datev-mail': ['Belege gehen per Mail an die Adresse für Rechnungseingang deines Mandanten in Belege online, statt an die sevDesk-Autobox. Die Kundenrechnung entsteht hier (Kundenrechnung › Rechnung schreiben) und geht an den Kunden und an die Adresse für Rechnungsausgang. Deine Absenderadresse muss bei DATEV für den Mandanten freigeschaltet sein. Kopie an mich: an die E-Mail unter Firma.',
      'Receipts are mailed to your client\'s address for invoices received in Belege online, instead of the sevDesk Autobox. The customer invoice is written here (Invoice › Write the invoice) and goes to the customer and to the address for invoices sent. Your sender address must be allowed at DATEV for the client. Copy to me: to the e-mail under Company.'],
    datev: ['Experimentell, nur in der Testumgebung erprobt. Belege gehen per Schnittstelle in Belege online des gewählten Mandanten. Die Weiterleitungs-URL genau wie im DATEV Developer Portal. Kopie an mich: an die E-Mail unter Firma.',
      'Experimental, tried in the test environment only. Receipts go by the interface into the chosen client\'s Belege online. The redirect URL exactly as in the DATEV Developer Portal. Copy to me: to the e-mail under Company.'],
  },
  archive: ['Belege und Kundenrechnungen zusätzlich per rclone ablegen – iCloud Drive, Google Drive oder jeder andere Speicher mit rclone-Remote auf dem Pi (rclone config). {YYYY} und {MM} stehen für Jahr und Monat. Belege: Vorhandenes bleibt, die neue Datei heißt dann „… (1).pdf“. Rechnungen: Rechnung und Zeitnachweis unter ihrer Nummer, 11_2026_Rechnung_0203.pdf, nur einmal.',
    'Receipts and invoices also stored with rclone – iCloud Drive, Google Drive or any other storage with an rclone remote on the Pi (rclone config). {YYYY} and {MM} stand for year and month. Receipts: what is there stays, the new file is then called “… (1).pdf”. Invoices: invoice and work log under its number, 11_2026_Rechnung_0203.pdf, once only.'],
  paperless: ['Für Belege und Kundenrechnungen. Gesendete Belege gehen zusätzlich an Paperless-ngx, mit dem Absender als Korrespondent, dem Datum aus dem Dateinamen und den Tags für Belege – etwa Firma, nach dem ein Workflow in Paperless ablegt. Die versendeten Kundenrechnungen (Kundenrechnung › Aus dem Postfach) bekommen den Kunden als Korrespondent und die Tags für Rechnungen. Ist Paperless nicht erreichbar (NAS aus), warten die Belege auf dem Pi und gehen hoch, sobald es wieder da ist; alle zehn Minuten wird es versucht. Das API-Token steht in Paperless unter Mein Profil.',
    'For receipts and invoices. Receipts sent also go to Paperless-ngx, with the sender as correspondent, the date from the file name and the tags for receipts – Firma, say, for a workflow in Paperless to file them by. The invoices sent (Invoice › From the mailbox) get the customer as correspondent and the tags for invoices. While Paperless cannot be reached (NAS off), the receipts wait on the Pi and go up once it is back; it is tried every ten minutes. The API token is in Paperless under My Profile.'],
  invoicemail: ['Geht bei „Ausstellen & senden“ an den Kunden – an seine Rechnungsadresse, in Kopie an die unter Kunden und an die Firmen-E-Mail (abschaltbar unter Buchhaltung) –, wie von sevDesk: Rechnung und Zeitnachweis in einem PDF (XRechnung darin) und der Zeitnachweis noch einmal einzeln. Platzhalter: {Nr} Rechnungsnummer, {Monat} Monat und Jahr, {Betrag} brutto, {Kunde}, {Bestellung} Bestellnummer, {Firma}, {Ansprechpartner} und {Signatur}: die Signatur aus Einstellungen › Firma. Ein Teil in [Klammern] entfällt, wenn ein Platzhalter darin leer ist. Leer: der Standard, sevDesks Text.',
    'Goes to the customer at “Issue & send” – to their invoice address, a copy to the one under Clients and to the company e-mail (can be switched off under Accounting) –, as from sevDesk: invoice and work log in one PDF (the XRechnung inside) and the work log once more on its own. Placeholders: {Nr} invoice number, {Monat} month and year, {Betrag} gross, {Kunde}, {Bestellung} order number, {Firma}, {Ansprechpartner} and {Signatur}: the signature of Settings › Company. A part in [brackets] goes if a placeholder in it is empty. Empty: the default, sevDesk\'s text.'],
  advanced: ['Experimentell: DATEV (API) unter Buchhaltung – nur in der DATEV-Testumgebung erprobt, für echte Mandanten braucht es DATEVs Freigabe.',
    'Experimental: DATEV (API) under Accounting – tried in DATEV\'s test environment only, real clients need DATEV\'s approval.'],
  web: ['Nur im Heimnetz: nur Geräte mit privater Adresse (192.168.…, 10.…, localhost), auch bei versehentlich offenem Port. Aus: auch von außen, etwa über Caddy — aber nur, wenn ein Mitarbeiter ein Passwort hat, und nur mit Anmeldung. Hinter Caddy zählt die Adresse des Besuchers; Caddy in Docker (172.…) braucht das Proxy-Token, dasselbe wie im Caddyfile.',
    'Home network only: only devices with a private address (192.168.…, 10.…, localhost), even with the port open by mistake. Off: from outside too, through Caddy say — but only once an employee has a password, and only after logging in. Behind Caddy the visitor\'s address counts; Caddy in Docker (172.…) needs the proxy token, the same as in the Caddyfile.'],
  advisor: ['„Steuerberater informieren“ auf Abschluss schickt diese Mail – an ihn, nicht an die Autobox; in Kopie (CC) und Blindkopie (BCC) an die Adressen darunter, wenn welche eingetragen sind, mehrere mit Komma. Absender leer: der aus E-Mail; Antworten gehen an „Antwort an“, wenn eingetragen. {MM}, {YYYY} und {MONAT} stehen für den Monat, {Signatur} für die Signatur aus Einstellungen › Firma – im Standardtext ist sie nicht. Auf Wunsch hängt ein ZIP mit allen Belegen des Monats aus der Ablage an – nur mit rclone.',
    '“Inform tax adviser” on Closing sends this mail – to him, not to the Autobox; a copy (CC) and a blind copy (BCC) to the addresses beneath, if set, several with commas. Sender empty: the one of Email; answers go to “Reply to”, if set. {MM}, {YYYY} and {MONAT} stand for the month, {Signatur} for the signature of Settings › Company – not in the default text. If asked, a zip of all of the month\'s receipts from the storage comes with it – with rclone only.'],
  notify: ['Aufs Handy kommt: ein Lauf aus dem Zeitplan, der fehlschlägt, und am Abschlusstag, welche Belege im Vormonat noch fehlen – nur von Quellen mit Zeitplan, die weder etwas gesendet noch nachgesehen haben. Die Anwendung legst du unter pushover.net/apps an; der User-Key steht auf pushover.net nach der Anmeldung.',
    'To the phone: a scheduled run that fails, and on the closing day which receipts last month is still missing – only of sources with a schedule that neither sent nor looked. Create the application at pushover.net/apps; the user key is on pushover.net once logged in.'],
};

/** Fills every settings part on the page from the one configuration they all edit. */
// The modules' switches on their pages: a module unticked is switched off — hidden below its
// heading, left out of the schedule and the closing — once saved.
function renderModules(cfg) {
  const show = () => {
    for (const box of document.querySelectorAll('input[data-use]')) {
      for (const body of document.querySelectorAll(`[data-module="${box.dataset.use}"]`)) body.hidden = !box.checked;
    }
  };
  for (const box of document.querySelectorAll('input[data-use]')) {
    const job = box.dataset.use;
    box.checked = !(cfg.Off || []).includes(job);
    box.onchange = () => {
      const off = (cfg.Off || []).filter((j) => j !== job);
      if (!box.checked) off.push(job);
      cfg.Off = off.length ? off : null; // none off as the server sends it: nothing to save
      show();
      refreshSave();
    };
  }
  show();
  // What needs sevDesk's API: shown only with it.
  for (const box of document.querySelectorAll('[data-api-only]')) box.hidden = !SEVDESK_API(cfg);
}

function renderSettings() {
  if (!settings) return;
  renderModules(settings.config);
  for (const form of document.querySelectorAll('form.part')) renderPart(form);
  renderNeeds();
  renderProposals();
  showNextInvoiceHint();
}

/** Draws only the parts named, as after a change in them: not the whole of the settings. */
function renderParts(...names) {
  if (!settings) return;
  for (const name of names) for (const form of document.querySelectorAll(`form.part[data-part="${name}"]`)) renderPart(form);
  renderNeeds();
}

/** Draws one part of the settings: its fields and what goes with them. */
function renderPart(form) {
  const cfg = settings.config;
  {
    const part = form.dataset.part;
    const children = [];
    for (const [title, fields] of PARTS[part]) {
      // Accounting: the provider's own fields, not the other's.
      if (part === 'accounting' && title in NOTES.accounting) {
        if (title === (cfg.Accounting?.Provider || 'sevdesk')) {
          children.push(el('fieldset', 'grid', ...fields.map((f) => field(cfg, f)).filter(Boolean)));
          if (title === 'datev') children.push(renderDatev());
        }
        continue;
      }
      if (title) children.push(el('h2', '', title));
      if (title === INLAND) {
        children.push(el('p', 'muted', T('Für Kunden ohne eigene Sätze. Leer: die gesetzlichen Pauschalen (Verpflegung 14 / 28 / 14 €, Übernachtung ohne Hotelrechnung 20 €). Auslandssätze: ',
          'For clients without their own rates. Empty: the legal allowances (meals 14 / 28 / 14 €, a night without a hotel invoice 20 €). Rates abroad: '), bmfLink(), '.'));
      }
      if (title === CLIENTS) children.push(renderClients(cfg));
      if (part === 'projects') children.push(renderProjects(cfg));
      if (part === 'tasks') children.push(renderTaskList(cfg));
      if (title === INLAND) children.unshift(el('p', 'muted', T('Die Kunden pflegst du unter Kunden; hier werden sie den Tagen zugeordnet.', 'The clients are kept under Clients; here they are assigned to the days.')));
      if (part === 'staff') children.push(renderStaff(cfg));
      if (fields.length) children.push(el('fieldset', 'grid', ...fields.map((f) => field(cfg, f)).filter(Boolean)));
      if (part === 'company' && title !== SIGNATURE) children.push(renderLogo());
      if (part === 'company' && title === SIGNATURE) children.push(renderSignatureNote(cfg));
      if (part === 'naming') children.push(renderNamingPreview(cfg));
    }
    const note = part === 'accounting' ? NOTES.accounting[cfg.Accounting?.Provider || 'sevdesk'] ?? NOTES.accounting.sevdesk : NOTES[part];
    if (note) children.push(el('p', 'muted', T(...note)));
    if (part === 'mail') children.push(renderMailboxes(cfg));
    if (part === 'mailrules') children.unshift(renderRules(cfg));
    if (part === 'bankrules') children.unshift(renderBankRules(cfg));
    if (part === 'invoicerules') children.unshift(renderInvoiceRules(cfg));
    if (part === 'notify') {
      const test = button(T('Test senden', 'Send test'), 'strong', async (b) => {
        b.disabled = true;
        try {
          await api('POST', '/api/notify/test');
          tell(T('Gesendet – kommt sie auf dem Handy an?', 'Sent – does it arrive on the phone?'));
        } catch (err) {
          tell(err.message);
        } finally {
          renderNeeds();
        }
      });
      test.id = 'notify-test';
      if (cfg.Notify?.Pushover?.Enabled) children.push(el('div', 'actions', test, el('span', 'muted gate-note', '')));
    }
    form.replaceChildren(...children);
    form.onsubmit = (e) => e.preventDefault(); // saved with the button at the bottom
  }
}

/** How a template names a file, as the server does: an empty value goes with the separator
 *  before it. */
function nameBy(template, values) {
  const out = template.replace(/\{[A-Za-z]+\}/g, (p) => values[p] || '\u0000').replace(/[_\- .]?\u0000/g, '');
  return `${out.replace(/^[_\- .]+|[_\- .]+$/g, '')}.pdf`;
}

/** Beneath the templates: what each names, by example, as it is typed. */
/** What the signature's placeholders are, and the default to take for editing. */
function renderSignatureNote(cfg) {
  const box = el('div', 'signature-box',
    el('p', 'muted', T('Für die Mails an Kunde und Steuerberater, dort als {Signatur}. Platzhalter: {Ansprechpartner}, {Firma}, {Telefon}, {Mobil}, {E-Mail}, {Web}, {Straße}, {PLZ}, {Ort}, {Registergericht}, {USt-IdNr}, {Steuernummer}, {Geschäftsführer}, {Bank}, {IBAN}, {BIC}. Leere Zeilen entfallen.',
      'For the mails to customer and tax adviser, there as {Signatur}. Placeholders: {Ansprechpartner}, {Firma}, {Telefon}, {Mobil}, {E-Mail}, {Web}, {Straße}, {PLZ}, {Ort}, {Registergericht}, {USt-IdNr}, {Steuernummer}, {Geschäftsführer}, {Bank}, {IBAN}, {BIC}. Empty lines go.')),
  );
  // To change the default rather than type it anew: put it in the field.
  if (!(cfg.Company?.SignatureText || '').trim()) {
    const take = button(T('Standard zum Bearbeiten übernehmen', 'Take the default to edit'), '', () => {
      const area = box.closest('form')?.querySelector('[data-path="Company.SignatureText"]');
      if (!area) return;
      area.value = settings.defaultSignature;
      area.dispatchEvent(new Event('input', { bubbles: true }));
      take.remove();
    });
    box.append(take);
  }
  return box;
}

function renderNamingPreview(cfg) {
  const box = el('div', 'naming-preview');
  const kinds = [
    ['Receipt', T('Beleg', 'Receipt'), { '{Quelle}': 'Amazon', '{Nr}': '17112026' }],
    ['Receipt', '', { '{Quelle}': 'Apple', '{Nr}': 'MX1A2B3C4' }],
    ['Travel', T('Reisekosten', 'Travel expenses'), { '{Art}': 'Verpflegungsmehraufwand' }],
    ['Invoice', T('Kundenrechnung', 'Customer invoice'), { '{Nr}': '0204' }],
    ['WorkLog', T('Zeitnachweis', 'Work log'), { '{Nr}': '0204' }],
  ];
  const show = () => {
    const rows = kinds.map(([key, label, values]) => {
      const tpl = (cfg.Naming?.[key] || '').trim() || PARTS.naming[0][1].find((f) => f[0] === `Naming.${key}`)[3];
      return el('li', '', el('span', 'muted', label), el('code', '', nameBy(tpl, { '{MM}': '11', '{YYYY}': '2026', ...values })));
    });
    box.replaceChildren(
      el('p', 'muted', T('Platzhalter: {MM} Monat und {YYYY} Jahr (immer nötig), {Quelle}, {Nr}, {Art}. Ohne .pdf; leer: der Standard.',
        'Placeholders: {MM} month and {YYYY} year (always needed), {Quelle}, {Nr}, {Art}. Without .pdf; empty: the default.')),
      el('p', 'muted', T('So heißen die Dateien damit, für 11/2026:', 'So the files are named, for 11/2026:')),
      el('ul', 'rows naming-rows', ...rows));
  };
  show();
  // As it is typed: the form's inputs set the configuration first.
  queueMicrotask(() => { const form = box.closest('form'); if (form) form.oninput = () => queueMicrotask(show); });
  return box;
}

/**
 * DATEV under its settings: whether logged in, logging in and out, and the clients the login may
 * work for. DATEV sends the browser back to the redirect URI; where that is not this page — on
 * localhost, the browser on another computer — the address it shows is pasted here.
 */
function renderDatev() {
  const box = el('div', 'datev');
  const status = el('p', 'muted', T('Anmeldung wird geprüft …', 'Checking the login …'));
  const clients = el('ul', 'datev-clients');
  const savedFirst = () => {
    if (!unsaved().includes('settings')) return true;
    tell(T('Bitte erst die Einstellungen speichern.', 'Please save the settings first.'));
    return false;
  };
  const login = button(T('Bei DATEV anmelden', 'Log in at DATEV'), 'strong', async (b) => {
    if (!savedFirst()) return;
    b.disabled = true;
    try {
      const { url } = await api('POST', '/api/datev/login');
      window.open(url, '_blank', 'noopener');
      paste.hidden = false;
    } catch (err) {
      tell(err.message);
    } finally {
      b.disabled = false;
    }
  });
  const pasted = el('input');
  pasted.type = 'text';
  pasted.placeholder = T('Adresse nach der DATEV-Anmeldung hier einfügen', 'Paste the address after the DATEV login here');
  pasted.autocomplete = 'off';
  const take = button(T('Übernehmen', 'Take'), '', async (b) => {
    b.disabled = true;
    try {
      await api('POST', '/api/datev/finish', { url: pasted.value });
      pasted.value = '';
      paste.hidden = true;
      tell(T('Bei DATEV angemeldet.', 'Logged in at DATEV.'));
      check();
    } catch (err) {
      tell(err.message);
    } finally {
      b.disabled = false;
    }
  });
  const paste = el('div', 'actions', pasted, take);
  paste.hidden = true;
  const logout = button(T('Abmelden', 'Log out'), '', async () => {
    if (!(await ask(T('Von DATEV abmelden?', 'Log out of DATEV?'), { yes: T('Abmelden', 'Log out') }))) return;
    try {
      await api('POST', '/api/datev/logout');
      clients.replaceChildren();
      check();
    } catch (err) {
      tell(err.message);
    }
  });
  const list = button(T('Mandanten abrufen', 'Fetch clients'), '', async (b) => {
    b.disabled = true;
    try {
      const res = await api('GET', '/api/datev/clients');
      shown = res.clients;
      showClients();
    } catch (err) {
      tell(err.message);
    } finally {
      b.disabled = false;
    }
  });
  // The clients fetched, the one the receipts go to ticked: picked here, kept with Save.
  let shown = [];
  const chosen = el('p', 'muted');
  const showChosen = () => {
    const id = settings.config.Datev?.Client || '';
    const c = shown.find((x) => x.id === id);
    chosen.textContent = id
      ? T(`Belege gehen an: ${c ? `${c.name} (${id})` : id}`, `Receipts go to: ${c ? `${c.name} (${id})` : id}`)
      : T('Noch kein Mandant gewählt – ohne ihn gehen keine Belege an DATEV.', 'No client chosen yet – without one no receipts go to DATEV.');
  };
  const showClients = () => {
    const id = settings.config.Datev?.Client || '';
    clients.replaceChildren(...(shown.length ? shown.map((c) => {
      const pick = button(c.id === id ? T('Gewählt', 'Chosen') : T('Wählen', 'Choose'), c.id === id ? 'strong' : '', () => {
        settings.config.Datev ??= {};
        settings.config.Datev.Client = c.id;
        refreshSave();
        showClients();
      });
      pick.disabled = c.id === id;
      return el('li', c.id === id ? 'on' : '', el('span', 'grow', el('strong', '', c.name || '–'), ` ${c.id}`), pick);
    }) : [el('li', 'muted', T('Keine Mandanten freigegeben.', 'No clients shared.'))]));
    showChosen();
  };
  showChosen();
  const check = async () => {
    try {
      const s = await api('GET', '/api/datev');
      const where = s.sandbox ? T('Testumgebung', 'sandbox') : T('Echtbetrieb', 'production');
      status.textContent = s.loggedIn
        ? T(`Angemeldet (${where}) seit ${shortWhen(s.since)}`, `Logged in (${where}) since ${shortWhen(s.since)}`) + (s.until ? T(`, gültig bis ${shortWhen(s.until)}`, `, valid until ${shortWhen(s.until)}`) : '') + '.'
        : T(`Nicht angemeldet (${where}).`, `Not logged in (${where}).`);
      logout.hidden = list.hidden = !s.loggedIn;
    } catch (err) {
      status.textContent = err.message;
    }
  };
  logout.hidden = list.hidden = true;
  check();
  clients.className = 'rows datev-clients';
  box.append(status, el('div', 'actions', login, list, logout), paste, chosen, clients);
  return box;
}

/**
 * Buttons that need settings not made yet: off, saying what is missing — as the settings are
 * saved, the secrets as they were loaded.
 */
function renderNeeds() {
  if (!settings) return;
  const cfg = settings.config;
  const set = settings.secretsSet || [];
  const has = (s) => !!String(s ?? '').trim();
  const need = (name, buttons, missing) => {
    for (const b of buttons) if (b) b.disabled = !!missing(b);
    const note = document.querySelector(`[data-need="${name}"]`);
    if (note) note.textContent = buttons.map(missing).find(Boolean) || '';
  };
  // With DATEV the customer invoices are off, all of them: the tab greyed, its buttons too. As
  // saved, not as chosen: the server goes by the file — asked before saving, it says no.
  const provider = JSON.parse(settings.saved || '{}').Accounting?.Provider || '';
  const invoicesOff = provider.startsWith('datev');
  const offNote = T('Mit DATEV aus – die Rechnung entsteht hier', 'Off with DATEV – the invoice is written here');
  $('tab-invoice').classList.toggle('invoices-off', invoicesOff);
  $('invoice-off').hidden = true; // with DATEV, sevDesk's ways are not shown: nothing to say of them
  $('billing').hidden = !invoicesOff;
  if (invoicesOff && billingLoaded !== provider) { billingLoaded = provider; loadBilling(); }
  if (!invoicesOff) billingLoaded = '';
  // Zeiterfassung only when the invoice's hours come from it; else its tab is away, and what the
  // invoice says of the work is set on Rechnung — with DATEV beside the invoice written there.
  const timesheet = !!settings.timesheet;
  document.querySelector('nav.tabs a[href="#times"]').hidden = !timesheet;
  if (!timesheet && location.hash === '#times') location.hash = '#customers';
  const items = $('invoice-items');
  items.hidden = timesheet;
  // Moved only when out of place: moving it would take the focus from a field being typed in.
  if (invoicesOff) {
    const before = $('billing').querySelector('details.part-box');
    if (items.nextElementSibling !== before) before.before(items);
  } else {
    const manual = $('upload-form').closest('details'); // after the manual entry
    if (items.previousElementSibling !== manual) manual.after(items);
  }
  // From Zeiten no Harvest token wanted.
  const token = set[3] || fromTimesheet(cfg);
  // The draft by sevDesk's API only: its token.
  const sevdesk = cfg.Accounting?.Provider === 'sevdesk-api' && set[10];
  const noToken = T('Harvest-API-Token fehlt (Einstellungen › Zeiterfassung)', 'No Harvest API token (Settings › Time tracking)');
  // The block's words by where the hours come from.
  for (const s of document.querySelectorAll('#tab-invoice [data-src]')) s.hidden = (s.dataset.src === 'times') !== timesheet;
  // Drafts only by sevDesk's API: without it their buttons are not there — the work log is.
  $('harvest-run').hidden = !sevdesk && !invoicesOff;
  $('draft-form').closest('details').hidden = !sevdesk && !invoicesOff;
  need('harvest', [$('harvest-run'), $('harvest-worklog')], () => invoicesOff ? offNote : !token ? noToken : '');
  need('draft', [document.querySelector('#draft-form button[type=submit]')], () => invoicesOff ? offNote : '');
  const archive = cfg.Archive?.Enabled && has(cfg.Archive.Remote) && has(cfg.Archive.InvoiceFolder);
  const paperless = cfg.Paperless?.Enabled && has(cfg.Paperless.URL) && set[8];
  need('rechnungen', [document.querySelector('[data-store="rechnungen"]'), document.querySelector('[data-view="rechnungen"]')], (b) => invoicesOff ? offNote : b.dataset.view || archive || paperless ? ''
    : T('Weder rclone mit Ordner für Rechnungen noch Paperless eingerichtet (Einstellungen)', 'Neither rclone with a folder for invoices nor Paperless set up (Settings)'));
  const test = $('notify-test');
  if (test) {
    const p = cfg.Notify?.Pushover ?? {};
    const missing = !p.Enabled ? T('Pushover ist aus', 'Pushover is off') : !set[6] || !set[7] ? T('Token oder User-Key fehlt', 'Token or user key missing') : '';
    test.disabled = !!missing;
    test.nextElementSibling.textContent = missing;
  }
}

// ── Saving: one button for everything, asked twice ─────────────────────────

/** What has changed and is not saved yet, by name. */
function unsaved() {
  const parts = [];
  if (settings && JSON.stringify(settings.config) !== settings.saved) parts.push('settings');
  if (schedule && scheduleJSON() !== schedule.saved) parts.push('schedule');
  if (lists.assignments.dirty) parts.push('assignments');
  if (lists.blocked.dirty) parts.push('blocked');
  if (logoDraft !== undefined) parts.push('logo');
  return parts;
}

/** The unsaved parts by their names on the page. */
const PART_NAMES = T({ settings: 'Einstellungen', schedule: 'Zeitplan', assignments: 'Zuordnungen', blocked: 'Gesperrte Tage', logo: 'Logo' },
  { settings: 'settings', schedule: 'schedule', assignments: 'assignments', blocked: 'blocked days', logo: 'logo' });
/** The unsaved parts' names in a line. */
const partNames = (parts) => parts.map((p) => PART_NAMES[p]).join(', ');

let armed = null; // the timer while the button asks "sicher?"

/** Shows whether anything is unsaved, and what: the save buttons on or off. */
function refreshSave() {
  renderNeeds();
  const parts = unsaved();
  const save = $('save-all');
  save.disabled = parts.length === 0;
  $('discard-all').disabled = parts.length === 0;
  if (!parts.length) disarm();
  $('save-note').textContent = parts.length ? `${T('Nicht gespeichert', 'Not saved')}: ${partNames(parts)}` : '';
}

/** Takes back the save button's "Sure?". */
function disarm() {
  clearTimeout(armed);
  armed = null;
  $('save-all').classList.remove('armed');
  $('save-all').textContent = T('Speichern', 'Save');
}
disarm();
$('discard-all').textContent = T('Abbrechen', 'Discard');

// Abbrechen: what is not saved yet dropped, everything as saved again.
$('discard-all').addEventListener('click', async () => {
  const parts = unsaved();
  if (!parts.length) return;
  disarm();
  for (const name of Object.keys(lists)) {
    if (lists[name].dirty) {
      lists[name].dirty = false;
      stopEditing(name);
    }
  }
  logoDraft = undefined;
  logoConfirm = false;
  settings = null;
  schedule = null;
  await Promise.all([loadSettings(), loadCron(), loadTravel()]);
  refreshSave();
  $('save-note').textContent = `${T('Verworfen', 'Discarded')}: ${partNames(parts)}.`;
});

$('save-all').addEventListener('click', async () => {
  if (!armed) {
    $('save-all').classList.add('armed');
    $('save-all').textContent = T('Sicher?', 'Sure?');
    armed = setTimeout(disarm, 4000);
    return;
  }
  disarm();
  const parts = unsaved();
  $('save-all').disabled = true;
  $('save-note').textContent = T('Speichere…', 'Saving…');
  try {
    // The settings first: an assignment may name a client added just now.
    if (parts.includes('settings')) await api('PUT', '/api/settings', settings.config);
    // With the jobs the list left out when loaded: kept by those, not by the settings saved a
    // moment before.
    if (parts.includes('schedule')) await api('PUT', `/api/schedule?hidden=${encodeURIComponent((schedule?.hidden ?? []).join(','))}`, JSON.parse(scheduleJSON()));
    if (parts.includes('logo')) {
      if (logoDraft) {
        const form = new FormData();
        form.append('logo', logoDraft);
        await api('PUT', '/api/logo', form);
      } else {
        await api('DELETE', '/api/logo');
      }
      logoDraft = undefined;
      logoStamp = Date.now();
    }
    for (const name of Object.keys(lists)) {
      if (lists[name].dirty) {
        await api('PUT', lists[name].path, lists[name].draft);
        lists[name].dirty = false;
        stopEditing(name);
      }
    }
  } catch (err) {
    $('save-note').textContent = `${T('Nicht gespeichert', 'Not saved')}: ${err.message}`;
    $('save-all').disabled = false;
    return;
  }
  settings = null;
  schedule = null;
  overview = null;
  await loadOverview();
  await Promise.all([loadSettings(), loadCron(), loadTravel()]);
  refreshSave();
  $('save-note').textContent = `${T('Gespeichert', 'Saved')}: ${partNames(parts)}.`;
});

// Every edit may change what is unsaved.
document.addEventListener('input', () => setTimeout(refreshSave));
document.addEventListener('change', () => setTimeout(refreshSave));

// ── Logo: chosen here, kept with the button at the bottom ────────────────────

let logoDraft; // undefined: unchanged; a File: to keep; null: to take away
let logoStamp = Date.now(); // a new one after saving, so that the browser fetches it again
let logoConfirm = false; // the × clicked: asking whether the logo should go

/** The company's logo: in the work log's head instead of its name. PNG or JPEG. */
function renderLogo() {
  // A file chosen or dropped: checked, and kept as the draft until Speichern.
  const take = (file) => {
    if (!file) return;
    if (!['image/png', 'image/jpeg'].includes(file.type)) {
      tell(T('Das Logo muss ein PNG oder JPEG sein.', 'The logo must be a PNG or JPEG.'));
      return;
    }
    if (file.size > 2 << 20) {
      tell(T('Das Logo ist größer als 2 MB.', 'The logo is larger than 2 MB.'));
      return;
    }
    logoDraft = file;
    logoConfirm = false;
    renderSettings();
    refreshSave();
  };
  const input = el('input');
  input.type = 'file';
  input.accept = 'image/png,image/jpeg';
  input.hidden = true;
  input.addEventListener('change', () => take(input.files[0]));

  const card = el('div', 'logo-card');
  dropZone(card, take);

  // Empty: the button, and where a file may be dropped instead.
  const empty = el('div', 'logo-empty',
    button(T('Logo hochladen', 'Upload logo'), '', () => input.click()),
    el('span', 'muted', T('oder hier hineinziehen', 'or drop it here')),
    el('span', 'muted', T('.jpg, .jpeg, .png (max. 2 MB, 1 Datei)', '.jpg, .jpeg, .png (max. 2 MB, 1 file)')));

  // With a logo: a red × over it, and asked once more before it goes.
  const preview = el('img', 'logo-preview');
  preview.alt = 'Logo';
  const remove = button('×', 'logo-remove', () => { logoConfirm = true; renderSettings(); });
  const removeText = T('Firmenlogo löschen', 'Delete company logo');
  remove.title = removeText;
  remove.setAttribute('aria-label', removeText);
  const confirmBox = el('div', 'logo-confirm',
    button(removeText, 'danger', () => {
      logoDraft = null;
      logoConfirm = false;
      renderSettings();
      refreshSave();
    }),
    button(T('Abbrechen', 'Cancel'), '', () => { logoConfirm = false; renderSettings(); }));
  const filled = el('div', `logo-filled${logoConfirm ? ' confirming' : ''}`, preview, remove, confirmBox);
  confirmBox.hidden = !logoConfirm;
  remove.hidden = logoConfirm;

  const show = (src) => {
    empty.hidden = !!src;
    filled.hidden = !src;
    if (src) preview.src = src;
  };
  preview.onerror = () => show(null);
  if (logoDraft) show(URL.createObjectURL(logoDraft));
  else if (logoDraft === null) show(null);
  else show(`/api/logo?t=${logoStamp}`);

  card.append(empty, filled, input);
  return el('div', 'logo-box',
    el('p', 'muted', fromTimesheet(settings?.config)
      ? T('Oben rechts im Zeitnachweis, Größe und Lage wie auf den sevDesk-Rechnungen — am besten dieselbe Datei. Ohne Logo: der Firmenname.',
        'At the top right of the work log, size and place as on the sevDesk invoices — best the same file. Without a logo: the company name.')
      : T('Oben rechts im Zeitnachweis, Größe und Lage wie auf den sevDesk-Rechnungen — am besten dieselbe Datei. Ohne Logo: der Firmenname, ohne den der Name des Harvest-Kontos.',
        "At the top right of the work log, size and place as on the sevDesk invoices — best the same file. Without a logo: the company name, without that the Harvest account's name.")),
    card);
}

/**
 * Other mailboxes the receipts come to — Anthropic's to another address, say — searched after
 * the main one, by IMAP only: the mail still goes out from the main one. A password left empty is
 * the one saved.
 */
function renderMailboxes(cfg) {
  cfg.Mail ??= {};
  cfg.Mail.Mailboxes ??= [];
  const boxes = cfg.Mail.Mailboxes;
  const changed = () => { renderSettings(); refreshSave(); };
  const list = el('ul', 'rows staff mailboxes', ...boxes.map((box, i) => {
    const user = el('input', 'grow');
    user.value = box.Username ?? '';
    user.placeholder = T('Adresse', 'Address');
    user.autocomplete = 'off';
    user.setAttribute('aria-label', T('Adresse', 'Address'));
    user.addEventListener('input', () => { box.Username = user.value.trim(); refreshSave(); });
    const password = el('input', 'password');
    password.type = 'password';
    password.autocomplete = 'new-password';
    password.placeholder = settings.mailboxes?.[i] ? T('gespeichert — neu eingeben', 'saved — type anew') : T('Passwort', 'Password');
    password.value = box.Password ?? '';
    password.setAttribute('aria-label', T('Passwort', 'Password'));
    password.addEventListener('input', () => { box.Password = password.value; refreshSave(); });
    const host = el('input', 'password');
    host.value = box.IMAPHost ?? '';
    host.placeholder = `IMAP: ${cfg.Mail.IMAPHost || T('wie oben', 'as above')}`;
    host.setAttribute('aria-label', T('IMAP-Server', 'IMAP server'));
    host.addEventListener('input', () => { box.IMAPHost = host.value.trim(); refreshSave(); });
    return el('li', '', user, password, host, removeX(T('Postfach entfernen', 'Remove mailbox'), () => {
      boxes.splice(i, 1);
      settings.mailboxes?.splice(i, 1);
      changed();
    }));
  }));
  return el('div', '',
    el('h2', '', T('Weitere Postfächer', 'Other mailboxes')),
    el('p', 'muted', T('Weitere Postfächer, in denen nach Belegen und Rechnungskopien gesucht wird. Gesendet wird vom obigen.',
      'Further mailboxes searched for receipts and invoice copies. Mail goes out from the one above.')),
    boxes.length ? list : el('p', 'muted', T('Keine.', 'None.')),
    el('div', 'actions', button(T('Postfach hinzufügen', 'Add mailbox'), '', () => { boxes.push({ Username: '' }); changed(); })));
}

/**
 * The further senders' rules: a name, the sender's domains, and optionally what the subject and
 * the PDF's name contain. Saved with the button at the bottom.
 */
// Senders proposed: found by the server, taken on or ignored here — in the settings as shown, saved
// with the button at the bottom as every change is; those taken or ignored meanwhile left out.
let proposalsFound = [];
async function loadProposals() {
  try {
    const res = await api('GET', '/api/proposals');
    proposalsFound = res.proposals;
    $('proposals-at').textContent = never(res.at) ? T('Noch nicht gesucht.', 'Not looked for yet.')
      : T(`Zuletzt gesucht: ${new Date(res.at).toLocaleString(LOCALE, { dateStyle: 'short', timeStyle: 'short' })}`, `Looked for last: ${new Date(res.at).toLocaleString(LOCALE, { dateStyle: 'short', timeStyle: 'short' })}`);
  } catch (err) {
    $('proposals-at').textContent = err.message;
  }
  renderProposals();
}

function renderProposals() {
  if (!settings) return;
  const cfg = settings.config;
  cfg.MailReceipts ??= {};
  cfg.MailReceipts.Rules ??= [];
  cfg.MailReceipts.Ignored ??= [];
  const covered = (domain) => cfg.MailReceipts.Ignored.includes(domain)
    || cfg.MailReceipts.Rules.some((r) => (r.From || '').toLowerCase().split(',').some((d) => d.trim() && (domain.includes(d.trim()) || d.trim().includes(domain))));
  const open = proposalsFound.filter((p) => !covered(p.domain));
  $('proposals').replaceChildren(...(open.length ? open.map((p) => {
    const take = button(T('Als Regel übernehmen', 'Take on as a rule'), 'slim', () => {
      cfg.MailReceipts.Rules.push({ ...p.rule });
      renderSettings();
      refreshSave();
    });
    const ignore = button(T('Ignorieren', 'Ignore'), 'slim', () => {
      cfg.MailReceipts.Ignored.push(p.domain);
      renderSettings();
      refreshSave();
    });
    const m = p.months.length;
    const months = T(`${m} ${m === 1 ? 'Monat' : 'Monate'}, ${p.count} ${p.count === 1 ? 'PDF' : 'PDFs'}`,
      `${m} ${m === 1 ? 'month' : 'months'}, ${p.count} ${p.count === 1 ? 'PDF' : 'PDFs'}`);
    return el('li', '', el('div', 'grow', el('strong', '', p.name), ` · ${p.domain} · ${months}`,
      el('div', 'muted', `${p.subject} — ${p.pdf}`)), take, ignore);
  }) : [el('li', 'muted', T('Keine neuen Absender.', 'No new senders.'))]));
}

function renderRules(cfg) {
  cfg.MailReceipts ??= {};
  cfg.MailReceipts.Rules ??= [];
  return ruleList(cfg.MailReceipts.Rules, T('Name', 'Name'), T('Absender-Domain', 'Sender domain'),
    T('Je Regel ein Absender: seine Domain, ein Wort im Betreff, ggf. im PDF-Namen.',
      'A sender per rule: its domain, a word in the subject, perhaps in the PDF\'s name.'),
    SEVDESK_API(cfg));
}

/**
 * The rules for the bank's transactions without a receipt: a name, the number's start ("LSt"),
 * the words in payee or purpose, and the booking account — its number, or a category's name.
 * Empty, the usual ones offered. Saved with the button at the bottom.
 */
// The usual rules, with their accounts in SKR03 and SKR04: the number is all a rule keeps.
const BANK_DEFAULTS = [
  { Name: 'USt', Match: 'UMS.ST', SKR03: '1780', SKR04: '3820' },
  { Name: 'LSt', Match: 'LOHNST', SKR03: '1741', SKR04: '3730' },
  { Name: 'KSt', Match: 'KOERPST', SKR03: '2200', SKR04: '7600' },
  { Name: 'KapESt', Match: 'SKAPST', SKR03: '2213', SKR04: '7630' },
  { Name: 'GewSt', Match: 'Gewerbesteuer, GewSt', SKR03: '4320', SKR04: '7610' },
  { Name: 'SV', Match: 'Knappschaft, Rentenversicherung, Krankenkasse', SKR03: '1759', SKR04: '3759' },
  { Name: 'Gehalt', Match: 'Gehalt', SKR03: '1740', SKR04: '3720' },
];
function renderBankRules(cfg) {
  cfg.Accounting ??= {};
  cfg.Accounting.Sevdesk ??= {};
  const rules = (cfg.Accounting.Sevdesk.Bank ??= []);
  const changed = () => { renderSettings(); refreshSave(); };
  const input = (rule, key, cls, placeholder) => {
    const i = el('input', cls);
    i.value = rule[key] ?? '';
    i.placeholder = placeholder;
    i.autocomplete = 'off';
    i.spellcheck = false;
    i.setAttribute('aria-label', placeholder);
    i.addEventListener('input', () => { rule[key] = i.value.trim(); refreshSave(); });
    return i;
  };
  const list = el('ul', 'rows staff rules', ...rules.map((rule, i) => {
    const on = el('input');
    on.type = 'checkbox';
    on.checked = !rule.Off;
    on.title = T('an', 'on');
    on.setAttribute('aria-label', T('Regel an', 'Rule on'));
    on.addEventListener('change', () => { rule.Off = !on.checked; refreshSave(); });
    const grip = dragHandle(rules, rule, changed);
    grip.dataset.list = 'bank';
    grip.dataset.at = String(i);
    return el('li', '', grip, on,
      input(rule, 'Name', 'account', T('Name', 'Name')),
      input(rule, 'Match', 'grow', T('Wörter in Empfänger oder Verwendungszweck', 'Words in payee or purpose')),
      input(rule, 'Account', 'grow', T('Buchungskonto oder Kategorie', 'Booking account or category')),
      removeX(T('Regel entfernen', 'Remove rule'), () => { rules.splice(i, 1); changed(); }));
  }));
  return el('div', '',
    el('p', 'muted', T('Je Regel: Wörter im Empfänger oder Verwendungszweck (mehrere mit Komma) und das Buchungskonto. Die erste passende Regel gilt – mit ⠿ verschieben.',
      'Per rule: words in the payee or purpose (several with commas) and the booking account. The first rule that fits applies – move it with ⠿.')),
    rules.length ? list : el('p', 'muted', T('Noch keine Regel.', 'No rule yet.')),
    el('div', 'actions',
      button(T('Regel hinzufügen', 'Add rule'), '', () => { rules.push({ Name: '', Match: '', Account: '' }); changed(); }),
      ...(rules.length ? [] : ['SKR03', 'SKR04'].map((chart) => button(T(`Übliche Regeln eintragen (${chart})`, `Add the usual rules (${chart})`), '', () => {
        rules.push(...BANK_DEFAULTS.map((r) => ({ Name: r.Name, Match: r.Match, Account: r[chart] })));
        changed();
      })))));
}

/**
 * The customers' invoices' rules: the customer, the sender's domains — sevDesk's — and what the
 * subject and the PDF's name contain. Saved with the button at the bottom.
 */
function renderInvoiceRules(cfg) {
  cfg.InvoiceMails ??= {};
  cfg.InvoiceMails.Rules ??= [];
  return ruleList(cfg.InvoiceMails.Rules, T('Kunde, Korrespondent in Paperless', 'Customer, correspondent in Paperless'), T('Absender-Domain', 'Sender domain'),
    T('Je Regel ein Kunde: Absender-Domain und ein Text im Betreff – „Kopie von Rechnung“ oder seine Bestellnummer.',
      'A customer per rule: sender domain and a text in the subject – “Kopie von Rechnung” or the customer\'s order number.'));
}

/** A list of mail rules, each: on, a name, the sender's domains, subject and PDF name contain. */
function ruleList(rules, namePlaceholder, fromPlaceholder, help, account = false) {
  const changed = () => { renderSettings(); refreshSave(); };
  const input = (rule, key, cls, placeholder, label) => {
    const i = el('input', cls);
    i.value = rule[key] ?? '';
    i.placeholder = placeholder;
    i.autocomplete = 'off';
    i.spellcheck = false;
    i.setAttribute('aria-label', label);
    i.addEventListener('input', () => { rule[key] = i.value.trim(); refreshSave(); });
    return i;
  };
  const list = el('ul', 'rows staff rules', ...rules.map((rule, i) => {
    const on = el('input');
    on.type = 'checkbox';
    on.checked = !rule.Off;
    on.title = T('an', 'on');
    on.setAttribute('aria-label', T('Regel an', 'Rule on'));
    on.addEventListener('change', () => { rule.Off = !on.checked; refreshSave(); });
    return el('li', '', on,
      input(rule, 'Name', 'grow', namePlaceholder, 'Name'),
      input(rule, 'From', 'grow', fromPlaceholder, T('Absender-Domains', 'Sender domains')),
      input(rule, 'Subject', 'grow', T('Betreff enthält', 'Subject contains'), T('Betreff enthält', 'Subject contains')),
      input(rule, 'Attachment', 'grow', T('PDF-Name enthält', 'PDF name contains'), T('PDF-Name enthält', 'PDF name contains')),
      // With sevDesk's API: the sender's booking account.
      account ? input(rule, 'Account', 'account', T('Konto', 'Account'), T('Buchungskonto', 'Booking account')) : null,
      removeX(T('Regel entfernen', 'Remove rule'), () => { rules.splice(i, 1); changed(); }));
  }));
  return el('div', '',
    el('p', 'muted', help),
    rules.length ? list : el('p', 'muted', T('Noch keine Regel.', 'No rule yet.')),
    el('div', 'actions', button(T('Regel hinzufügen', 'Add rule'), '', () => { rules.push({ Name: '', From: '' }); changed(); })));
}

/**
 * The employees, the selected one ticked: the Lieferant on the travel expenses, and whose hours
 * in Harvest make the work log and the invoice. Saved with the button at the bottom.
 */
/**
 * An employee's authenticator — Google Authenticator or another — for logging in from outside:
 * set up in a dialog by its QR code and confirmed with a code, or removed. Saved at once, not
 * with the page.
 */
function totpCell(name, has) {
  // Only for an employee saved with a password: without one there is no login to guard.
  if (!has || !settings.logins?.[name]) return el('span');
  // One button: set up while there is none, removed while there is — a new phone is both.
  if (settings.totp?.[name]) {
    return button(T('2FA entfernen', 'Remove 2FA'), 'slim', async () => {
      if (!(await ask(T(`Authenticator von ${name} entfernen? Von außen reicht dann das Passwort.`, `Remove ${name}'s authenticator? From outside the password is then enough.`),
        { yes: T('Entfernen', 'Remove') }))) return;
      try {
        await api('POST', '/api/totp/remove', { name });
        delete settings.totp[name];
        renderSettings();
      } catch (err) {
        await tell(err.message);
      }
    });
  }
  return button(T('2FA einrichten', 'Set up 2FA'), 'slim', async (b) => {
    b.disabled = true;
    try {
      totpDialog(name, await api('POST', '/api/totp/setup', { name }));
    } catch (err) {
      await tell(err.message);
    }
    b.disabled = false;
  });
}

/**
 * The setup, a dialog over the page as ask()'s: the QR code to scan, the key to type instead,
 * the app's code to confirm. Cancel or Escape leaves the authenticator of before.
 */
function totpDialog(name, { qr, secret }) {
  const img = el('img', 'totp-qr');
  img.src = qr;
  img.alt = T('QR-Code für die Authenticator-App', 'QR code for the authenticator app');
  const code = el('input', 'totp-code');
  code.inputMode = 'numeric';
  code.autocomplete = 'one-time-code';
  code.maxLength = 7;
  code.placeholder = '123456';
  code.setAttribute('aria-label', T('Code aus der App', 'Code from the app'));
  const error = el('p', 'error');
  error.hidden = true;
  const cancel = button(T('Abbrechen', 'Cancel'), '', () => dialog.close());
  const confirm = button(T('Bestätigen', 'Confirm'), 'strong', async () => {
    confirm.disabled = true;
    try {
      await api('POST', '/api/totp/confirm', { name, code: code.value });
      settings.totp = { ...(settings.totp ?? {}), [name]: true };
      dialog.close();
      renderSettings();
      await tell(T(`2FA für ${name} ist eingerichtet. Von außen fragt die Anmeldung jetzt nach dem Code — je Browser alle 30 Tage.`,
        `2FA for ${name} is set up. From outside the login now asks for the code — every 30 days per browser.`));
    } catch (err) {
      error.textContent = err.message;
      error.hidden = false;
      confirm.disabled = false;
      code.select();
    }
  });
  code.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); confirm.click(); } });
  const dialog = el('dialog', 'ask totp-dialog',
    el('h3', '', T(`2FA für ${name} einrichten`, `Set up 2FA for ${name}`)),
    el('p', 'ask-text', T('1. In Google Authenticator „+“ › „QR-Code scannen“.\n2. Den Code aus der App eingeben und bestätigen.',
      '1. In Google Authenticator “+” › “Scan a QR code”.\n2. Enter the code from the app and confirm.')),
    img,
    el('p', 'muted totp-key', T('Ohne Kamera: „Einrichtungsschlüssel eingeben“ mit ', 'Without a camera: “Enter a setup key” with '),
      el('code', 'totp-secret', secret.replace(/(.{4})/g, '$1 ').trim())),
    code,
    error,
    el('div', 'live-row end', cancel, confirm));
  dialog.addEventListener('close', () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();
  code.focus();
}

function renderStaff(cfg) {
  cfg.Staff ??= {};
  cfg.Staff.Names ??= [];
  const staff = cfg.Staff;
  const changed = () => { renderSettings(); refreshSave(); };
  const list = el('ul', 'rows staff employees', ...staff.Names.map((name, i) => {
    const pick = el('input');
    pick.type = 'radio';
    pick.name = 'staff-current';
    pick.checked = name === staff.Current;
    pick.setAttribute('aria-label', T(`${name || 'Mitarbeiter'} auswählen`, `Select ${name || 'employee'}`));
    pick.addEventListener('change', () => { staff.Current = staff.Names[i]; changed(); });
    const input = el('input', 'grow');
    input.value = name;
    input.placeholder = fromTimesheet(cfg) ? T('Vorname Nachname', 'First and last name') : T('Vorname Nachname, wie in Harvest', 'First and last name, as in Harvest');
    input.setAttribute('aria-label', 'Name');
    // Renaming the selected one keeps it selected; the list redraws once the field is left.
    input.addEventListener('input', () => {
      if (staff.Current === staff.Names[i]) staff.Current = input.value;
      // The mail address goes with the name.
      if (staff.Emails && staff.Names[i] in staff.Emails) {
        staff.Emails[input.value] = staff.Emails[staff.Names[i]];
        delete staff.Emails[staff.Names[i]];
      }
      staff.Names[i] = input.value;
      refreshSave();
    });
    input.addEventListener('change', changed);
    // The mail address the employee logs in with from outside.
    const email = el('input', 'email');
    email.type = 'email';
    email.autocomplete = 'off';
    email.value = staff.Emails?.[name] ?? '';
    email.placeholder = T('E-Mail für Anmeldung', 'email for login');
    email.setAttribute('aria-label', T(`E-Mail von ${name || 'dem Mitarbeiter'}`, `Email of ${name || 'the employee'}`));
    email.addEventListener('input', () => {
      staff.Emails ??= {};
      const current = staff.Names[i];
      if (email.value.trim()) staff.Emails[current] = email.value.trim();
      else delete staff.Emails[current];
      refreshSave();
    });
    // The employee's password for logging in: typed anew, or none any more. Kept only as a hash.
    const has = settings.logins?.[name] && !(staff.NoLogin ?? []).includes(name);
    const password = el('input', 'password');
    password.type = 'password';
    password.autocomplete = 'new-password';
    password.placeholder = has ? T('gesetzt — neu eingeben', 'set — type anew') : T('Passwort für Anmeldung', 'password for login');
    password.value = staff.Passwords?.[name] ?? '';
    password.setAttribute('aria-label', T(`Passwort für ${name || 'den Mitarbeiter'}`, `Password for ${name || 'the employee'}`));
    password.addEventListener('input', () => {
      staff.Passwords ??= {};
      if (password.value) staff.Passwords[name] = password.value;
      else delete staff.Passwords[name];
      refreshSave();
    });
    const remove = removeX(T(`${name || 'Mitarbeiter'} entfernen`, `Remove ${name || 'employee'}`), () => {
      staff.Names.splice(i, 1);
      if (staff.Current === name) staff.Current = staff.Names[0] ?? '';
      changed();
    });
    return el('li', '', pick, input, email, password, totpCell(name, has), remove);
  }));
  const add = button(T('Mitarbeiter hinzufügen', 'Add employee'), '', () => {
    staff.Names.push('');
    if (!staff.Current) staff.Current = '';
    renderSettings();
    refreshSave();
    const inputs = document.querySelectorAll('.staff input.grow');
    inputs[inputs.length - 1]?.focus();
  });
  return el('div', '',
    el('p', 'muted', fromTimesheet(cfg)
      ? T('Der ausgewählte Mitarbeiter ist Lieferant der Reisekosten; seine Stunden in der Zeiterfassung ergeben Zeitnachweis und Kundenrechnung.',
        'The selected employee is the supplier on the travel expenses; their hours in time tracking make the work log and the invoice.')
      : T('Der ausgewählte Mitarbeiter ist Lieferant der Reisekosten; seine Harvest-Stunden ergeben Zeitnachweis und Kundenrechnung — Name wie in Harvest.',
        'The selected employee is the supplier on the travel expenses; their Harvest hours make the work log and the invoice — the name as in Harvest.')),
    el('p', 'muted', T('Anmeldung mit E-Mail und Passwort (mind. 8 Zeichen). Solange niemand eines hat, antwortet die Seite nur im Heimnetz.',
      'Log in with email and password (8 characters or more). While no one has one, the page answers the home network only.')),
    el('p', 'muted', T('2FA: von außen Pflicht – nach dem Passwort der Code aus Google Authenticator, je Browser alle 30 Tage; im Heimnetz nie. Wird sofort gespeichert.',
      '2FA: a must from outside — after the password, the code from Google Authenticator, every 30 days per browser; never at home. Saved at once.')),
    staff.Names.length ? list : el('p', 'muted', T('Noch niemand eingetragen.', 'No one entered yet.')),
    el('div', 'actions', add));
}

/** The clients' list: each a box of fields, to add and remove. */
// The customer invoice's fields of a client: where it goes, its references, what is invoiced.
const INVOICE_FIELDS = [
  ['Street', T('Straße', 'Street')], ['Zip', T('PLZ', 'Postcode')], ['City', T('Ort', 'City')], ['VATID', T('USt-IdNr.', 'VAT ID')],
  ['Email', T('Rechnung an (E-Mail)', 'Invoice to (email)')], ['CC', T('Kopie an (mehrere mit Komma)', 'Copy to (several with commas)')],
  ['PaymentDays', T('Zahlungsziel (Tage)', 'Payment terms (days)'), 'number', 30],
];

function renderClients(cfg) {
  cfg.TravelExpense ??= {};
  cfg.TravelExpense.Clients ??= [];
  const box = el('div', '');
  cfg.TravelExpense.Clients.forEach((c, i) => {
    const card = el('details', 'client');
    card.dataset.flap = c.ID ? `client:${c.ID}` : ''; // a new one, without a number: not kept
    card.open = !c.Name;
    card.append(el('summary', '', el('strong', '', c.Name || T('Neuer Kunde', 'New client')), c.ID ? ` · ${c.ID}` : ''),
      removeX(T('Kunde entfernen', 'Remove client'), () => { cfg.TravelExpense.Clients.splice(i, 1); renderSettings(); refreshSave(); }, 'remove'),
      el('h4', '', T('Reisekosten', 'Travel expenses')),
      el('p', 'muted', T('Feiertage: in Deutschland die des Bundeslands, sonst die des Landes. Kunden außerhalb Europas bekommen nur zugeordnete Tage. Im Ausland die Pauschalen des Landes eintragen: ',
        "Holidays: in Germany the state's, elsewhere the country's. Clients outside Europe get assigned days only. Abroad, enter the country's allowances: "), bmfLink(), '.'),
      el('div', 'grid', ...CLIENT_FIELDS
        .filter(([key]) => key !== 'Province' || (c.Country || 'DE').toUpperCase() === 'DE')
        .map((f) => field(c, f))),
      el('h4', '', T('Kundenrechnung', 'Customer invoice')),
      el('div', 'grid', ...INVOICE_FIELDS.map((f) => field(c, f))),
      el('p', 'muted', fromTimesheet(cfg)
        ? T('Was berechnet wird – Position, Text, Stundensatz, Bestellnummer – steht beim Projekt unter Zeiterfassung › Projekte.',
          'What is invoiced – item, text, hourly rate, order number – is with the project under Time tracking › Projects.')
        : T('Was berechnet wird – Position, Text, Stundensatz, Bestellnummer – steht unter Rechnung › Rechnungsangaben.',
          'What is invoiced – item, text, hourly rate, order number – is under Invoice › Invoice details.')));
    box.append(card);
  });
  box.append(el('div', 'actions', button(T('Kunde hinzufügen', 'Add client'), '', () => {
    cfg.TravelExpense.Clients.push({ Province: 'BW', PaymentDays: 30 });
    renderSettings();
    refreshSave();
  })));
  return box;
}

// The next invoice's number as the storage has it: the highest there plus one — shown where it
// is left empty.
let nextInvoiceHint = '';
async function loadNextInvoice() {
  try {
    const r = await api('GET', '/api/invoices/next');
    nextInvoiceHint = T(`automatisch: ${r.next}${r.highest ? ` (höchste in der Ablage: ${r.highest})` : ''}`, `automatic: ${r.next}${r.highest ? ` (highest in the storage: ${r.highest})` : ''}`);
  } catch (err) {
    nextInvoiceHint = err.message;
  }
  showNextInvoiceHint();
}
function showNextInvoiceHint() {
  const input = document.querySelector('[data-path="Company.NextInvoice"]');
  if (input && nextInvoiceHint) input.placeholder = nextInvoiceHint;
}

// Company and client taken over from the last invoice in the storage: only the fields empty, the
// client found by name or VAT ID, else added; saved with the button at the bottom.
$('customers-template').addEventListener('click', async (e) => {
  const b = e.currentTarget;
  b.disabled = true;
  try {
    const { template: t, file } = await api('POST', '/api/customers/template');
    const cfg = settings.config;
    const fill = (obj, key, v) => { if (v !== undefined && v !== null && v !== '' && v !== 0 && !obj[key]) obj[key] = v; };
    cfg.Company ??= {};
    const co = cfg.Company, s = t.seller;
    for (const [k, v] of [['Name', s.name], ['Street', s.street], ['Zip', s.zip], ['City', s.city], ['Contact', s.contact], ['Phone', s.phone],
      ['Email', s.email], ['VATID', s.vatId], ['TaxNo', s.taxNo], ['Register', s.register], ['Managers', s.managers], ['IBAN', t.bank.iban], ['BIC', t.bank.bic]]) fill(co, k, v);
    if (s.country && s.country !== 'DE') fill(co, 'Country', s.country);
    cfg.TravelExpense ??= {};
    cfg.TravelExpense.Clients ??= [];
    const b2 = t.buyer;
    const same = (a, x) => String(a || '').trim().toLowerCase() === String(x || '').trim().toLowerCase() && String(a || '').trim() !== '';
    let c = cfg.TravelExpense.Clients.find((x) => same(x.Name, b2.name) || same(x.VATID, b2.vatId));
    if (!c) {
      // Its number now, so that its project can name it.
      const next = Math.max(0, ...cfg.TravelExpense.Clients.map((x) => Number(x.ID) || 0)) + 1;
      c = { ID: String(next), Province: 'BW' };
      cfg.TravelExpense.Clients.push(c);
    }
    for (const [k, v] of [['Name', b2.name], ['Street', b2.street], ['Zip', b2.zip], ['City', b2.city], ['VATID', b2.vatId], ['Email', b2.email],
      ['PaymentDays', t.paymentDays]]) fill(c, k, v);
    // What was invoiced: to the client's project, one made if it has none.
    cfg.Projects ??= [];
    // From Harvest to the invoice details on Rechnung, from Zeiterfassung to the project. The
    // order number is the buyer reference (Leitweg-ID) too.
    let p;
    if (fromTimesheet(cfg)) {
      p = c.ID ? cfg.Projects.find((x) => x.Client === c.ID && !x.Archived) : null;
      if (!p) {
        p = { Name: t.itemName || b2.name || '', Client: c.ID || '', Tasks: [] };
        cfg.Projects.push(p);
      }
    } else {
      p = (cfg.HarvestInvoice ??= {});
    }
    for (const [k, v] of [['OrderRef', t.orderRef || t.buyerRef], ['ArticleNo', t.articleNo], ['Item', t.itemName], ['ItemText', t.description], ['Rate', t.price / 100]]) fill(p, k, v);
    if (b2.country && b2.country !== 'DE') fill(c, 'Country', b2.country);
    renderSettings();
    refreshSave();
    tell(T(`Übernommen aus ${file.split('/').pop()} – prüfen und speichern.`, `Taken over from ${file.split('/').pop()} – check and save.`));
  } catch (err) {
    tell(err.message);
  } finally {
    b.disabled = false;
  }
});

// ── Closing: a month's books, source by source ─────────────────────────────

// The month shown: the current one, each time the tab is opened; ‹ › go back and forth from there.
let closingMonth = null;

/** The first of the current month. */
function thisMonth() {
  const now = new Date();
  return new Date(now.getFullYear(), now.getMonth(), 1);
}

/** Loads the closing month shown and shows it. */
async function loadClosing() {
  let data;
  const key = closingMonth && slashMonth(closingMonth);
  try {
    data = await api('GET', `/api/closing${key ? `?month=${encodeURIComponent(key)}` : ''}`);
  } catch (err) {
    $('closing').replaceChildren(el('li', 'badge failed', err.message));
    return;
  }
  if (!closingMonth) {
    closingMonth = thisMonth();
    return loadClosing();
  }
  renderClosing(data);
}
// Opened, the tab shows the current month — not the one looked at last.
loaders.closing = () => { closingMonth = thisMonth(); return loadClosing(); };

$('closing-prev').addEventListener('click', () => { closingMonth.setMonth(closingMonth.getMonth() - 1); loadClosing(); });
$('closing-next').addEventListener('click', () => { closingMonth.setMonth(closingMonth.getMonth() + 1); loadClosing(); });

// The receipts taken out of the ledger while the page is open: shown struck through, as going
// again with the next run — gone from the ledger, they would else be gone from the list.
const unsent = [];

/** A paper plane, 16 × 16: send again. */
function planeIcon() {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('width', '16');
  svg.setAttribute('height', '16');
  svg.setAttribute('aria-hidden', 'true');
  const wing = document.createElementNS(ns, 'path');
  wing.setAttribute('d', 'M1.5 7.2 14.5 1.5 10.6 14.5 7.6 9.1Z');
  const fold = document.createElementNS(ns, 'path');
  fold.setAttribute('d', 'M7.6 9.1 14.5 1.5');
  svg.append(wing, fold);
  return svg;
}

/** (paper plane): the receipt out of the ledger, at once — several in a row, the next run sends them all. */
/** Says a month has nothing from a row's source, or takes that back. */
function noneButton(row, month) {
  const none = !never(row.none);
  const b = button(none ? T('Doch erwartet', 'Expected after all') : T('Diesen Monat keine', 'None this month'), 'link none-toggle', async () => {
    b.disabled = true;
    try {
      await api('POST', '/api/closing/none', { source: row.source, month, none: !none });
    } catch (err) {
      tell(err.message);
    }
    loadClosing();
  });
  return b;
}

function unsendButton(row, doc, id) {
  const b = button('', 'link unsend', async () => {
    b.disabled = true;
    try {
      await api('DELETE', '/api/sent', { source: row.source, id });
      unsent.push({ source: row.source, name: doc.name, month: doc.month });
    } catch (err) {
      tell(err.message);
    }
    loadClosing();
  });
  b.append(planeIcon());
  b.title = T('Erneut senden', 'Send again');
  b.setAttribute('aria-label', b.title);
  return b;
}

/** The no-entry sign: a red ring with a stroke through, 16 × 16. */
function noEntryIcon() {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('width', '16');
  svg.setAttribute('height', '16');
  svg.setAttribute('aria-hidden', 'true');
  const ring = document.createElementNS(ns, 'circle');
  ring.setAttribute('cx', '8'); ring.setAttribute('cy', '8'); ring.setAttribute('r', '6.5');
  const bar = document.createElementNS(ns, 'line');
  bar.setAttribute('x1', '3.4'); bar.setAttribute('y1', '3.4'); bar.setAttribute('x2', '12.6'); bar.setAttribute('y2', '12.6');
  svg.append(ring, bar);
  return svg;
}

/** (✓): the mark "paid privately", to take off again — a green tick. */
function tickIcon() {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('width', '16');
  svg.setAttribute('height', '16');
  svg.setAttribute('aria-hidden', 'true');
  const tick = document.createElementNS(ns, 'path');
  tick.setAttribute('d', 'M2.5 8.5 L6.5 12.5 L13.5 3.5');
  svg.append(tick);
  return svg;
}

/** (⃠): the receipt paid privately — or the mark taken off. Marked, it never goes again, is left
 *  out of the tax adviser's zip, and is deleted from Paperless. */
function privateButton(row, doc, id) {
  const b = button('', `link private${doc.private ? ' on' : ''}`, async () => {
    b.disabled = true;
    try {
      const res = await api('POST', '/api/sent/private', { source: row.source, id, private: !doc.private });
      if (!doc.private && res.paperlessDropped) tell(T('Aus der Paperless-Warteschlange genommen.', 'Taken out of the Paperless queue.'));
    } catch (err) {
      tell(err.message);
    }
    loadClosing();
  });
  b.append(doc.private ? tickIcon() : noEntryIcon());
  b.title = doc.private ? T('Markierung als privat aufheben', 'Unmark as private') : T('Als privat markieren', 'Mark as private');
  b.setAttribute('aria-label', b.title);
  b.setAttribute('aria-pressed', String(Boolean(doc.private)));
  return b;
}

/** A time short: 30.11.2026, 07:00. */
const shortWhen = (iso) => new Date(iso).toLocaleString(LOCALE, { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });

let closingData = null;

/** A month's state in words: closed, under way, or nothing yet. */
const STATE = () => T({ done: 'Abgeschlossen: alle Belege da, Rechnung in sevDesk', progress: 'In Arbeit', none: 'Noch nichts passiert' },
  { done: 'Closed: all receipts in, invoice in sevDesk', progress: 'Under way', none: 'Nothing has happened yet' });

/** Shows a month's closing: its state, and source by source what was sent and what is open. */
function renderClosing(data) {
  closingData = data;
  const name = `${MONTHS[closingMonth.getMonth()]} ${closingMonth.getFullYear()}`;
  $('closing-title').textContent = name;
  const state = $('closing-state');
  state.dataset.state = data.state;
  state.title = STATE()[data.state];
  state.setAttribute('aria-label', STATE()[data.state]);
  renderAdvisor(data);
  const open = data.rows.filter((r) => r.open).map((r) => sourceName(r.source));
  const expected = data.rows.filter((r) => r.expected).length;
  const day = `${data.closingDay}.`;
  $('closing-note').textContent = [
    open.length ? T(`Noch offen: ${open.join(', ')}.`, `Still open: ${open.join(', ')}.`)
      : expected ? T(`Alle ${expected} Quellen mit Zeitplan sind erledigt.`, `All ${expected} sources with a schedule are done.`) : '',
    data.notify ? T(`Am ${day} des Folgemonats um 9:00 kommt per Pushover, was dann noch fehlt.`, `On the ${data.closingDay}th of the next month at 9:00 Pushover tells what is still missing.`)
      : T(`Mit Pushover (Einstellungen) käme am ${day} des Folgemonats eine Nachricht, wenn noch etwas fehlt.`, `With Pushover (Settings) a message would come on the ${data.closingDay}th of the next month if something is missing.`),
  ].filter(Boolean).join(' ');

  $('closing').replaceChildren(...data.rows.map((r) => {
    const sent = r.docs.length;
    // Filed by hand: found in the storage, booked by hand rather than sent. Private: paid privately.
    const priv = r.docs.filter((d) => d.private).length;
    const filed = r.docs.filter((d) => d.filed && !d.private).length;
    const booked = sent - filed - priv;
    const counted = [booked && T(`${booked} gesendet`, `${booked} sent`), filed && T(`${filed} von Hand`, `${filed} by hand`), priv && T(`${priv} privat`, `${priv} private`)].filter(Boolean).join(', ');
    // The customer invoice: drafted, or sent — its copy back from the mailbox, no draft's note.
    const mailed = r.docs.some((d) => !(d.key || '').startsWith('draft-'));
    const invoice = mailed ? T('Rechnung versendet', 'invoice sent') : T('Entwurf angelegt', 'draft created');
    const state = sent ? el('span', 'badge ok', r.source === 'Kundenrechnung' ? invoice : counted)
      : !never(r.none) ? el('span', 'badge ok', T('diesen Monat keine', 'none this month'))
      : !never(r.checked) ? el('span', 'badge ok', r.job === 'harvest-invoice' ? T('keine Stunden', 'no hours') : T('nichts gefunden', 'nothing found'))
        : r.open ? el('span', 'badge failed', T('offen', 'open'))
          : el('span', 'badge', '—');
    const lines = [];
    for (const d of r.docs) {
      const id = d.hash || d.name;
      // Filed by hand: said on a line of its own beneath the name, the date being the finding's.
      const filed = d.filed && el('span', 'filed muted', d.filed === d.name ? T('von Hand abgelegt', 'filed by hand') : T(`von Hand abgelegt als ${d.filed}`, `filed by hand as ${d.filed}`));
      const priv = d.private && el('span', 'filed muted', T('privat – nicht gebucht, wird nie wieder gesendet', 'private – not booked, never sent again'));
      // From the storage, to look at and save: a file there only, not a draft's mere note.
      const stored = data.advisor.zip && /\.(pdf|jpe?g|png)$/i.test(d.filed || d.name);
      const link = stored ? el('a', '', d.name) : d.name;
      if (stored) {
        link.href = `/api/closing/file?source=${encodeURIComponent(r.source)}&name=${encodeURIComponent(d.name)}`;
        link.target = '_blank';
        link.rel = 'noopener';
        link.title = T('Aus der Ablage öffnen', 'Open from the storage');
      }
      lines.push(el('div', d.private ? 'doc private' : 'doc', el('span', 'grow', link), !d.filed && el('span', 'muted', shortWhen(d.at)),
        // A draft in sevDesk is made once; a receipt taken out goes again with the next run — not
        // one paid privately.
        // Private: no paper plane, its place kept so the dates line up.
        r.job !== 'harvest-invoice' && (d.private ? el('span', 'unsend-gap') : unsendButton(r, d, id)),
        r.job !== 'harvest-invoice' && privateButton(r, d, id), priv || filed));
    }
    for (const d of unsent.filter((u) => u.source === r.source && u.month === data.month)) {
      lines.push(el('div', 'doc unsent', el('span', 'grow', d.name), el('span', 'muted', T('geht beim nächsten Lauf erneut', 'goes again with the next run'))));
    }
    if (!sent && !never(r.checked)) {
      lines.push(el('div', 'muted', r.job === 'harvest-invoice' ? T(`Keine Stunden (nachgesehen ${shortWhen(r.checked)}).`, `No hours (looked ${shortWhen(r.checked)}).`)
        : T(`Nachgesehen ${shortWhen(r.checked)}, kein Beleg für den Monat.`, `Looked ${shortWhen(r.checked)}, no receipt for the month.`)));
    }
    if (r.failed) lines.push(el('div', 'badge failed', `${T('Letzter Lauf fehlgeschlagen', 'Last run failed')} ${never(r.failedAt) ? '' : shortWhen(r.failedAt)}: ${r.failed}`));
    if (r.expected && !never(r.next) && never(r.none)) lines.push(el('div', 'muted', `${T('Nächster Lauf', 'Next run')}: ${shortWhen(r.next)}`));
    // Nothing from it this month — no customer invoice, say: said so, not waited for; or taken back.
    if (!sent && (r.open || !never(r.none))) lines.push(noneButton(r, data.month));
    const link = el('a', 'source', sourceName(r.source));
    link.href = r.job === 'travel-expense' ? '#travel' : r.job === 'harvest-invoice' ? '#invoice' : '#receipts';
    return el('li', r.open ? 'open' : '', el('div', 'closing-head', link, state), lines.length > 0 && el('div', 'closing-lines small', ...lines));
  }));
}

/** The tax adviser's mail of the month as it will go, and whether and when it went. */
function renderAdvisor(data) {
  const a = data.advisor;
  $('advisor-note').textContent = !a.to ? T('Noch keine Adresse: unter Einstellungen › Steuerberater eintragen.', 'No address yet: enter it under Settings › Tax adviser.')
    : !never(a.informed) ? T(`Informiert am ${shortWhen(a.informed)}.`, `Informed on ${shortWhen(a.informed)}.`)
      : T('Noch nicht informiert.', 'Not informed yet.');
  $('advisor-send').disabled = !a.to;
  $('advisor-zip-label').hidden = !a.zip;
  if (!a.zip) $('advisor-zip').checked = false;
}

$('advisor-send').addEventListener('click', async () => {
  const data = closingData;
  if (!data) return;
  const a = data.advisor;
  const zip = $('advisor-zip').checked;
  const open = data.rows.filter((r) => r.open).map((r) => sourceName(r.source));
  const lines = [T(`„${a.subject}“ an ${a.to} senden${zip ? ', mit allen Belegen des Monats als ZIP' : ''}?`, `Send “${a.subject}” to ${a.to}${zip ? ', with all of the month\'s receipts as zip' : ''}?`)];
  if (open.length) lines.push(T(`Achtung, noch offen: ${open.join(', ')}.`, `Mind, still open: ${open.join(', ')}.`));
  if (!never(a.informed)) lines.push(T(`Schon informiert am ${shortWhen(a.informed)}.`, `Informed already on ${shortWhen(a.informed)}.`));
  if (!(await ask(lines.join('\n\n'), { yes: T('Senden', 'Send') }))) return;
  start('advisor', 'POST', '/api/advisor/send', { month: data.month, zip }, () => loadClosing());
});

// ── Zeiten: the time booked, a week at a time ──────────────────────────────

// The day picked — its week the one shown, as the server works it out; what it said of it.
let timesDay = '';
let times = null;

/** A day n days on from an ISO day. */
const dayPlus = (day, n) => { const d = new Date(`${day}T12:00`); d.setDate(d.getDate() + n); return isoDay(d); };

/** Hours with two places, as the work log has them: 8,50. */
const hoursFixed = (h) => h.toFixed(2).replace('.', LANG === 'en' ? '.' : ',');

/** Loads the week of the day picked; open: from today on, the first week not locked yet. */
async function loadTimes(open = false) {
  timesDay ||= isoDay(new Date());
  const person = $('times-person').value || '';
  try {
    times = await api('GET', `/api/times?day=${timesDay}&person=${encodeURIComponent(person)}${open ? '&open=1' : ''}`);
  } catch (err) {
    $('times-note').textContent = err.message;
    return;
  }
  renderTimes();
}
// Entering the page: from today on, the first week not locked yet, today in it if it is.
loaders.times = () => { loadSettings(); timesDay = ''; loadTimes(true); };

function timesWeekDays() {
  return Array.from({ length: 7 }, (_, i) => new Date(`${dayPlus(times.monday, i)}T00:00`));
}

function renderTimes() {
  const days = timesWeekDays();
  if (!days.some((d) => isoDay(d) === timesDay)) timesDay = isoDay(days[0]);
  const fmt = (d) => d.toLocaleDateString(LOCALE, { day: '2-digit', month: '2-digit' });
  $('times-title').textContent = `${T('KW', 'Week')} ${times.week.slice(6)} · ${fmt(days[0])}–${days[6].toLocaleDateString(LOCALE, { day: '2-digit', month: '2-digit', year: 'numeric' })}`;

  // Who: one of the employees, shown when there is more than one.
  const pick = $('times-person');
  $('times-person-label').hidden = times.people.length < 2;
  if (pick.options.length !== times.people.length) pick.replaceChildren(...times.people.map((p) => el('option', '', p)));
  pick.value = times.person;

  const total = (date) => times.entries.filter((e) => e.date === date).reduce((s, e) => s + e.hours, 0);
  const names = LANG === 'en' ? ['MON', 'TUE', 'WED', 'THU', 'FRI', 'SAT', 'SUN'] : ['MO', 'DI', 'MI', 'DO', 'FR', 'SA', 'SO'];
  const today = isoDay(new Date());
  $('times-week').replaceChildren(...days.map((d, i) => {
    const date = isoDay(d);
    const b = button('', `${date === timesDay ? 'on' : ''} ${date === today ? 'today' : ''}`.trim(), () => { timesDay = date; renderTimes(); });
    b.append(el('span', '', `${names[i]} ${d.getDate()}.`), el('b', '', hoursFixed(total(date))));
    if (times.locked) b.append(icon('lock', T('Woche abgeschlossen', 'Week locked')));
    return b;
  }), el('div', 'week-total', T('Woche', 'Week'), el('b', '', hoursFixed(times.entries.reduce((s, e) => s + e.hours, 0)))));

  const locked = times.locked;
  const open = times.projects.filter((p) => !p.archived);
  const day = times.entries.filter((e) => e.date === timesDay);
  const dayDate = new Date(`${timesDay}T12:00`);
  const dayName = dayDate.toLocaleDateString(LOCALE, { weekday: 'long', day: 'numeric', month: 'long' });
  $('times-day-title').textContent = timesDay === today ? T(`Heute: ${dayName}`, `Today: ${dayName}`) : dayName;
  $('times-track').disabled = locked || !open.length;
  $('times-note').textContent = !open.length ? T('Erst unten ein Projekt anlegen und speichern.', 'Add a project below and save first.')
    : locked ? T('Woche abgeschlossen – zum Ändern wieder öffnen.', 'Week locked – open it again to change it.') : '';

  $('times-day').replaceChildren(...(day.length ? day.map((e) => timesRow(e, locked)) : [el('li', 'muted', T('Keine Buchungen an dem Tag.', 'No bookings that day.'))]));

  const lock = $('times-lock');
  lock.textContent = locked ? T('Woche wieder öffnen', 'Open the week again') : T('Woche abschließen', 'Lock the week');
  lock.classList.toggle('strong', !locked);
  $('times-lock-note').textContent = locked ? T('Abgeschlossen: Buchungen gesperrt.', 'Locked: bookings cannot be changed.') : '';
  renderTimesGrid(days);
}

function projectTitle(id) {
  const p = times.projects.find((x) => x.id === id);
  return p ? (p.client ? `${p.title} (${p.client})` : p.title) : id;
}

/** A booking of the day: a click on it opens it, unless locked. */
function timesRow(e, locked) {
  const what = el('div', 'grow', el('strong', '', times.projects.find((x) => x.id === e.project)?.title ?? e.project), e.task ? ` · ${e.task}` : '', e.notes && el('div', 'muted', e.notes));
  const tail = e.billed ? el('span', 'badge ok', T(`abgerechnet (${e.billed})`, `invoiced (${e.billed})`))
    : !locked && button(T('Bearbeiten', 'Edit'), 'link', () => openBooking(e));
  return el('li', '', el('span', 'when', `${e.start.replace(/^0/, '')} – ${e.end.replace(/^0/, '')}`), what, el('span', 'hours', hoursFixed(e.hours)), tail);
}

// The booking open in the dialog: null for a new one.
let booking = null;

/** Minutes after midnight of "7", "730", "7:30", "7.30"; NaN if none. */
function clockMinutes(v) {
  const s = String(v || '').trim().replace('.', ':');
  let m = /^(\d{1,2}):(\d{2})$/.exec(s) || /^(\d{1,2})(\d{2})$/.exec(s) || /^(\d{1,2})()$/.exec(s);
  if (!m) return NaN;
  const h = Number(m[1]), min = Number(m[2] || 0);
  return h > 24 || min > 59 || (h === 24 && min) ? NaN : h * 60 + min;
}

/** The hours between from and to, as Harvest shows them: 1:30. */
function showSpan() {
  const d = clockMinutes($('t-end').value) - clockMinutes($('t-start').value);
  $('t-hours').textContent = d > 0 ? `${Math.floor(d / 60)}:${String(d % 60).padStart(2, '0')}` : '0:00';
}
$('t-start').addEventListener('input', showSpan);
$('t-end').addEventListener('input', showSpan);

/** The tasks of the project chosen: a choice of them, or a field when it has none. */
function timesTasks(value = '') {
  const p = times?.projects.find((x) => x.id === $('t-project').value);
  const tasks = p?.tasks ?? [];
  const pick = $('t-task-pick');
  pick.hidden = !tasks.length;
  $('t-task').hidden = !!tasks.length;
  pick.replaceChildren(...tasks.map((t) => el('option', '', t)));
  if (value && tasks.length && !tasks.includes(value)) pick.append(el('option', '', value));
  if (tasks.length) pick.value = value || tasks[0];
  else $('t-task').value = value;
}
$('t-project').addEventListener('change', () => timesTasks());

/** Opens the dialog: for a booking to change, or for a new one on the day picked. */
function openBooking(e = null) {
  booking = e;
  const day = new Date(`${e?.date ?? timesDay}T12:00`).toLocaleDateString(LOCALE, { weekday: 'long', day: 'numeric', month: 'long' });
  $('times-dialog-title').textContent = e ? T(`Buchung am ${day}`, `Booking on ${day}`) : T(`Neue Buchung für ${day}`, `New booking for ${day}`);
  // The projects by client; one archived only for a booking already on it.
  const proj = $('t-project');
  const shown = times.projects.filter((p) => !p.archived || p.id === e?.project);
  const groups = new Map();
  for (const p of shown) {
    if (!groups.has(p.client)) groups.set(p.client, []);
    const o = el('option', '', p.title);
    o.value = p.id;
    groups.get(p.client).push(o);
  }
  proj.replaceChildren(...[...groups].map(([client, opts]) => { const g = el('optgroup'); g.label = client || T('ohne Kunde', 'no client'); g.append(...opts); return g; }));
  // A new one as the day's last was: its project and task, from where it ended.
  const last = times.entries.filter((x) => x.date === timesDay).at(-1);
  const like = e ?? last;
  if (like && shown.some((p) => p.id === like.project)) proj.value = like.project;
  timesTasks(like?.task ?? '');
  $('t-notes').value = e?.notes ?? '';
  $('t-start').value = (e ? e.start : last?.end ?? '').replace(/^0/, '');
  $('t-end').value = (e?.end ?? '').replace(/^0/, '');
  $('t-delete').hidden = !e;
  $('t-error').textContent = '';
  showSpan();
  $('times-dialog').showModal();
  ($('t-start').value ? $('t-end') : $('t-start')).focus();
}
$('times-track').addEventListener('click', () => openBooking());
$('t-cancel').addEventListener('click', () => $('times-dialog').close());

$('times-form').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const body = {
    ...(booking ?? { date: timesDay, person: times.person }),
    start: $('t-start').value, end: $('t-end').value, project: $('t-project').value,
    task: $('t-task-pick').hidden ? $('t-task').value : $('t-task-pick').value, notes: $('t-notes').value,
  };
  try {
    await (booking ? api('PUT', `/api/times/${booking.id}`, body) : api('POST', '/api/times', body));
    $('times-dialog').close();
    loadTimes();
  } catch (err) {
    $('t-error').textContent = err.message;
  }
});

$('t-delete').addEventListener('click', async () => {
  if (!booking) return;
  $('times-dialog').close();
  if (!(await ask(T('Buchung löschen?', 'Delete the booking?'), { yes: T('Löschen', 'Delete') }))) return;
  try {
    await api('DELETE', `/api/times/${booking.id}`);
    loadTimes();
  } catch (err) {
    tell(err.message);
  }
});

/** The week by project and task: the hours of each day, as Harvest's week shows them. */
function renderTimesGrid(days) {
  const rows = new Map();
  for (const e of times.entries) {
    const key = `${projectTitle(e.project)}${e.task ? ` · ${e.task}` : ''}`;
    if (!rows.has(key)) rows.set(key, Array(7).fill(0));
    rows.get(key)[days.findIndex((d) => isoDay(d) === e.date)] += e.hours;
  }
  if (!rows.size) {
    $('times-grid').replaceChildren(el('p', 'muted', T('Noch nichts gebucht in der Woche.', 'Nothing booked this week yet.')));
    return;
  }
  const names = LANG === 'en' ? ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] : ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So'];
  const cell = (tag, text, cls = '') => el(tag, cls, text);
  const head = el('tr', '', cell('th', T('Projekt · Tätigkeit', 'Project · task')), ...names.map((n) => cell('th', n)), cell('th', T('Summe', 'Total')));
  const sums = Array(7).fill(0);
  const body = [...rows].map(([key, hours]) => {
    hours.forEach((h, i) => { sums[i] += h; });
    return el('tr', '', cell('td', key), ...hours.map((h) => cell('td', h ? hoursFixed(h) : '')), cell('td', hoursFixed(hours.reduce((a, b) => a + b, 0))));
  });
  const foot = el('tr', 'sum', cell('td', T('Summe', 'Total')), ...sums.map((h) => cell('td', hoursFixed(h))), cell('td', hoursFixed(sums.reduce((a, b) => a + b, 0))));
  $('times-grid').replaceChildren(el('div', 'table-scroll', el('table', 'times-grid', el('thead', '', head), el('tbody', '', ...body, foot))));
}

/** Another week: back or forth by n. */
function timesGo(n) {
  timesDay = dayPlus(timesDay, 7 * n); // the same weekday, n weeks on
  loadTimes();
}
$('times-prev').addEventListener('click', () => timesGo(-1));
$('times-next').addEventListener('click', () => timesGo(1));
$('times-today').addEventListener('click', () => { timesDay = isoDay(new Date()); loadTimes(); });
$('times-person').addEventListener('change', loadTimes);

// The weeks gone through sideways: a swipe on the phone, the arrow keys outside a field.
{
  let x0 = null;
  const strip = $('times-week');
  strip.addEventListener('touchstart', (e) => { x0 = e.touches[0].clientX; }, { passive: true });
  strip.addEventListener('touchend', (e) => {
    if (x0 === null) return;
    const dx = e.changedTouches[0].clientX - x0;
    x0 = null;
    if (Math.abs(dx) > 60) timesGo(dx < 0 ? 1 : -1);
  });
  document.addEventListener('keydown', (e) => {
    if ($('tab-times').hidden || e.target.closest('input, select, textarea') || e.altKey || e.ctrlKey || e.metaKey) return;
    if (e.key === 'ArrowLeft') timesGo(-1);
    if (e.key === 'ArrowRight') timesGo(1);
  });
}

$('times-lock').addEventListener('click', async () => {
  if (!times) return;
  try {
    await api('POST', '/api/times/lock', { person: times.person, week: times.week, locked: !times.locked });
    loadTimes();
  } catch (err) {
    tell(err.message);
  }
});

// The projects: a list by client, each with its budget; one opened as Harvest shows it, its
// settings beneath.
const PROJECT_FIELDS = [
  ['Code', T('Nummer', 'Number')], ['Name', T('Name', 'Name')], ['Client', T('Kunde', 'Client'), 'client'],
  ['From', T('Laufzeit von', 'Runs from'), 'date'], ['To', T('bis', 'to'), 'date'],
  ['Budget', T('Budget (Stunden)', 'Budget (hours)'), 'number'],
  ['OrderRef', T('Bestellnummer', 'Order number')], ['ArticleNo', T('Artikelnummer', 'Article number')], ['Item', T('Position', 'Item')],
  ['Rate', T('Stundensatz netto (€)', 'Hourly rate net (€)'), 'money'],
  ['ItemText', T('Text darunter', 'Text beneath'), 'textarea', undefined, { rows: 3 }],
  ['Archived', T('Archiviert (keine neuen Buchungen)', 'Archived (no new bookings)'), 'bool', false],
];

// The project open: its index in the configuration; -1 for the list.
let projectOpen = -1;
let projectRange = 'all';

$('times-nav').addEventListener('click', (e) => {
  const b = e.target.closest('button[data-tview]');
  if (b) showTimesView(b.dataset.tview);
});

/** Timesheet, projects or tasks: one at a time. */
function showTimesView(view) {
  for (const b of $('times-nav').querySelectorAll('button')) b.classList.toggle('on', b.dataset.tview === view);
  for (const d of document.querySelectorAll('[data-times-view]')) d.hidden = d.dataset.timesView !== view;
  if (view === 'projects') { projectOpen = -1; renderParts('projects'); loadProjectList(); }
  if (view === 'sheet') loadTimes();
}

const clientName = (cfg, id) => (cfg.TravelExpense?.Clients || []).find((c) => c.ID && c.ID === id)?.Name || '';
const projectName = (p) => p.Name ? (p.Code ? `[${p.Code}] ${p.Name}` : p.Name) : T('Neues Projekt', 'New project');

/** Euros with thousands: 88.375,00 €. */

/** A bar of hours against a budget: filled up to what is spent, red past it. */
function budgetBar(hours, budget) {
  const bar = el('div', 'budget-bar');
  const fill = el('span');
  fill.style.width = `${Math.min(100, budget ? (hours / budget) * 100 : 0)}%`;
  if (budget && hours > budget) bar.classList.add('over');
  bar.append(fill);
  return bar;
}

async function loadProjectList() {
  const cfg = settings?.config;
  if (!cfg) return;
  let sums = {};
  try { sums = await api('GET', '/api/projects'); } catch (err) { tell(err.message); }
  const groups = new Map();
  cfg.Projects ??= [];
  cfg.Projects.forEach((p, i) => {
    const c = clientName(cfg, p.Client) || T('ohne Kunde', 'no client');
    if (!groups.has(c)) groups.set(c, []);
    groups.get(c).push([p, i]);
  });
  const head = el('tr', '', el('th', '', T('Projekt', 'Project')), el('th', '', T('Budget', 'Budget')), el('th', '', T('Gebucht', 'Spent')), el('th', '', T('Rest', 'Remaining')), el('th', ''));
  const rows = [];
  for (const [client, list] of groups) {
    rows.push(el('tr', 'group', el('td', '', client), el('td'), el('td'), el('td'), el('td')));
    for (const [p, i] of list) {
      const s = sums[p.ID] ?? { hours: 0 };
      const name = button(projectName(p), 'link project-link', () => openProject(i));
      const rest = p.Budget ? p.Budget - s.hours : null;
      const tr = el('tr', p.Archived ? 'archived' : '', el('td', '', name, p.Archived ? el('span', 'muted', ` · ${T('archiviert', 'archived')}`) : ''),
        el('td', 'num', p.Budget ? hoursFixed(p.Budget) : '–'), el('td', 'num', hoursFixed(s.hours)),
        el('td', `num${rest !== null && rest < 0 ? ' bad' : ''}`, rest === null ? '–' : hoursFixed(rest)),
        el('td', 'bar-cell', p.Budget ? budgetBar(s.hours, p.Budget) : ''));
      rows.push(tr);
    }
  }
  $('project-list').replaceChildren(
    el('div', 'actions', button(`+ ${T('Neues Projekt', 'New project')}`, 'strong', () => {
      cfg.Projects.push({ Name: '', Client: cfg.HarvestInvoice?.ClientID || '', Tasks: [...(cfg.Tasks || [])] });
      refreshSave();
      openProject(cfg.Projects.length - 1);
    })),
    rows.length ? el('div', 'table-scroll', el('table', 'times-grid project-table', el('thead', '', head), el('tbody', '', ...rows)))
      : el('p', 'muted', T('Noch keine Projekte.', 'No projects yet.')));
  $('project-list').hidden = false;
  $('project-page').hidden = true;
}

/** Opens a project: its report from the server — saved ones — and its settings. */
async function openProject(i) {
  projectOpen = i;
  $('project-list').hidden = true;
  renderParts('projects');
  const p = settings.config.Projects[i];
  const page = $('project-page');
  page.hidden = false;
  const back = button(`‹ ${T('Alle Projekte', 'All projects')}`, 'link', () => { projectOpen = -1; renderParts('projects'); loadProjectList(); });
  let r = null;
  if (p.ID) {
    try { r = await api('GET', `/api/projects/${encodeURIComponent(p.ID)}?range=${projectRange}`); } catch { /* not saved yet */ }
  }
  if (projectOpen !== i) return;
  if (!r) {
    page.replaceChildren(back, el('h2', '', projectName(p)), el('p', 'muted', T('Neues Projekt: unten ausfüllen und speichern.', 'New project: fill in below and save.')));
    return;
  }
  const date = (d) => d ? new Date(`${d}T12:00`).toLocaleDateString(LOCALE, { day: '2-digit', month: 'short', year: 'numeric' }) : '';
  let period = '';
  if (r.from || r.to) {
    period = `${date(r.from)} – ${date(r.to)}`;
    if (r.to) {
      const weeks = Math.ceil((new Date(`${r.to}T23:59`) - new Date()) / 604800000);
      if (weeks > 0) period += T(` (noch ${weeks} Wochen)`, ` (${weeks} weeks left)`);
    }
  }
  const tile = (label, value, extra) => el('div', 'stat', el('span', 'muted', label), el('b', '', value), extra);
  const tiles = el('div', 'stats',
    tile(T('Stunden gesamt', 'Total hours'), hoursFixed(r.all), r.budget ? el('div', '', budgetBar(r.all, r.budget),
      el('span', 'muted small', T(`von ${hoursFixed(r.budget)} Budget`, `of ${hoursFixed(r.budget)} budget`))) : ''),
    r.budget ? tile(T('Budget übrig', 'Budget left'), `${hoursFixed(r.budget - r.all)} (${Math.round(((r.budget - r.all) / r.budget) * 100)} %)`) : '',
    tile(T('Abgerechnet', 'Invoiced'), euro(r.invoiced)),
    tile(T('Nicht abgerechnet', 'Uninvoiced'), euro(r.uninvoiced)));
  const ranges = el('select');
  for (const [v, t] of [['all', T('Gesamt', 'All time')], ['year', T('Dieses Jahr', 'This year')], ['month', T('Dieser Monat', 'This month')], ['lastmonth', T('Letzter Monat', 'Last month')]]) {
    const o = el('option', '', t); o.value = v; ranges.append(o);
  }
  ranges.value = projectRange;
  ranges.addEventListener('change', () => { projectRange = ranges.value; openProject(i); });
  // Hours, and what they are worth at the project's rate: all, invoiced, not yet.
  const row = (cls, name, h, b) => el('tr', cls, el('td', '', name), el('td', '', hoursFixed(h)), el('td', '', euro(h * r.rate)),
    el('td', '', euro(b * r.rate)), el('td', '', euro((h - b) * r.rate)));
  const table = (title, parts) => el('div', 'table-scroll', el('table', 'times-grid',
    el('thead', '', el('tr', '', el('th', '', title), el('th', '', T('Stunden', 'Hours')), el('th', '', T('Betrag', 'Amount')),
      el('th', '', T('Abgerechnet', 'Invoiced')), el('th', '', T('Offen', 'Uninvoiced')))),
    el('tbody', '', ...(parts.length ? parts.map((x) => row('', x.name, x.hours, x.billed))
      : [el('tr', '', el('td', 'muted', T('Nichts gebucht.', 'Nothing booked.')), el('td'), el('td'), el('td'), el('td'))]),
    row('sum', T('Summe', 'Total'), r.hours, r.billed))));
  const tabs = el('div', 'project-tabs');
  const tasksBox = table(T('Tätigkeit', 'Task'), r.tasks), teamBox = table(T('Mitarbeiter', 'Employee'), r.people);
  teamBox.hidden = true;
  const tabBtn = (label, show) => button(label, '', (b) => {
    for (const x of tabs.querySelectorAll('button')) x.classList.toggle('on', x === b);
    tasksBox.hidden = show !== tasksBox; teamBox.hidden = show !== teamBox;
  });
  const tb = tabBtn(T('Tätigkeiten', 'Tasks'), tasksBox);
  tb.classList.add('on');
  tabs.append(tb, tabBtn(T('Team', 'Team'), teamBox), ranges);
  page.replaceChildren(back,
    el('div', 'muted', r.client), el('h2', 'project-title', r.title), r.archived ? el('span', 'badge', T('archiviert', 'archived')) : '',
    period && el('p', 'muted', period), r.orderRef && el('p', 'muted', T(`Bestellnummer ${r.orderRef}`, `Order number ${r.orderRef}`)),
    tiles, projectCharts(r), tabs, tasksBox, teamBox,
    el('h2', '', T('Projektdaten', 'Project details')));
}

// The chart shown on a project: the budget's progress, or the hours of each week.
let projectChart = 'budget';

/** The project's charts, one at a time, as Harvest has them. */
function projectCharts(r) {
  if (!r.weeks.length) return '';
  const box = el('div', '');
  const pick = el('div', 'project-tabs chart-pick');
  const show = () => {
    for (const b of pick.querySelectorAll('button')) b.classList.toggle('on', b.dataset.chart === projectChart);
    box.replaceChildren(projectChart === 'weeks' ? weeksChart(r) : budgetChart(r));
  };
  for (const [k, t] of [['budget', T('Budgetverlauf', 'Budget progress')], ['weeks', T('Stunden pro Woche', 'Hours per week')]]) {
    const b = button(t, '', () => { projectChart = k; show(); });
    b.dataset.chart = k;
    pick.append(b);
  }
  show();
  return el('div', '', pick, box);
}

/** An SVG for a chart: its size, a maker of its elements, and the scale of hours up to max. */
function chartFrame(label, max) {
  const W = 760, H = 240, L = 48, R = 16, Tp = 16, B = 28;
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
  svg.setAttribute('class', 'budget-chart');
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', label);
  const mk = (tag, attrs, text) => { const n = document.createElementNS(ns, tag); for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v); if (text !== undefined) n.textContent = text; svg.append(n); return n; };
  const y = (h) => Tp + (1 - h / max) * (H - Tp - B);
  const step = Math.pow(10, Math.floor(Math.log10(max / 4)));
  const tick = [1, 2, 2.5, 5, 10].map((m) => m * step).find((s) => max / s <= 5) ?? step * 10;
  for (let v = 0; v <= max; v += tick) {
    mk('line', { x1: L, x2: W - R, y1: y(v), y2: y(v), class: 'grid' });
    mk('text', { x: L - 6, y: y(v) + 4, class: 'axis', 'text-anchor': 'end' }, Math.round(v).toLocaleString(LOCALE));
  }
  const tip = el('div', 'chart-tip');
  tip.hidden = true;
  /** On hover: the index under the pointer (from its x in the chart's units), shown by show(i)
   * with text(i) as the tip at x(i); all hidden again by hide() on leaving. */
  const hover = (indexAt, x, text, show, hide) => {
    svg.addEventListener('pointermove', (e) => {
      const rect = svg.getBoundingClientRect();
      const i = indexAt(((e.clientX - rect.left) / rect.width) * W);
      show(i);
      tip.hidden = false;
      tip.textContent = text(i);
      tip.style.left = `${(x(i) / W) * 100}%`;
    });
    svg.addEventListener('pointerleave', () => { hide(); tip.hidden = true; });
  };
  return { svg, mk, y, W, H, L, R, B, tip, hover, box: el('div', 'chart-box', svg, tip) };
}

/** The months along the bottom of a chart, at the first week of each. */
function monthTicks(f, weeks, x) {
  let last = '';
  weeks.forEach((w, i) => {
    const m = new Date(`${w.thursday}T12:00`); // its month the week's, as the server says
    const key = `${m.getFullYear()}-${m.getMonth()}`;
    if (key !== last) {
      last = key;
      f.mk('text', { x: x(i), y: f.H - 8, class: 'axis', 'text-anchor': 'middle' }, m.toLocaleDateString(LOCALE, { month: 'short' }));
    }
  });
}

const weekTip = (w) => T(`KW ${w.week.slice(6)}/${w.week.slice(0, 4)}: ${hoursFixed(w.hours)} h · gesamt ${hoursFixed(w.total)} h`,
  `Week ${w.week.slice(6)}/${w.week.slice(0, 4)}: ${hoursFixed(w.hours)} h · total ${hoursFixed(w.total)} h`);

/** The hours of each week as bars: thin, rounded at the top, a gap between. */
function weeksChart(r) {
  const max = Math.max(...r.weeks.map((w) => w.hours), 1) * 1.1;
  const f = chartFrame(T('Stunden pro Woche', 'Hours per week'), max);
  const n = r.weeks.length, span = (f.W - f.L - f.R) / n, bw = Math.max(2, Math.min(28, span - 2));
  const x = (i) => f.L + span * i + span / 2;
  const bars = r.weeks.map((w, i) => {
    const top = f.y(w.hours), base = f.y(0);
    const rr = Math.min(4, bw / 2, base - top);
    const d = w.hours > 0 ? `M${x(i) - bw / 2},${base} V${top + rr} Q${x(i) - bw / 2},${top} ${x(i) - bw / 2 + rr},${top} H${x(i) + bw / 2 - rr} Q${x(i) + bw / 2},${top} ${x(i) + bw / 2},${top + rr} V${base} Z` : '';
    return f.mk('path', { d, class: 'week-bar' });
  });
  monthTicks(f, r.weeks, x);
  f.hover((px) => Math.max(0, Math.min(n - 1, Math.floor((px - f.L) / span))), x, (i) => weekTip(r.weeks[i]),
    (i) => bars.forEach((b, j) => b.classList.toggle('on', j === i)), () => bars.forEach((b) => b.classList.remove('on')));
  return f.box;
}

/** The hours week by week, added up, against the budget: one line and the budget as a rule. */
function budgetChart(r) {
  const max = Math.max(r.budget || 0, r.weeks.at(-1).total, 1) * 1.08;
  const f = chartFrame(T(`Budgetverlauf: ${hoursFixed(r.all)} von ${hoursFixed(r.budget || 0)} Stunden`, `Budget progress: ${hoursFixed(r.all)} of ${hoursFixed(r.budget || 0)} hours`), max);
  const n = r.weeks.length;
  const x = (i) => f.L + (n < 2 ? 0 : (i / (n - 1)) * (f.W - f.L - f.R));
  monthTicks(f, r.weeks, x);
  if (r.budget) {
    f.mk('line', { x1: f.L, x2: f.W - f.R, y1: f.y(r.budget), y2: f.y(r.budget), class: 'budget-line' });
    f.mk('text', { x: f.W - f.R, y: f.y(r.budget) - 6, class: 'axis', 'text-anchor': 'end' }, `Budget ${hoursFixed(r.budget)} h`);
  }
  f.mk('polyline', { points: r.weeks.map((w, i) => `${x(i)},${f.y(w.total)}`).join(' '), class: 'spent-line' });
  // Hover: a dot and the week's figures.
  const dot = f.mk('circle', { r: 5, class: 'spent-dot', visibility: 'hidden' });
  f.hover((px) => Math.max(0, Math.min(n - 1, Math.round(((px - f.L) / (f.W - f.L - f.R)) * (n - 1)))), x, (i) => weekTip(r.weeks[i]),
    (i) => { dot.setAttribute('cx', x(i)); dot.setAttribute('cy', f.y(r.weeks[i].total)); dot.setAttribute('visibility', 'visible'); },
    () => dot.setAttribute('visibility', 'hidden'));
  return f.box;
}

/** The open project's settings, saved with the bar beneath; nothing on the list. */
function renderProjects(cfg) {
  cfg.Projects ??= [];
  const p = cfg.Projects[projectOpen];
  if (!p) return el('div');
  const tasks = el('div', 'task-picks');
  for (const t of cfg.Tasks || []) {
    const box = el('input');
    box.type = 'checkbox';
    box.checked = (p.Tasks || []).includes(t);
    box.addEventListener('change', () => {
      p.Tasks = (cfg.Tasks || []).filter((x) => x === t ? box.checked : (p.Tasks || []).includes(x));
      refreshSave();
    });
    tasks.append(el('label', 'check', box, t));
  }
  if (!(cfg.Tasks || []).length) tasks.append(el('span', 'muted', T('Noch keine Tätigkeiten: unter „Tätigkeiten“ anlegen.', 'No tasks yet: add them under “Tasks”.')));
  const fields = PROJECT_FIELDS.map((f) => field(p, f));
  const remove = button(`× ${T('Projekt entfernen', 'Remove project')}`, 'link danger', async () => {
    if (!(await ask(T(`${projectName(p)} entfernen? Mit Buchungen geht das nicht – dann archivieren.`, `Remove ${projectName(p)}? Not with bookings – archive it then.`), { yes: T('Entfernen', 'Remove') }))) return;
    cfg.Projects.splice(projectOpen, 1);
    projectOpen = -1;
    refreshSave();
    renderParts('projects');
    loadProjectList();
  });
  return el('div', '',
    el('div', 'grid', ...fields),
    el('h4', '', T('Tätigkeiten', 'Tasks')), tasks,
    el('p', 'muted', T('Die Monatsrechnung nimmt das erste nicht archivierte Projekt ihres Kunden: Position, Text, Stundensatz und Bestellnummer.',
      'The month\'s invoice takes the first project of its client not archived: item, text, hourly rate and order number.')),
    el('div', 'actions', remove));
}

/** All the tasks there are: each project picks from them. */
function renderTaskList(cfg) {
  cfg.Tasks ??= [];
  const list = el('ul', 'rows');
  cfg.Tasks.forEach((t, i) => {
    const used = (cfg.Projects || []).filter((p) => (p.Tasks || []).includes(t)).length;
    list.append(el('li', '', el('span', 'grow', t), el('span', 'muted', used ? T(`in ${used} Projekt${used > 1 ? 'en' : ''}`, `in ${used} project${used > 1 ? 's' : ''}`) : ''),
      removeX(T('Tätigkeit entfernen', 'Remove task'), () => {
        cfg.Tasks.splice(i, 1);
        for (const p of cfg.Projects || []) p.Tasks = (p.Tasks || []).filter((x) => x !== t);
        renderParts('tasks', 'projects');
        refreshSave();
      })));
  });
  const input = el('input');
  input.placeholder = T('Neue Tätigkeit', 'New task');
  const add = () => {
    const t = input.value.trim();
    if (!t || cfg.Tasks.includes(t)) return;
    cfg.Tasks.push(t);
    renderParts('tasks', 'projects');
    refreshSave();
  };
  input.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); add(); } });
  return el('div', '', el('p', 'muted', T('Eine Liste für alle Projekte; jedes Projekt wählt seine aus. Buchungen behalten ihren Text, auch wenn die Tätigkeit hier entfernt wird.',
    'One list for all projects; each project picks its own. Bookings keep their text even if the task is removed here.')),
  list, el('div', 'actions', input, button(T('Hinzufügen', 'Add'), '', add)));
}

// ── Start ──────────────────────────────────────────────────────────────────

// Back from DATEV's login: how it went, and the address without it.
{
  const datev = new URLSearchParams(location.search).get('datev');
  if (datev !== null) {
    history.replaceState(null, '', location.pathname + location.hash);
    tell(datev === 'ok' ? T('Bei DATEV angemeldet.', 'Logged in at DATEV.') : datev);
  }
}

loadOverview();
showTab();
setInterval(loadOverview, 10_000);
// Started: lang.js need not load the page anew.
window.fmaStarted = true;

// ── The invoice written here (DATEV) ────────────────────────────────────────

let billingLoaded = ''; // the provider the invoice's state was loaded for
{
  const now = new Date();
  $('billing-month').value = `${now.getMonth() + 1}/${now.getFullYear()}`;
}

/** The draft and the invoices issued, as the server has them. */
async function loadBilling() {
  try {
    showBilling(await api('GET', '/api/billing'));
  } catch (err) {
    $('billing-box').replaceChildren(el('p', 'badge failed', err.message));
  }
}

function showBilling(st) {
  const box = $('billing-box');
  const d = st.draft;
  if (!d) {
    box.replaceChildren(el('p', 'muted', T('Kein Entwurf offen.', 'No draft open.')));
  } else {
    const row = (k, v) => [el('dt', '', k), el('dd', '', v)];
    const facts = el('dl', '',
      ...row(T('Kunde', 'Client'), d.client),
      ...row(T('Leistungszeitraum', 'Period'), `${d.from} – ${d.to}`),
      ...row(T('Stunden', 'Hours'), String(d.hours).replace('.', ',')),
      ...row(T('Netto / Brutto', 'Net / gross'), `${d.net} / ${d.gross}`),
      ...row(T('Geht an', 'Goes to'), [d.mail || '–', d.cc ? ` (${T('Kopie', 'copy')}: ${d.cc})` : ''].join('')),
      ...row(T('Nummer', 'Number'), st.next ? T(`${st.next} – beim Ausstellen`, `${st.next} – when issued`) : (st.nextError || '–')));
    const view = button(T('Vorschau ansehen', 'View preview'), '', () => window.open('/api/billing/preview.pdf', '_blank', 'noopener'));
    const issue = button(T('Ausstellen & senden', 'Issue & send'), 'strong', async (b) => {
      const ok = await ask(T(`Rechnung ${st.next} über ${d.gross} an ${d.mail} ausstellen und senden? Danach geht sie auch zu DATEV und in die Ablage – zurück geht das nicht.`,
        `Issue invoice ${st.next} of ${d.gross} to ${d.mail} and send it? It then goes to DATEV and the storage too – there is no undoing it.`),
      { yes: T('Ausstellen & senden', 'Issue & send') });
      if (!ok) return;
      b.disabled = true;
      try {
        const r = await api('POST', '/api/billing/issue');
        tell(r.error ? T(`Rechnung ${r.issued.number} ausgestellt, aber: ${r.error}`, `Invoice ${r.issued.number} issued, but: ${r.error}`)
          : T(`Rechnung ${r.issued.number} ausgestellt und gesendet.`, `Invoice ${r.issued.number} issued and sent.`));
      } catch (err) {
        tell(err.message);
      } finally {
        loadBilling();
      }
    });
    issue.disabled = !!d.problem || !st.next;
    box.replaceChildren(facts, d.problem ? el('p', 'problem', d.problem) : '', el('div', 'actions', view, issue));
  }
  const ways = (i) => [`${i.mailed ? '✓' : '✗'} ${T('Mail', 'mail')}`, `${i.datev ? '✓' : '✗'} DATEV`, `${i.stored ? '✓' : '✗'} ${T('Ablage', 'storage')}`].join(' · ');
  $('billing-issued').replaceChildren(...(st.issued || []).slice(0, 12).map((i) => {
    const done = i.mailed && i.datev && i.stored;
    const again = done ? '' : button(T('Erneut senden', 'Send again'), 'slim', async (b) => {
      b.disabled = true;
      try {
        const r = await api('POST', '/api/billing/send', { number: i.number });
        tell(r.error || T(`Rechnung ${i.number}: alles gesendet.`, `Invoice ${i.number}: all sent.`));
      } catch (err) {
        tell(err.message);
      } finally {
        loadBilling();
      }
    });
    return el('li', '', el('span', 'grow', el('strong', '', i.number), ` · ${i.client} · ${shortWhen(i.at)}`),
      el('span', 'ways', ways(i)), i.error ? el('span', 'badge failed', i.error) : '', again);
  }));
}

$('billing-draft').addEventListener('click', async (e) => {
  const b = e.currentTarget;
  b.disabled = true;
  try {
    showBilling(await api('POST', '/api/billing/draft', { month: $('billing-month').value }));
  } catch (err) {
    tell(err.message);
  } finally {
    b.disabled = false;
  }
});
