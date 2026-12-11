[English](configuration.md) | [Русский](configuration.ru.md)

# Optional variables

Required variables are described in the [README](../README.md#required-variables).

| Variable | Default | Description |
|---|---|---|
| `TELEGRAM_API_URL` | `http://telegram-bot-api:8081` | Address of the local Bot API server. |
| `IMMICH_PUBLIC_URL` | none | External address of the Immich web interface. Needed for the album link on the upload card. |
| `LISTEN_ADDR` | `:8080` | Address and port of the HTTP server inside the container. |
| `HTTP_PORT` | `8080` | Host port for `docker-compose.yml`. |
| `DB_PATH` | `/data/bot.db` | Path to the SQLite database file. |
| `TRACKER_MATCH_WINDOW_MINUTES` | `120` | Maximum time difference between a snapshot and a tracker point in minutes. |
| `IMMICH_GEO_WINDOW_MINUTES` | `120` | Maximum time difference between a file and a photo in Immich in minutes. The search starts at 15 minutes and widens in 15 minute steps up to this value. Changed in `/settings` (30 min - 6 h). |
| `GEO_CLUSTER_RADIUS_METERS` | `2000` | Radius in metres within which points of Immich photos count as one place (positive integer). Changed in `/settings` (500 m - 10 km). |
| `BATCH_GEO_FALLBACK_WINDOW_HOURS` | `12` | Maximum interval to a neighbouring upload with a location in hours. |
| `BATCH_WINDOW_SECONDS` | `300` | Wait time for the other files of an album or archive for one card. |
| `LOCATION_RETENTION_DAYS` | `90` | Tracker point retention in days. Older records are deleted. |
| `LOCATION_MAX_ACCURACY_M` | `100` | GPS accuracy threshold in metres. Points with worse accuracy are dropped. |
| `TRACKER_MAX_SPEED_KMH` | `250` | Speed threshold in km/h for the GPS spoofing check. The value `0` turns the check off. |
| `DEFAULT_TIMEZONE` | `Europe/Moscow` | IANA time zone (for example, `Europe/Berlin`) when coordinates are missing. |
| `DEFAULT_MAP` | `osm` | Map for new users: `osm`, `google` or `yandex`. Changed in `/settings`. |
| `GEOCODER` | `immich` | Address provider: `immich` or `nominatim`. Nominatim returns names in the user's language, Immich in the server language. |
| `NOMINATIM_URL` | `https://nominatim.openstreetmap.org` | Nominatim server address. |
| `NOMINATIM_USER_AGENT` | none | Required with `GEOCODER=nominatim`. Format: `telegram-immich-drop/1.0 (admin@example.com)`. |
| `MAX_CONCURRENT_UPLOADS` | `2` | Number of simultaneous uploads to Immich (integer, minimum 1). |
| `ALBUM_PAGE_SIZE` | `20` | Number of albums per picker page (minimum 1, maximum 50). |
| `LOG_LEVEL` | `info` | Logging level: `debug`, `info`, `warn` or `error`. |
| `DEBUG` | `false` | Turns on the `/gpx` command and disables inline answer caching. |
| `BOT_LANG` | `en` | Default interface language (file name from `LOCALES_DIR` without the `.json` extension). |
| `LOCALES_DIR` | `./locales` | Directory with JSON translation files. |
| `MEDIA_PUBLIC_URL` | `PUBLIC_URL` | Public HTTPS address for `/m/` links (tiles and preview videos). |
| `ORIGINAL_PUBLIC_URL` | `MEDIA_PUBLIC_URL` | Public HTTPS address for `/o/` links (original files). |
| `MEDIA_SIGNING_SECRET` | from `ENCRYPTION_KEY` | base64 key (minimum 32 bytes) for signing media links. |
| `MEDIA_SIGNING_SECRET_OLD` | none | Old secret during rotation. Links signed with it keep working. |
| `MEDIA_LINK_TTL` | `600` | Lifetime of tile and video links in seconds (minimum `INLINE_CACHE_TIME` + 120). |
| `ORIGINAL_LINK_TTL` | `2592000` | Lifetime of the "Original" link in seconds (`0` removes the limit, otherwise not less than `MEDIA_LINK_TTL`). |
| `INLINE_PAGE_SIZE` | `20` | Number of results per page in inline search (minimum 1, maximum 50). |
| `INLINE_MAX_RESULTS` | `100` | Maximum results per inline query (not less than `INLINE_PAGE_SIZE`). |
| `INLINE_CACHE_TIME` | `60` | Inline answer cache time on Telegram servers in seconds (`0` is allowed; with `DEBUG=true` always `0`). |
| `INLINE_MIN_QUERY_LEN` | `2` | Minimum query length for inline search. Shorter input returns an empty list. |
| `INLINE_QUERY_TIMEOUT` | `7` | Timeout for an Immich search response in seconds. |
| `INLINE_VIDEO_MAX_MB` | `20` | Video size limit for inline search in MB. Bigger files go as a photo tile. |
| `TRUST_CF_HEADER` | `false` | Read the client IP for rate limits from `CF-Connecting-IP`. Turn it on only if the bot is fully behind Cloudflare. |
| `BOT_VERSION` | `latest` | Docker image tag from `ghcr.io` for `docker-compose.yml`. |
| `BOT_UID`, `BOT_GID` | `101` | UID and GID of the user inside the bot container for `docker-compose.yml`. |

Some parameters are checked at bot start:

- `MEDIA_LINK_TTL` cannot be less than `INLINE_CACHE_TIME` + 120.
- `ORIGINAL_LINK_TTL` must be `0` or not less than `MEDIA_LINK_TTL`.
- `MEDIA_PUBLIC_URL` and `ORIGINAL_PUBLIC_URL` must start with `https://`.

If these conditions are violated, the bot exits and prints the list of broken variables to the log.


## Nominatim

By default Immich does the reverse geocoding. To get addresses in the language of the selected locale, connect Nominatim:

```ini
GEOCODER=nominatim
NOMINATIM_URL=https://nominatim.openstreetmap.org
NOMINATIM_USER_AGENT=telegram-immich-drop/1.0 (admin@example.com)
```

The public OpenStreetMap API requires an owner contact in `User-Agent`, so `NOMINATIM_USER_AGENT` is required with `GEOCODER=nominatim`. If you run your own Nominatim server, put its address into `NOMINATIM_URL`.

## Rotating MEDIA_SIGNING_SECRET

Move the current value to `MEDIA_SIGNING_SECRET_OLD`, set a new `MEDIA_SIGNING_SECRET` and restart the bot. Links with the old secret keep working while `MEDIA_SIGNING_SECRET_OLD` is filled. You can delete it after `ORIGINAL_LINK_TTL` expires (or later if the lifetime is unlimited).
