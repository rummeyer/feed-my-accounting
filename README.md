<h1 align="center"><img src="docs/icon.png" alt="" width="32" height="32" align="absmiddle"> feed-my-accounting</h1>

<p align="center">
  <img src="docs/logo.png" alt="feed-my-accounting: a suitcase packed with a boarding pass and the Vodafone, Apple, Harvest and sevDesk invoices, on a pixel world map with a flight path" width="640">
</p>

<p align="center">
  <a href="https://github.com/rummeyer/feed-my-accounting/releases"><img src="https://img.shields.io/github/v/release/rummeyer/feed-my-accounting?label=release" alt="Release"></a>
  <a href="https://github.com/rummeyer/feed-my-accounting/actions/workflows/build.yml"><img src="https://github.com/rummeyer/feed-my-accounting/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <a href="https://github.com/rummeyer/feed-my-accounting/blob/main/LICENSE"><img src="https://img.shields.io/badge/licence-PolyForm%20Noncommercial-blue" alt="Licence: PolyForm Noncommercial"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/rummeyer/feed-my-accounting" alt="Go version"></a>
  <img src="https://img.shields.io/badge/runs%20on-Raspberry%20Pi%20%C2%B7%20Linux-c51a4a" alt="Runs on Raspberry Pi and Linux">
  <a href="https://sevdesk.de"><img src="https://img.shields.io/badge/accounting-sevDesk-orange" alt="For sevDesk"></a>
  <a href="https://www.datev.de"><img src="https://img.shields.io/badge/accounting-DATEV-2c8a3b" alt="For DATEV"></a>
</p>

<p align="center"><b><a href="https://rummeyer.github.io/feed-my-accounting/">rummeyer.github.io/feed-my-accounting</a></b></p>

One web app on your own Pi that closes your books for the month.

Every month, freelancers and small GmbHs billing by the hour juggle the same ritual: collect invoices from Amazon, Apple, Vodafone and whoever else mails them, generate travel expense reports, turn Harvest timesheets into outgoing invoices, feed everything into the accounting system — none of it twice — and tell the tax adviser once the month is booked. **feed-my-accounting** automates all of it — from source to [sevDesk](https://sevdesk.de) or [DATEV](https://www.datev.de).

It connects its sources — mailboxes, Amazon Business, MeinVodafone, [Harvest](https://www.getharvest.com/) (time tracking) or the hours booked on *Time tracking*, your calendar and receipts uploaded by hand — to your sevDesk account or to DATEV's Belege online, each handled by a dedicated module:

| Module | Source | What it does | Delivery |
|--------|--------|-------------|----------|
| **travel-expense** | Config (clients, distances) | Generates Kilometergelderstattung, Verpflegungsmehraufwand and Übernachtungspauschale PDFs | Email → sevDesk Autobox or DATEV |
| **apple-invoice** | IMAP inbox and *Rechnungen* | Fetches Apple invoice emails, converts HTML to PDF via headless Chrome | Email → sevDesk Autobox or DATEV |
| **amazon-invoice** | Amazon Business (amazon.de) | Logs in via headless Chrome, downloads the invoices of the month's orders | Email → sevDesk Autobox or DATEV |
| **vodafone-invoice** | MeinVodafone portal | Logs in via headless Chrome, downloads Mobilfunk + Kabel invoices | Email → sevDesk Autobox or DATEV |
| **mail-receipts** | IMAP inbox and *Rechnungen* | Takes the PDF invoices of senders by a rule each — Anthropic's receipts, Strato, the tax adviser, set up on the web interface | Email → sevDesk Autobox or DATEV |
| **upload** | Web interface | A receipt nobody fetches — a hotel's invoice, a photo from the phone — uploaded by hand, a photo made a PDF | Email → sevDesk Autobox or DATEV |
| **harvest-invoice** | Harvest API or *Time tracking* | Reads the month's hours of a client from the [Harvest](https://www.getharvest.com/) API — or from *Times*, the time tracking built in — makes the work log PDF and the draft invoice — in sevDesk, or with DATEV written here as an e-invoice | sevDesk by browser automation, or by its API; with DATEV to the customer and DATEV by mail |
| **invoice-mails** | IMAP inbox | Takes the copy sevDesk mails of each invoice sent, by a rule per customer (sevDesk only) | Storage (rclone) and Paperless |
| **bank-bookings** | sevDesk's bank transactions | Books the recurring debits without an invoice — taxes, social insurance, salaries — by rules: a voucher on its account, paid by the transaction (sevDesk (API) only) | sevDesk's API |

### How it all fits together

<p align="center"><img src="docs/architecture.svg" alt="Architecture: the web interface and the schedule start feed-my-accounting, one Go binary with one config.yaml. Its sources — mailboxes over IMAP, Amazon Business and MeinVodafone by headless Chrome, a receipt uploaded by hand, the calendar and clients of the config, the Harvest API — feed nine modules: mail-receipts, apple-invoice, amazon-invoice, vodafone-invoice, upload, travel-expense, harvest-invoice, the invoice written here and invoice-mails. Receipts and drafts go to the accounting — sevDesk by mail to its Autobox and drafts by headless Chrome, or DATEV by mail to Belege online, the DATEV API experimental; the invoice written here goes to the customer as one PDF with the XRechnung inside; everything is filed in the storage and Paperless, queued while one is down, noted in the ledger and the closing, with Pushover and the tax adviser, and in the log. It runs on a Raspberry Pi under systemd, behind Caddy with HTTPS, login with password and 2FA from outside, one job at a time." width="900"></p>

The receipt modules — mail-receipts, amazon, apple, vodafone, the upload and travel-expense — deliver their documents to the accounting: by mail to sevDesk's **Autobox** — an inbox that imports and OCR-parses incoming PDFs as bookkeeping records — or to DATEV's address for *Rechnungseingang* at Belege online; each receipt once, none you filed by hand. With sevDesk's API (its Pro plan) the receipts it can read — and the travel expenses, known — are booked on their accounts instead, and the bank's recurring debits — taxes, salaries — are booked by rules. For the customer invoice, harvest-invoice creates a fully populated draft in sevDesk for review — on its pages, or by its API; with DATEV, the invoice is written here instead — an e-invoice with the XRechnung inside, sent to the customer and to DATEV only at a press.

Everything runs from the web interface — by hand, or on its own schedule — and your accounting is fed.

All modules share a single `config.yaml` with a common `mail` block for SMTP/IMAP credentials and addresses.

Start the program and open the **web interface**: first the month's **closing** — what came in, what is still missing, the tax adviser told — then a register card per area of work, a month calendar for the travel expenses with vacation and client assignments, the customer invoice — a draft in sevDesk, or written here as an e-invoice for DATEV —, a built-in **schedule** that replaces crontab, a live log of every run, and the settings. See [Web interface](#web-interface).

## Requirements

- Google Chrome or Chromium (required by `amazon-invoice`, `apple-invoice`, `vodafone-invoice`, and `harvest-invoice`) — in the Docker image already
- [rclone](https://rclone.org/) for the storage, if wanted (1.69 or later for iCloud) — in the Docker image already
- `pdftotext` (poppler-utils) for receipts the built-in PDF reader cannot read: sevDesk's own invoice, the Bundesanzeiger's — in the Docker image already
- Go 1.26+ only to build it yourself

## Installation

### Docker

```bash
docker run -d --name feed-my-accounting --network host --restart unless-stopped \
  -v fma-data:/data ghcr.io/rummeyer/feed-my-accounting
```

Then `http://<host>:8595`. The image (amd64 and arm64 — a Raspberry Pi too) has Chromium and
rclone; everything kept — `config.yaml`, the ledger, the bookings, rclone's login
(`/data/rclone.conf`) — is in the volume `/data`, so an update is `docker pull` and a new
container. On the first start the configuration is empty: all is set on the web interface.
`--network host` so that the page sees the browser's real address — the home network is let in
without a password; behind Docker's own network every visitor would look like a stranger, and be
turned away until a password is set. On Docker Desktop (Mac, Windows) `-p 8595:8595` instead.

A password from the terminal: `docker exec -it feed-my-accounting /app/feed-my-accounting
--config /data/config.yaml --set-password "Max Mustermann"`; rclone's login likewise:
`docker exec -it feed-my-accounting rclone config`.

### The program from the release

Each [release](https://github.com/rummeyer/feed-my-accounting/releases) has it built for Linux
(amd64, arm64 — the Pi) and macOS (Intel, Apple silicon), with `SHA256SUMS`:

```bash
tar xzf feed-my-accounting-v*-linux-arm64.tar.gz
cd feed-my-accounting-v*-linux-arm64 && ./feed-my-accounting
```

Chromium, pdftotext and rclone are installed beside it (`sudo apt install chromium poppler-utils`, rclone from rclone.org).

### Built from the source

```bash
go build -o feed-my-accounting .
```

## Usage

```bash
feed-my-accounting [--config path]                      # the web interface, web.listen (default :8595)
feed-my-accounting [--config path] --set-password NAME  # a new password for an employee, typed in
feed-my-accounting --version
```

There are no commands since 2.0: every module runs on the web interface — by hand, or on its schedule. A run needs nobody at the terminal: what a login asks, a code say, is asked in the live view on the page. `--set-password` is the way back in when a password is forgotten; it is typed twice and not shown, and never goes over the network.

## Web interface

```bash
feed-my-accounting          # http://<host>:8595
```

<p align="center"><sub>All screenshots here are with made-up customers, people, data and logo. The page speaks German or English — the browser's language at first, then *DE | EN* at the top right; the PDFs and mails stay German, for the German books. Dark mode follows the system, or the switch beside it — sun, moon, half disc, as on rummeyer.com: <a href="docs/travel-dark.png">Travel in dark</a>, <a href="docs/settings.png">Clients</a>, <a href="docs/company.png">Company and employees</a>, <a href="docs/einvoice-pdf.png">an invoice written here (draft)</a>, <a href="docs/worklog.png">a work log (Zeitnachweis)</a>, <a href="docs/login.png">the login</a>.</sub></p>

The program is a small web server — one Go binary, the page embedded — with a register card per area of work. It reads `config.yaml` afresh on every request, so edits by hand count at once.

A button that sends or transfers something — a mail, the draft to sevDesk, a Pushover test — is solid black; one that only shows or edits here is light. Every setting is on the card where it is used. Nothing saves by itself: one red *Save* at the bottom of the page saves every change on every card — settings, schedule, assignments, blocked days — and says beside it what is not saved yet. The first click turns it into *Sure?*, the second within four seconds saves. *Discard* beside it drops what is not saved yet, everything as saved again.

| Card | What it does |
|------|--------------|
| **Closing** | The first card, the overview: the month's state at a glance — a green tick when every source is done and the invoice drafted in sevDesk, a road block while it is under way, a red cross while nothing has happened yet — then a month's books, source by source: the receipts sent for it, with when — a click on its name opens it from the storage, to look at and save, if rclone is used — each with a paper plane that takes it out of the ledger — several at a time, the next run sends them again, until then struck through — and last a red no-entry sign (⃠) that marks it paid privately: never sent again, not in the tax adviser's zip, out of Paperless; *nothing found* where a run looked and found none; *open*, in red, where the schedule runs a source that has neither sent nor looked yet; its last run's error, and its next run. The current month each time the card is opened; ‹ › for others. Beneath, *Inform tax adviser*: the mail to the tax adviser as set, *Belege 11/2026* — with *Attach all receipts as zip* the month's receipts from the storage zipped beside it — and when he was told. See [Never twice, and the month's closing](#never-twice-and-the-months-closing). |
| **Schedule** | The schedule: each job with its cron expression (`minute hour day month weekday`, as in crontab, with Quartz's forms for days — see below), and beneath it in one line when it last ran — *manuell* or *zeitgesteuert*, the same day as *vor 2 h* — and its next runs, as many as fit; and a switch to turn it off. Runs by hand start on their own cards. Replaces the crontab entries — keep only one of the two, or jobs run twice. |
| **Receipts** | Apple, Amazon and Vodafone invoices on demand, each with its settings and an *enabled* tick beside its heading: unticked, the source is hidden there, left out of the schedule and its job choice, and not waited for at the closing — no push that it is missing; its schedule entries are kept for when it is ticked again. The same for *Others*.: the Apple mail filter, the Amazon and Vodafone logins. Apple with *View PDFs*, fetching them for download, and *Send to sevDesk* (*Send to DATEV* with DATEV as the books), sending them too, after asking; Amazon and Vodafone with *Send to …* only, at any time — both keep their login in a browser profile: Amazon and Apple by month — `11/2026`, the current one at first — Vodafone the current month's. The schedule sends the current month's. Last, *Others*: the rules for further senders, by month to look at or to send — see [mail-receipts](#module-mail-receipts). At the foot, *Upload a receipt*: one fetched nowhere — a hotel's invoice, a shop's slip — sent the same ways, see [Uploading a receipt](#uploading-a-receipt). |
| **Travel** | A month calendar: which client gets which day, day trips and overnight trips, holidays, blocked days, and each day's meal allowance and mileage, with the month's totals. *Assignments* gives date ranges to a client explicitly; *Blocked days* blocks vacation and the like, *Weihnachtswoche frei* beneath. Both are edited as drafts — add, *bearbeiten*, remove with × — and saved with the *Save* at the bottom; until then nothing changes. *View PDFs* generates the two PDFs to look at; *Send to …* sends them to the address under Settings › E-mail — with DATEV, uploads them. Below: the inland rates; the clients themselves are on *Clients*. |
| **Clients** | The clients, for the travel expenses and the customer invoice alike, each a card that folds: *Travel expenses* — number, name, from and to, purpose, distance, country, state, meal rates — and *Customer invoice* — address, VAT ID, where the invoice goes and in copy to whom, payment terms; what is invoiced (position, text, rate, article and order number — the order number is the buyer reference, Leitweg-ID, too) is under *Invoice › Invoice details*, with the client's name in Harvest; from Time tracking with the project. On top, *The month's invoice*: which client it is for, the next invoice number (empty: the highest in the storage's folder for invoices plus one), sevDesk's no-duplicates. *Take over from the last invoice* reads the latest invoice in the storage — its XRechnung — for the company's and the client's data: empty fields only, then save. |
| **Invoice** | *Create from Harvest* runs harvest-invoice for the month given next to it (`11/2026`): the hours come from the Harvest API, and the month's work log PDF comes with the run for download — on iCloud Drive, say. *Work log only* makes only the work log. Fewer hours than the days booked × 8 log a warning with the link to the time entries in Harvest: each day with an entry a workday of 8 hours at least, however many days a week are worked for the client. A project of the work log over its budget in Harvest — hours or money, as Harvest's project budget report has it — logs a warning too, with the link to the project; a monthly budget only for the current month, Harvest reporting only its spending. As a fallback, behind its own flap at the foot of the card, *Manual entry*: *Leistung von*, *Leistung bis* and *Stunden gesamt* typed in — the current month at first — or filled from a work log PDF dropped in, Harvest's or one from here, and correctable either way; then *Create draft in sevDesk* creates the draft invoice for the client, article and reference of the settings beneath — with the same duplicate check. Then *From the mailbox*: the invoices sent, from the copies sevDesk mails, by month to look at (*View PDFs*) or to store (*Store*), with their rules folded away — see [Invoices from the mailbox](#invoices-from-the-mailbox). The client, its article and reference come from *Clients*. **With DATEV** — by e-mail, or the experimental API — the card shows only *Write the invoice*: the invoice written here, as an e-invoice — see [The customer invoice written here](#the-customer-invoice-written-here); sevDesk's ways are not shown. |
| **Time tracking** | The time tracking built in, instead of [Harvest](https://www.getharvest.com/), in three parts. *Timesheet*: a week at a time — ‹ › to go through the weeks (arrow keys, a swipe on the phone), a strip of the seven days with their hours, and the day picked with its bookings. *+ Track time* opens a dialog, as in Harvest: project (by client) and task, a note, *from* to *to* with the hours beside. *From* starts where the day's last booking ends, project and task as it had them. *Edit* opens the same dialog for a booking, with *Delete*. *Lock the week* locks it once done, *Open the week again* opens it; a booking invoiced is locked for good. Beneath, the week by project and task as Harvest shows it. With more than one employee, a choice whose times are shown. *Projects*: the list by client with budget, hours spent and left, a bar each; a project opened as in Harvest — client, number and name, its time with the weeks left, the order number, total hours against the budget, invoiced and uninvoiced in euros, the budget's progress week by week, and the hours by task and by employee (all time, this year, this month, last month). Beneath, its settings: number and name as in the work log (`[0042] Name`), client, time from and to, budget in hours, its tasks, and what the invoice says — item, text beneath, hourly rate, order number. A project with bookings is archived, not removed. *Tasks*: the one list of tasks all projects pick from. |
| **Log** | The last 50 runs; a click opens a run's output under it, with the PDFs it made to download. The history is kept in `feed-my-accounting-jobs.json` next to the config; the PDFs until the server restarts, then listed by name only. Web addresses in the output are links. *Delete* at the bottom, after *Sicher?*, empties it. |
| **Settings** | What all of them share: the **company** — its name, address, contact, tax numbers, register and bank, as the invoices written here say them, and its logo (PNG or JPEG, kept beside the configuration as `feed-my-accounting-logo.png`), which the work log shows instead of the name — the **employees** — the one ticked is the Lieferant on the travel expenses and whose hours in Harvest make the work log and the invoice, named as in Harvest; shown at the top right as *Employee* — the mail account and further mailboxes, the storage (*rclone enabled*) and **Paperless** (*Paperless enabled*, tags for receipts and for invoices) — each for receipts and invoices alike — **Pushover** with *Send test*, the tax adviser's mail, and the web interface's address and password. One part at a time, picked on the left — *Company*, *E-mail*, *Accounting*, *Storage*, *Tax adviser*, *Notifications*, *Access*; on a phone in a row above that scrolls sideways. The part last looked at opens again; *Save* beneath keeps the changes of all of them. |

Passwords are never sent to the page: leave a password field empty to keep it. A field left empty shows its default as a hint. A button whose settings are missing is off, saying what is missing beside it: *Create from Harvest* without the Harvest token or the sevDesk login, *Store* of the invoices without rclone's folder for invoices or Paperless, *Send test* without Pushover; *Attach all receipts as zip* shows with rclone used only.

**Saving from the web interface rewrites `config.yaml`** — values intact, comments gone — and keeps the previous file as `config.yaml.bak`.

One job runs at a time; a scheduled job due while another runs is tried again every minute for half an hour.

### Running it as a service

[`feed-my-accounting.service`](feed-my-accounting.service) runs the web interface and its schedule at boot. Set `User`, `WorkingDirectory` and the paths to yours, then:

```bash
sudo cp feed-my-accounting.service /etc/systemd/system/
sudo systemctl enable --now feed-my-accounting
journalctl -u feed-my-accounting -f
```

### Cron expressions

Five fields, `minute hour day month weekday`, as in crontab — `*`, numbers, ranges `1-5`, lists `1,15` and steps `*/15` — a day matching when its day of month or its weekday does, both being restricted. Beyond that, what Quartz has for days:

<p align="center">
  <img src="docs/cron.png" alt="The Schedule card: seven jobs in the order they run next, each with its cron expression, its last run and the next ones — Fetch Apple invoices, Fetch Vodafone invoices, Invoice: draft from Harvest, Fetch Amazon invoices, Fetch further invoices, Store invoices from the mailbox, Send travel expenses" width="380">
  <img src="docs/log.png" alt="The Log card: a run's live output and the three PDFs it made" width="380">
</p>

| Form | Field | Means | Example |
|------|-------|-------|---------|
| `L` | day | the month's last day | `0 7 L * *` — the 30th, 31st, 28th… at 7:00 |
| `L-n` | day | n days before it | `0 7 L-2 * *` |
| `nW` | day | the workday nearest the nth, within the month | `0 7 15W * *` |
| `LW` | day | the month's last workday | `0 7 LW * *` |
| `nL` | weekday | the month's last such weekday | `0 7 * * 5L` — the last Friday |
| `n#k` | weekday | the kth such weekday | `0 7 * * 1#2` — the second Monday |
| `JAN`–`DEC`, `SUN`–`SAT` | month, weekday | names for the numbers | `0 7 * * MON-FRI` |
| `?` | day, weekday | the same as `*` | |
| `@yearly`, `@monthly`, `@weekly`, `@daily`, `@hourly` | — | shorthands, at midnight | `@monthly` |

A workday for `W` and `LW` is one as the travel expenses count it: Monday to Friday, no public holiday — Germany's, in the state of the first German client — no blocked day, and not in the Christmas week if that is off. With the 31st of December blocked, `LW` in December 2026 is the 30th.

Several expressions, split by `;`, run the job when any of them matches: `0 6 * * 1; 0 18 L * *` — Mondays at 6:00 and the month's last day at 18:00. The comma stays the list within a field.

New entries start at `0 7 1 * *`, the 1st at 7:00.

### Who may reach it

The page holds the keys to your mail, Vodafone, Harvest and sevDesk accounts, so by default it answers **the home network only** (`web.homeOnly`, on the web interface *Home network only*): private addresses (`10.…`, `192.168.…`), localhost and local IPv6 — not `172.16–31.…`, where Docker puts its containers: one of them, open to the internet, is not at home. Anything else gets *403*, even if the port is open to the internet by mistake. A VPN such as Tailscale uses addresses outside the private ranges (`100.64.…`) and is not let in.

### Logging in

Every employee can have a **password** (Settings › Company › Employees, at least 8 characters, kept only as a bcrypt hash in `staff.logins`). As soon as one has, every page and call needs a session:

- **Email and password**, always, at home and from outside — typed, no list of employees shows; the email set beside the employee's name (`staff.emails`), a mail address and none twice, whatever its case. An employee without an email yet logs in by the name until one is set; one without a password gets in nowhere.
- **At home** never the 2FA code: someone there is in the home network already. A lockout at home is the address's own: the one of all logins from outside, a botnet trying, does not keep the home network out.
- **From outside** — `web.homeOnly` switched off, through a reverse proxy with HTTPS — **2FA is a must**: an employee without it gets no login from there, and a session begun at home does not count there either.

<p align="center"><img src="docs/login.png" alt="The login page: the email typed, max.mustermann@example.com, and the password beneath, with Login" width="480"></p>

As long as no employee has a password, the page answers the home network only, whatever `web.homeOnly` says. A session ends after 24 hours without a request — the page's own polling does not count, so an open tab logs out too and shows the login — and each request renews it; it is in a cookie the page's scripts cannot read, sent over HTTPS only when the browser talks HTTPS, and only from this site's pages; the Pi keeps the sessions' hashes, not their tokens, in `feed-my-accounting-sessions.json`, so a restart logs no one out. A new password ends the employee's other sessions. Five failed logins from one address lock it for 15 minutes, and each lockout after doubles the one before — 30 minutes, an hour … up to 24 hours — until it has been quiet for a day or logged in; twenty from any addresses within 15 minutes, as a botnet would try, lock all logins from outside for 15 minutes — at home no password is asked, so it still lets in. Uploads are capped: the logo at 2 MB, a work log at 10 MB. Calls that change something are taken only from the page itself, and the page loads only its own scripts and cannot be framed.

**Password forgotten:** on the Pi, `feed-my-accounting --set-password "Max Mustermann"` sets a new one, typed twice in the terminal.

**Two-factor login (2FA):** under *Settings › Company › Employees*, *Set up 2FA* beside an employee with a password opens a dialog over the page: a QR code for Google Authenticator, or any other TOTP app, the setup key to type instead, and the app's code to confirm it — saved at once; *Abbrechen* keeps the one of before. From outside, the login asks for email and password first; then, on a screen of its own, the app's code — once per browser every 30 days, a cookie (`fma_trusted`, sent to the login only) remembering it; at home never. A code counts once; a wrong one counts as a failed login. Set up, the button turns into *Remove 2FA*: back to the password alone, every browser forgotten — for a new phone, remove and set up anew. The secrets are kept in `config.yaml` (`staff.totp`), never sent to the page; the trusted browsers' hashes in `feed-my-accounting-trusted.json`.

<img src="docs/totp.png" alt="The 2FA setup dialog: the QR code, the setup key and the code to confirm" width="440">

### Behind Caddy with HTTPS

A reverse proxy on the Pi or anywhere else in the home network: the web interface takes the client's address from `X-Forwarded-For` — the entry the proxy adds, last — when the request comes from a home address, so a visitor from the internet does not count as at home through it. Caddy sets the header by itself:

```
accounting.example.com {
	reverse_proxy 192.168.178.10:8595   # the Pi; localhost:8595 with Caddy on the Pi
}
```

**Caddy in Docker** reaches the Pi from a Docker address, `172.…`, which counts neither as home nor as a proxy to believe — else any container could claim to be at home. Give it a token: a long random one, `openssl rand -hex 32`, as `web.proxyToken` (on the web interface *Proxy-Token*, under *Home network only*) and in the Caddyfile:

```
accounting.example.com {
	reverse_proxy 172.18.0.1:8595 {   # the Docker network's gateway: the Pi
		header_up X-Proxy-Token "the same token"
	}
}
```

Keep the Caddyfile readable for its owner only: it holds the token.

Then switch off *Home network only* and give the employees who log in from outside a password.

## Configuration

Copy `config.yaml.example` to `config.yaml` and fill in your details:

```bash
cp config.yaml.example config.yaml
```

The config file is searched in the following order:
1. Path provided via `--config`
2. Current working directory
3. Directory of the executable

The mail account is on *Settings › E-mail*: SMTP and IMAP, the sender, and beneath it the further mailboxes searched for receipts and invoices. Where the receipts are mailed — sevDesk's Autobox, or DATEV's address — is on *Settings › Accounting*, with the copies to the company's e-mail. The Autobox takes mails from the sevDesk account's own address only: the sender must be it.

<p align="center"><img src="docs/mail.png" alt="Settings › E-mail with made-up data: SMTP and IMAP server and port, the user and the sender; beneath, Other mailboxes and Add mailbox" width="760"></p>

## Logging

All module output is written to both stderr and `feed-my-accounting.log` next to the executable. The file is opened in append mode at startup — rotate it externally if it grows too large. Each module uses a prefixed logger (`[apple-invoice]`, `[vodafone-invoice]`, `[harvest-invoice]`, `[travel-expense]`, `[invoice-mails]`, `[books-transfer]` — the receipts handed to the books, by API or by mail —, `[email]`, `[sevdesk]`) so you can `grep` per module.

### Full config reference

```yaml
company:
  name: "Muster GmbH"            # the work log's head, unless there is a logo; default: Harvest's account name
  signature: |                   # optional: the mails' signature, {Signatur} in their texts; default sevDesk's
    Viele Grüße
    {Ansprechpartner}
    Tel. {Telefon}[ · Mobil {Mobil}]
    {Firma}, {Straße}, {PLZ} {Ort}

staff:                           # who works with the tool
  names: ["Max Mustermann", "Erika Musterfrau"]
  current: Max Mustermann        # the Lieferant on the travel expenses, whose Harvest hours count

mail:
  smtpHost: "smtp.example.com"
  smtpPort: 587
  imapHost: "imap.example.com"
  imapPort: 993
  username: "user@example.com"
  password: "your-password"
  from: "user@example.com"       # optional, falls back to username
  mailboxes:                     # optional: further accounts receipts come to, searched after this one
    - username: "max@example.de"
      password: "the-other-password"
      # imapHost, imapPort: optional, default this one's

travel-expense:
  christmasWeekOff: true         # optional, default: true
  mealRates:                     # optional: inland rates, default the legal 14 / 28 / 14
    day: 14
    fullDay: 28
    travelDay: 14
  clients:
    - id: "1"
      name: Acme GmbH
      from: "Stuttgart, Heimatbüro (Your Company GmbH)"
      to: "München, Hauptstr. (Acme GmbH)"
      reason: Projektarbeit
      distance: 42
      province: BW
    - id: "2"
      name: Globex Inc.
      from: "Stuttgart, Heimatbüro (Your Company GmbH)"
      to: "Miami, Brickell Ave (Globex Inc.)"
      reason: Projektarbeit vor Ort
      distance: 25               # the drive to the airport, first and last day
      country: US                # optional, default DE: whose public holidays count
      mealFullDay: 65            # abroad: the country's rates (BMF table)
      mealTravelDay: 44
      lodging: 256               # a night without a hotel invoice (BMF table)
  blocked:                       # optional: no travel on these days
    - from: 2026-08-03
      to: 2026-08-14
      note: Urlaub
  assignments:                   # optional: days given to a client explicitly
    - client: "2"                # id or name
      from: 2026-12-03
      to: 2026-12-09
      overnight: true
      note: Miami

apple-invoice:
  filter:
    count: 1000                    # the month's emails at the most, in each folder
    from: "apple.com"
    subject: "Deine Rechnung von Apple"
    folders: [INBOX, Rechnungen]   # searched in this order: the inbox first

mail-receipts:                     # optional: further senders' PDF invoices, a rule each
  count: 1000                      # default
  folders: [INBOX, Rechnungen]     # default
  rules:
    - name: Anthropic              # in the file names and the mail's subject
      from: "mail.anthropic.com, stripe.com"
      subject: "Your receipt from Anthropic"
      attachment: "receipt"        # the receipt, not the invoice beside it
    - name: Strato
      from: "strato.de"            # sender domains, comma-separated
      subject: "Rechnung"          # optional: the subject contains it, whatever the case
      attachment: ""               # optional: the PDF's name contains it
    - name: Steuerberater
      from: "datev.de"
      subject: "Rechnung"
      off: true                    # switched off: left out

advisor:                           # optional: the tax adviser, told on Closing
  to: "steuerberater@example.com"
  from: "me@example.com"           # optional: the sender; empty: mail.from
  replyTo: "me@example.com"        # optional: where his answer goes; empty: the sender
  cc: "kanzlei@example.com"        # optional: a copy, several with commas
  bcc: "me@example.com"            # optional: a blind copy, to yourself say
  subject: "Belege {MM}/{YYYY}"    # default; {MONAT} is the month's name
  text: "Hallo,\n\nalle Rechnungen & Belege sind für {MM}/{YYYY} in sevDesk gebucht.\n\nViele Grüße"   # default; with DATEV "… an DATEV übermittelt."; {Signatur} the company's signature

notify:                            # optional: Pushover, to the phone
  pushover:
    enabled: true
    token: "your-pushover-application-token"
    user: "your-pushover-user-key"
    device: ""                     # optional: one device's name; empty: all
  closingDay: 5                    # default: the 5th, at 9:00, the month before looked over
  closing: true                    # default: tell of a month not complete

vodafone-invoice:
  username: "your-vodafone-email@example.com"
  password: "your-vodafone-password"
  stayLoggedIn: true              # keep the browser, tick "Eingeloggt bleiben" (default)

harvest-invoice:
  skipExisting: true               # optional, default: true
  harvest:
    token: "123456.pt.your-personal-access-token"   # id.getharvest.com/developers
    client: "Acme GmbH"            # optional, default: sevdesk.clientName
  sevdesk:
    username: "sevdesk-login@example.com"
    password: "your-sevdesk-password"
    clientName: "Acme GmbH"        # the client in sevDesk
    productName: "Acme Produkt"    # search term for product field
    productNum: "0102"             # article number to select from dropdown
    referenceNum: "REF-123"        # Kundenreferenz für E-Rechnung

web:                               # optional
  listen: ":8595"                  # default
  homeOnly: true                   # default: answer the home network only
  password: ""                     # optional: asked for by the browser

schedule:                          # optional: the runs on their own
  - job: travel-expense            # travel-expense, amazon-invoice, apple-invoice, vodafone-invoice, mail-receipts, harvest-invoice, invoice-mails
    cron: "0 6 5 * *"              # minute hour day month weekday
    enabled: true
  - job: harvest-invoice
    cron: "0 12 25-31 * 1-5"       # as in cron: the 25th–31st or any weekday
    enabled: true
```

### Storage (rclone)

The receipts mailed — Amazon, Apple, Vodafone, the rules' — can be copied to a storage too, by [rclone](https://rclone.org): iCloud Drive, Google Drive, OneDrive, Dropbox, Nextcloud by WebDAV, a NAS by SFTP — any remote set up for it. Each goes into its month's folder (`Belege/2026/11`, by the `11_2026_…` its name begins with), or into one folder for all without `{YYYY}`/`{MM}`. A name taken there is kept: the new one gets *(1)*, *(2)* before its extension, as the Finder does. On *Settings › Storage* or in `config.yaml` — *rclone enabled* (`enabled`) switches it for the receipts and the customers' invoices alike:

```yaml
archive:
  enabled: true
  remote: icloud                 # the rclone remote
  folder: "Belege/{YYYY}/{MM}"   # default
  invoiceFolder: "Rechnungen/{YYYY}"   # optional: the invoices and work logs, by number
```

With *Folder for invoices* set, the invoice run puts the work log there too, named after its invoice — `11_2026_Rechnung_0203_Zeitnachweis.pdf` in `Rechnungen/2026` — and once sent, the invoice follows from sevDesk's copy by mail, `11_2026_Rechnung_0203.pdf`: see [Invoices from the mailbox](#invoices-from-the-mailbox). Once: one of that name there already stays as it is, as the one attached to the draft in sevDesk does. Without the invoice's number found, it is not kept.

Set the remote up once on the machine, as the user the service runs as, and check it:

```bash
rclone config        # n, a name, the storage, its login
rclone lsd icloud:   # its folders: it works
```

**iCloud Drive** (`iclouddrive`, rclone 1.69 or later): Apple has no API for the Drive, rclone talks to icloud.com as its web page does. *Advanced Data Protection* must be off for the Apple ID. rclone asks for a two-factor code and keeps a trust token in `~/.config/rclone/rclone.conf`; when Apple wants a new code, after a month or two, the copy fails — the receipts sent all the same, their copies waiting in `feed-my-accounting-archive-pending/` beside the configuration, as Paperless's do; the next run or the hourly try copies them once the storage answers again, one filed there by hand meanwhile left out. The log says what to do: `rclone config reconnect icloud:` with a new code. The storage is also tried once a day at 06:45, before the morning's runs; while it does not answer, a red ⚠ *Verbindung abgelaufen* stands on *Settings › Storage*, beneath its settings — on hovering it, what and what to do; a click tries it again.

### File names

*Settings › File names* sets how the files made here are named, one template per kind, without `.pdf` — empty, as always:

| Kind | Default | Placeholders |
|---|---|---|
| Receipts | `{MM}_{YYYY}_Rechnung_{Quelle}_{Nr}` | `{Quelle}` Amazon, Apple, Vodafone, the rule's name; `{Nr}` the order, the day, the contract |
| Travel expenses | `{MM}_{YYYY}_Reisekosten_{Art}` | `{Art}` Kilometergelderstattung, Verpflegungsmehraufwand, Uebernachtungspauschale |
| Customer invoice | `{MM}_{YYYY}_Rechnung_{Nr}` | `{Nr}` the invoice number |
| Work log | `{MM}_{YYYY}_Rechnung_{Nr}_Zeitnachweis` | `{Nr}` the invoice number |

Each needs `{MM}` and `{YYYY}`: the storage's folders, the receipts filed by hand, the number scan for the next invoice and Paperless read the month from the name — and files named as before are still read, the work logs' former `…_WorkLog.pdf` too; one there under its former name is not stored again under the new. Beneath, what each names for 11/2026, as it is typed; saving refuses a template missing what it needs.

```yaml
naming:
  receipt: "{YYYY}-{MM} Beleg {Quelle} {Nr}"
  invoice: "RE-{Nr} {YYYY}-{MM}"
```

<p align="center"><img src="docs/naming.png" alt="Settings › File names: the four templates empty, their defaults shown, the placeholders explained, and beneath how the files are named for 11/2026 — 11_2026_Rechnung_Amazon_17112026.pdf, 11_2026_Reisekosten_Verpflegungsmehraufwand.pdf, 11_2026_Rechnung_0204.pdf, 11_2026_Rechnung_0204_Zeitnachweis.pdf" width="760"></p>

### Accounting: sevDesk or DATEV

*Settings › Accounting* chooses where the bookkeeping is done: where the receipts go, and who
writes the customer invoice.

| Provider | State | Receipts | Customer invoice |
|---|---|---|---|
| **sevDesk** | In daily use | Mailed to sevDesk's Autobox | Drafted in sevDesk from Harvest; sevDesk sends it |
| **sevDesk (API)** | New — needs sevDesk's Pro plan | Those read booked as open vouchers by the API, the others mailed to the Autobox; recurring bookings — taxes and salaries — from the bank | Drafted by the API, no login; the work log attached by hand on sending |
| **DATEV (E-Mail)** | Ready — new in 2.0, no approval by DATEV needed | Mailed to the client's address for *Rechnungseingang* at Belege online | Written here, mailed to the customer and to the address for *Rechnungsausgang* |
| **DATEV (API)** | **Experimental** — tried in DATEV's sandbox only, hidden unless switched on | Uploaded by DATEV's API | Written here, uploaded by the API |

Copies go to the company's e-mail (*Settings › Company*), each by its tick: *Receipts in copy to
me*, off by default — the receipts go to the books alone —, and with DATEV *Invoices in copy to me*,
on by default.

#### sevDesk

The receipts are mailed to the Autobox, the address given here; the customer invoice is drafted on
sevDesk's pages with the login given here — see [harvest-invoice](#module-harvest-invoice).
Before 2.0 the receipts' recipient and copy were `mail.to` and `mail.cc`: read once into these —
the recipient as the Autobox, a copy to the company's e-mail as the receipts' tick; a copy
elsewhere is dropped.

```yaml
accounting:
  provider: sevdesk
  autobox: "autobox@sevdesk.email"
  receiptsCopy: false                # the receipts in copy to company.email; default off
```

#### sevDesk (API)

As sevDesk, and with the API token of sevDesk's Pro plan (*Settings › Accounting*) the receipts
it reads — Vodafone's, Apple's, Amazon's, Anthropic's, STRATO's, sevDesk's own, the Bundesanzeiger's, a tax adviser's by DATEV's
layout — are booked as open vouchers on the booking account set with each source on *Receipts*,
the PDF attached, for sevDesk to link to the payment: no draft to complete — a receipt is only
booked when its sums add up. Both of sevDesk's bookkeeping systems: on 2.0 by DATEV's account and tax rule,
on 1.0 by the category with the account's number, or its name — a booking account made in sevDesk
(*Einstellungen › Buchhaltung › Buchungskonten*: Körperschaftsteuer on 7600, say) by the number
given it there.

The travel expenses need no reading: made here, their totals are known — each PDF is a voucher
at 0 %, its number and day as the PDF has them.

**Where the booking accounts are set** — the account's number as the books keep it (SKR04 below),
or on sevDesk's bookkeeping 1.0 a category's name; a field left empty, that source's receipts
are mailed to the Autobox as before:

| Source | Where | Field | SKR04, say |
|---|---|---|---|
| Vodafone | *Receipts › Vodafone settings* | Booking account mobile / cable | 6805 / 6810 |
| Apple | *Receipts › Apple settings* | Booking account | 6837 |
| Amazon | *Receipts › Amazon settings* | Booking account | 6815 |
| Further senders | *Receipts › Others*, per rule | Account | 6810 Strato, 6827 tax adviser |
| Travel expenses | *Travel expenses › Settings* | Booking account mileage / meals / overnight | 6668 / 6664 / 6660 |
| Recurring bookings | *Receipts › Recurring bookings*, per rule | Account | 3820 VAT, 3730 wage tax |

<p align="center"><img src="docs/accounts.png" alt="The Vodafone card with sevDesk's API: Send to sevDesk, booked as vouchers; beneath, Vodafone settings opened — user, password, and the booking accounts mobile 6805 and cable 6810" width="760"></p>

sevDesk reads nothing sent by its API — a voucher uploaded without its figures stays empty —, so
what fma cannot read itself, an upload by hand say, and what has no account set, still goes to
the Autobox.

Each voucher carries its due day (*Fälligkeit*) as the receipt names it — Apple's
*Fälligkeitsdatum*, the tax adviser's *Fälligkeitstag*, the day Vodafone debits it — else the
receipt's own day: Amazon's and Anthropic's, paid already, Strato's, the travel expenses.

A receipt whose source has an account but that fma could not read — a layout it does not know
yet, as Vodafone's new mobile invoice in December 2026, or sums not adding up — is mailed to the
Autobox all the same, and shown with ⚠ beneath its box's last run on *Receipts*: to be checked in
sevDesk, then marked *done*. Sent again and booked by the API, the warning goes by itself. The
list is kept in `feed-my-accounting-unread.json` beside the configuration.

**The customer invoice** is drafted by the API too — no browser, no login: the client's last
invoice is the template (address, texts with the order number, contact person, payment, tax), the
article's position takes the month's hours, the service period is the month, the date today and
the number the next of sevDesk's number range, as its own page gives a draft. sevDesk counts on
when the invoice is issued, so a draft deleted leaves no gap. The client's first invoice is
written by hand. The API attaches nothing to an invoice: the work log, offered for download and
filed, is attached on sending it from sevDesk — and the copy of the sent invoice takes it apart
again, whether it comes in one PDF with the invoice or as a file of its own, whatever its name.

**Recurring bookings** (*Receipts › Recurring bookings*, job
`bank-bookings`): debits without an invoice — VAT, wage tax, corporate tax, trade tax, social
insurance, salaries — are booked as by hand. Each open transaction of the last 45 days whose payee
or purpose has one of a rule's words gets a voucher without PDF on the rule's account, at 0 %,
numbered by the day booked (`20261116-1`), its text the rule's name and the period read from the
purpose (*LSt 10/2026*, *KSt Q3/2026*), due — sevDesk's *Fälligkeit* — the day the bank paid it,
and is paid by the transaction. The first rule that fits
applies — drag a rule by its grip (⠿) to move it, or use the arrow keys on it; a transaction no rule fits is left alone. *Add the usual rules (SKR04)* fills in the
common ones.

<p align="center"><img src="docs/recurring.png" alt="Recurring bookings on the Receipts card: what it does, Book now, and the rules — USt on UMS.ST to 3820, LSt on LOHNST to 3730, KSt, KapESt, GewSt, SV and Gehalt, each with a grip to move it, its words and booking account" width="760"></p>

```yaml
accounting:
  provider: sevdesk-api
  sevdesk:
    token: "…"                       # sevDesk › Settings › Users › API token
    vodafoneMobile: "6805"           # the booking accounts of the receipts read — none: mailed
    vodafoneCable: "6810"
    apple: "6837"
    amazon: "6815"
    mileage: "6668"                  # the travel expenses, filed with their totals as made here
    meals: "6664"
    lodging: "6660"
    bank:
      - name: USt
        match: UMS.ST                # words in payee or purpose, several with commas
        account: "3820"              # the number, or on bookkeeping 1.0 a category's name
      - name: Gehalt
        match: Gehalt
        account: "3720"

mail-receipts:
  rules:
    - name: Strato
      from: strato.de
      account: "6810"                # a further sender's booking account, with the API
```

#### DATEV (E-Mail)

Belege online gives each client mail addresses to send documents to, one per kind. The receipts
are mailed to the one for *Rechnungseingang* instead of the Autobox — the copy to me goes along,
if ticked — and the customer invoice written here (below) goes to the customer and to the one for
*Rechnungsausgang* — both addresses needed. No API, no approval by DATEV, no sevDesk: it works with real clients from
the start. DATEV takes such mails from the sender addresses allowed for the client only: yours
must be one of them.

```yaml
accounting:
  provider: datev-mail
  datevMail:
    incoming: "rechnungseingang@example.com"   # Rechnungseingang
    outgoing: "rechnungsausgang@example.com"   # Rechnungsausgang
  invoiceCopy: true                            # the invoice in copy to company.email; default on
```

<p align="center"><img src="docs/accounting.png" alt="Settings › Accounting with made-up data: the provider DATEV (e-mail), the address for invoices received rechnungseingang@example.com and for invoices sent rechnungsausgang@example.com, Receipts in copy to me unticked, Invoices in copy to me ticked, and the note what goes where" width="760"></p>

### The customer invoice written here

With either DATEV, feed-my-accounting writes the customer invoice itself — DATEV has no way to
write one. With sevDesk this card is off, sevDesk drafts it.

It is an e-invoice as Germany's e-invoice duty wants it between businesses: every company must
be able to receive one since 1 January 2025; from 2027 those with more than €800,000 turnover in
the year before must send them, from 2028 all — a PDF by mail no longer counts as an invoice then.
What is written here is ZUGFeRD (EN 16931) with its XRechnung inside, PDF/A-3, checked in CI by
KoSIT's validator and veraPDF.

<p align="center"><img src="docs/einvoice.png" alt="Write the invoice on the Invoice card, with made-up data: the month 12/2026 and Create draft; the draft for Acme GmbH, 01.11.2026 – 30.11.2026, 165 hours, 41,250.00 EUR net and 49,087.50 EUR gross, going to rechnung@acme.example, number 0001 when issued; View preview and Issue &amp; send" width="620"></p>

On the *Invoice* card, *Write the invoice*: *Create draft* fetches the month's hours (from Harvest or *Time tracking*) and
makes their work log, as before; the client is the one chosen on *Clients* (*The month's
invoice from Harvest*). The card shows the client, the period, the hours, net and gross, where it
goes and the number it would get. *View preview* opens the PDF with ENTWURF across it — no
number yet, no XRechnung: a draft is no invoice. Nothing goes out before **Issue & send**, and
that only after *Sure?*: the next number — the one set on *Clients* unless taken, else the one
after the highest in the storage and of those issued here — checked against the storage; the
invoice made and kept beside the configuration (`invoices/11_2026_Rechnung_0204.pdf` and its work
log); then mailed to the client, in copy to the company's address unless unticked (*Invoices in copy to me*), with the work log; to
DATEV as *Rechnungsausgang* — mailed to its address, or with the API uploaded; copied to the storage's folder for invoices and queued for
Paperless. Each way is ticked as it is done; one that failed shows with its error and *Send
again*, which sends it alone — nothing twice. With DATEV, the schedule shows no *Store invoices
from the mailbox* (sevDesk's copies; its entries are kept for sevDesk), and its invoice run —
*Customer invoices (current month)*, as with sevDesk — makes the month's draft here, with a push that it
is there (with sevDesk too, for a new draft there; *Settings › Notifications*, `harvest-invoice.draftPush`, shown with Pushover on); nothing is issued or sent by the schedule, and a month already invoiced gets no new draft from it — a second invoice for it never a press away. *Closing* expects no sevDesk draft.

<p align="center"><img src="docs/einvoice-pdf.png" alt="The invoice written here, a draft with made-up data: the logo at the top right, the sender's line, the address of Acme GmbH, the facts on the right — Rechnungs-Nr. ENTWURF, date, reference, period, the client's VAT ID, the contact — the position Beratung, 80 hours at 250 EUR, the sums with 19 % VAT, the terms, and the company in four columns at the foot" width="420"></p>

The invoice is an **e-invoice** as German businesses must send them: a PDF/A-3 with its
XRechnung inside (`xrechnung.xml`, UN/CEFACT CII, XRechnung 3.0 — ZUGFeRD / Factur-X with the
profile XRECHNUNG), in the look of the invoices sevDesk made, Open Sans embedded. The work log
goes along inside the XRechnung too, and in Liberation Sans (Helvetica's measures, SIL OFL)
embedded, so it can stand behind the invoice in one PDF/A-3. Every push checks a sample invoice
with made-up data in CI, alone and with its work log behind it:
the XRechnung by [KoSIT's validator](https://github.com/itplr-kosit/validator) with the official
XRechnung configuration, the PDF by [veraPDF](https://verapdf.org) as PDF/A-3b — neither needs
anything on the Pi.

**The signature** — *Settings › Company › Signature*, `company.signature` — is the mails' closing: the invoice mail's `{Signatur}`, and the tax adviser's if put in its text (its default has none). Placeholders from the company's fields: `{Ansprechpartner}`, `{Firma}`, `{Telefon}` (the mail's number, else the phone), `{Mobil}`, `{E-Mail}`, `{Web}`, `{Straße}`, `{PLZ}`, `{Ort}`, `{Registergericht}`, `{USt-IdNr}`, `{Steuernummer}`, `{Geschäftsführer}`, `{Bank}`, `{IBAN}`, `{BIC}`. A line whose placeholders are all empty goes; a paragraph with them, its heading — *Anschrift:* — too; a part in `[brackets]` goes if a placeholder in it is empty. Empty: sevDesk's, line by line; *Take the default to edit* puts it in the field to change.

The mail it goes to the customer with is set beneath, under *Mail to the customer*: subject and text, with `{Nr}` the number, `{Monat}` month and year, `{Betrag}` the gross sum, `{Kunde}`, `{Bestellung}` the order number, `{Firma}`, `{Ansprechpartner}` and `{Signatur}` — the signature of *Settings › Company* (see below); a part in `[brackets]` goes if a placeholder in it is empty. Empty: sevDesk's mail word for word. Attached as sevDesk sent it: one PDF named by the number — the invoice, the XRechnung inside, with its Zeitnachweis behind it, still a PDF/A-3 — and the Zeitnachweis once more on its own. DATEV's address for *Rechnungsausgang* gets the invoice alone; the storage keeps the two as two files.

```yaml
invoice-mail:
  subject: "Rechnung Nr. {Nr} von {Firma}[ zur Bestellung Nr. {Bestellung}]"
  text: |
    Sehr geehrte Damen und Herren,

    Im Anhang befindet sich eine PDF-Datei meiner Rechnung sowie des Zeitnachweises. Bei Überweisung geben Sie bitte die Rechnungsnummer an. Vielen Dank.

    {Signatur}
```

### Paperless

Beside the storage, or instead of it, the receipts mailed can go to [Paperless-ngx](https://docs.paperless-ngx.com) by its API: the sender as the correspondent (Amazon, Apple, a rule's name; none for the travel expenses), the day from the name as created (`…_17112026.pdf`, else Paperless reads it from the PDF), the title from the name (*Rechnung Amazon 17.11.2026*) and the tags for receipts — `Firma`, say, for a workflow there to give it its storage path. A tag or correspondent Paperless does not have yet is made. On *Settings › Storage › Paperless* or in `config.yaml` — *Paperless enabled* (`enabled`) switches it for the receipts and the customers' invoices alike:

```yaml
paperless:
  enabled: true
  url: "http://nas:8000"
  token: "..."                   # Paperless › My Profile › API Auth Token
  tags: [Firma]                  # the receipts'
  invoiceTags: [Firma, Rechnungen]   # the customers' invoices'
```

Paperless on a NAS that is off most of the time is fine: each receipt waits in `feed-my-accounting-paperless/` beside the configuration until Paperless takes it — tried right after sending and every ten minutes while the web interface runs. Not reaching Paperless never fails a run; the log says how many wait. What Paperless took is noted in `feed-my-accounting-paperless/uploaded`, by its SHA-256, and not queued again — and Paperless refuses a file it has already, so a receipt uploaded twice is still one document. The customers' invoices go there too: see [Invoices from the mailbox](#invoices-from-the-mailbox).

<p align="center"><img src="docs/storage.png" alt="Settings: Storage (rclone) with rclone enabled ticked, the remote icloud, the folders Belege/{YYYY}/{MM} and Rechnungen/{YYYY}, and beneath them ⚠ Connection expired. — the storage wants a new login; beneath, Paperless with Paperless enabled ticked, the address http://nas:8000, the API token saved, the tags for receipts and invoices" width="760"></p>

### Never twice, and the month's closing

What goes to sevDesk's Autobox is booked — twice if it comes twice. So every receipt mailed is noted in `feed-my-accounting-sent.json` beside the configuration: its name, its SHA-256, and what it is — the Amazon order and its invoice, the Apple order, the mail and attachment of a rule's receipt — Anthropic's, say. A run, scheduled or by hand, leaves out what was sent before, the same file or the same receipt fetched anew, and says so: *sent on 12.11.2026 11:37 already — not again*. Nothing new: no mail. The travel expenses, made anew each time, are left alone by the schedule once sent, filed by hand in the storage under their name, or marked private; sent by a press on *Travel* they go again — a correction — with a warning in the log. A receipt that should go again: the paper plane beside it on *Closing*, and the next run sends it.

<p align="center">
  <img src="docs/closing.png" alt="The Closing card for November 2026 with made-up receipts: a green tick, all sources done; source by source the receipts, each name a link to the file in the storage — travel expenses, the customer invoice 0203 marked Invoice sent beside its work log, Amazon, Apple, Vodafone, Anthropic, Strato, the tax adviser with nothing found — each with when, a paper plane and a no-entry sign; beneath, the tax adviser informed" width="760">
</p>

**Open a receipt**: each name on *Closing* is a link — the file is read from the storage by rclone, from its month's folder (the customer invoice and its work log from the folder for invoices), and shown in a tab of its own, to look at and save. Only what the ledger lists can be opened; without a storage the names are plain text. The customer invoice's row says *Rechnung versendet* once its copy came back from the mailbox, *Entwurf angelegt* while only the draft is there.

**Paid privately**: a receipt the company is not to book — an Anthropic invoice paid privately, found by the rule all the same — the red no-entry sign (⃠), last beside it on *Closing* marks it *privat*. It stays in the ledger, struck through as *privat – nicht gebucht*, so no run ever sends it again, from the mail or found in the storage, and its paper plane is gone until the mark is taken off — the sign is a green tick then, a click on it takes the mark off. It is left out of the tax adviser's zip, by its file or its name; a receipt still waiting for Paperless is taken out of the queue, one Paperless took already is moved to its trash — at once, or once the NAS answers. What went to sevDesk before is deleted there by hand, and the file in the storage too, if wanted.

**Filed by hand**: a receipt downloaded and booked by hand — an Amazon invoice fetched while there was time — and put in the storage as the others are, is not sent by the run either. Before sending, a run fetches the month's receipts from the storage and leaves out the same file, whatever its name; Apple's and Vodafone's also by their name, as their files differ each time they are made — Apple's carries the order's number, Vodafone's the month and contract. Amazon's not by name: the orders of a day are numbered as found. What it finds is noted in the ledger, on *Closing* as *von Hand abgelegt*; the paper plane sends it all the same. A storage that cannot be read — iCloud wanting a new code — stops nothing: the run warns that it could not look there and sends what the ledger has not seen sent, so nothing goes twice by the run itself; only a receipt filed by hand alone, never sent, could.

The ledger also notes, for each source and month, when a run last looked — finding nothing is an answer too. *Closing* shows a month from it, and on the closing day — the 5th by default, at 9:00 — the month before is looked over: with Pushover set up, the phone is told what is still *open*, a source the schedule runs that has neither sent nor looked: *Monatsabschluss November 2026 — Noch offen: Vodafone*. Nothing when it is complete. A scheduled run that fails is told at once, with its error; runs by hand are seen on the page.

**A month without**: the travel expenses are listed only for a month whose calendar on *Travel* has days away. A month without hours in Harvest needs no customer invoice: the schedule's run notes it as *keine Stunden* and it counts as done. A source that has nothing this month otherwise gets *Diesen Monat keine* beneath it while it is open: it counts as done then, is not pushed as missing, and the schedule makes no invoice draft for that month; *Doch erwartet* takes it back. A source the schedule does not run and with nothing for the month is not listed at all — Vodafone, with the phone at another provider; on *Receipts* its *enabled* tick hides it there as well.

**The tax adviser**: once a month is booked, *Inform tax adviser* on *Closing* mails him, as set on *Settings › Tax adviser* — to him, not to the Autobox; from the sender set there, else the one of *E-Mail*; answers to *Antwort an* if set; a copy (CC) and a blind copy (BCC) to the addresses set for them, if any. *Attach all receipts as zip*, shown with rclone used only, fetches the month's receipts from the storage first — in a folder for all, those whose name begins with the month, `11_2026_…`, the ones put there by hand too — and attaches them as `Belege_11_2026.zip`, offered for download with the run.

<p align="center"><img src="docs/advisor.png" alt="Settings › Tax adviser: Sender empty for the one of E-mail, To steuerberater@example.com, Subject empty for the default, Reply to, Copy (CC) to kanzlei@example.com, Blind copy (BCC) to oneself, and the text of the mail" width="760"></p>

**Pushover**: an application at [pushover.net/apps](https://pushover.net/apps) for its token, and the user key from pushover.net once logged in, on *Settings › Notifications*; *Send test* checks them.

---

## Module: travel-expense

Generates up to three PDF documents per month for German business travel expense reporting:

- **Kilometergelderstattung** — mileage reimbursement (distance × €0.30/km, one-way)
- **Verpflegungsmehraufwand** — meal allowance (€14.00 for trips 8h–24h)
- **Übernachtungspauschale** — the flat rate for each night of an overnight trip without a hotel invoice, see below

<p align="center">
  <img src="docs/travel.png" alt="The Travel card for December 2026 with fictional companies: each client in its own colour — an overnight trip to Miami for Globex Inc. from the 3rd to the 9th with a moon on each day, day trips to Acme GmbH and Initech GmbH, blocked vacation days and the Christmas week — the month's sums beneath, View PDFs and Send to sevDesk, then the assignments" width="760">
</p>

### How it works

1. Calculates workdays for the month (excluding weekends, German public holidays, blocked days, and optionally the Christmas/New Year week)
2. Gives the days of explicit **assignments** to their client, and the remaining workdays to the other clients in consecutive blocks of equal size
3. Generates formatted PDF documents with smart page breaks (blocks never split across pages)
4. Sends the PDFs via email as in-memory attachments (no files written to disk)

### PDF output

- `MM_YYYY_Reisekosten_Kilometergelderstattung.pdf`
- `MM_YYYY_Reisekosten_Verpflegungsmehraufwand.pdf`
- `MM_YYYY_Reisekosten_Uebernachtungspauschale.pdf` — only with nights at the flat rate

PDFs include a structured `Beleg-Nr.` (format: `RK-YYYY-MM-XXXX`) and are formatted for sevDesk OCR recognition. The selected employee (`staff.current`) is rendered prominently at the top as the Lieferant.

### Clients

Each client represents a destination:

<p align="center"><img src="docs/settings.png" alt="The Clients card with made-up data: on top the month's invoice from Harvest for Acme GmbH, the next number automatic, the Harvest token saved; beneath, the client Acme GmbH opened — its travel fields, Munich, 42 km, and its invoice fields: address, VAT ID, invoice to rechnung@acme.example, buyer reference and order number 4500012345, article 0102, Beratung with its text, 250 EUR an hour, 30 days — and Initech GmbH and Globex Inc. folded" width="620"></p>

| Field | Description |
|-------|-------------|
| `id` | Identifier shown in the document |
| `name` | Client name used as section header |
| `from` | Origin address (e.g. `"Stuttgart, Heimatbüro (Your Company GmbH)"`) |
| `to` | Destination address (e.g. `"München, Hauptstr. (Acme GmbH)"`) |
| `reason` | Purpose of the trip (e.g. `Projektarbeit`) |
| `distance` | One-way distance in kilometres; `0` for no mileage |
| `country` | ISO 3166 code of the client's country, default `DE`: its public holidays count (see below) |
| `province` | German state code for holiday calculation, for `DE` only (see below) |
| `street`, `zip`, `city`, `vatId` | The client's address and VAT ID, for the invoice |
| `email`, `cc` | Where the invoice written here goes, and in copy |
| `paymentDays` | Days to pay, 30 by default |

What is invoiced belongs to the client's **project** (`projects:`, on *Time tracking › Projects*): `orderRef`, `articleNo`, `item`, `itemText`, `rate` — order number, article number, the position's name and text beneath, net EUR per hour. How sevDesk's draft uses these, and the invoice written here: [The client's fields in sevDesk](#the-clients-fields-in-sevdesk).

When multiple clients are configured, the workdays are split into consecutive blocks, one per client: with 20 workdays and 2 clients, the first 10 go to one, the other 10 to the next. Mileage is calculated per client based on their distance.

### Assignments and overnight trips

<p align="center"><img src="docs/assignments.png" alt="Assignments and Blocked days on the Travel card: Globex Inc. from 3 to 9 December 2026 overnight in Miami, the form to add one beneath; three days of vacation blocked, and Christmas week off ticked" width="760"></p>

Both ways of splitting the days work together:

- **Equal distribution**: the clients in Europe without assignments share the remaining workdays in consecutive blocks of equal size, in the order they are listed — with two clients and 21 days, the first 11 to one, the other 10 to the next. A day in a client's block that is a public holiday of its own is off.
- **Outside Europe** (`US`, `CA`, `MX`, `BR`, `AR`, `JP`, `TH`, `NZ`, `ZA`): never in the equal distribution — going there and back every day is no way to travel. Such a client only gets the days of its assignments, overnight as a rule. Europe — Switzerland, Austria, France and so on — takes part: a long drive, but a day trip.
- **Assignments**: a date range given to one client explicitly. A client with assignments gets those days and no others; the remaining workdays are shared by the clients without any.
  - **Day trips** (`overnight: false`): the workdays in the range, each with the day rate and the drive there and back.
  - **Overnight** (`overnight: true`): every day of the range counts, weekends and holidays too — the first and last day at the travel day rate (An-/Abreisetag) with the drive to and from the airport or station, the days between at the full day rate, without mileage. A client without `distance` has no mileage at all; a month without driving sends only the Verpflegungsmehraufwand PDF.

Example: 3–9 December in Miami for Globex, overnight; every other workday with Acme. The calendar on the web interface shows the result before anything is sent.

### Meal allowance rates

Every client uses the **inland rates** under `mealRates`, unless it has rates of its own:

| Inland (`mealRates`) | Client | Day | Default |
|----------------------|--------|-----|---------|
| `day` | `mealDay` | day trip, more than 8 hours away | 14 € |
| `fullDay` | `mealFullDay` | a full day away, overnight trips | 28 € |
| `travelDay` | `mealTravelDay` | the day of arrival or departure of an overnight trip | 14 € |

The defaults are the German Verpflegungspauschalen by law. If the law changes, change `mealRates` — on the web interface under *Inland rates* — and every client without rates of its own follows. For trips abroad, set the BMF's Auslandspauschalen for the country on that client — the table has one rate for the day of arrival or departure *and* for a day of more than 8 hours away, so a client abroad with only one of `mealDay` and `mealTravelDay` uses it for both; only with neither does the inland rate apply, marked red in the calendar: the BMF's table in the [Lohnsteuer-Handbuch of the year](https://lsth.bundesfinanzministerium.de/lsth/2026/B-Anhaenge/Anhang-25/I/inhalt.html) — Miami, say, 65 € for 24 hours and 44 € for the day of arrival or departure. The web interface links the table where the rates are entered, for the year of the month shown — the year before's while the year's handbook is not out yet, in its first weeks — so the link needs no change from year to year.

### Countries

A client's day trips skip the public holidays of its country: in Germany those of its state (`province`), elsewhere the national ones. Known countries:

`DE` Deutschland · `AR` Argentinien · `AT` Österreich · `BE` Belgien · `BG` Bulgarien · `BR` Brasilien · `CA` Kanada · `CH` Schweiz · `CZ` Tschechien · `DK` Dänemark · `ES` Spanien · `FI` Finnland · `FR` Frankreich · `GB` Vereinigtes Königreich · `GR` Griechenland · `HR` Kroatien · `IE` Irland · `IS` Island · `IT` Italien · `JP` Japan · `LT` Litauen · `LU` Luxemburg · `LV` Lettland · `MX` Mexiko · `NL` Niederlande · `NO` Norwegen · `NZ` Neuseeland · `PL` Polen · `RO` Rumänien · `SE` Schweden · `SI` Slowenien · `SK` Slowakei · `TH` Thailand · `UA` Ukraine · `US` USA · `ZA` Südafrika

Abroad the German meal rates do not apply: give the client the country's rates. A run that has to fall back to a German rate for a client abroad says so in the log. Overnight trips count every day regardless of holidays.

### Province codes (Bundesland)

| Code | State (German) | State (English) |
|------|----------------|-----------------|
| BW | Baden-Württemberg | Baden-Württemberg |
| BY | Bayern | Bavaria |
| BE | Berlin | Berlin |
| BB | Brandenburg | Brandenburg |
| HB | Bremen | Bremen |
| HH | Hamburg | Hamburg |
| HE | Hessen | Hesse |
| MV | Mecklenburg-Vorpommern | Mecklenburg-Western Pomerania |
| NI | Niedersachsen | Lower Saxony |
| NW | Nordrhein-Westfalen | North Rhine-Westphalia |
| RP | Rheinland-Pfalz | Rhineland-Palatinate |
| SL | Saarland | Saarland |
| SN | Sachsen | Saxony |
| ST | Sachsen-Anhalt | Saxony-Anhalt |
| SH | Schleswig-Holstein | Schleswig-Holstein |
| TH | Thüringen | Thuringia |

Defaults to `BW` if omitted or invalid. Only used for `country: DE`.

### Excluded dates

- Weekends (Saturday, Sunday)
- German public holidays for the client's province
- Christmas/New Year week off when `christmasWeekOff: true` (the default):
  - December 24
  - December 27–31

  December 25–26 are already excluded as public holidays (Weihnachten). Set `christmasWeekOff: false` to only exclude public holidays.
- Blocked ranges under `blocked` — vacation, illness, training — on the web interface under *Blocked days*

A month without any travel day — all of it vacation, say — is logged as nothing to send, not an error, so `all` goes on with the other modules.

### Nights without a hotel invoice

Without a hotel invoice, the employer may pay a flat rate per night instead, tax free (Übernachtungspauschale): 20 € in Germany, abroad the BMF's rate for the place — Miami 256 €, in the same table as the meal rates. Every **overnight assignment** has a night on each of its days but the last: 3–9 December are six nights, from the 3rd to the 4th up to the 8th to the 9th, each in the month it starts in. The rate is the client's `lodging`, else the inland `lodgingRate` (default 20 €; abroad that is marked red, as with the meal rates). An assignment with `hotel: true` — on the web interface *Hotelrechnung* — has no flat rate: its hotel invoice is accounted on its own, not twice. With `nightFlight: true` — *Nachtflug* — the night before the day of arrival is spent on the plane, as on the way home from the USA: 3–9 December are five nights then, the last from the 7th to the 8th; the meals stay, the 8th a full day away. The nights come as a third PDF, *Übernachtungspauschale*, and show in the calendar, after a pixel bed, and in the totals.

### travel-expense config options

| Field | Description | Default |
|-------|-------------|---------|
| `christmasWeekOff` | Exclude Dec 24 and Dec 27–31 | `true` |
| `clients` | List of client/trip configurations | required |
| `mealRates` | Inland meal rates in EUR: `day`, `fullDay`, `travelDay` | 14 / 28 / 14 |
| `lodgingRate` | Inland flat rate for a night without a hotel invoice, in EUR | 20 |
| `clients[].lodging` | The client's flat rate for a night, in EUR; abroad the BMF's | `lodgingRate` |
| `clients[].mealDay`, `mealFullDay`, `mealTravelDay` | The client's own meal rates in EUR, see above | `mealRates` |
| `clients[].country` | ISO 3166 code: whose public holidays count | `DE` |
| `blocked` | Date ranges without travel: `from`, `to` (optional), `note` | — |
| `assignments` | Date ranges for one client: `client` (id or name), `from`, `to`, `overnight`, `hotel` (the nights have a hotel invoice: no flat rate), `nightFlight` (home through the night before arrival: no flat rate for it), `note` | — |

---

## On the phone

The web interface works on a phone as it is, and added to the home screen — Safari's *Share ›
Add to Home Screen*, Chrome's *Install app* — it opens as an app of its own: its icon, its name
*Buchhaltung*, full screen without the browser's bar. On a narrow screen the picture at the top
is smaller and the lists wrap; on *Receipts*, *Take a photo* photographs a receipt for the upload.
Reached from outside, it needs HTTPS and the login, as in the browser — see [Behind Caddy with HTTPS](#behind-caddy-with-https).

## Uploading a receipt

A receipt no module fetches — a hotel's invoice handed over at the desk, a shop's slip, a PDF
from a portal — is uploaded on *Receipts › Upload a receipt*: a PDF, or a photo (JPEG, PNG), put
on an A4 page of its own as a PDF — turned the way the phone was held, and made smaller when
larger than 2400 pixels; *From*, who issued it; its *Invoice date*. On a phone or tablet,
*Take a photo* opens the camera at once. *Send*, after
*Sure?*, sends it the ways the fetched receipts go:

- to the books — mailed to sevDesk's Autobox or DATEV's address for *Rechnungseingang*, or with
  DATEV's API uploaded —, in copy to me if ticked;
- named as the others, by who and when: `12_2026_Rechnung_Hotel-Adler_14122026.pdf`;
- copied to the storage's folder of its month, and queued for Paperless, if they are on — the
  storage not to be reached, the copy waits as the others do;
- noted in the ledger: the closing lists it under its issuer, and the same file never goes twice —
  a second upload of it is refused.
  Another receipt of the same issuer and day — two taxi rides — gets `_2` and so on in its name.

Without it, a receipt fetched nowhere had to go by hand to each place: put into sevDesk it is in
the books, but sevDesk gives it to neither the storage nor Paperless; filed in the storage by
hand it is only seen there — not sent again, but not sent to the books either.

A hotel's invoice for overnight trips: the nights of an assignment with `hotel` ticked count
without the flat rate for a night (see [Assignments and overnight trips](#assignments-and-overnight-trips));
the invoice itself is this upload.

## Module: mail-receipts

<p align="center"><img src="docs/rules.png" alt="Further invoices on Receipts with made-up senders: two senders proposed — a hoster of three months, a register's yearly fee of one — each with Take on as a rule and Ignore, Look for new senders now; beneath, the rules Anthropic, Steuerberater and Strato, each with its sender domains, the word in the subject and in the PDF's name" width="760"></p>

The PDF invoices of senders without a module of their own, by rules set up on *Receipts › Others* — no code for a new one. Each rule: a name, the sender's domains, and if need be what the subject and the PDF's name contain.

**Senders proposed**: with every *Fetch receipts – Others* of the schedule — or *Look for new senders now* — the same folders of every mailbox are looked through for the last six months, by each mail's envelope and structure only: every sender who sent a PDF and is not known yet is proposed (once is enough: a yearly invoice is one too), with its name, domain, months and a subject and PDF of its. Known are those with a rule (switched off too), those fetched otherwise — Amazon, Apple, Vodafone, sevDesk, Harvest — those ignored, and the mailboxes' own domains. *Take on as a rule* adds the rule — its name without the company form (and without what follows a *|*), its domain, and the invoice word all its subjects share, if one does (*Rechnung*, *Invoice* …); *Ignore* leaves it out for good (`mail-receipts.ignored`). Either is saved with *Save*, as every change.

1. Searches the folders in order, the inbox first and then *Rechnungen*, where receipts filed by hand are — in the main mailbox and then in each of `mail.mailboxes`; the same mail found twice counts once
2. Takes the month's mails of each rule — the current month's on the schedule, *Fetch receipts – Others*; any month's on the web interface — and their PDF attachments
3. Names each by the rule and the mail's date, as the other receipts are: `11_2026_Rechnung_Strato_03112026.pdf`; a second of the same day `…_2.pdf`
4. Sends each rule's in one email, *Deine PDF-Rechnungen von Strato* — those not sent before

PDFs only: a sender whose invoice is the mail itself, as Apple's, needs a module of its own.

**Anthropic** is such a rule since 1.25 — the module anthropic-invoice of before became one on the first start, its schedule entry *Fetch receipts – Others*: mails from `mail.anthropic.com, stripe.com` — Anthropic Ireland's come from Stripe — whose subject contains *Your receipt from Anthropic*, and of their two PDFs the one whose name contains *receipt*, not the invoice. `feed-my-accounting anthropic-invoice` runs mail-receipts.

| Field | Description | Default |
|-------|-------------|---------|
| `count` | The month's emails to scan at the most, in each folder | `1000` |
| `folders` | Folders to search, in this order | `INBOX`, `Rechnungen` |
| `rules[].name` | The sender, in the file names and the mail's subject | — |
| `rules[].from` | Sender domains, comma-separated | — |
| `rules[].subject` | The subject contains it, whatever the case; empty: any | — |
| `rules[].attachment` | The PDF's name contains it, whatever the case; empty: any PDF | — |
| `rules[].off` | Switched off: left out | `false` |

---

## Module: apple-invoice

Fetches Apple invoice emails from an IMAP inbox, converts their HTML body to PDF using headless Chrome, and sends all PDFs as attachments in a single email.

<p align="center"><img src="docs/receipts.png" alt="The Receipts card with made-up data, each source with its enabled tick: Apple with the month, View PDFs and Send to sevDesk; Amazon with Send to sevDesk, its last run failed for a code not entered, beneath it ⚠ Login expired." width="760"></p>

### How it works

1. Connects to the IMAP server and scans the last N recent emails of each folder, the inbox first and then *Rechnungen*, where invoices filed by hand are
2. Filters by subject, sender domain, and current month; the same invoice found in both folders counts once, the inbox's
3. Extracts the HTML body and converts each to an A4 PDF via headless Chrome
4. Embeds external images as base64 data URIs for reliable rendering
5. Names each PDF as `MM_YYYY_Rechnung_Apple_BESTELLNUMMER.pdf` using the order number extracted from the invoice HTML; falls back to subject-based naming if not found
6. Sends all PDFs as attachments in a single email

### apple-invoice config options

| Field | Description | Default |
|-------|-------------|---------|
| `filter.count` | The month's emails to scan at the most, in each folder — the IMAP server picks the month's, however full the folder | `1000` |
| `filter.from` | Sender domain to match | `apple.com` |
| `filter.subject` | Exact subject line to match | `Deine Rechnung von Apple` |
| `filter.folders` | Folders to search, in this order; the same invoice in two counts once | `INBOX`, `Rechnungen` |

The IMAP host and port are configured under the top-level `mail:` section.

---

## Module: amazon-invoice

Logs into an Amazon Business account on amazon.de via headless Chrome, downloads the invoices of the orders placed in a month — on a month's last day the current one, else the one before — and sends them as PDF attachments via email.

1. Opens the order history with the browser profile kept beside `config.yaml` (`feed-my-accounting-amazon-browser/`): still logged in from the last run, it goes on at once
2. Else it enters the email address from *Amazon settings* and hands the password page to the live view: *Passwort eintragen* types the stored one key by key, *Login* is clicked by hand, *Angemeldet bleiben* ticked. Amazon's **one-time code** — from the authenticator app or a text message — is typed in the web interface's live view, *Don't require a code on this device* ticked by the run first: the next runs need no code. A captcha, or a page it does not know, goes to the live view too.
3. Goes through the order history of that month's year, newest first, for the orders placed in it
4. Fetches each order's invoice PDFs from its invoice popover, as the page, with its cookies; an order with no invoice yet — a seller who has not uploaded one — is logged and skipped
5. Sends them in one email (*Amazon*), named `11_2026_Rechnung_Amazon_17112026.pdf` — the month, then the order's day — numbered `_2`, `_3` for more of the same day

Whether the next run will want someone is told without logging in — a login only to look would count against the account. Beneath Amazon's buttons on *Receipts*: *angemeldet* and the day of the last sign-in; and a red ⚠ while the last run stopped at the sign-in (*Code nötig.*, *Captcha nötig.*, *Anmeldung abgelehnt.*, …) or the profile holds the login's cookie no more (*Anmeldung abgelaufen.*) — what to do on hovering it, the ⚠ at Amazon's schedule entry too. What the last run met is kept in `feed-my-accounting-amazon-login.json`. The cookie's own expiry tells nothing: Amazon sets it a year ahead on every visit, and asks for a code again as it sees fit.

```yaml
amazon-invoice:
  username: "your-amazon-business-email@example.com"
  password: "your-amazon-password"
```

## Module: vodafone-invoice

Logs into the MeinVodafone portal via headless Chrome, downloads Mobilfunk and Kabel invoices, and sends them as PDF attachments via email.

### How it works

1. **Only what is missing:** a contract whose invoice of the month is in the books already — sent, or filed by hand in the storage — is not looked for; with Mobilfunk and Kabel both in, the run ends before the browser starts, no login. The schedule leaves such a run out of the runs to come (*next run*, *Schedule*), and on *Receipts › Vodafone* *Send to …* is off, saying both are in; with one in, the line says only the other is fetched.
1. Launches headless Chrome with bot-detection evasion (new headless mode, custom user agent, `navigator.webdriver` removed via CDP)
2. Opens MeinVodafone with the browser profile kept beside `config.yaml` (`feed-my-accounting-vodafone-browser/`): still logged in from the last run, it goes on at once. Else it logs in at a person's pace: a look at the page, the fields typed key by key with uneven gaps, *Eingeloggt bleiben* ticked — its overlay, *bis zu 180 Tage*, read and closed with its ×, as a person does — and a pause before *Login*. *Stay logged in (up to 180 days)* in *Receipts › Vodafone* (`stayLoggedIn`, default on) switched off: a fresh browser each run, nothing kept. A login MeinVodafone turns down stops the run with why: *username or password wrong*, or blocked for now after too many tries.
3. **Logging in by hand:** without a password stored, or when MeinVodafone neither lets it in nor says why — a captcha, as a rule — a run started in the web interface, by hand or on schedule, waits up to 10 minutes. A window opens on the page with the Vodafone page as the run sees it: used as the page itself — a click on the picture clicks there, the keyboard types into the field clicked (a phone's keyboard too, pasting as well), the mouse wheel scrolls; once you are logged in the run goes on by itself, the login kept for the next runs. *Lauf abbrechen* ends it.
4. Navigates to the invoice page of each contract still missing, Mobilfunk first, then Kabel
5. Downloads the invoice shown in the "Aktuelle Rechnung" block by intercepting the blob URL created by the browser — the current month's only: one not there yet is left for a later run
6. Sends the invoices found

### When to run

Run near the **end of the month** (around the 25th or later). Vodafone invoices are typically generated mid-month and may not be available earlier.

### PDF output

- `MM_YYYY_Rechnung_Vodafone_Mobilfunk.pdf`
- `MM_YYYY_Rechnung_Vodafone_Kabel.pdf`

### Adding contract types

Edit `contractTypes` in `vodafone-invoice/vodafone-invoice.go`:

```go
var contractTypes = map[string]string{
    "mobilfunk": "Mobilfunk",
    "kabel":     "Kabel",
    "dsl":       "DSL", // example
}
```

### vodafone-invoice config options

| Field | Description | Default |
|-------|-------------|---------|
| `username` | MeinVodafone login email | required |
| `password` | MeinVodafone password | required |

---

## Module: harvest-invoice

Reads a month's hours of a client from the [Harvest](https://www.getharvest.com/) API — or from *Time tracking* (below) — and creates a draft invoice (Entwurf) for them in sevDesk via browser automation — or, with *sevDesk (API)*, by sevDesk's API, no browser at all ([below](#with-sevdesks-api)). The month is the current one, or the one given on the web interface (`10/2026`).

<p align="center">
  <img src="docs/worklog.png" alt="A Zeitnachweis for November 2026 with made-up entries: the company's logo at the top right (here a made-up one), the period and its hours, and a table by day — Kunde Acme GmbH, Projekt with the times and notes beneath, Tätigkeit, Mitarbeiter Max Mustermann, Stunden" width="560">
</p>

<p align="center"><img src="docs/harvest.png" alt="From Harvest on the Invoice card: the month, Create from Harvest and Work log only; beneath, Manual entry opened — a work log PDF to drop in, Service from, Service to, Total hours and Create draft in sevDesk" width="760"></p>

### How it works

1. Reads the time entries of the client (`harvest.client`, else `sevdesk.clientName`) by the selected employee (`staff.current`, named as in Harvest; without one, everyone's) in the month from the Harvest API v2 and sums them — rounded hours, as Harvest's reports count them. Fewer hours than the days booked × 8, or a project of the month over its budget in Harvest, log a warning with the link to Harvest — a warning only, the run goes on
2. Makes the month's **work log**, laid out as Harvest's *Detailed time report*, in German — *Zeitnachweis*: the company's logo, sized and placed as sevDesk does on its invoices (or without one its name: `company.name`, else Harvest's account name), the period, its hours, the hours billable and not billed yet and what is left of the project's budget in hours in Harvest (*151,00 Stunden verbleibend*) — in red when less than a twelfth of the budget is left, a month's share (under 120 of 1440 hours); none left, *Keine Stunden verbleibend* in red. Hours beyond the budget are not billed: with 60 hours left before the month and 80 booked, *60,00 Stunden abrechenbar*, in red *20,00 Stunden nicht abrechenbar*, and the draft in sevDesk takes the 60 — as does the manual entry, from the work log dropped in. What a budget had left before the month is what Harvest has left now plus the month's own hours — then a table by day — Kunde, Projekt with the times and the note beneath, Tätigkeit, Mitarbeiter, Stunden — with the table's head on every page and the total and page number at its foot. The web interface offers it with the run
3. **Guard: `skipExisting`** — logs into sevDesk, navigates to the Rechnungen list via the menu, and checks if any invoice for the same client has a Rechnungsdatum within the month; skips if found (works for Entwurf, Offen, and Bezahlt invoices)
4. Logs into sevDesk and creates a new E-Rechnung draft with:
   - **Rechnungsdatum** pre-filled as today's date by sevDesk
   - **Leistungszeitraum** set to the whole month (e.g. 01.04.2026 - 30.04.2026)
   - **Referenznummer** and **Kundenreferenz** from config
   - **Product** selected via typeahead search (search term + article number)
   - **Menge** set to the total hours
5. Saves the invoice as draft — it is never sent to the client
6. Attaches the work log to the draft under *Dokumente hinzufügen*, as `0203_WorkLog.pdf` beside sevDesk's own `0203.pdf`, and saves it again: sevDesk binds it into the E-Rechnung, and it goes with the invoice's mail

### With sevDesk's API

With *sevDesk (API)* chosen under *Settings › Accounting*, steps 3 to 6 go by the API — no
browser, no login, no sevDesk password kept:

1. **Guard**: the client's invoices by the API — one whose service period starts in the month, or
   dated within it, of any status, and the run is skipped
2. **Draft**: the client's last invoice is the template — address, head and foot text (the order
   number as `[%REFNUMMER%]`), contact person, payment method and terms, tax — and the new one
   gets the article by its number with the month's hours as its quantity, the month as its
   service period, today's date, and the next number of sevDesk's number range in the header
   (*Rechnungs Nr. 0204*) — as sevDesk's own page gives a draft. sevDesk counts on only when an
   invoice is issued: a draft deleted leaves no gap. The client's first invoice is written by hand
3. **The work log** is not attached — sevDesk's API attaches nothing to an invoice. It is offered
   on the card and filed as always, named after the draft's number: attach it on sending from
   sevDesk. The copy of the sent invoice takes it apart again ([below](#invoices-from-the-mailbox))

### Hours from Time tracking instead of Harvest

[Harvest](https://www.getharvest.com/) is a time tracking service; with no Harvest account, book
the hours on *Time tracking* instead: *Settings › Time tracking*, *Built in*, for all clients
(`harvest-invoice.source: timesheet`). With *Harvest* chosen there, its API token is set beside it. The month's bookings by the current employee then make the same work log and the same invoice as
Harvest's hours — with sevDesk one per client and order number, see [Several clients and
projects](#several-clients-and-projects); with DATEV the invoice client's only:
date, from and to, client, `[number] project`, task, employee, note, hours. No Harvest token is
needed. Once the invoice is issued (or the draft made in sevDesk), the month's bookings are marked
invoiced and locked. A month without bookings counts as *no hours*, as with Harvest.

<p align="center"><img src="docs/times.png" alt="The timesheet under Time tracking, with made-up data: week 50 of 2026, the days Monday to Sunday with their hours, today picked; its bookings with Edit; over them the dialog New booking for Tuesday, 8 December — project [0042] Plattform-Migration, task Analyse, a note, 15:00 to 16:30 = 1:30, Cancel and Save" width="760"></p>

<p align="center"><img src="docs/projects.png" alt="A project opened under Time tracking › Projects, with made-up data: Acme GmbH, [0042] Plattform-Migration - 2026, 1 Sept to 31 Dec 2026 with 4 weeks left, order number 4500012345; total hours 570 of a 600-hour budget, invoiced 88,375 €, uninvoiced 54,125 €; the budget progress as a line rising week by week toward the dashed budget line; Tasks and Team, All time" width="760"></p>

<p align="center"><img src="docs/weeks.png" alt="The same project with Hours per week chosen instead of Budget progress, with made-up data: a bar for each week from September to December 2026, most between 35 and 40 hours" width="620"></p>

Getting started:

1. *Settings › Time tracking*: *Built in*. Save — the *Time tracking* tab shows from then on.
2. *Time tracking › Tasks*: the tasks you book on (Analysis, Meeting, …).
3. *Time tracking › Projects › + New project*: number and name (`[0042] Name` in the work log),
   client, time from and to, budget in hours, its tasks, and what the invoice says — item, text
   beneath, hourly rate, article and order number. Save.
4. *Time tracking › Timesheet*: *+ Track time* for each piece of work, *from* and *to*; *Lock the
   week* once it is done.
5. At the month's end the invoice as ever — *Create draft* (sevDesk) or *Issue & send* (DATEV), or
   the schedule's *Customer invoices (current month)*. The bookings taken are marked invoiced.

Back to Harvest: *Settings › Time tracking*, *Harvest*; the bookings stay, unused.

The bookings are kept beside the configuration in `feed-my-accounting-times.json`; the projects in
`config.yaml` (`projects:`, the tasks in `tasks:`). Switching from Harvest is done by hand under *Settings › Time tracking*, from the first month booked here. The *Time tracking* tab is shown only then.
What is invoiced — item, text, rate, article and order number — the client does not hold; it
keeps address, VAT ID, where the invoice goes and the payment terms. With the hours from Harvest
it is under *Invoice › Invoice details* (in the Harvest block; with DATEV beside *Write the
invoice*), and nothing of *Time tracking* is used. With the hours from *Time tracking* it belongs
to the project: a line per project, or with one project the invoice's one line; where the
month has no bookings to go by — *Manual entry* without a project chosen — the first project of
the client not archived. A config from
before has these on the client: they move to the invoice details and a project by themselves.
With sevDesk the article number picks sevDesk's article, and its price is sevDesk's.

### Several clients and projects

With sevDesk's API a month's hours make **an invoice per client and order number** — from *Time
tracking* or from Harvest alike, each with its own work log, each in the ledger and on the closing:

- Every client on *Clients* with hours in the month gets its own draft. A client in Harvest not
  on *Clients* gets none, and the run says so.
- Projects of one client under the same order number (the project's, else the client's) are
  lines of one invoice: a line per project, its hours, its article — its name beneath the
  article's text. From Harvest each line takes what its budget leaves billable.
- Projects with different order numbers are invoices of their own. sevDesk's duplicate check then
  goes by the order number too: an invoice of the month counts only for the order its internal
  note (*Interne Notiz*) names — the drafts made here have it there. An invoice written by hand
  for such a client wants the order number there too; one in the month without any is named in
  the log, and the draft made all the same.
- With sevDesk's web pages instead of its API it stays one invoice a month, for the client of
  *The month's invoice*: the pages find an invoice by client and month only, and take one line.
- A client on *The month's invoice* only by its sevDesk name, not on *Clients* — a configuration
  from before — keeps its one invoice of all its hours in Harvest.
- A Harvest project is matched to a project here by its code, else its name: that is where its
  order number and article come from. A project not matched takes the client's.
- *Work log only* makes one work log per invoice, named with its client and order number.

*Manual entry* has a choice of client and, with more than one, project: the draft takes the
project's article and order number. The invoice written here (with DATEV) stays one a month, for
the client of *The month's invoice*.

**In sevDesk**, for each client invoiced:

- **A contact** named as the client on *Clients* — case and spaces aside.
- **One invoice to it already.** The draft takes its address, texts, contact person and payment
  terms from the client's last invoice, so the first invoice to a new client is written by hand
  once; without one the run stops for that client and says so.
- **An article per price.** Each line takes its article by number from sevDesk — price, tax,
  unit and text are sevDesk's. Projects at the same price share the client's article and need
  none of their own; a project at another price, or with another text, needs its own article in
  sevDesk, its number on the project.

An example: Acme GmbH with order number 4500000001 on the client; its projects *Portal* (article
0102) and *App* (article 0103) without order numbers of their own, *Audit* with 4500000777; and
Globex Inc. with one project. In November that makes three drafts: Acme's with two lines, Portal
and App, each its hours at its article's price; Acme's Audit alone, under 4500000777; and Globex's
with one line.

### The client's fields in sevDesk

sevDesk keeps its own contacts and products: the draft is put together from those, and the
fields here only say which to take. The invoice written here (with DATEV) has no such store, so it
takes everything from them. Name, address, VAT ID, e-mail and payment days are the client's (on
*Clients*); item, text, rate, article and order number are the invoice details — on *Invoice ›
Invoice details* with the hours from Harvest, on the project with the hours from *Time tracking*.
*Client in Harvest* (on the invoice details) is the client's name in Harvest, if it differs.

| Field | sevDesk draft | Invoice written here |
|---|---|---|
| Name (`name`) | Typed into sevDesk's contact search (*Person oder Organisation*); the suggestion named exactly so is taken (case and spaces aside), else the one only that holds the name. None, or several alike: no draft, an error instead. sevDesk then fills in the address, VAT ID and terms of that contact. | The buyer's name |
| Address, VAT ID (`street`, `zip`, `city`, `vatId`) | not used — from sevDesk's contact | Buyer's address and VAT ID |
| Order number (`orderRef`) | Written into *Referenznummer* (as *Bestellung vom Käufer BT-13*) and into *Kundenreferenz* — what sevDesk needs for the E-Rechnung | BT-13, the order number, and BT-10, the buyer reference (Leitweg-ID) — one number, given per order; named in the invoice's text and the mail's subject |
| Item (`item`) | The search term typed into *Produkt suchen* | The position's name; empty: *Dienstleistung* |
| Article number (`articleNo`) | Picks the product among the suggestions: the one showing this number, else the first. Price, unit and text come from sevDesk's product. | The position's article number |
| Text beneath, rate, payment days (`itemText`, `rate`, `paymentDays`) | not used — from sevDesk's product and contact | The position's text, the net price per hour, the due date |
| E-mail, CC (`email`, `cc`) | not used — sevDesk sends the invoice itself | Where the invoice goes, and in copy |

The hours come from Harvest as *Menge*, the month as *Leistungszeitraum*. So in sevDesk the
contact and the product must exist and match: the name finds the contact, item and article
number find the product.

The Harvest API needs a personal access token from [id.getharvest.com/developers](https://id.getharvest.com/developers) — on every plan, the free one too. sevDesk is used through its web interface with headless Chrome — no sevDesk API token needed.

The work log is made before the sevDesk check, so it comes even when the draft exists already. It is named after the invoice it goes with, `10_2026_Rechnung_0202_Zeitnachweis.pdf`, its number read off sevDesk's Rechnungen list — the existing invoice's, or the new draft's once saved; without one found, and with *Work log only*, `10_2026_Rechnung_Zeitnachweis.pdf`. Uploaded again, it is read like Harvest's own report.

**Attached to the draft**: the draft there already gets the work log too, if it does not have one of that name — run again, it is left as it is; an invoice no longer a draft (*Offen*, *Bezahlt*) is not changed. Attaching failing — sevDesk's page changed, say — the draft stays and is noted, the run says *the draft is there, the work log not attached*: attach it by hand, or run again.

On the web interface, *Manual entry* creates the draft without the API: *Leistung von*, *Leistung bis* and *Stunden gesamt* typed in, or filled from a work log PDF dropped in — Harvest's report or one from here: the hours (`157,00 Hours`, `157,00 Stunden`) and the period (the first two dates as `dd.mm.yyyy`) — and correctable either way. The client is the one chosen — first the month's invoice client —, with a project chosen its article and order number; else `sevdesk.*` as for the run. The duplicate check the same. See [Several clients and projects](#several-clients-and-projects).

### harvest-invoice config options

| Field | Description | Default |
|-------|-------------|---------|
| `skipExisting` | Check sevDesk for an existing invoice with the same client and period before creating | `true` |
| `source` | Where the hours come from: empty, Harvest; `timesheet`, the bookings on *Time tracking* | Harvest |
| `clientId` | The client on *Clients* the month's invoice is for: its name, with the invoice details (`item`, `articleNo`, `orderRef`) and `harvest.client`, stands in for the `sevdesk.*` and `harvest.client` below | the client named as `sevdesk.clientName`, once |
| `harvest.token` | Personal access token for the Harvest API v2 | required |
| `harvest.accountId` | Harvest account to read | the token's Harvest account |
| `harvest.client` | The client's name in Harvest, if another (*Invoice › Invoice details*) | the client's name |
| `sevdesk.username` | sevDesk login email | required |
| `sevdesk.password` | sevDesk login password | required |
| `sevdesk.clientName` | Client in sevDesk | required |
| `sevdesk.productName` | Search term typed into the product field (e.g. "Acme Produkt") | required |
| `sevdesk.productNum` | Article number to select from the typeahead dropdown (e.g. "0102") | required |
| `sevdesk.referenceNum` | Kundenreferenz for E-Rechnung | — |

With a client chosen (`clientId`), the `sevdesk.clientName`, `productName`, `productNum`, `referenceNum` and `harvest.client` of before are no longer read: they were taken into that client's fields once, empty ones only.

### Safe to run again: duplicate prevention

harvest-invoice can run repeatedly without creating duplicate invoices: with **`skipExisting`** (default: `true`; *Settings › Accounting › sevDesk*, *No duplicate drafts*), before opening the invoice form, the module logs into sevDesk via headless Chrome, navigates to the Rechnungen list, and checks if any invoice for the same client has a Rechnungsdatum within the month. This covers all statuses (Entwurf, Offen, Bezahlt). If a match is found, the run is skipped: the first successful run creates the invoice, all later ones are no-ops. With sevDesk's API the check is the API's, and no login. Note that a draft made mid-month keeps the hours of that day — delete it, or correct the Menge, at the end of the month.

### Invoices from the mailbox

Sent from sevDesk with a copy to yourself, each invoice comes back: *Kopie von Rechnung Nr. 0203 von … zur Bestellung Nr. …*, from sevdesk.de, with `0203.pdf` and the work log — since sevDesk puts the work log attached to the draft into the invoice's PDF, behind it, in `0203.pdf` itself: taken apart again, from the page that begins *Zeitnachweis*, the invoice alone kept as an e-invoice with its `xrechnung.xml`. The job **invoice-mails** — *Store customer invoices* on the schedule, or *Store* on the Invoice card by month — takes them by rules, as mail-receipts does the further senders' receipts, a rule per customer: the sender's domains, what the subject contains — *Kopie von Rechnung*, or the customer's *Bestellung Nr.* to tell customers apart — and what the PDF's name contains, if anything. sevDesk changing its mail, the rule is changed on the card. Each invoice:

- comes with its work log either way: behind the invoice in one PDF, taken apart, or as a PDF of its own — named after the invoice, or by any name, known then by its first page (*Zeitnachweis 11/2026*) and given the number of the mail's one invoice; with two invoices in the mail such a work log is left out, said so
- is named after its number, `11_2026_Rechnung_0203.pdf`: the number the PDF's (`0203.pdf`, `RE-0203.pdf`), else the subject's (*Nr. 0203*); the month the work log's in the same mail, else the mail's — none found, it is left out, said so
- goes to the storage's *Folder for invoices*, if rclone is used, beside its work log — once: one of that name there stays as it is. The mail's work log goes there too, should it be missing
- goes to Paperless, if used: the rule's name — the customer — as correspondent, *Rechnung 0203 Acme GmbH* as title, the day of the mail as created, and the tags for invoices (`paperless.invoiceTags`, *Settings › Storage › Paperless*). Its work log too, as *Zeitnachweis zu Rechnung 0203 Acme GmbH*. Each once: a part taken from a PDF with both is known by that PDF
- shows on *Closing* under *Kundenrechnung*, beside the draft's work log — *Rechnung versendet* then, not *Entwurf angelegt*: noted in the ledger, once
- is mailed nowhere: the books have it from sevDesk

<p align="center"><img src="docs/invoicemails.png" alt="From the mailbox on the Invoice card: the month, View PDFs and Store — off here, with neither storage nor Paperless set up; beneath, the rules opened — Acme GmbH, sevdesk.de, Kopie von Rechnung — and the folders searched, INBOX" width="760"></p>

The schedule's run looks at the current month and the one before, an invoice sent on the first seen still; run daily, say `0 20 * * *`. The rules are on the card, behind *Regeln*:

```yaml
invoice-mails:
  folders: [INBOX]                 # default
  rules:
    - name: "Acme GmbH"            # the customer
      from: "sevdesk.de"
      subject: "Kopie von Rechnung"
```

### Notes

- Harvest's web sign in has an hCaptcha that turns an automated browser away — hence the API
- Chrome runs in headless mode with German locale (`de-DE`)
- Date fields are set via the native date picker components (uib-datepicker and daterangepicker) to ensure Angular model consistency

---

## DATEV (API, experimental)

> **Experimental:** never used in production. *DATEV (API)* was built and tried only against
> DATEV's sandbox (*Testumgebung*) — receipts uploaded, invoices written and validated — never
> with a real client: DATEV approves an app for real clients only after its onboarding, which
> costs. For DATEV without approval, take *DATEV (E-Mail)* above.

Offered only with *Settings › Advanced › Enable experimental features* ticked
(`experimental: true`), off by default. It works by DATEV's APIs, into DATEV Unternehmen online. The
receipts — Amazon, Apple, Vodafone, the others, the travel expenses — are uploaded to the
chosen client's *Belege online* (the API *accounting:documents*) as *Rechnungseingang*, each with
a note of where it came from; no mail goes to sevDesk then, there is no running both. As with
sevDesk, none goes twice: each is noted as sent once DATEV has taken it, so one failing leaves
the others done, and it alone goes again at the next run. DATEV has no API to write an invoice:
with DATEV — either way — feed-my-accounting writes the customer invoice itself — see [The customer invoice written here](#the-customer-invoice-written-here).

For the API, register an app in the [DATEV Developer Portal](https://developer.datev.de) under
your company's organisation, subscribe it to the APIs, and enter its client ID, secret and
redirect URI here — the redirect URI exactly as in the portal; `https://<this host>/api/datev/callback`
finishes the login by itself, any other (`http://localhost:…`) by pasting the address the
browser ends on after DATEV's login. *Testumgebung* uses the portal's sandbox: real clients only
once DATEV has approved the app. Then save, and *Bei DATEV anmelden*: the tax adviser with his
DATEV access, for all his clients. *Mandanten abrufen* lists the clients the login may work for;
*Wählen* picks the one the receipts go to, kept with *Speichern*. The API asked for is
`openid profile offline_access accounting:clients:read accounting:documents` unless set otherwise — the app must be
subscribed to *accounting:documents* in the portal. The token is kept in `feed-my-accounting-datev.json` beside
the configuration, readable by its owner only, and renewed by itself; *Abmelden* has DATEV
revoke it.

## Project structure

```
feed-my-accounting/
├── main.go                        # the web interface; --set-password
├── internal/
│   ├── config/                    # config.yaml: company, staff, mail, archive, modules, schedule
│   ├── jsonfile/                  # state files written whole: temp file, then renamed
│   ├── naming/                    # the file names' templates, read back the same way
│   ├── ledger/                    # every receipt sent or filed, once; a month's receipts
│   ├── logins/                    # Amazon's and Vodafone's logins noted
│   ├── notify/                    # Pushover
│   ├── paperless/                 # uploads to Paperless-ngx, waiting while it is off
│   ├── archive/                   # receipts copied to the storage with rclone
│   ├── invoices/                  # the customers' invoices from sevDesk's copies, invoice and work log apart
│   ├── modules/                   # each module run with its settings
│   ├── jobs/                      # one job at a time, its output kept; the built-in scheduler
│   ├── closing/                   # the month's books per source; the tax adviser's mail
│   ├── web/                       # the web interface: login, 2FA, the API, the live view
│   │   └── static/                # the page itself, embedded
│   ├── travelexpense/             # travel expenses: day plan, documents, PDF
│   ├── mailreceipts/              # receipts from mail by rules
│   ├── apple/                     # Apple invoices from mail, HTML to PDF
│   ├── amazon/                    # Amazon Business invoices, with the live view
│   ├── upload/                    # a receipt uploaded by hand: a photo made a PDF, sent the receipts' ways
│   ├── vodafone/                  # MeinVodafone invoices, browser automation
│   ├── harvest/                   # Harvest hours, the work log PDF, the sevDesk draft
│   ├── sevdesk/                   # sevDesk's API: receipts read and booked, the invoice's draft, recurring bookings
│   ├── einvoice/                  # the customer invoice: XRechnung (CII), PDF, PDF/A-3 hybrid
│   ├── billing/                   # with DATEV: the invoice drafted, issued and sent its ways (mail, API)
│   ├── datev/                     # DATEV's login (OIDC + PKCE), clients, Belege online upload
│   ├── browser/                   # headless Chrome, typing as a person, the live view, handover
│   ├── email/                     # SMTP sending, IMAP fetching
│   └── pdfdoc/                    # PDF basics: A4 pages, blocks never split
├── feed-my-accounting.service     # systemd unit for the web interface
├── config.yaml.example
└── go.mod
```

Each package of the first group uses only those above it; the modules below are used by `modules`, `jobs` and `web`.

## Changelog

See [CHANGELOG.md](CHANGELOG.md).

## License

Source-available under the [PolyForm Noncommercial License 1.0.0](LICENSE): free for private,
non-commercial use; **for a business — your own books as a freelancer too — a commercial license
is needed**, see [LICENSING.md](LICENSING.md) — bought on the
[website](https://rummeyer.github.io/feed-my-accounting/#license), paid through Stripe. Versions up to
1.38.1 were MIT and stay so.
