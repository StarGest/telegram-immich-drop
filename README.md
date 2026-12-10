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

### People

The `/face` command works in one message that the bot edits in place.

- Menu with stats: people found, named, waiting for a name, hidden.
- Queue: unnamed people one after another, with a skip button.
- Catalogs of named and hidden people, page by page. Type part of a name to search. The search forgives typos, letter case and a wrong keyboard layout.
- The queue and the hidden list come in random order. People you have not seen yet go first, so after a restart you do not flip through the same faces again.
- Person card: face crops in a grid of 4 or 6, or one at a time. Photos are shuffled, so one day of shots does not fill the first pages. The current cover has a yellow frame and a star. A star button under the grid sets the cover in one tap.
- Name (text in the chat or a Telegram contact), birthday (buttons or typed as `DD.MM.YYYY`), hide, unhide, merge.
- If a typed name already exists, the bot offers to merge or keep a separate profile.
- Merge cannot be undone. The bot sends a collage first: on the left faces of the cluster that goes in, on the right the profile that stays. Then it asks once more before the merge.

The session lives 20 minutes without actions and is kept in memory. After a bot restart send `/face` again. Covers set from the bot and the people you have seen are kept in the bot database. Immich does not tell which photo is the cover, so a cover set in the Immich web UI shows only as the first frame.

### Users and other

- Several users, each with their own Immich API key and tracker link. A file goes to the library of the user who sent it.
- Access by one-time invite or by admin list. Immich keys are stored encrypted.
- `/search` runs a smart search in Immich and returns previews.
- Inline search: type `@bot query` in any chat and pick a photo or video from your library, see [Inline search](#inline-search).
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
| `PUBLIC_URL` | public HTTPS address of the bot HTTP server, for example `https://track.example.com`. The old name `TRACKER_BASE_URL` still works |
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
| `DEFAULT_MAP` | map link for new users: `osm`, `google` or `yandex`, default `osm`. Users change it in `/settings` |
| `GEOCODER` | `immich` or `nominatim` for address search, default `immich`. Nominatim returns names in the user's bot language, Immich in its own |
| `NOMINATIM_URL`, `NOMINATIM_USER_AGENT` | Nominatim server and a user agent with your contact, the agent is required for `nominatim` |
| `LOG_LEVEL` | `debug`, `info`, `warn` or `error`, default `info` |
| `MAX_CONCURRENT_UPLOADS` | parallel uploads to Immich, default 2 |
| `ALBUM_PAGE_SIZE` | albums per page in the picker, 1 to 50, default 20 |
| `BOT_LANG` | language for users who did not pick one in `/settings`, default `en` |
| `LOCALES_DIR` | directory with locale files, default `./locales` |
| `DEBUG` | `true` turns on `/gpx`, default `false` |
| `LISTEN_ADDR` | address the HTTP server listens on inside the container, default `:8080`. The old name `TRACKER_LISTEN_ADDR` still works |
| `HTTP_PORT` | host port of the HTTP server, default 8080. The old name `TRACKER_PORT` still works |
| `MEDIA_PUBLIC_URL` | public HTTPS address for `/m/` links (tiles and video), default `PUBLIC_URL`. Must start with `https://` |
| `ORIGINAL_PUBLIC_URL` | public HTTPS address for `/o/` links (originals), default `MEDIA_PUBLIC_URL`. Must start with `https://` |
| `MEDIA_SIGNING_SECRET` | base64, at least 32 bytes, signs media links. By default it is derived from `ENCRYPTION_KEY` |
| `MEDIA_SIGNING_SECRET_OLD` | previous secret, set it for the time of a rotation. Links signed with it stay valid |
| `MEDIA_LINK_TTL` | lifetime of tile and video links in seconds, default 600 |
| `ORIGINAL_LINK_TTL` | lifetime of the "Original" button link in seconds, default 2592000 (30 days), `0` means no expiry |
| `INLINE_PAGE_SIZE` | results per inline page, 1 to 50, default 20 |
| `INLINE_MAX_RESULTS` | results per query in total, not less than `INLINE_PAGE_SIZE`, default 100 |
| `INLINE_CACHE_TIME` | seconds Telegram may keep an inline answer, default 60. With `DEBUG=true` it is always 0 |
| `INLINE_MIN_QUERY_LEN` | shorter queries get an empty answer, default 2 |
| `INLINE_QUERY_TIMEOUT` | seconds to wait for Immich search, default 7 |
| `INLINE_VIDEO_MAX_MB` | largest video sent as video, default 20 |
| `TRUST_CF_HEADER` | `true` takes the client address for media rate limits from `cf-connecting-ip`, default `false`. Set it only when the host is behind Cloudflare |
| `BOT_VERSION` | image tag from ghcr.io, default `latest` |
| `BOT_UID`, `BOT_GID` | user of the bot container, default 101 (same as `telegram-bot-api`) |

Generate the key:

```bash
openssl rand -base64 32
```

The same command makes `MEDIA_SIGNING_SECRET`. The bot does not start when `MEDIA_LINK_TTL` is less than `INLINE_CACHE_TIME` + 120.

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
4. Tick these permissions: `asset.upload`, `asset.update`, `asset.delete`, `asset.read`, `asset.view`, `asset.download`, `album.read`, `album.create`, `album.update`, `album.delete`, `album.share`, `albumAsset.create`, `albumAsset.delete`, `albumUser.create`, `albumUser.update`, `albumUser.delete`, `sharedLink.create`, `sharedLink.read`, `sharedLink.update`, `sharedLink.delete`, `notification.read`, `map.search`, `user.read`, `person.read`, `person.update`, `person.merge`, `person.statistics`, `face.read`.
5. Create the key and copy it at once. Immich shows it one time.

In the bot send `/start`, then the key in one message. The bot deletes that message and stores the key encrypted with AES-256-GCM.

Without a key the bot does nothing: the menu holds `/start` alone, other commands and files are refused. After 10 bad keys in a row the bot stays quiet for 12 hours and stops reading messages.

If the key lacks permissions, the bot saves it anyway and lists what is missing.

`asset.view` and `asset.download` are new, inline search needs them. Add these two permissions to old keys in Immich or create a new key.

`person.read`, `person.update`, `person.merge`, `person.statistics` and `face.read` are for `/face`. Old keys need them too.

## HTTPS for the tracker

Port `HTTP_PORT` (8080 by default) must be reachable over HTTPS. Traccar Client and OwnTracks do not like plain http.

Put a reverse proxy in front, for example `https://track.example.com` to `http://127.0.0.1:8080`. Do not publish port 8080 to the internet directly.

The endpoint is `https://track.example.com/<tracker_token>`. Your personal link is shown in `/settings`. Media links of inline search (`/m/...` and `/o/...`) are served by the same port.

## Inline search

Turn it on once in [@BotFather](https://t.me/BotFather): `/setinline`, pick the bot, set a placeholder text, for example `search your photos`.

Type `@bot query` in any chat. The search is the same smart search as in `/search`, so describe what is in the photo. An empty query or one shorter than `INLINE_MIN_QUERY_LEN` shows nothing. Results come in pages while you scroll.

Only your own Immich library is searched. A user without access or without a key gets an empty answer.

- A photo goes out as a photo with the "Original" button under it.
- A video up to `INLINE_VIDEO_MAX_MB` in mp4 or mov goes out as a video, with the same button.
- Any other video goes out as a photo tile with a caption.

Telegram fetches the files by link and has its own limits: 5 MB for a photo, 20 MB for a video. The bot recompresses previews to JPEG, WebP ones too. Keep JPEG as the preview format in the Immich settings, then the bot has less to convert.

## Media links

A link carries a token signed with HMAC. The Immich API key is not in the URL. The bot opens the asset with the key of the user who got the link, and only while that user still has access in the bot.

- Tile and video links (`/m/`) live `MEDIA_LINK_TTL` seconds.
- The "Original" button (`/o/`) lives `ORIGINAL_LINK_TTL` seconds and works while its owner has access in the bot.
- A link can be forwarded and it will open for the recipient. This is intended.
- Changing `MEDIA_SIGNING_SECRET` kills all issued links. Without it the secret comes from `ENCRYPTION_KEY`, so changing that key does the same.

To rotate `MEDIA_SIGNING_SECRET`, put the old value into `MEDIA_SIGNING_SECRET_OLD`, set a new one, restart, and clear the old one after `ORIGINAL_LINK_TTL`.

## If Telegram cannot reach the main domain

Give the media links their own domain behind Cloudflare. Only `/m/` goes there. Originals can use a second domain, so large files do not pass through Cloudflare:

```
MEDIA_PUBLIC_URL=https://tgm.example.com
ORIGINAL_PUBLIC_URL=https://orig.example.com
```

Nginx Proxy Manager, one proxy host per domain:

1. Forward to the IP of the Docker host and `HTTP_PORT`. NPM may sit in another docker network, so the container name may not resolve.
2. SSL tab: certificate, Force SSL, HTTP/2 on.
3. Advanced tab:

```nginx
if ($uri !~ ^/(m/|\.well-known/)) { return 404; }
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
client_max_body_size 1k;
access_log off;
```

On the host for originals use `o/` instead of `m/`. The `.well-known` part keeps the Let's Encrypt HTTP challenge working. `access_log off` is needed because the URL holds the token.

Cloudflare (Free plan):

1. DNS: the record is proxied (orange cloud). SSL/TLS mode is Full (strict).
2. Caching, Cache Rules: a rule for the host with Bypass cache.
3. Turn off Rocket Loader, Mirage, Email Obfuscation and Browser Integrity Check for the host.
4. If Security Events block the user agent "TelegramBot (like TwitterBot)", turn off Bot Fight Mode on the zone. The Free plan has no skip rule for it.
5. Set `TRUST_CF_HEADER=true` only for a host behind Cloudflare. A host reachable directly must keep `false`, otherwise anyone can fake the header.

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
| `/face` | people: names, birthdays, hide, merge |
| `/help` | how to send files |
| `/forget` | delete the point history |
| `/invite` | admin: one-time invite link for 24 hours |
| `/users` | admin: list of users |
| `/allow <id>`, `/deny <id>` | admin: grant or revoke access |
| `/gpx` | only with `DEBUG=true`: tracker points for a period as a GPX file |

Every screen a command opens has a `✖ Close` button: `/settings`, `/albums`, `/status`, `/help`, `/users`, `/invite`, `/gpx` and the final message of `/search`. The button deletes the message. Nested screens that ask for input or offer a picker, like the album name prompt or the language picker, have no close button.

The bot deletes the message with the command right after it runs. Only the card stays in the chat.

`/forget` asks for confirmation. The delete button shows the number of removed points in a popup and deletes the confirmation message. Cancel deletes the same message and leaves nothing in the chat.

During `/search` the Cancel button stops the search and deletes the status message. The result message and the nothing found message have the `✖ Close` button.

A new command drops an unfinished input. When the bot waited for an album name, an Immich key, a search query or a GPX range, the prompt message is deleted. The upload card keeps its prompts for date, place and description.

Short replies to errors (unknown command, admin only, wrong command format, Immich not connected) disappear after 20 seconds.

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
- Inline results are empty or tiles do not load: check `PUBLIC_URL` or `MEDIA_PUBLIC_URL` from outside, they must be HTTPS and reachable by Telegram.
- The bot exits at start with a `MEDIA_LINK_TTL` error: raise it to `INLINE_CACHE_TIME` + 120 or more.
- A reply vanishes after a few seconds: it is a service reply to an error, they are deleted after 20 seconds. Screens and cards stay.
- The bot stopped waiting for an album name, Immich key or search query: a new command dropped the input. Run the step again.

## Limits

- Encrypted OwnTracks is not supported.
- One date and one location per album message. Files from different places need the card buttons.
- Deleted assets go to the Immich trash (`force=false`) and can be restored.

## Security

See [SECURITY.md](SECURITY.md).

## License

MIT

Licenses of the Go modules used by the bot are in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
