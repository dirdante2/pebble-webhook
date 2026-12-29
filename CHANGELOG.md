# Changelog

Every version gets a short list of what is new, changed or fixed. The web app shows these notes when it finds an update.

Version numbers X.Y.Z:
- **X** – breaking for database or app: needs a new database or is hard to roll back (e.g. migrations that change columns).
- **Y** – a new feature (e.g. appointments, multiple languages, theme choice with day/night mode).
- **Z** – all other UI changes and small bug fixes; safe to install or roll back at any time.

Own builds show X.Y.Z.A: **A** is a local build counter (one per deployed change, starting at 1 for every new X.Y.Z); it never appears in Git or releases, so one version can collect several changes.

## [5.4.0] - 2026-12-29

### Added
- Ring gestures: drag note, appointment, planning and action to "Hold", "Click + hold" or "Inactive"; with several the AI picks, preferring the upper ones (Account → Pebble app).

### Fixed
- Lists: checked items stay struck through in place until the configured time is up.
- Shipments: an AI instruction (e.g. "ready for pickup at …") now updates the shipment's status instead of turning the note into a list item.
- Shipments: a carrier mail without order number no longer stays a second entry once the shop reports its tracking number.
- Shipments: payment status mails now go to their order (or create it) and list the ordered items.
- Shipments: a mail about an already completed order no longer creates a second entry.
- Shipments: the title now follows when an order is split into several packages.

### Changed
- Shipments: item prices are kept in any currency, not only euro.
- Webhooks: configured senders may send ten times the calls per minute; unknown ones keep the limit.

## [5.3.0] - 2026-12-22

### Added
- Quick bar at the bottom of every page: up to three menu links with a counter for new entries.
- Quick bar settings (Account → Quick bar): three slots, tap a slot and fill it with +, drag to reorder, collapsible list of all menu links.

### Fixed
- Weak connection no longer shows "Offline" at once: reads retry up to 3 times with 20 s timeout.

### Changed
- Offline: retry every 10 s while the page is visible; notice with countdown, queued actions and "Try now".
- Shipments: finer groups (overdue/problem, ready for pickup, delivered, out for delivery, shipped, ordered) in history and order lists.
- Order lists show the same status badges as history, incl. "overdue".
- Recordings and planning rounds under 3 words are discarded as misfires; text in asterisks (e.g. *Music*) does not count.

## [5.2.0] - 2026-12-14

### Added
- Shipments: city of the delivery address as tag on the note (schema 12, existing shipments too); shown after list items.
- Category "Audiobook" (Hörbuch).

### Changed
- Mail inbox reads every mail; "Personal senders" (MAIL_SENDERS) and forwarded mails (Fwd:/WG:) are never dropped as ads.
- Changes by system, AI or MCP mark a note unread again and show it under "New" (schema 13, jobs.changed_at).
- New shipment status or delivery day marks the shipment new again.
- "New" shows only open entries.
- Card preview uses the cleaned text of the evaluation.

### Fixed
- Spoken notes with fewer than two words count as misfire, discarded without AI.

## [5.1.0] - 2026-12-01

### Added
- Attachments on notes: any file up to 25 MB (setting ANHANG_MAX_MB), stored encrypted like images.
- Note view lists attachments as links (open in new tab); page "Attachments" via the ⋯ menu with drop zone, rename, delete.
- MCP: anhaenge, anhang_lesen, anhang_hinzufuegen (Base64 or URL), anhang_bearbeiten, anhaenge_loeschen.
- MCP: notiz_bearbeiten, punkt_bearbeiten, punkt_hinzufuegen, punkte_loeschen, notiz_loeschen – no AI, answer shows stored values.

### Changed
- Attachments stay in the trash; files are deleted only when the note is deleted for good.

## [5.0.0] - 2026-12-01

### Changed
- Database schema 11: real foreign keys between all tables; "no reference" is NULL. Going back only via backup.
- Deleting a note, list or user removes its dependent rows in the database (items, appointments, shipments, logins).
- Startup check: foreign keys and list items of deleted notes.

### Fixed
- List item of a note deleted while the AI was still sorting stayed visible in its list.
- Planning with rounds in the trash could not be removed once its last visible round was gone.

## [4.11.0] - 2026-11-30

### New
- AI channels replace the fixed areas: transcription, low/medium/high effort, web research, decision, images; each prompt (AI call site) has a channel and can be remapped under Status → AI → Prompts.
- Prompt registry: every AI call site has a stable id, title and description; new admin page lists prompts per channel.
- Request log stores channel, prompt id and – for decision calls – the compact answer; technical details show every single request with time, channel, model, tokens and price.
- Cost page computes entirely from the request log: per channel, per prompt and per model, with daily totals per request time.
- Cost page redesigned: channel share bar, daily columns stacked by channel, bars per channel with expandable prompts, bars per model.
- Prompts page: prompts are cards with title and description, dragged onto a channel tab to remap; channel pages link straight to their prompts.
- OpenAI prices come from the official price list (fetched monthly, "Check" on the access fetches now); no more prices per entry.
- OpenAI costs count cached input tokens at the cache price; images are billed by tokens (text input, image output).
- Statistics: second switch "Send AI tokens and models" (default on) – sent with every statistics report: requests and tokens of the last day, 7 and 30 days per model and channel; no dates, no costs, no providers, no content.
- Statistics page: AI models of all installations as one card per channel (1 day / 1 week / 1 month) – requests as one share bar, cost per request per model from cheapest to most expensive installation with the average and this installation marked; same model counted together across providers, fixed color per model; only visible to installations that send AI data themselves.
- pebble-admin computes the price per request from the OpenRouter catalog (daily).
- OpenAI model choice: GPT-6.2 Sol, GPT-6.2 Astra, GPT Image 2.6 Flare/Sunburst, Whisper.
- Webhooks: any number of incoming webhooks per user (User → Webhooks) – kinds shipments, note, Pebble app.
- Webhooks: shipments from other services with fixed parcel ids, links and delivery photo; AI assigns only in doubt.
- Shipments: mail, MCP and webhooks never create the same shipment twice.
- Pebble app uses the common webhook address `/api/v1/webhooks`; the old address keeps working and shows a hint.
- Shipments: more states – label created, delayed, delivery attempt, returning, cancelled.
- Shipment notes get tags from the mail analysis (purpose, project, occasion).
- Mail check recognises advertising and newsletters; they are not imported.
- Discarded advertising mails listed under E-Mail for 7 days (temporary cache only) and can be imported anyway.
- Optional features switchable for the whole installation (Status → Configuration → Features): shipments with mail inbox, actions with agent.
- Setup wizard: new step "Features"; new installations start with optional features off.

### Fixed
- Note detail showed "Recording and transcript" twice.

### Changed
- Webhook shipments: an already done shipment of the same order is matched, no duplicate.
- Webhook shipments: long item titles are shortened by AI (remembered per title).
- Delivery photo shown above the note text, cropped; tap opens it full size.
- Webhook order events update the existing shipment of the order, never a second one.
- Item images of shipments shown cropped (2-column grid), tap opens full size.
- Webhook: only images of the shipment's own items are added (no images of other packages).
- Webhook: an entry assigned to an existing shipment by AI is removed afterwards (no note per event).
- Webhook: duplicate delivery photos are skipped (content hash).
- Shipments (webhook, mail, MCP import): filled fields stay (items, prices, address, facts); only empty ones are filled, status changes.
- One delivery photo per shipment; extra ones are removed.
- Webhook shipments: status time is the carrier's time; an event without it only fills a shipment without status.
- Ring usage: recording time chart opens per day by default.
- Statistics page: "Advanced" is now "What data is sent"; settings collapsed while both switches are on.
- Technical details of notes and plannings as tables with short labels; AI requests with time, prompt, model, tokens, $ and total.
- Background AI calls (shipment details, agent titles and explanations, backfills, sorting) are now tied to their note and appear in its technical details.
- Migration from 4.10: short-title entries become "low effort", analysis becomes "medium effort", "high effort" starts as a copy of analysis (own monthly limit), mail entries attach inactive to "low effort"; KI_BEREICHE stays untouched for downgrades.
- Note: changes made to the old area setting after a downgrade are ignored once KI_CHANNELS exists.

## [4.10.0] - 2026-11-29

### New
- New note type "Action": the AI recognises dictated server tasks and an agent on your own server (`pebble-webhook agent`) carries them out, live log in the note.
- Action approvals: restarts, updates and changes wait for Approve/Deny in the note; push channel "Agent". Commands the fixed rules don't know are checked by the decision model – read-only ones run without approval.
- Decision model recognises commands and hands them straight to the agent, without the AI evaluation; the short title follows after the agent's result.
- Action note: result and open approvals on top, execution log collapsed below the text.
- User → Agent (every user): pair with a 6-digit code, settings (environment, limits, commands allowed without approval), actions of the last 7 days; execution logs are deleted after 7 days (result stays on the note).
- Installer: `install.sh --agent ADDRESS CODE` installs and pairs only the agent (`pebble-agent.service`).
- MCP `sendungen_melden`: optional product photos from the email (`bilder`), saved as images in the note.

### Changed
- Model suggestions moved to the area page, comparing current and suggested model side by side (price, context, ratings).
- Model choice: sort by quality, price or a metric; the top matching model is marked "Automatic" and is what the template suggests.
- Filter and sorting are saved as template right away and re-checked (no extra switch).
- Price filter reversed: left all models, right only the cheapest.

### Fixed
- Links in note text and transcript are clickable and shortened to the host name.

## [4.9.0] - 2026-11-28

### New
- Every recovery code field shows the date of the valid code.
- New-address sign-in: account name first, then the code field with its date.
- Failed recovery-code sign-ins (with account names) show up for admins on the status page.
- Restoring a backup on a new install asks only for the system key code; the page compares the address with the backup's.
- Docker: encryption keys in their own volume `/keys` (compose: `pebble-keys`); old `/config/keys` move there on start once mounted, otherwise a status warning.
- Clear warning wherever a recovery or system code is shown: without it data or backups cannot be restored.
- Recordings stored by source: `audio/pebble/…` (ring) and `audio/app/…` (web app), then type, year and month.
- Recording file names start with the recording time to the second (`YYYYMMDD-HHMMSS_<id>…`); existing files are renamed on start.
- E-mail inbox per user (IMAP, read only): mails become notes; optional list of allowed senders (empty = all).
- User settings tab "E-mail": connection window (IMAP receive, SMTP send for later), connection test, allowed senders.
- Shipments: order, shipping and delivery mails of any shop or carrier become parcels with their latest status.
- Shipments as a tab in the history (open/done via the history toggle), tracking link per carrier, detail and edit page.
- Every shipment article is a list item in group "Orders", one list per shop; ticking all items marks the shipment done.
- Partial deliveries split into separate parcels; unclear mails change no status.
- Mail pipeline: AI area "Read e-mail" (cheap model, falls back to short title) extracts the facts; decision model checks for manipulation and classifies order vs. note; then the main evaluation.
- Suspicious mails are held until released; suspicious passages can be removed; the AI gets a warning.
- Technical details show the decision model's answers and the e-mail check.
- MCP tools `sendungen` (read) and `sendungen_melden` (create/update parcels, e.g. from any mailbox an agent reads).
- Push channel "Shipments": delivered, ready for pickup, problem, delayed.
- Shipments: unit price per item (MCP, mails, edit page).
- `sendungen_melden`: field `details` (links, total, address, pickup …) as text; AI turns it into key facts and links of the note.
- Tracking link from the details when carrier/number give none.
- AI model filter (ratings, new price slider) can be saved as template per entry; weekly check suggests a better fitting model.
- Model suggestions with Apply/Dismiss on the entry page, badge on the area page, push channel "AI models" (admins).

### Changed
- Key facts: label column only as wide as the longest label; a shipment's data is part of its note's key facts (no second table).
- Shipments tab grouped by status: delivered, shipped, ordered, then done.
- Shipment status chip coloured by status; red "overdue" when the expected day passed without a new status.
- A shipment is a normal note (type "Shipment"): shown under "All", detail with technical details, done and trash like any note.
- Follow-up mails attach to their shipment's note and are listed there instead of in the history.
- Shipment list items carry the note number and start with the current status.
- Type-specific fields live in own tables linked to the note: appointments (`appointments`), shipments (`shipments`).
- Every note has a fixed type column (`art`: note, appointment, shipment, planning); history tabs and counters filter on it.

### Fixed
- History index covers follow-up mails and type: counters and neighbours read only the index (neighbours 280 → 37 ms on 39k entries).
- Open appointments are read from the appointment table first (26 → 4 ms).
- Search index rebuilds completely after many changes instead of deleting row by row (startup with 15k new notes: minutes → seconds).
- Shipment backfill at startup only touches shipments without a note.

## [4.8.1] - 2026-11-28

### Changed
- Statistics: report after start, switching on or channel change only 4–8 min later and only if something changed.
- Statistics: first switch-on sends right away.
- Statistics hint names what you get: statistics of all installations, OpenRouter model ratings.
- Automatic update: default time random between 01:00 and 05:00.
- Default language English (German browser: German); existing installations keep German.
- Setup output of installer, log and CLI in English.
- Docker: `OPENROUTER_API_KEY` from the environment sets up OpenRouter in the setup wizard.
- README and docs shorter, with English UI names.

### Fixed
- New version or update channel did not reach the admin statistics after a quick restart.

## [4.8.0] - 2026-11-28

### New
- Decision step before the evaluation: a decision model (OpenRouter) classifies each note as appointment or note and its content (film, series, …); confident answers are fixed input for the evaluation.
- Decision model also picks the list of a note (evaluation then sees only that list), sorts closed plannings and old notes into existing lists, and assigns planning rounds – without the large AI request when confident.
- AI costs: share of the decision model shown under “What for”.
- AI costs: “What for” splits note evaluation from planning research (both were shown as research).
- OpenRouter: model choice per area from OpenRouter's own catalogue – five models across the price range, offline search (up to 10 matches), prices, context size and privacy.
- OpenRouter: privacy switch shows only models without data retention and enforces it on requests.
- AI entries: reasoning per entry (default, off, low, medium, high), only for models that can reason.
- OpenRouter catalogue is fetched once when connecting and stored locally (retry at most every 24 h if missing).
- OpenRouter model choice shows ratings from Artificial Analysis (intelligence, speed, Elo, error rate) – only with statistics on, refreshed at most every 24 h.
- OpenRouter model choice lists only rated models when ratings exist for the area (the chosen model always stays).

### Changed
- AI areas: editing an entry opens its own page instead of a dialog.
- AI areas: the provider's own web search is always used; the switch is gone.
- Model cards: price tier as $ to $$$ and a shield for no data retention, always in the same place.

### Fixed
- Same item twice (e.g. same film): new note stays under notes, marked “Duplicate” with a link to the original.
- Old notes whose items were silently dropped as duplicates get marked by `notizen-einsortieren` (also when the AI is unavailable).
- New evaluation after answers, transcript edit or re-transcription no longer leaves old items in group lists.
- New evaluation keeps a list chosen by hand and ticks of unchanged items.
- AI prompt names the list a note is in now, not an outdated one.
- Visible notes for list entries without items and for more than 20 items (no longer silent).
- Note keeps the AI's original type (`art_ki`).

## [4.7.0] - 2026-11-27

### New
- Statistics page: "Advanced" shows the JSON that is sent, with a comment per field.
- Setup wizard in 6 steps with progress bar and summary; rarely needed settings under "Advanced", notifications use defaults.
- Setup: AI providers and areas right in the wizard; Whisper large-v3-turbo as default.
- Setup: choose one shared key (single admin) or a separate system key (several admins); codes shown after the passkey.
- New recovery code re-encrypts all own data with a new key, with progress bar.
- Own page "Account": passkeys, connected apps, calendar feed, API tokens and recovery code in one place.
- Any number of named API tokens, one per app or script.
- Sidebar footer: no header; name with gear leads to Account settings, red sign-out button beside it; version and donate link in one line; usage bar highlights as a link.
- Account settings with tabs Overview, Pebble app, Push, Calendar, Theme; Status keeps only its own tabs.
- "Connect app" guided per app (Claude, ChatGPT, Claude Code, scripts); tokens are created right there and filled into commands.
- OpenRouter as recommended AI provider: connect your account instead of an API key; covers evaluation, web search, images and transcription.
- New AI providers xAI Grok, Google Gemini and Meta Muse with their own web search, images and transcription.
- Prices optional for the new providers; OpenRouter and Grok report their costs themselves.

### Fixed
- Setup: switching to English no longer reloads in German.
- File pickers match the app design.
- Setup: after saving it goes straight to the first passkey and then to the recovery code (no longer back to the start page).

### Changed
- Pebble test events only confirm the connection: no entry, no recording, no evaluation; a card on every page shows the latest test until confirmed.
- Breaking: all external addresses versioned under /api/v1/ (Pebble webhook /api/v1/pebble/hook, calendar /api/v1/calendar/…, MCP /api/v1/mcp, OAuth /api/v1/oauth/…); the old addresses no longer exist.
- Settings: on/off and choice options with self-explanatory names; token header fixed, no longer editable.
- Images and reasoning effort no longer limited to OpenAI.

## [4.6.1] - 2026-11-27

### New
- Ring edit: "Already used (min)" next to capacity; counts towards usage and statistics.

### Changed
- All input fields share one style (text, number, email, date, select).
- Statistics send the version without channel suffix and the chosen update channel.

## [4.6.0] - 2026-11-27

### New
- Ring edit: "Set inactive" with reason (lost, defective, battery empty, other) and "Set active".
- Question to set an unused ring inactive after 14 days while another ring is in use.
- Ring usage page: multi-coloured bar (notes, plannings, misfires, deleted) with matching cards; hold and click + hold as cards.
- Ring usage page links to the ring lifetime of all installations.
- Statistics page shows the ring lifetime of all installations (cached for 6 hours) with your own rings, only while this installation sends.
- Statistics are sent once at start and when switched on (at most hourly), including inactive rings with reason and date.
- Anonymous monthly statistics (app version, app ID, hash and usage of active rings), switched by admins for the whole installation.
- Send feedback: comment or bug report from the status page, with app version and optional email for a reply.
- First setup without a link: "Set up" on the start page within 5 minutes after the start.
- `/admin` leads admins to an operator's own admin page (`ADMIN_LINK`).

### Changed
- Inactive rings no longer warn or send push notifications.
- Menu link "Usage" is always visible, also without an active ring.
- An inactive ring that sends a recording again becomes active automatically.
- Sign-in page accepts a return path (`?weiter=`).
- Service worker serves the app shell only for app pages.
- Statistics and feedback are sent encrypted for the receiver.
- Setup wizard and first passkey no longer print a link.
- New installations transcribe locally with Whisper; recordings stay on the server.
- README: local Whisper, own AI providers and encrypted storage.
- Docs: device code has 6 digits (was described as 4).

### Fixed
- Installer: downloaded release is stored in the local cache again.

## [4.5.0] - 2026-11-26

### New
- Ring recognised by the identifier in the delivery; no ring header needed, several rings side by side.
- Ring description (e.g. its colour); card when the Pebble app was updated.
- Term list for speech recognition (names, own terms, favourites always sent); AI suggests new terms.
- Cost view: all AI requests from the log by provider and purpose, including local transcription.
- Option "Capture deliveries": raw deliveries of the Pebble app for analysis.
- Several different things in one note: the AI asks whether to split; on "yes" each becomes its own note, the original goes to the trash.

### Changed
- Setting "Header for the ring ID" removed.
- Key facts belong to the note only; list items carry none (database column removed, existing facts moved to their notes).
- A film, book etc. is always its own note with one list item; existing collections are split into one note per item.
- Recordings from the ring are never split.
- A note may hold several list items for the sub-steps of a task.

### Fixed
- Key facts no longer show twice on notes sorted into a list.

## [4.4.1] - 2026-11-25

### Fixed
- Release build: checksum check of the transcription engine works with BusyBox.

## [4.4.0] - 2026-11-25

### New
- Status → AI: providers as a list (OpenAI, OpenAI-compatible services, local models like Ollama, SearXNG), any number, each with its own name.
- AI areas (transcription, short titles, evaluation, web research, images) each with an ordered list of providers; drag to reorder or to "Inactive".
- Fallback: if a provider fails or reaches its monthly cost limit, the next one takes over.
- Web search per entry: provider's own search and/or SearXNG.
- OpenAI: fixed model choice per area with approximate prices.
- Local transcription with Whisper on the server, optionally with cloud fallback.
- New address: passkeys for a new domain via recovery code or one-time code from the admin.
- Setup with backup: upload a backup and enter recovery codes instead of a fresh setup.

### Changed
- Saving AI settings applies immediately without restart; a new Whisper model loads in the background, transcriptions wait meanwhile.
- API keys in backups are encrypted with a system key that never leaves the server.
- Releases are signed; the installer only installs signed releases.
- Docker base images pinned by digest.

### Fixed
- Webhook: only audio types accepted for recordings.
- MCP: note contents marked as data for the model.

## [4.3.0] - 2026-11-25

### New
- Status → Connected apps: button "Connect an app" with address and steps for Claude, ChatGPT and Claude Code.
- Ring usage: recording time per day, week or month.

### Changed
- Ring page renamed to "Ring usage"; card "My data" on top (only active entries sent by the ring).
- Ring usage: misfires and deleted as small tiles; "Swap ring" always at the bottom of the screen.
- Status: "Received" card moved to Ring usage.

### Removed
- Status: adding trailers to older film and series notes.

## [4.2.0] - 2026-11-24

### New
- Docker: `PUID`/`PGID` (default 1000:1000); folders, also bind-mounted ones, get that owner, then the app drops root.
- Docker: own paths directly under `/` allowed (e.g. `/media`).
- `docker/compose.yaml` and Docker Hub page from `docker/README.md`.
- Docker: restore and upload backups in the app (restart, data swapped before start, current state backed up first).
- Docker: backup before update on the first start of a new version, then migration.
- Command `wiederherstellen` (Docker): list backups or mark one for the next start, also when the app no longer starts.

### Changed
- Docker: fixed image tag is only `X.Y.Z`, no channel suffix.
- Docker mode is fixed in the image (no environment variable).
- Docker: setup wizard and settings without automatic update.

## [4.1.0] - 2026-11-24

### New
- Docker image on Docker Hub per release (amd64, arm64) with fixed and moving channel tags.
- Docker: update page shows the `docker pull` command; install, restore and auto-update off.
- API keys (`OPENAI_API_KEY`, `YOUTUBE_API_KEY`) from the environment win over the app and are locked there.
- Command `healthcheck` (Docker HEALTHCHECK).
- Status → Notifications: channels on/off per user (AI questions, errors, saved entries, appointments, ring, updates).
- Push for every failed note and Joplin transfer (channel errors); push for saved notes (off by default).
- Push when an update is available (admins, once per version).

### Changed
- Installer: old API keys in `/etc/pebble-webhook/env` commented out once (already in the database).

## [4.0.1] - 2026-11-24

### New
- Every page: card for every user when a storage location is at least 90 % full (only the fullest).
- Status → Storage (admin): pie charts for data and media by user with list, largest first.

### Changed
- Status → Storage: collapsed shows own storage, app versions and backups (for every user) plus full or unreadable ones; two columns; recordings and images as "Your media".
- Status → Storage: own storage bar shows own use (accent) and the rest of the mount in use (grey); full: whole bar red.
- Status → Storage: header shows everything the app uses; free space hidden for own storage when expanded.

### Fixed
- Charts: pie charts no longer squashed (CSS class clash).

## [4.0.0] - 2026-11-24

### New
- Notes and plannings: charts (bar, horizontal, stacked, line, pie, flow), tables, images (AI-generated or from the web) and YouTube trailers in the text; plannings prefer images and charts.
- Films and series: trailer in app language, English as fallback (YouTube API key or AI web search).
- Images stored encrypted per user, loaded on demand, kept offline for at most 7 days.
- Status: "Add 5" trailers to older film and series notes.
- Settings: YouTube API key, image model, image generation on/off, image price.
- New note from a group or list page: modal shows "Recorded in group/list" (removable with ×); sent to the AI as a sorting hint.
- CLI `verzeichnisse`: create folders and set owner/modes (runs before every start).

### Changed
- Media folder MEDIA_DIR/<id>/audio|bilder replaces AUDIO_DIR/<id>; recordings move on start.
- Backup format 3: recordings and images under medien/; format 2 backups still restorable.
- Docs: own mounts recommended for users/, media and backups (1 GB each).
- Sidebar: personal settings on top, admin items (updates, backups, users) in own group "System".

### Fixed
- Start and install: folders (DATA_DIR/users, MEDIA_DIR, BACKUP_DIR, KEY_DIR) get owner pebble and modes; service refuses to start if one is not writable.
- Installer: restore and rollback work when DATA_DIR/users is a mount of its own.
- Status → Storage: free space per storage location from its own file system.
- AI instructions and answers: relative dates ("tomorrow") count from when they were given, not from the recording; shown with timestamp.

## [3.1.0] - 2026-11-24

### New
- Backups page: delete a single backup (trash button).
- Backups page: "delete all but the 10 newest".
- CLI `aufnahmen-verschluesseln`: encrypt and move recordings until 2.x at once.

### Changed
- Status → Storage: clean-up keeps the 10 newest backups instead of the last 7 days.

## [3.0.0] - 2026-11-24

### New
- Multiple users (prepared): user 1 is admin; roles admin/user; admins manage updates, backups, system settings and users.
- Every user sees only own data, settings, devices, tokens, calendar and MCP connections – admins included.
- Own encrypted database per user (`users/<id>/daten.db`, Adiantum) and encrypted recordings (`AUDIO_DIR/<id>/…enc`).
- Keys per user in `/etc/pebble-webhook/keys` (never in backups); recovery code to reopen data on a new server.
- Setup wizard asks for your name; menu says "Hello <name>"; welcome page shows the recovery code once.
- Users page (admin): invite link, role, lock, delete; only usage numbers, never content.
- Personal settings (language, Pebble gestures, Joplin, display and memory values) apply instantly without restart.
- Status → Access and security: own API token, new recovery code.
- CLI: `nutzer-anlegen`, `schluessel-wiederherstellen`; `PEBBLE_NUTZER=<id>` for per-user commands.
- One input window for new note, AI instruction and planning answer: type or record.
- System card on the status page (admin): OS, CPU, RAM, load, this service, top processes.

### Changed
- Database driver ncruces/go-sqlite3 (still without cgo).
- `pebble.db` moves to `system.db` + `users/1/daten.db` on update; old file kept as `pebble.db.vor-3.0`.
- Backups format 2: system database plus encrypted user data; only encrypted recordings.
- Pebble app token, API token and calendar link belong to a user (Pebble app needs no new setup).
- Webhook, API token, MCP and calendar link resolve the user from their token.
- Recordings until 2.x get encrypted and moved 24 h after the update.

## [2.3.0] - 2026-11-24

### Changed
- Database driver ncruces/go-sqlite3 (without cgo); database format unchanged.
- Installer prepares the update to 3.0: key folder `/etc/pebble-webhook/keys`, backup and rollback of the new data layout.
- Installer runs `pebble-webhook vorbereiten` with the service stopped, without the health-check time limit.

## [2.2.0] - 2026-11-23

### New
- Record notes in the web app: "+" button next to the search, up to 60 s, queued offline; not counted as ring usage.
- Web recordings named `<id>-web`; reimport keeps them as web recordings.
- Notes in context: AI sees notes from the last minutes and links follow-ups to the same list.
- AI can search earlier notes itself (several searches at once, limited output).
- Tag filter on lists, group pages and single lists.
- MCP: import entries as text (`notizen_importieren`), the AI sorts them.
- MCP: list overview (`listen_struktur`), re-evaluate notes (`notizen_anreichern`).
- MCP: tidy up lists and groups (`listen_aufraeumen`), proposal first, execute after consent.
- Films and series: title with year, "Zu sehen bei" (streaming or buy link), director and cast on history cards.

### Changed
- List overview: at most 10 items per list, "Load 10 more".
- Single list: no per-item menu; move items via the note's "Change list".
- "Change list": lists grouped by group, collapsible, with search field.
- Sidebar counters and groups refresh on every change.
- "Deselect all" in the tag filter closes the dialog.
- AI instructions shown collapsed at the bottom of a note.

### Fixed
- Sidebar showed outdated counts and groups until History or Lists was opened.

## [2.1.0] - 2026-11-23

### New
- AI instruction per note: own page with free text, the AI re-evaluates the note (e.g. split into two items).
- API: create notes from external sources by token (`POST /api/eintraege`), with known ids (`GET /api/eintraege/extern`).
- Notes from Joplin feedback are sorted by the AI like dictations; source shown as "Joplin".

### Changed
- README title: Pebble Index Webapp.
- Title button on detail pages in accent colour.

## [2.0.0] - 2026-11-23

### New
- Database schema version: migrations run in order at start, also across skipped versions.
- History: toggle "only open ↔ all" at the end of the tab bar, for all history tabs (default only open).
- History: swipe hint below the list.
- Search on the server: all words must match, text/title before tags, newest first, endless loading.
- Search: match shown per word; search kept on back; words highlighted on the detail page.
- Backups: upload an archive and restore it directly (only the exact download format).
- Status → Storage: database and cached app versions separate; delete backups older than 7 days and old app versions.

### Changed
- Going back to an older version only without database changes in between, otherwise via a backup; versions before 2.0.0 are no longer offered.
- History: one group per day under "Recent"; endless loading instead of "Show all"; counters include unloaded entries.
- History loads new entries first, then 10, then 50 per scroll.
- Update card: versions side by side; "View changes" and "Confirm" side by side.
- Lists page loads open and recently done items; past ones on demand.
- Faster with 10k+ entries: indexes, full-text search index, aggregated tags.

### Fixed
- Hiding done entries no longer shows more entries than showing all.

## [1.37.0] - 2026-11-22

### New
- Status → Inputs: words per recording (last 30 days) as a bar from min to max with the average marked.

### Changed
- "Support me" button (Ko-fi style) in the menu and at the end of the status page opens Ko-fi in a sheet.
- "App updated" card lists the changes of every version since the last confirmed one.
- History: done entries show only header and title (greyed, not struck through).
- History: last 24 h only the time, older "21.11, 18:53"; the time stays top right.
- History: number of planning rounds as a counter next to the type badge.

## [1.36.0] - 2026-11-22

### New
- Ko-fi link in the menu and at the end of the status page; link from `FUNDING.yml` of the update source.

## [1.35.1] - 2026-11-22

### Changed
- Releases: a push no longer builds a nightly; one build per push via `deploy/release.sh`.

## [1.35.0] - 2026-11-22

### New
- Calendar subscription: secret iCal link with all appointments (Status → Kalender-Abo).
- Ring page: counters for misfires and deleted recordings.

### Changed
- beta also offers stable, nightly offers beta and stable.
- App manifest in English and German, picked by device language.
- `deploy/deploy.sh` only counts A up; X.Y.Z is set by hand.

## [1.34.0] - 2026-11-22

### New
- Ring usage: every recording is counted per ring (length, kind, gesture), also after deletion.
- Hints and push at 60/80/95/100 % of the ring capacity (default 12 h); "+30 min" at 100 %.
- Ring ID `#12345` via header `X-Ring-ID`; hint and "Apply ring swap" when it changes.
- Ring page: usage, recording time per month, forecast, rings compared.
- README: hardware note and ring usage.

### Fixed
- "App updated" card shows the changes right there.
- A list whose last item was just ticked off stays active for a while.

### Changed
- One version per channel: tags `vX.Y.Z-stable|beta|nightly`.
- Update page shows when each release was published.
- Own builds show `X.Y.Z.A` (local counter).
- A release from the same commit as the running version never counts as newer.

## [1.33.9] - 2026-11-22

### Changed
- "App updated" card is confirmed once for all devices.

## [1.33.8] - 2026-11-22

### Changed
- Backups have their own menu item (`/status/backups`).

## [1.33.7] - 2026-11-22

### Fixed
- Menu update icon follows the chosen channel again.

## [1.33.6] - 2026-11-22

### New
- Update page: "New version available" card with changes and install button.

## [1.33.5] - 2026-11-22

### Changed
- Stable tags are named `vX.Y.Z-stable`.

## [1.33.4] - 2026-11-22

### Changed
- Docs: install command with `--channel stable`.

## [1.33.3] - 2026-11-22

### New
- Moving GitHub releases `stable`, `beta`, `nightly`; installer option `--channel`.

## [1.33.2] - 2026-11-22

### Fixed
- Own builds: every later release of the chosen channel counts as newer.

## [1.33.1] - 2026-11-22

### Changed
- Versions shown as X.Y.Z with a channel badge; release titles "X.Y.Z stable|beta|nightly".

## [1.33.0] - 2026-11-22

### New
- Card "App updated" (old → new) on every page until confirmed.

### Changed
- Update icon only when the running channel has a newer release.

## [1.32.0] - 2026-11-22

### New
- Offline first: script, styles and icons come from the service worker cache of the installed version; a new version is fetched once in the background and loads on the next page change.
- Lists, status, memory, costs, trash and tags show the stored state at once and refresh it from the network afterwards.
- The app opens without waiting for the server when the device was signed in before.

### Changed
- Less traffic: JSON answers carry an ETag (unchanged data = "304" without body) and are gzip-compressed; static files are pre-compressed.
- Recordings stay in the browser cache for 30 days after playing; they still load only when played.

## [1.31.13] - 2026-11-22

### Changed
- Status page: entries and storage cards separate their title from the content with a line.

## [1.31.12] - 2026-11-22

### Changed
- Status page: the storage card has a title "Storage" with the total size used, like the entries card.

## [1.31.11] - 2026-11-22

### Changed
- Status page: storage as one collapsed card – data, recordings and backups each with size used and a bar; tapping it shows path and free/total per location. Heading "Storage" removed.

## [1.31.10] - 2026-11-22

### Changed
- Status page: the entries card is collapsed by default – total, recordings and only what needs attention (in progress, failed; hidden when zero). Tapping it opens a ring chart of notes, appointments and planning rounds with a legend, plus plannings, recordings and web answers.

## [1.31.9] - 2026-11-22

### Changed
- Status page: the entries card shows the recordings (number, average size and length, total length) at the top and the counts as small tiles; in progress and failed are coloured when not zero.

## [1.31.8] - 2026-11-22

### Changed
- Status page: entries as a card – notes and planning rounds, with recording / text answers from the web app / text only from the Pebble app, in progress and failed.
- Storage card of the recordings: number of files, average size and length, total length (length read from the m4a files once and kept in memory).

## [1.31.7] - 2026-11-22

### Changed
- Status page, storage: free/total right-aligned in the path line; explanatory line removed.

## [1.31.6] - 2026-11-22

### Changed
- Empty recordings (no speech recognised) are deleted for good after `EMPTY_RETENTION_HOURS` (default 1 h) again.
- Entries that failed for good are never deleted automatically (setting `FAILED_RETENTION_HOURS` removed): fix the cause, then restart them; delete only by hand.

## [1.31.5] - 2026-11-22

### Changed
- Recordings are kept: no more deletion after a number of days (setting `AUDIO_RETENTION_DAYS` removed). A recording is only deleted together with its entry when the trash deletes it for good.
- Empty recordings and entries that failed for good go to the trash after their period instead of being deleted at once; their recording stays until the trash period ends.

## [1.31.4] - 2026-11-22

### New
- Status page: storage per location (data, recordings, backups) with path, space used by the app, and free/total of the file system as a bar.

### Changed
- Daily cleanup also removes leftovers of interrupted backups (`.snapshot-*`, `.*.tmp` older than a day) and empty month folders in the audio folder.

## [1.31.3] - 2026-11-22

### New
- Backups list: number of backups and the total space they use above the list (old backup folders counted with their program).

## [1.31.2] - 2026-11-22

### Changed
- Backups list: date (without year in the current year) and reason on one line; "before update" shortened to "Update".

## [1.31.1] - 2026-11-22

### Changed
- Backups list: download and restore as icon buttons, size right-aligned next to them; channel and version, date and reason each on their own line.

### Fixed
- The restore button also triggered the app's back navigation (shared `data-zurueck` attribute).

## [1.31.0] - 2026-11-22

### New
- Recordings are stored by kind: `AUDIO_DIR/diktat/…` for notes, `AUDIO_DIR/planung/…` for planning rounds. On start existing recordings are moved there and the paths in the database follow the files (also after restoring an older backup).
- Importing recordings without entry keeps their kind: notes are evaluated first; planning rounds wait until all imported notes are through, then run one round without questions, and the AI assigns them to a planning.

## [1.30.0] - 2026-11-22

### New
- Recordings without entry: on start, daily and when the status page opens, the app compares the files in the audio folder with the database (path and file name, no reading of the files). Unknown recordings – e.g. after restoring an older backup – are listed on the status page as errors, with a red counter at *Status* in the menu and a red dot on the menu button.
- *Import* (one or all) creates a new entry per recording with the file time as received time; it is transcribed and evaluated by the AI like a new recording.

### Changed
- Recordings are deleted after the retention time only once their entry is done or has failed for good.

## [1.29.0] - 2026-11-22

### New
- Backups: every backup is one archive in `BACKUP_DIR` (start value in `/etc/pebble-webhook/env`, default `/srv/pebble-backup`) with the database including all settings, the start values, version and channel – optionally the recordings.
- Scheduled full backup: daily, weekly (Mondays) or monthly (on the 1st) at a chosen time, kept for a chosen number of days (default daily 03:00, 30 days, without recordings; `BACKUP_SCHEDULE`, `BACKUP_TIME`, `BACKUP_RETENTION_DAYS`, `BACKUP_AUDIO`). "Back up now" and download on the Backups tab.
- Restoring a backup brings back data and settings and installs the version it was made with from its channel (own builds: data only).

### Changed
- Backups before updates are archives in the same format (database, settings, version, channel); the program is no longer copied – it can be downloaded again. They stay 30 days. Old backup folders remain restorable until they expire.
- The health-check rollback after an update uses a copy kept only for that run.

## [1.28.1] - 2026-11-22

### New
- Safer updates: after installing, the installer waits up to 30 s for the service to answer /healthz. If it does not, it goes back to the version that ran before – program and database from the backup – and reports "rolled back" on the update page.
- The service refuses to start on a damaged database (SQLite quick_check), which triggers that rollback after an update.

### Fixed
- Editing a setting from the update page (time of the automatic update) returns to the update page after saving or cancelling.

## [1.28.0] - 2026-11-22

### New
- Automatic update: once a day at a chosen time (default 04:00) the newest version of the update channel is installed if it is newer than the running one; a backup is taken first. Switched on or off on the update page (default on), the time is set under Configuration (`AUTO_UPDATE`, `AUTO_UPDATE_TIME`). The page shows the last run.

## [1.27.11] - 2026-11-22

### New
- Downloaded releases stay on the server (DATA_DIR/releases); switching back to one does not download it again (checksums are still verified). The update page marks them "lokal". Releases unused for 30 days are deleted, like backups.

## [1.27.10] - 2026-11-22

### Changed
- Updates: the cache keeps the last 20 releases per channel; older ones are dropped. The page shows 3, "Mehr" shows the rest of the chosen channel.

## [1.27.9] - 2026-11-22

### Changed
- Updates: the newest version of a channel is labelled "latest"; "new" only marks versions released later than the installed one (compared by date, since channel numbers are independent). Channel buttons show an arrow icon when that channel has something newer.
- The channel badge stands left of the version (installed version and backups).

## [1.27.8] - 2026-11-22

### Changed
- Updates and backups are two tabs on the update page.
- The installed version shows its channel (stable, beta, nightly, or local for own builds); a version counts as installed only if number and channel match. Coming from another channel, the newest version of the chosen one is marked "neueste" with a hint instead of "neu".

## [1.27.7] - 2026-11-22

### Fixed
- A backup holds only the live database files (no stray old copies).

## [1.27.6] - 2026-11-22

### Changed
- "Frühere Stände" is now "Backups": one per update or version switch, with version, channel (stable/beta/nightly, or local for own builds) and date, newest first.
- Backups older than 30 days are deleted automatically (daily, and by the installer); the newest one always stays.

## [1.27.5] - 2026-11-22

### Changed
- Update page rebuilt: installed version on top, channel as a button group, only the last 3 versions of the chosen channel as compact rows, earlier states below. Change lists open on demand in a sheet ("Änderungen") with a link to the full list on GitHub; no more long logs on the page.

## [1.27.4] - 2026-11-22

### New
- Updates: the last 3 versions of every channel (the chosen one first, the others folded).
- "Frühere Stände": go back to program and database as they were before an update; the current state is backed up first. The installer now saves the program next to the database backup (older backups hold only the database).

## [1.27.3] - 2026-11-22

### Fixed
- Update source defaults to the project repository; before, the update check was off unless the setting was saved once, so no releases showed up.
- Updates: versions of a channel are ordered by release date, not by number – channels are independent (a stable can have a higher number than a nightly). The newest one of the channel is offered unless it is installed; every other version of the channel can be installed.

### Changed
- Releases are cached in the database; only the background check (every 4 hours) or "Jetzt prüfen" asks GitHub.
- "Frühere Änderungen" shows the last 10 versions with a link to the full list on GitHub.

## [1.27.2] - 2026-11-21

### Fixed
- Updates: the page lists all versions of the chosen channel, newest first, separate from the installed one; every version can be installed (back to 1.14.0).
- Switching channel (e.g. nightly → stable) offers the newest version of the new channel, even if its number is lower than the installed one.
- Pre-release builds (e.g. 1.26.1-nightly.N) show the change list of their version.

## [1.27.1] - 2026-11-21

### Fixed
- English: appointment times no longer show a stray space before the full stop; the menu says "Appointments" (the filter bar keeps the short "Dates").

### Changed
- README and screenshots in English.

## [1.27.0] - 2026-11-21

### New
- Language setting German/English (`LANGUAGE`): chosen in the setup wizard (preset from the browser language, switches the wizard at once) and under Status → Configuration.
- English covers the web app, server messages, push notifications, MCP answers and tool descriptions, Joplin note headings, date formats, and what the AI writes; transcription follows the language. Existing entries stay as they are.

## [1.26.1] - 2026-11-21

### Fixed
- Detail page: with three main actions (e.g. a planning with open questions) the first one spans the full width; button labels no longer break mid-word.

### Changed
- Screenshots in the README and docs (demo data).

## [1.26.0] - 2026-11-21

### New
- Update page: "Frühere Änderungen" lists the changes of earlier versions. On nightly every single version (CHANGELOG.md); on beta and stable the summarised release notes (new RELEASES.md: only what lasts since the previous beta/stable, written when a release is tagged).
- Release workflow: beta and stable tags take their notes from RELEASES.md (required), nightly builds from the CHANGELOG.md section of their version.

## [1.25.1] - 2026-11-21

### Changed
- Reschedule window easier on phones: large date and time fields (tapping opens the system picker), ‹ › for one day or 15 minutes, quick picks (Heute, Morgen, +1 Woche; 07:00 … 18:00), weekday shown next to the date.

## [1.25.0] - 2026-11-21

### New
- Appointments can be rescheduled: second button "Verschieben" on the detail page opens a window with date, time and "ganztägig". The new time becomes the appointment, the old one is kept as a note ("Verschoben am …; vorher: …"); the reminder keeps its lead time and comes again, a confirmed or missed appointment is open again.

## [1.24.4] - 2026-11-21

### Changed
- Planning detail page: two main actions side by side, "Antworten" and "Schließen" (a closed planning shows "Wieder öffnen").

## [1.24.3] - 2026-11-21

### Fixed
- "⋯" sheet: focus on the sheet itself, really without highlighting the first entry.

## [1.24.2] - 2026-11-21

### Fixed
- The "⋯" sheet no longer highlights its first entry when it opens.

## [1.24.1] - 2026-11-21

### Changed
- Detail page of a note or planning tidied up: the number sits larger in the breadcrumb next to a "⋯" button; the title adapts its size to its length; below it only date, time and tags. One large main action (Erledigt, Antworten …), everything else (Teilen, Kopieren, Wortlaut, Liste, Tags, Papierkorb) in a sheet from the "⋯" button. List badge, type badge and "fertig" are gone; recording and transcript are collapsed.

## [1.24.0] - 2026-11-21

### New
- MCP tools beyond lists: `termine` (appointments with date, time and place; next N days or also past ones), `notizen_suchen` (full-text search in all notes, appointments and plannings) and `notiz_lesen` (any note or planning by its number).

## [1.23.0] - 2026-11-21

### New
- OAuth for the MCP server: Claude, ChatGPT and other apps connect as a connector with just the address `/mcp`; you approve them on a page of the web app (passkey sign-in). Status lists the connected apps; "Trennen" revokes access.

## [1.22.6] - 2026-11-21

### Fixed
- Listen: "Ohne Gruppe" lines up with the other group titles (space where the pencil icon sits).

## [1.22.5] - 2026-11-21

### Fixed
- Space for the scroll bar is always reserved (page and menu), so the layout no longer shifts when content gets long enough to scroll.

## [1.22.4] - 2026-11-21

### Changed
- Listen: group titles are buttons (open the group), with a pencil icon to edit and more space between groups.

## [1.22.3] - 2026-11-21

### Changed
- Breadcrumbs are large tap targets; the first one has a back arrow.
- Group page: pencil icon left of the group title to edit it; expanding or collapsing the open items is a large icon on the right of the title (also on Listen).

## [1.22.2] - 2026-11-21

### Fixed
- Breadcrumb of a note opened from a list shows the list number (L9).

## [1.22.1] - 2026-11-21

### Changed
- Breadcrumbs instead of back buttons: "Listen › Gruppe › Liste › #Nr" on a note or planning opened from a list, "Verlauf › #Nr" otherwise.
- A list group opens as its own sub-page (/listen/gruppe/…, in the menu too) with "Listen › Gruppe" on top instead of being a filter.

## [1.22.0] - 2026-11-21

### New
- MCP server at `/mcp` (Bearer API token): read lists and items, read an item in full, tick items off or re-open them – from Claude, OpenAI and other MCP clients.
- List items can be ticked off one by one: a note with several items gets ids #59.1, #59.2 …; the machine API returns them as `ref`.

## [1.21.4] - 2026-11-21

### Changed
- README and documentation brought up to date (menu, status tabs, Joplin, configuration with explanations and validation, themes, "new" across devices).

## [1.21.3] - 2026-11-21

### Changed
- "Last seen" is shared by all devices (stored on the server): what was already new on the phone is not new again on the desktop days later.

## [1.21.2] - 2026-11-21

### Changed
- An entry that has been opened is never marked as new (history, menu counters, list dots).
- History tabs on the page only show filters with open entries ("Alles" and the selected one always stay); the menu still lists all filters.

## [1.21.1] - 2026-11-21

### Fixed
- Tabs wrap into two rows up to 640 px width, so "Planungen" is readable on larger phones too.

## [1.21.0] - 2026-11-21

### New
- Joplin switch (aktiv/inaktiv) in the configuration; when active, Status has a "Joplin" tab to set up the connection and test it before saving.

### Changed
- On narrow screens the tabs of history and status wrap into two rows.
- Every save checks the values: number ranges, valid addresses (public address only https://host without path or invalid characters), IP of the reverse proxy, header and model names, update source. Invalid values are rejected with a message instead of breaking the service.

## [1.20.5] - 2026-11-21

### Changed
- Konfiguration: each value has a "?" (short explanation below it) and a pencil to change just that value; the page for editing all values at once is gone.
- Every setting has a short explanation.

## [1.20.4] - 2026-11-21

### Changed
- "New" now means: received after your last action of the previous visit (every tap, key press or page change stores its time; a new visit after a pause or a login takes that time as "last seen"). Before, it was the start of the previous visit.

## [1.20.3] - 2026-11-21

### Changed
- Lists: open items added since the previous visit get a muted yellow dot on the right, left of their number.

## [1.20.2] - 2026-11-21

### Changed
- History counters (tabs and menu) count only open entries; all tabs and menu items are always shown and clickable, done entries stay visible in the view.
- Empty views say "Keine Einträge vorhanden."

## [1.20.1] - 2026-11-21

### Fixed
- History filter counts use the time window of their own filter: "Planungen" no longer shows 0 (and disappears) while that view has entries.

## [1.20.0] - 2026-11-21

### New
- Status → Theme: day/night mode (automatic, light, dark) and colour palettes (blue, green, violet, amber, graphite) or a custom colour.
- Theme page previews the 3 latest entries and the button styles.
- Menu footer with the version and a theme icon stays at the bottom; "Abmelden" is the last menu item.
- Chosen per device; a new device takes over the last chosen appearance when it is opened for the first time.

## [1.19.7] - 2026-11-21

### Fixed
- History filters without entries (counter 0) are greyed out in the menu and not clickable; before, they jumped back to "Alles".

## [1.19.6] - 2026-11-21

### Changed
- On wide screens (from 1100 px) the menu stays visible on the left; the menu button is only used on narrow screens.
- Header in one row: menu button and search bar; on desktop the search bar sits centred.

## [1.19.5] - 2026-11-21

### Changed
- Menu: the list groups also show the muted yellow badge for open items added since the previous visit.

## [1.19.4] - 2026-11-21

### Changed
- Menu: a muted yellow badge next to each history filter counts the entries that are new since the previous visit.

## [1.19.3] - 2026-11-21

### Fixed
- The second gesture is called "Klick + Halten" (as in the Pebble app), not "Doppelklick + Halten".

## [1.19.2] - 2026-11-21

### Changed
- "Abmelden" button at the bottom of the menu, next to the version.

## [1.19.1] - 2026-11-21

### Changed
- Status has tabs: Übersicht, Pebble-App, Konfiguration (each its own page); Pebble-App left the menu.

## [1.19.0] - 2026-11-21

### New
- Add a device with a 4-digit code instead of a long link: the code is shown under Status → "Weiteres Gerät hinzufügen", is valid for at most 5 minutes and only while that page stays open; the new device enters it on the login page ("Mit Code hinzufügen"); at most one attempt every 5 seconds, the button counts down.
- Tapping a tag on the Tags page opens the history filtered to that tag.

### Changed
- Status page: short stats on top, then notifications, devices and the configuration (values collapsed, "Konfiguration bearbeiten").
- Pebble app is its own menu item again; "Konfiguration" is no longer a menu item.

## [1.18.0] - 2026-11-21

### New
- Einstellungen → Tags: every tag with its number of entries; deleting removes it from all notes and plannings (also in Joplin).
- The installed version is shown at the bottom of the menu.

### Changed
- Status page tidied up: Pebble app setup is part of it (values collapsible), the settings summary is gone; Konfiguration moved to the end of the menu.

## [1.17.1] - 2026-11-21

### Changed
- Menu: counters on the right of every sub-page (entries, open list items, memory suggestions, trash); Listen shows the 5 most recent groups plus "Ohne Gruppe".
- Update page shows the installed version with its change notes.

## [1.17.0] - 2026-11-21

### Changed
- Menu button (☰) on the left instead of the tab bar: Verlauf, Listen and Einstellungen with their sub-pages (history filters, list groups, status, settings, updates, memory, AI costs, trash, Pebble app).
- A dot on the menu button shows an available update or open memory suggestions.

### Removed
- Sub-tab bar on the status pages (now in the menu).

## [1.16.1] - 2026-11-21

### Fixed
- Update icon visible on the active "Status" button; long tab names in the status bar are shortened at the end.

## [1.16.0] - 2026-11-21

### New
- The service checks for updates in the background every 4 hours; an icon on "Status" and a card on the status page announce a new version.
- Switch the update channel with a dropdown on the update page (applies immediately).

### Changed
- Only releases of the active channel are offered (beta shows only betas, nightly only nightlies).

## [1.15.1] - 2026-11-21

### Fixed
- Update page: newer versions below the newest were offered as rollback.

## [1.15.0] - 2026-11-21

### New
- Update channels: stable (long-term), beta (new features, not mature yet), nightly (every change, untested); chosen in the settings.
- Roll back to any older release from the update page (down to 1.14.0).
- The database is backed up before every update or rollback (newest 5 kept).
- Releases are built by GitHub Actions: nightly on every push, beta and stable from tags.

## [1.14.0] - 2026-11-21

### New
- Setup wizard on first start: all settings are entered in the browser, prefilled with defaults; webhook token and signing secret are generated.
- Status → Einstellungen: view and edit every setting in the web app; the service restarts itself after saving.
- Update check under Status → Updates: shows newer releases with their change notes and installs them with one click.
- `install.sh`: installs or updates on Debian/Ubuntu with systemd (release download with checksum check, or build from source).

### Changed
- Settings live in the database; the env file only keeps `LISTEN`, `DATA_DIR` and `AUDIO_DIR`. An existing env file is imported once on the first start.

## [1.13.1] - 2026-11-21

### New
- Tag filter filters live while tags are tapped; tags that never occur together with the selection are greyed out.
- Active tag filter is shown above the history with a one-tap reset.

## [1.13.0] - 2026-11-21

### New
- Tag filter as a funnel icon in the search bar with multi-select (entries must carry all selected tags).
- Long-press a card to start multi-select; the selection bar can mark entries as done, not only delete them.
- Badge on the next-appointment line: appointments in the next 24 hours.

### Removed
- "Auswählen" and "Tags" buttons above the history.

## [1.12.2] - 2026-11-21

### Changed
- Appointments always have a time: without one they start at 07:00; all-day only when said explicitly.

## [1.12.0] - 2026-11-21

### New
- Trash: deleted entries can be restored under Status → Papierkorb and are removed for good after 183 days.

## [1.11.3] and earlier

- Voice notes from the Pebble Index 01 via webhook, transcription, notes, appointments, plannings with web research, lists and groups sorted by AI, memory, tags, search, Joplin export, web push, passkey login.
