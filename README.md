[🇬🇧 English](README.md) | [🇷🇺 Русский](README.ru.md)

# Immich Telegram bot

Self-hosted Telegram bot for Immich. Send it a photo or video and it lands in Immich with the capture date, GPS coordinates and description set. Coordinates come from your Traccar Client or OwnTracks history, or from neighbouring uploads. Live Photo, albums and shared links work too.

The bot talks to a local Telegram Bot API server, so files up to 2 GB work. That is a hard Telegram limit. A bigger file is not downloaded and the bot says so in the chat.

| Upload card | Album | Public link | Settings |
|---|---|---|---|
| <img src="doc/screenshots/en-upload-result-card.jpg" width="200"> | <img src="doc/screenshots/en-album.jpg" width="200"> | <img src="doc/screenshots/en-share-link.jpg" width="200"> | <img src="doc/screenshots/en-bot-settings.jpg" width="200"> |

## What it does

### Files

- Photos, videos, video notes (circles), GIFs and documents. Forwarded messages work too.
- Formats: JPG, PNG, HEIC/HEIF, AVIF, WebP, GIF, TIFF, RAW (DNG, CR2, CR3, NEF, ARW, RAF, ORF, RW2 and others), MOV, MP4, MKV, WebM, AVI, 3GP.
- Archives zip, rar, 7z and tar (with gz, bz2, xz) are unpacked on the server. Media files from nested folders go to Immich, the rest is skipped. The card shows unpacking progress.
- Files up to 2 GB through the local Bot API server.
- Duplicates are not uploaded twice. Immich checks the checksum, the card shows how many files were already there.
- A failed file gets a retry button on the card.

### Live Photo

- An iPhone Live Photo sent through Telegram arrives as a photo plus a short video. The bot uploads both and links them in Immich, so you get one Live Photo with motion.
- The same works for a pair of files with one name, for example `IMG_1234.HEIC` and `IMG_1234.MOV`. They can come in one message, in one archive or in separate messages within 15 minutes.

### Albums and descriptions

- All files of one Telegram album message go into one card. Date, location, album and description apply to the whole batch.
- The album button lists your albums and albums shared with you, page by page. You can create a new album right there or remove the files from an album.
- The album picker has an "Add to <album>" button for the album you used last. It stays for 24 hours.
- Period album: pick an album and a time (from 1 hour to a month), and every upload in that time goes there by itself. Handy for a trip.
- The description button sets one text for all files of the batch, Immich searches by it. On the same screen the last text can be applied again with one tap, or the description cleared.
- With `IMMICH_PUBLIC_URL` set, the card links to the album in Immich.

### Album management

The `/albums` command or the button in `/settings`. When a card has an album, the "⚙️ Album" button opens it directly.

- Create an album with a name and description, rename it, change or remove the description.
- Delete an album after a confirmation. The files stay in the library. If the album was the period album or the last album, the bot drops it from there.
- Members: add an Immich user (the list shows names only), change the role, remove. A new member gets the viewer role.
- Public links. A new link works for 30 days, metadata and download are on, upload is off. Expiry, password, description and the three flags are changed with buttons.
- A link gets a short address right away, like `/s/otpusk-2026-k3f9`: the transliterated album name plus a random tail. You can set your own or remove it, then the link is `/share/<key>`.
- The full link address comes from `IMMICH_PUBLIC_URL`, without it from the external domain in the Immich server settings. With neither, the bot shows only the key.
- Only the owner can change an album. Albums shared with you are shown read only.
- When someone adds you to an album (in the bot or in the Immich web), the bot tells you in the chat. It reads Immich notifications every 2 minutes and does not mark them as read. Notifications from before the bot was connected are not sent.

### Date and time zone

- Date comes from EXIF (with the offset if present), video metadata, the file name (`20240512_143000`) or the time of the original message for forwards.
- A photo sent without compression keeps its EXIF. A compressed one loses it, then the bot uses the message time and marks the place as approximate.
- The time zone is found offline from the coordinates (`tzf`), so the date in Immich matches local time at the place.
- The date button opens a picker by day, hour and minute, or takes typed text.

### Location

- Order: GPS from the file, the sender's tracker for forwards, your tracker, a neighbouring upload with a location.
- Trackers: Traccar Client, OwnTracks, a Telegram location or live location.
- Time windows for the tracker and for neighbouring uploads are set per user in `/settings`.
- GPS spoofing check. The bot looks at all tracker points before and after the capture time. If getting from one to another needs more than `TRACKER_MAX_SPEED_KMH`, the track is contradictory: the bot sets no location and says so on the card. No geo is better than a point 30 km off. In `/gpx` such a track is split into segments at the jumps.
- The location button takes a Telegram point or an address. When the full address finds nothing, the bot tries parts of it and offers options.
- The card shows the place name, where the coordinates came from and a link to OpenStreetMap, Google Maps or Yandex Maps.

### Users and other

- Several users, each with their own Immich API key and tracker link. A file goes to the library of the user who sent it.
- Access by one-time invite or by admin list. Immich keys are stored encrypted.
- `/search` runs a smart search in Immich and returns previews.
- Delete moves the files to the Immich trash, restore brings them back.
- Interface languages come from JSON files, English and Russian ship with the bot. Each user picks a language in `/settings`.

## Requirements

- Docker and Docker Compose v2, amd64 or arm64
- Immich reachable from the bot container. Tested only with Immich 3.4.1. Other versions may change the API, please report what breaks
- Go 1.26 only for a local build

## Tokens

1. Bot token: ask [@BotFather](https://t.me/BotFather), `/newbot`.
2. API ID and API hash: [my.telegram.org](https://my.telegram.org), API development tools. These belong to an app, not to the bot. The local Bot API server needs them.

## Configuration

```bash
git clone https://github.com/StarGest/telegram-immich-drop.git
cd telegram-immich-drop
cp .env.example .env
```

Required:

| Variable | Meaning |
|---|---|
| `BOT_TOKEN` | token from BotFather |
| `TELEGRAM_API_ID`, `TELEGRAM_API_HASH` | from my.telegram.org |
| `IMMICH_URL` | Immich address inside the docker network, for example `http://immich-server:2283` |
| `TRACKER_BASE_URL` | public HTTPS address for trackers, for example `https://track.example.com` |
| `ADMIN_IDS` | your Telegram ID, comma separated for several admins |
| `ENCRYPTION_KEY` | 32 bytes in base64, encrypts the stored Immich keys |

Optional:

| Variable | Meaning |
|---|---|
| `IMMICH_PUBLIC_URL` | external Immich address, used for the album link on the card and for public link addresses |
| `TRACKER_MATCH_WINDOW_MINUTES` | how far from the capture time a tracker point may be, default 120 |
| `BATCH_GEO_FALLBACK_WINDOW_HOURS` | how far a neighbouring upload may be, default 12 |
| `BATCH_WINDOW_SECONDS` | how long a card waits for more files of an album or archive, default 300 |
| `LOCATION_RETENTION_DAYS` | tracker points older than this are deleted, default 90 |
| `LOCATION_MAX_ACCURACY_M` | points with worse accuracy are dropped, default 100 |
| `TRACKER_MAX_SPEED_KMH` | spoofing check, see below, default 250, `0` turns it off |
| `DEFAULT_TIMEZONE` | zone when there are no coordinates, default `Europe/Moscow` |
| `GEOCODER` | `immich` or `nominatim` for address search, default `immich`. Nominatim returns names in the user's bot language, Immich in its own |
| `NOMINATIM_URL`, `NOMINATIM_USER_AGENT` | Nominatim server and a user agent with your contact, the agent is required for `nominatim` |
| `LOG_LEVEL` | `debug`, `info`, `warn` or `error`, default `info` |
| `MAX_CONCURRENT_UPLOADS` | parallel uploads to Immich, default 2 |
| `ALBUM_PAGE_SIZE` | albums per page in the picker, 1 to 50, default 20 |
| `BOT_LANG` | language for users who did not pick one in `/settings`, default `en` |
| `LOCALES_DIR` | directory with locale files, default `./locales` |
| `DEBUG` | `true` turns on `/gpx`, default `false` |
| `TRACKER_PORT` | host port of the tracker endpoint, default 8080 |
| `BOT_VERSION` | image tag from ghcr.io, default `latest` |
| `BOT_UID`, `BOT_GID` | user of the bot container, default 101 (same as `telegram-bot-api`) |

Generate the key:

```bash
openssl rand -base64 32
```

The compose file joins the external network `immich_default`. If your Immich project uses another network name, change it in `docker-compose.yml`.

## Language

Texts live in `locales/<lang>.json`, a flat `"key": "value"` file. They are read from disk at start and are not embedded in the binary.

At start the bot reads every `*.json` in `LOCALES_DIR`. Each file goes over `en.json`, so a key missing from a translation falls back to English. If `en.json` or the `BOT_LANG` file is missing, or any file does not parse, the bot exits at start.

Each user picks a language in `/settings`, there is one button per file in the directory. Until a user picks one, `BOT_LANG` applies. If the chosen file is removed later, the user falls back to `BOT_LANG`. The button label comes from the `lang.name` key in the file itself.

To add a language, copy `en.json` to `de.json`, set `lang.name` to `Deutsch`, translate the values and restart the bot. `BOT_LANG=de` makes it the default. Keep placeholders (`%s`, `%d`, `%[1]s`) and HTML tags. Plural forms are separated with `|`: two forms for English (`file|files`), three for Russian.

## Run

The container runs as `BOT_UID:BOT_GID` (101:101), not as root. `telegram-bot-api` saves files as 101:101 with mode 750, so the bot must use the same ids. Give it ./data before the first start:

```bash
mkdir -p data && sudo chown -R 101:101 data
```

```bash
docker compose pull
docker compose up -d
docker compose logs -f telegram-immich-drop
```

The image comes from `ghcr.io/stargest/telegram-immich-drop`. `BOT_VERSION` in `.env` pins a release, for example `1.0.0`, the default is `latest`. To build from the source instead, run `docker compose up -d --build`.

Update: `docker compose pull && docker compose up -d`. Database migrations run by themselves at start, back up `./data` before an update.

On the first start the bot calls `logOut` on the cloud Bot API. Without it the local server gets no updates. The call is made once.

The `telegram-bot-api` image is pinned by digest and has a healthcheck on port 8081. The bot starts after the healthcheck passes.

## Immich key

1. Log in to Immich as your own user. A key belongs to an account.
2. Avatar in the top right corner, Account Settings.
3. API Keys, New API Key, any name.
4. Tick these permissions: `asset.upload`, `asset.update`, `asset.delete`, `asset.read`, `album.read`, `album.create`, `album.update`, `album.delete`, `album.share`, `albumAsset.create`, `albumAsset.delete`, `albumUser.create`, `albumUser.update`, `albumUser.delete`, `sharedLink.create`, `sharedLink.read`, `sharedLink.update`, `sharedLink.delete`, `notification.read`, `map.search`, `user.read`.
5. Create the key and copy it at once. Immich shows it one time.

In the bot send `/start`, then the key in one message. The bot deletes that message and stores the key encrypted with AES-256-GCM.

If the key lacks permissions, the bot saves it anyway and lists what is missing.

## HTTPS for the tracker

Port `TRACKER_PORT` (8080 by default) must be reachable over HTTPS. Traccar Client and OwnTracks do not like plain http.

Put a reverse proxy in front, for example `https://track.example.com` to `http://127.0.0.1:8080`. Do not publish port 8080 to the internet directly.

The endpoint is `https://track.example.com/<tracker_token>`. Your personal link is shown in `/settings`.

## Trackers

All points go to one table with the source type (`traccar`, `owntracks`, `telegram`). The card shows where the coordinates came from.

Traccar Client (Android, iOS):

1. Install Traccar Client from [Google Play](https://play.google.com/store/apps/details?id=org.traccar.client) or the [App Store](https://apps.apple.com/app/traccar-client/id843156974).
2. Device identifier: any name. The bot ignores it, but the field is required.
3. Server URL: your link from `/settings`.
4. Location accuracy: High or Highest.
5. Use platform location: off. With it on, the phone trusts raw GPS, and where GPS is spoofed (Moscow, for example) the track jumps by tens of kilometres.
6. Interval: 60 to 300 seconds, distance: 50 to 100 metres.
7. Turn on offline buffering, so points arrive after a network loss.
8. Allow location "all the time" with precise location, and set battery usage to unrestricted.

The bot shows the same steps in `/settings` under the Traccar Client button.

OwnTracks (Android, iOS):

1. Install OwnTracks.
2. Preferences, Mode: HTTP.
3. URL: your link from `/settings`.
4. Payload encryption: off. The bot cannot decrypt it.
5. Turn on significant changes or background reporting, otherwise there are few points.
6. Device ID can be anything. Routing uses the token in the link.

Telegram location:

- Paperclip, Location: one point is saved at once.
- Paperclip, Location, Share live location for 1 or 8 hours: every update goes to the same table as tracker points.

When no tracker point is close enough, the bot takes coordinates from a neighbouring upload and labels the card with the source. A manually set location is marked as such.

Reissuing the tracker link in `/settings` asks for confirmation. The old link stops working at once, so update your tracker apps.

## Commands

| Command | Action |
|---|---|
| `/start` | settings and tracker link |
| `/settings` | Immich key, tracker link, time windows, map provider, period album |
| `/status` | last upload, recent album, last tracker point |
| `/albums` | albums: create, edit, members, public links |
| `/search` | search photos and videos in Immich |
| `/help` | how to send files |
| `/forget` | delete the point history |
| `/invite` | admin: one-time invite link for 24 hours |
| `/users` | admin: list of users |
| `/allow <id>`, `/deny <id>` | admin: grant or revoke access |
| `/gpx` | only with `DEBUG=true`: tracker points for a period as a GPX file |

A new user without an invite gets a refusal with their Telegram ID to pass to the admin. An invite works once, through `https://t.me/<bot>?start=inv_...`.

## Data and backup

- SQLite database in `./data/bot.db`, a bind mount next to the compose file.
- Archives are unpacked into `./data/tmp`. One archive may take up to 2 GB plus 8 GB unpacked there for a while, so keep that much free space on the disk with `./data`.
- Downloaded files are in the volume `tg_bot_api_data`. The bot removes them right after the upload. A background job deletes orphans older than a day.

Back up `./data` and `.env`. Without `ENCRYPTION_KEY` the stored Immich keys cannot be read. Copying the database with `cp` while the bot runs is risky because of WAL. Use a filesystem snapshot or stop the container for a moment.

## Troubleshooting

- `permission denied` on a file: the bot and `telegram-bot-api` write to one volume. Set `BOT_UID` and `BOT_GID` to the uid and gid that own the volume files.
- The bot is silent after switching to the local API: check that `logOut` went through and `TELEGRAM_API_URL=http://telegram-bot-api:8081`.
- Date is off by hours: the photo has no EXIF offset and no tracker point matched. Fix it with the date button on the card.
- Photo without EXIF: Telegram compresses photos. Send them as a file.
- `permission not allowed` from Immich: the API key lacks a permission from the list above.

## Limits

- Encrypted OwnTracks is not supported.
- One date and one location per album message. Files from different places need the card buttons.
- Deleted assets go to the Immich trash (`force=false`) and can be restored.

## Security

See [SECURITY.md](SECURITY.md).

## License

MIT
