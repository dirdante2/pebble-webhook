# Releases

Summarised notes for **beta** and **stable** releases. Each section lists only what lasts since the previous beta or stable release – intermediate steps, reverted attempts and small fixes of things that were new in the same span are left out. Every single version with all its steps is in [CHANGELOG.md](CHANGELOG.md) (that is what the nightly channel shows).

A tag `vX.Y.Z-stable` (stable; before 1.33.5 `vX.Y.Z`) or `vX.Y.Z-beta` (beta) needs a section `## [X.Y.Z]` or `## [X.Y.Z-beta]` here; the release workflow uses it as the release notes.

## [5.3.0] - 2026-12-22

### Quick bar
- Bar at the bottom of every page: up to three menu links with a counter for new entries.
- Settings (Account → Quick bar): tap a slot, fill it with +, drag to reorder; all slots empty hides the bar.

### Offline
- Weak connection: reads retry before "Offline" appears; then retry every 10 s with countdown, queued actions and "Try now".

### Shipments
- Finer groups in history and order lists, with the same status badges incl. "overdue".

### Other
- Recordings and planning rounds under 3 words are discarded as misfires; text in asterisks does not count.

## [5.2.0] - 2026-12-14

### Mail
- Every mail is read; personal senders and forwarded mails (Fwd:/WG:) are never dropped as ads, the AI sorts out the rest.

### New and unread
- Changes by system, AI or MCP make a note unread again and put it under "New"; "New" shows only open entries.
- Shipments become new again on a new status or delivery day.

### Shipments
- City of the delivery address as tag on the note, also for existing shipments; shown after list items.

### Other
- Category "Audiobook"; spoken notes under two words are misfires without AI.

## [5.1.0] - 2026-12-01

### Attachments
- Any file (PDF, Word, …) up to 25 MB on a note, encrypted like images; limit under Status → Configuration (ANHANG_MAX_MB).
- Note shows a list of links (new tab); page "Attachments" in the ⋯ menu: drop zone or file picker, rename, delete.
- PDF, images, text, audio and video open in the browser; everything else downloads.
- Kept in the trash, removed only when the note is deleted for good.

### MCP
- Edit notes and list items without AI: notiz_bearbeiten, punkt_bearbeiten, punkt_hinzufuegen, punkte_loeschen, notiz_loeschen.
- Attachments: anhaenge, anhang_lesen, anhang_hinzufuegen (Base64 or URL), anhang_bearbeiten, anhaenge_loeschen.

## [5.0.0] - 2026-12-01

### Database
- Real foreign keys between all tables (schema 11); going back only via backup.
- Leftovers cleaned on update: list items without note or list, references to deleted notes.

### Fixed
- List items of notes in the trash no longer show in lists.

## [4.11.0] - 2026-11-30

### Optional features
- Shipments with mail inbox and actions with agent can be turned on or off for the whole installation (Status → Configuration → Features).
- Setup wizard: new step "Features"; new installations start with optional features off.

### AI channels and costs
- AI channels replace the fixed areas (transcription, low/medium/high effort, web research, decision, images); every prompt has a channel, remappable under Status → AI → Prompts.
- Request log with channel, prompt and model; cost page per channel, prompt and model with daily totals.
- OpenAI prices from the official price list; cached input tokens billed at cache price.
- Statistics: optional AI tokens and models per channel; statistics page compares models of all installations.
- Migration from 4.10: old areas become channels automatically.

### Webhooks and shipments
- Any number of incoming webhooks per user (kinds shipments, note, Pebble app); Pebble app uses `/api/v1/webhooks`, the old address keeps working.
- Shipments from webhooks with parcel ids, links and delivery photo; mail, MCP and webhooks never create the same shipment twice.
- More shipment states (label created, delayed, delivery attempt, returning, cancelled); tags from the mail analysis.
- Advertising and newsletters are not imported; discarded ones listed for 7 days and importable.

### Changed
- Technical details of notes as tables, with all AI requests of the note including background calls.
- Ring usage chart opens per day.

## [4.10.0] - 2026-11-29

### Actions (agent on your own server)
- New note type "Action": dictate a server command; an agent on your own server (`pebble-webhook agent`, Claude Code) carries it out.
- Decision model recognises commands and sends them straight to the agent; short title after the agent's result.
- Read-only steps run right away (fixed rules, otherwise decision model); everything else waits for Approve/Deny in the note (push channel "Agent").
- Note shows result and open approvals on top, execution log collapsed; logs are deleted after 7 days.
- User → Agent for every user: pair with a 6-digit code, settings (environment, limits, allowed commands).
- Installer: `install.sh --agent ADDRESS CODE` installs and pairs only the agent.

### Shipments and AI models
- MCP `sendungen_melden`: optional product photos in the note.
- Model suggestions on the area page with side-by-side comparison; sorting by quality, price or metric; price filter reversed.

### Fixed
- Links in note text and transcript are clickable and shortened to the host name.

## [4.9.0] - 2026-11-28

### E-mail and shipments
- E-mail inbox per user (IMAP, read only): mails become notes; optional allowed senders; settings tab "E-mail" with connection test.
- Order, shipping and delivery mails become shipments with status, tracking link and articles as list items (group "Orders").
- Shipments tab in the history grouped by status; overdue marker; push channel "Shipments".
- Mail check: decision model flags manipulation; suspicious mails are held until released.
- MCP tools `sendungen` and `sendungen_melden` (with price per item and free-text details).

### AI models
- Model filter saved as template per AI entry; weekly check suggests a better model (Apply/Dismiss, push channel "AI models").

### Recovery codes and keys
- Every recovery code field shows the date of the valid code.
- New address: admin signs in with account name and recovery code; failed attempts are shown to admins.
- Restoring a backup on a new install asks only for the system key code and compares the address with the backup's.
- Clear warning wherever a code is shown: without it data or backups cannot be restored.
- Docker: keys in their own volume `/keys` (`pebble-keys`); old `/config/keys` move there once mounted, otherwise a status warning.

### Recordings
- Stored by source (`audio/pebble`, `audio/app`), type, year and month; file names start with the recording time to the second. Existing files are renamed on start.

### Notes
- Every note has a fixed type (note, appointment, shipment, planning); appointments and shipments keep their fields in own tables.
- Faster history counters, neighbours and appointment lookups; search index rebuilds in seconds.

## [4.8.1] - 2026-11-28

### Statistics
- Reports after start, switch-on or channel change 4–8 min later, only when changed; first switch-on right away.
- New version or channel reaches the admin statistics reliably.

### Setup
- Default language English; existing installations keep German.
- Automatic update at a random time between 01:00 and 05:00 by default.
- Docker: `OPENROUTER_API_KEY` sets up OpenRouter in the setup wizard.
- Shorter README and docs.

## [4.8.0] - 2026-11-28

### Decision model
- Optional decision step (OpenRouter) before the evaluation: appointment or note, content and list; confident answers are fixed, otherwise the AI decides as before.
- Also sorts closed plannings and old notes into lists and assigns planning rounds without the large AI request when confident.

### AI providers
- OpenRouter model choice from its own catalogue with prices, context size, privacy filter and ratings from Artificial Analysis.
- Reasoning per AI entry; editing an entry opens its own page; the provider's web search is always used.
- AI costs split by purpose (decision model, note evaluation, planning research).

### Lists
- Same item twice (e.g. same film): no second list item; the new note stays under notes, marked "Duplicate" with a link to the original.
- New evaluation (answers, transcript edit, re-transcription, instruction) replaces old items without leftovers, keeps a list chosen by hand and ticks of unchanged items; if the AI fails, the previous evaluation stays.
- Visible notes instead of silent fixes: list entry without items, more than 20 items.

## [4.7.0] - 2026-11-27

### Account
- Own settings page "Account" with tabs Overview, Pebble app, Push, Calendar, Theme: passkeys, apps and access, recovery code.
- Any number of named API tokens; "Connect app" guided per app, tokens created and filled in right there.
- New recovery code re-encrypts all own data with a new key, with progress bar.

### AI providers
- OpenRouter as recommended provider (connect your account instead of an API key).
- New providers xAI Grok, Google Gemini and Meta Muse with web search, images and transcription.

### Setup
- Wizard in 6 steps with AI providers, key choice (one shared or separate system key) and summary.

### Changed
- Breaking: all external addresses under /api/v1/ (Pebble webhook, calendar, MCP, OAuth); old addresses gone.
- Pebble test events only confirm the connection; a card shows the latest test until confirmed.
- Sidebar: name with gear leads to Account settings, sign-out beside it; version and donate link in one line.

## [4.6.1] - 2026-11-27

Stable release of 4.6.0 plus:
- Ring edit: usage before the first recording ("already used") counts towards the ring.
- Uniform input fields.

## [4.6.0] - 2026-11-27

### Rings
- "Set inactive" with reason (lost, defective, battery empty, other); "Set active"; inactive rings stay silent.
- Question after 14 days whether an unused ring should be set inactive; a ring that sends again becomes active.
- Ring usage: multi-coloured bar by notes, plannings, misfires and deleted; "Usage" always in the menu.

### Statistics and feedback
- Anonymous, encrypted statistics (ring hash and usage time), switched by admins, on by default.
- Ring lifetime of all installations with your own rings for comparison.
- Feedback (comment or bug) with app version and optional email.

### Setup
- First setup without a printed link: "Set up" on the start page within 5 minutes after the start.

## [4.5.0] - 2026-11-26

### Rings
- Recognised by their own identifier; no ring header, several rings side by side.
- Description per ring; hint when the Pebble app was updated.

### Notes and lists
- Key facts only on the note, never on list items; existing data moved.
- A film, book etc. is its own note; several things in one note are split after asking (never for the ring).

### Speech recognition and costs
- Term list with favourites as a hint for speech recognition.
- All AI requests by provider and purpose, including local transcription.

## [4.4.0] - 2026-11-25

### AI providers
- Providers as a list (OpenAI, OpenAI-compatible services, local models, SearXNG), each with its own name.
- Per area an ordered list with fallback and monthly cost limit; drag to reorder or to "Inactive".
- Web search per entry (provider's search, SearXNG); OpenAI model choice with approximate prices.
- Changes apply without restart.
- Local transcription with Whisper, optional cloud fallback.

### Security and setup
- New address: new passkeys via recovery code or admin code.
- Setup from a backup with recovery codes.
- API keys in backups encrypted with a server-only system key; signed releases.

## [4.3.0] - 2026-11-25

### Ring usage
- Renamed from Ring; card "My data" on top with only the active entries sent by the ring.
- Recording time per day, week or month; misfires and deleted as small tiles.
- "Swap ring" always at the bottom of the screen.

### Status
- "Connect an app": MCP address and steps for Claude, ChatGPT and Claude Code.
- Removed: adding trailers to older notes.

## [4.2.0] - 2026-11-24

First stable release since 2.3.0 – everything below lasts since then.

### Docker
- Image `dirdante/pebble-index-webapp` (amd64/arm64), tags `X.Y.Z`, `stable`, `latest`, `X.Y`, `X`, `beta`, `nightly`.
- `PUID`/`PGID` (default 1000:1000), all paths and API keys via environment; ready-made `docker/compose.yaml`.
- Backup before every new version, then automatic migration; restore and upload in the app.
- Command `wiederherstellen` to go back to an older image.

### Multiple users and encryption
- Admin/user roles, invite links, lock and delete users; everyone sees only own data.
- Own encrypted database, recordings and images per user; recovery code after a restore.

### Media in notes and plannings
- Charts, tables, images and YouTube trailers in the text.

### Notifications
- Channels on/off per user; push for errors, saved notes and new updates.

### Storage and backups
- Own mounts for databases, media and backups; owner and modes fixed before every start.
- Storage overview with warning at 90 %; delete single or old backups.
- API keys from the environment win over the app and are locked there.

## [4.1.0] - 2026-11-24

### Docker
- Image on Docker Hub (`dirdante/pebble-index-webapp`, amd64/arm64) with channel tags; update page shows the pull command.
- API keys from the environment win over the app and are locked there.

### Notifications
- Channels on/off per user; push for failed notes and Joplin transfers, saved notes and new updates.

## [4.0.1] - 2026-11-24

### Storage overview
- Warning card on every page when a storage location is 90 % full.
- Status → Storage: own use vs. rest of the mount in one bar, two columns; admins see usage per user as pie charts.

## [4.0.0] - 2026-11-24

### Media in notes and plannings
- Charts, tables, images (AI-generated or from the web) and YouTube trailers right in the text.
- Films and series always get a trailer (app language, else English).
- Images encrypted per user, loaded on demand, offline for at most 7 days; part of backups with recordings.

### Storage
- New layout MEDIA_DIR/<id>/audio|bilder (moves automatically); backup format 3.
- Own mounts recommended for databases, media and backups; owner and modes fixed before every start.

## [3.1.0] - 2026-11-24

### Backups
- Delete single backups; one button deletes all but the 10 newest (also under Status → Storage).

## [3.0.0] - 2026-11-24

### Multiple users (prepared)
- First user is admin; roles admin/user; invite, lock and delete users (admin).
- Everyone sees only own data and settings – admins included.
- Personal settings apply instantly; "Hello <name>" in the menu.

### Encryption
- Own encrypted database and encrypted recordings per user; keys never in backups.
- Recovery code reopens data after a restore on a new server.
- Update moves the old database automatically; Pebble app keeps working unchanged.

## [2.3.0] - 2026-11-24

### Preparing 3.0
- New database driver (no cgo), same database format; going back to 2.2 stays possible.
- Installer prepares the move to multiple users with encrypted data in 3.0 – update to 2.3 first.

## [2.2.0] - 2026-11-23

### Recording and AI
- Record notes directly in the web app ("+" next to the search, up to 60 s, offline queue); not counted as ring usage.
- Follow-up notes are linked to the previous topic and sorted into the same list.
- The AI searches earlier notes itself when context is missing.

### Lists
- Tag filter also on lists; overview shows 10 items per list with "Load 10 more".
- "Change list" grouped by group with search; sidebar always up to date.
- Films and series with year, streaming provider or buy link, director and cast.

### MCP
- Import entries as text, the AI sorts them; re-evaluate notes.
- Tidy up lists and groups with a proposal before executing.

## [2.1.0] - 2026-11-23

### Notes
- AI instruction per note: tell the AI what to change, it re-evaluates the note.
- External notes via API (token): e.g. feedback from Joplin, sorted by the AI.

## [2.0.0] - 2026-11-23

### Database
- Schema version: migrations run in order, also across skipped versions.
- Going back only without database changes in between, otherwise via a backup; versions before 2.0.0 are no longer offered.

### History
- Toggle "only open ↔ all" for all tabs (default only open); swipe hint below the list.
- One group per day; endless loading; counters include unloaded entries.
- Done entries show only header and title; last 24 h only the time.
- Number of planning rounds next to the type badge.

### Search
- On the server: all words must match, text/title before tags, newest first.
- Match shown per word; words highlighted on the detail page.

### Backups and status
- Upload a backup and restore it directly.
- Storage: database and app versions separate; delete old backups (older than 7 days) and old app versions.
- Inputs: words per recording (last 30 days).

### Other
- "App updated" card lists all changes since the last confirmed version.
- Ko-fi link in the menu and on the status page.
- Faster with 10k+ entries.

## [1.35.1] - 2026-11-22

### Releases
- One build per version and channel; stable and beta no longer get a nightly of the same number.

## [1.35.0] - 2026-11-22

### New
- Calendar subscription: secret iCal link with all appointments (Status → Kalender-Abo).
- Ring page: counters for misfires and deleted recordings.

### Changed
- beta also offers stable, nightly offers beta and stable.
- App manifest in English and German, picked by device language.

## [1.34.0] - 2026-11-22

### Ring usage
- Every recording is counted per ring (length, kind, gesture), also after deletion.
- Ring ID `#12345` via header `X-Ring-ID`; "Apply ring swap" when it changes.
- Hints and push at 60/80/95/100 % of the capacity (default 12 h); "+30 min" at 100 %.
- Ring page with recording time per month, forecast and comparison; usage bar in the menu.

### Updates
- Tags `vX.Y.Z-stable|beta|nightly`; same commit never counts as newer; publication time shown.
- Own builds show `X.Y.Z.A`.
- "App updated" card shows the changes right there.

### Lists
- A list whose last item was just ticked off stays active for a while.

## [1.33.9] - 2026-11-22

### Updates
- "New version available" card on the update page.
- Menu update icon follows the chosen channel.
- Backups have their own menu item.
- "App updated" card is confirmed once for all devices.

## [1.33.4] - 2026-11-22

### Updates
- Moving releases `stable`, `beta`, `nightly`; installer option `--channel`.
- Versions shown as X.Y.Z with a channel badge.
- Card "App updated" (old → new) until confirmed.

## [1.32.0] - 2026-11-22

### Offline and traffic
- The app shell (script, styles, icons) is cached per version and starts without the network; a new version loads once in the background and takes over on the next page change.
- All views show the stored state at once and then refresh; the app opens without waiting for the server.
- Unchanged data costs only a "304" without body (ETag); everything else is gzip-compressed. Recordings load only when played.

### Backups
- Every backup is one archive in `BACKUP_DIR` (default `/srv/pebble-backup`) with database, settings, start values, version and channel – optionally the recordings.
- Scheduled full backup: daily, weekly or monthly at a chosen time with retention in days (default daily 03:00, 30 days, without recordings).
- Restoring brings back data and settings and installs the version the backup was made with. Backups can be downloaded.
- Backups list with channel, version, date, reason and size; number and total space on top. Leftovers and old releases are cleaned up automatically.

### Updates
- Update page rebuilt: installed version with channel on top, channels as button group, last versions per channel, change lists on demand.
- Automatic update once a day at a chosen time (default 04:00), with a backup first.
- After installing, the service must answer within 30 s; otherwise program and database go back to the previous state. A damaged database stops the start.
- Downloaded releases stay on the server for switching back without a new download.

### Recordings
- Recordings are kept until their entry is deleted for good from the trash; empty recordings are deleted after 1 hour, failed entries never automatically.
- Stored by kind (`diktat/`, `planung/`); recordings without entry (e.g. after a restore) are listed on the status page with a red badge and can be imported again – notes first, then plannings in one round without questions.

### Status page
- Entries card (recordings with average size and length, in progress, failed) that opens to a ring chart of notes, appointments and plannings.
- Storage card for data, recordings and backups with size, bar, path and free/total.

## [1.32.0-beta.1] - 2026-11-22

### Offline and traffic
- The app shell (script, styles, icons) is cached per version and starts without the network; a new version loads once in the background and takes over on the next page change.
- All views show the stored state at once and then refresh; the app opens without waiting for the server.
- Unchanged data costs only a "304" without body (ETag); everything else is gzip-compressed. Recordings load only when played.

### Backups
- Every backup is one archive in `BACKUP_DIR` (default `/srv/pebble-backup`) with database, settings, start values, version and channel – optionally the recordings.
- Scheduled full backup: daily, weekly or monthly at a chosen time with retention in days (default daily 03:00, 30 days, without recordings).
- Restoring brings back data and settings and installs the version the backup was made with. Backups can be downloaded.
- Backups list with channel, version, date, reason and size; number and total space on top. Leftovers and old releases are cleaned up automatically.

### Updates
- Update page rebuilt: installed version with channel on top, channels as button group, last versions per channel, change lists on demand.
- Automatic update once a day at a chosen time (default 04:00), with a backup first.
- After installing, the service must answer within 30 s; otherwise program and database go back to the previous state. A damaged database stops the start.
- Downloaded releases stay on the server for switching back without a new download.

### Recordings
- Recordings are kept until their entry is deleted for good from the trash; empty recordings are deleted after 1 hour, failed entries never automatically.
- Stored by kind (`diktat/`, `planung/`); recordings without entry (e.g. after a restore) are listed on the status page with a red badge and can be imported again – notes first, then plannings in one round without questions.

### Status page
- Entries card (recordings with average size and length, in progress, failed) that opens to a ring chart of notes, appointments and plannings.
- Storage card for data, recordings and backups with size, bar, path and free/total.

## [1.27.4-beta.1] - 2026-11-22

First public beta.

### Voice notes
- Recordings from the Pebble Index 01 arrive by webhook; transcription, a short title and an evaluation follow automatically.
- Two gestures: dictation (click) – the AI makes a note, list item or appointment of it; planning with web research (click + hold).
- Notes are sorted into lists and groups by the AI; every note and planning has a fixed number (#42), every list one too (L12).
- Appointments with reminder by web push; reschedule them with date and time pickers (the old time stays as a note).
- Plannings run in rounds: answer the AI's questions or add a new recording, close them when done.
- Correct the transcript; changed words are learned as suggestions for the memory.

### Web app
- Installable app (PWA) with passkey login, works offline with the last state; new devices join with a 4-digit code.
- Menu with history filters, list groups and settings, each with counters for open and new entries; fixed on wide screens.
- History with search, tag filter, multi-select and swipe gestures; "new" is shared by all devices.
- Lists by group with breadcrumbs, single items can be ticked off; trash keeps deleted entries for 6 months.
- Detail pages with one main action and the rest in a "⋯" sheet.
- Themes: light/dark/automatic, five colour palettes or a custom colour.
- English or German: web app, messages, push notifications and the texts the AI writes; chosen in the setup wizard (preset from the browser).

### Integration
- MCP server with OAuth: connect Claude, ChatGPT and others to read lists, appointments and notes and tick items off.
- Machine access with an API token for scripts.
- Optional one-way export to Joplin.

### Operation
- Setup wizard in the browser, every setting with explanation and validation.
- Updates from the web app with channels stable, beta and nightly: the last 3 versions of each channel, any of them installable.
- Program and database are backed up before every change; "Frühere Stände" goes back to an earlier state in one step.

## [1.27.4] - 2026-11-22

First public release.

### Voice notes
- Recordings from the Pebble Index 01 arrive by webhook; transcription, a short title and an evaluation follow automatically.
- Two gestures: dictation (click) – the AI makes a note, list item or appointment of it; planning with web research (click + hold).
- Notes are sorted into lists and groups by the AI; every note and planning has a fixed number (#42), every list one too (L12).
- Appointments with reminder by web push; reschedule them with date and time pickers (the old time stays as a note).
- Plannings run in rounds: answer the AI's questions or add a new recording, close them when done.
- Correct the transcript; changed words are learned as suggestions for the memory.

### Web app
- Installable app (PWA) with passkey login, works offline with the last state; new devices join with a 4-digit code.
- Menu with history filters, list groups and settings, each with counters for open and new entries; fixed on wide screens.
- History with search, tag filter, multi-select and swipe gestures; "new" is shared by all devices.
- Lists by group with breadcrumbs, single items can be ticked off; trash keeps deleted entries for 6 months.
- Detail pages with one main action and the rest in a "⋯" sheet.
- Themes: light/dark/automatic, five colour palettes or a custom colour.
- English or German: web app, messages, push notifications and the texts the AI writes; chosen in the setup wizard (preset from the browser).

### Integration
- MCP server with OAuth: connect Claude, ChatGPT and others to read lists, appointments and notes and tick items off.
- Machine access with an API token for scripts.
- Optional one-way export to Joplin.

### Operation
- Setup wizard in the browser, every setting with explanation and validation.
- Updates from the web app with channels stable, beta and nightly: the last 3 versions of each channel, any of them installable.
- Program and database are backed up before every change; "Frühere Stände" goes back to an earlier state in one step.
