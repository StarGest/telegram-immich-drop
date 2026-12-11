[English](README.md) | [Русский](README.ru.md)

# Immich Telegram bot

A Telegram bot for easy media upload to Immich. Just send or forward it a photo, video or archive, and the file is saved to your library with the original capture date, caption and location. If the file has no GPS tags, the bot takes coordinates from your tracker, from photos already in Immich or from a previous upload close in capture time.

The bot runs through a local Telegram Bot API server, so it accepts files up to 2 GB. Files over 2 GB are not downloaded and the bot says so in the chat.

## Features

- Photos, videos, video notes, GIFs, documents and forwarded messages. Formats: JPG, PNG, HEIC/HEIF, AVIF, WebP, TIFF, RAW (DNG, CR2, CR3, NEF, ARW and others), MOV, MP4, MKV, WebM, AVI, 3GP.
- Archives zip, rar, 7z and tar (including gz, bz2, xz).
- iPhone Live Photos and file pairs with the same name are linked in Immich into one live photo.
- Capture date is read from EXIF, video metadata and the file name. The bot calculates the time zone from GPS coordinates.
- Location is detected from GPS tags in the file, tracker data, photos in Immich, a Telegram live location or a snapshot close in time. GPS spoofing check. The card has a button to find the place again.
- Files that are already in Immich keep their date and location. The card shows how many there are.
- Albums: adding to your own and shared albums, a quick repeat of the last choice and auto-upload to a chosen album for a set period (for example, for the duration of a trip). From the bot you can also create, rename and delete albums, manage members, set up public links with short addresses and get notifications about invitations.
- Tagging people from Immich. It lets you name face clusters, set a birth date, pick the main photo, hide extra profiles (the bot asks for confirmation) and merge duplicates.
- Every user has an own Immich API key (stored encrypted), so files go to the sender's library. A separate personal link is issued for the GPS tracker.
- Smart search over your Immich library: through `/search` or by typing `@bot` in any chat.
- Localization. English and Russian are available out of the box.


## Quick start

### What you need

- Docker and Docker Compose v2 on amd64 or arm64.
- An Immich 3.x server with network access from the bot container.
- Go 1.26 if you build the image from source.

### Tokens

1. `BOT_TOKEN`: from [@BotFather](https://t.me/BotFather), command `/newbot`.
2. `TELEGRAM_API_ID` and `TELEGRAM_API_HASH`: get them at [my.telegram.org](https://my.telegram.org) under API development tools.

### docker-compose.yml

```yaml
services:
  telegram-bot-api:
    image: aiogram/telegram-bot-api:latest
    restart: unless-stopped
    environment:
      TELEGRAM_API_ID: ${TELEGRAM_API_ID}
      TELEGRAM_API_HASH: ${TELEGRAM_API_HASH}
      # local mode lifts the 20 MB cap
      TELEGRAM_LOCAL: "1"
      TELEGRAM_WORK_DIR: /var/lib/telegram-bot-api
      TELEGRAM_TEMP_DIR: /tmp/telegram-bot-api
    volumes:
      - tg_bot_api_data:/var/lib/telegram-bot-api
    healthcheck:
      test: ["CMD-SHELL", "nc -z 127.0.0.1 8081 || exit 1"]
      interval: 15s
      timeout: 3s
      retries: 5
      start_period: 30s

  telegram-immich-drop:
    image: ghcr.io/stargest/telegram-immich-drop:${BOT_VERSION:-latest}
    container_name: telegram-immich-drop
    restart: unless-stopped
    # telegram-bot-api writes files as 101:101, the bot must read them under the same uid
    user: "${BOT_UID:-101}:${BOT_GID:-101}"
    env_file: .env
    depends_on:
      telegram-bot-api:
        condition: service_healthy
    ports:
      - "8080:8080"
    volumes:
      # shared volume with telegram-bot-api
      - tg_bot_api_data:/var/lib/telegram-bot-api
      - ./data:/data
    networks:
      - default
      - immich

networks:
  immich:
    external: true
    name: immich_default

volumes:
  tg_bot_api_data:
```

The bot joins the standard `immich_default` network of the Immich containers. If the network has another name, change it in `networks.immich.name`.

Port 8080 runs over HTTP. GPS trackers and Telegram inline links need HTTPS, so a reverse proxy is put in front of the bot (examples are in [doc/reverse-proxy.md](doc/reverse-proxy.md)). With Nginx or Caddy it is enough to route the traffic of the whole domain to this port.

### .env

```ini
BOT_TOKEN=123456:ABC...
TELEGRAM_API_ID=1234567
TELEGRAM_API_HASH=abcdef0123456789

# Immich address from the bot container
IMMICH_URL=http://immich-server:2283

# public HTTPS address of the bot
PUBLIC_URL=https://track.example.com

# your Telegram ID, several admins can be listed comma separated
ADMIN_IDS=123456789

# openssl rand -base64 32
ENCRYPTION_KEY=
```

Generate the key for `ENCRYPTION_KEY` with `openssl rand -base64 32` and put the result into `.env`. Other variables are optional.

### Run

```bash
mkdir -p data && sudo chown -R 101:101 data
docker compose up -d
docker compose logs -f telegram-immich-drop
```

`telegram-bot-api` saves downloaded files from the user 101:101 with mode 750. The bot runs under the same uid and gid and reads files from the shared volume. The `./data` directory must also belong to 101:101.

On the first start the bot calls `logOut` on the cloud Bot API once. Without it the local server gets no updates.

### First setup

1. Send `/start` to the bot. A Telegram ID from `ADMIN_IDS` gets access automatically.
2. Create an Immich API key as described below and send it to the bot.
3. The tracker link and the other settings are in `/settings`.
4. Give other users access with `/invite`.

### Inline search

Turn the mode on in [@BotFather](https://t.me/BotFather): send `/setinline`, pick the bot and set a hint (for example, `Search photos...`). After that, typing `@bot query` in any chat shows photos and videos from the library of the user who makes the request. Search works only for users registered in the bot.

## Immich key

1. Log in to Immich as your own user. A key belongs to an account, files land in its library.
2. Avatar in the top right corner, Account Settings.
3. API Keys, New API Key.
4. Tick the permissions from the list below.
5. Create the key and copy it at once. Immich shows it one time.

<details>
<summary>Key permissions</summary>

- `asset.upload`, `asset.update`, `asset.delete`, `asset.read`, `asset.view`, `asset.download`
- `album.read`, `album.create`, `album.update`, `album.delete`, `album.share`
- `albumAsset.create`, `albumAsset.delete`
- `albumUser.create`, `albumUser.update`, `albumUser.delete`
- `sharedLink.create`, `sharedLink.read`, `sharedLink.update`, `sharedLink.delete`
- `notification.read`
- `map.search`
- `user.read`
- `person.read`, `person.update`, `person.merge`, `person.statistics`
- `face.read`

</details>

If permissions are missing, the bot saves the key and shows the list of missing ones.

The bot does not answer users without access from an administrator or an invite at all.

For users with access, only the `/start` command is available without an API key.

After 10 wrong keys in a row the bot blocks the user for 12 hours.

## Location and trackers

The bot determines coordinates in a strict order:

1. GPS tags from the file itself.
2. A location you edited in Immich for the same file, when you send it again.
3. Tracker (the forward author's or your own) and photos in Immich. The source whose point is closer in time wins.
4. A neighbouring upload with a location.

All incoming tracker points go through a GPS spoofing check.

For photos in Immich the bot starts with a 15 minute window and widens it in 15 minute steps up to the limit from `/settings` (30 min - 6 h, default 120 min). If the window has several points, the biggest group within the radius from `/settings` (500 m - 10 km, default 2 km) wins. Only locations from the file's EXIF or set by a person count, the bot's own guesses are skipped. This needs the `asset.read` key permission.

The bot does not change the date and location of files that were already in Immich. The upload card shows how many there are.

The card button "Find the place again" repeats the search for the current date. After a manual date change the search runs by itself. If the result differs from the current place, the bot shows options to choose from.

Points are accepted from Traccar Client, OwnTracks and a Telegram live location. Step-by-step setup for each: [doc/trackers.md](doc/trackers.md). Place addresses through Nominatim: [doc/configuration.md](doc/configuration.md#nominatim).


## Configuration

### Required variables

| Variable | Meaning |
|---|---|
| `BOT_TOKEN` | Bot token from [@BotFather](https://t.me/BotFather). |
| `TELEGRAM_API_ID` | Positive integer from my.telegram.org. |
| `TELEGRAM_API_HASH` | App hash from my.telegram.org. |
| `IMMICH_URL` | Immich address inside the container network, for example `http://immich-server:2283`. |
| `PUBLIC_URL` | Public HTTPS address of the bot, for example `https://track.example.com`. Accepts tracker points and serves `/m/` and `/o/` links. |
| `ADMIN_IDS` | Telegram IDs of administrators, comma separated. They get access automatically. |
| `ENCRYPTION_KEY` | A 32 byte key in base64 (`openssl rand -base64 32`). Encrypts Immich keys in the database. |

Other variables are optional, the list with descriptions: [doc/configuration.md](doc/configuration.md).


## Localization

Instructions for adding a new language are in [doc/localization.md](doc/localization.md).


## Commands

| Command | Purpose |
|---|---|
| `/start` | Access check, Immich key input and greeting. |
| `/settings` | Immich key, tracker link, location windows, map, period album and language. |
| `/status` | Information about the last upload, active album and tracker point. |
| `/albums` | Management of albums, members and public links. |
| `/search` | Smart search for photos and videos in the Immich library. |
| `/face` | Tagging people, setting names, birth dates, covers and merging profiles. |
| `/help` | Help. |
| `/forget` | Deleting the tracker point history. |
| `/invite` | One-time invite link for 24 hours (admins only). |
| `/users` | List of bot users (admins only). |
| `/allow <id>`, `/deny <id>` | Grant or revoke access by Telegram ID (admins only). |
| `/gpx` | Export of tracker points for a period to a GPX file (works with `DEBUG=true`). |

A new user without an invite gets a message with their Telegram ID, which must be passed to the administrator.

An invite works once through a link like `https://t.me/<bot>?start=inv_...`.


## Maintenance

### Backup

The database is in `./data/bot.db`, the same directory has `./data/tmp` for archive unpacking. Copy `./data` and `.env`.

Without `ENCRYPTION_KEY` the stored Immich keys cannot be read. Copying the database with `cp` while the bot runs is risky because of WAL. Make a filesystem snapshot or stop the container for the copy.

One archive may temporarily take up to 2 GB in `./data/tmp`, unpacked files up to 8 GB. Keep that much free space on the disk with `./data`.

### Update

```bash
docker compose pull
docker compose up -d
```

Database migrations run at start. Before an update make a copy of `./data`.

### Troubleshooting

- `permission denied` on a downloaded file: the bot and `telegram-bot-api` write to one volume. Set `BOT_UID` and `BOT_GID` to the owner of the files in the volume.
- The bot is silent after switching to the local API: check that `logOut` went through and `.env` has `TELEGRAM_API_URL=http://telegram-bot-api:8081`.
- The date is off by hours: the photo has no EXIF offset and no tracker point matched. Fix the date with the button on the card.
- A photo came without EXIF: Telegram compresses photos. Send them as a file.
- `permission not allowed` from Immich: the key lacks a permission from the list above.
- Inline results are empty or tiles do not load: check `PUBLIC_URL` or `MEDIA_PUBLIC_URL` from outside. The address must be HTTPS and reachable by Telegram.
- The bot exits at start with a `MEDIA_LINK_TTL` error: raise the value to `INLINE_CACHE_TIME` + 120 or more.
- A reply vanished after a few seconds: it is a service message about an error, they are deleted after 20 seconds. Screens and cards stay.
- The bot stopped waiting for an album name, Immich key or search query: a new command dropped the input. Repeat the step.

## Limits

- Encrypted OwnTracks payload is not supported.
- One date and one location per album message. Files from different places are fixed with the card buttons.
- Deleted assets go to the Immich trash and can be restored.

## Security

See [SECURITY.md](SECURITY.md).

## License

MIT

Licenses of Go modules: [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
