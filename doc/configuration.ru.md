[English](configuration.md) | [Русский](configuration.ru.md)

# Дополнительные переменные

Обязательные переменные описаны в [README](../README.ru.md#обязательные-переменные).

| Переменная | По умолчанию | Описание |
|---|---|---|
| `TELEGRAM_API_URL` | `http://telegram-bot-api:8081` | Адрес локального сервера Bot API. |
| `IMMICH_PUBLIC_URL` | нет | Внешний адрес веб-интерфейса Immich. Нужен для ссылки на альбом в карточке загрузки. |
| `LISTEN_ADDR` | `:8080` | Адрес и порт HTTP-сервера внутри контейнера. |
| `HTTP_PORT` | `8080` | Порт на хосте для `docker-compose.yml`. |
| `DB_PATH` | `/data/bot.db` | Путь к файлу базы данных SQLite. |
| `TRACKER_MATCH_WINDOW_MINUTES` | `120` | Максимальный разброс по времени между снимком и точкой трекера в минутах. |
| `IMMICH_GEO_WINDOW_MINUTES` | `120` | Максимальный разброс по времени между файлом и фото в Immich в минутах. Поиск начинается с 15 минут и расширяется шагом 15 минут до этого значения. Меняется в `/settings` (30 мин - 6 ч). |
| `GEO_CLUSTER_RADIUS_METERS` | `2000` | Радиус в метрах, в котором точки фото из Immich считаются одним местом (положительное целое). Меняется в `/settings` (500 м - 10 км). |
| `BATCH_GEO_FALLBACK_WINDOW_HOURS` | `12` | Максимальный интервал до соседней загрузки с геолокацией в часах. |
| `BATCH_WINDOW_SECONDS` | `300` | Время ожидания остальных файлов альбома или архива для одной карточки. |
| `LOCATION_RETENTION_DAYS` | `90` | Срок хранения точек трекера в днях. Старые записи удаляются. |
| `LOCATION_MAX_ACCURACY_M` | `100` | Порог точности GPS в метрах. Точки с худшей точностью отбрасываются. |
| `TRACKER_MAX_SPEED_KMH` | `250` | Порог скорости в км/ч для проверки на подмену GPS. Значение `0` отключает проверку. |
| `DEFAULT_TIMEZONE` | `Europe/Moscow` | Часовой пояс IANA (например, `Europe/Berlin`), когда координаты отсутствуют. |
| `DEFAULT_MAP` | `osm` | Карта для новых пользователей: `osm`, `google` или `yandex`. Меняется в `/settings`. |
| `GEOCODER` | `immich` | Провайдер адресов: `immich` или `nominatim`. Nominatim отдает названия на языке пользователя, Immich на языке сервера. |
| `NOMINATIM_URL` | `https://nominatim.openstreetmap.org` | Адрес сервера Nominatim. |
| `NOMINATIM_USER_AGENT` | нет | Обязателен при `GEOCODER=nominatim`. Формат: `telegram-immich-drop/1.0 (admin@example.com)`. |
| `MAX_CONCURRENT_UPLOADS` | `2` | Число одновременных загрузок в Immich (целое число, минимум 1). |
| `ALBUM_PAGE_SIZE` | `20` | Количество альбомов на одной странице выбора (минимум 1, максимум 50). |
| `LOG_LEVEL` | `info` | Уровень логирования: `debug`, `info`, `warn` или `error`. |
| `DEBUG` | `false` | Включает команду `/gpx` и отключает кэширование inline-ответов. |
| `BOT_LANG` | `en` | Язык интерфейса по умолчанию (имя файла из `LOCALES_DIR` без расширения `.json`). |
| `LOCALES_DIR` | `./locales` | Каталог с JSON-файлами переводов. |
| `MEDIA_PUBLIC_URL` | `PUBLIC_URL` | Публичный HTTPS-адрес для ссылок `/m/` (плитки и превью-видео). |
| `ORIGINAL_PUBLIC_URL` | `MEDIA_PUBLIC_URL` | Публичный HTTPS-адрес для ссылок `/o/` (оригиналы файлов). |
| `MEDIA_SIGNING_SECRET` | из `ENCRYPTION_KEY` | Ключ в base64 (минимум 32 байта) для подписи медиассылок. |
| `MEDIA_SIGNING_SECRET_OLD` | нет | Старый секрет на время ротации. Подписанные им ссылки продолжают работать. |
| `MEDIA_LINK_TTL` | `600` | Время жизни ссылок на плитки и видео в секундах (минимум `INLINE_CACHE_TIME` + 120). |
| `ORIGINAL_LINK_TTL` | `2592000` | Время жизни ссылки "Оригинал" в секундах (`0` убирает ограничение, иначе не меньше `MEDIA_LINK_TTL`). |
| `INLINE_PAGE_SIZE` | `20` | Число результатов на страницу в inline-поиске (минимум 1, максимум 50). |
| `INLINE_MAX_RESULTS` | `100` | Максимум результатов на один inline-запрос (не меньше `INLINE_PAGE_SIZE`). |
| `INLINE_CACHE_TIME` | `60` | Время кэширования inline-ответа на серверах Telegram в секундах (`0` допустим; при `DEBUG=true` всегда `0`). |
| `INLINE_MIN_QUERY_LEN` | `2` | Минимальная длина запроса для inline-поиска. Более короткий ввод возвращает пустой список. |
| `INLINE_QUERY_TIMEOUT` | `7` | Таймаут ожидания ответа от поиска Immich в секундах. |
| `INLINE_VIDEO_MAX_MB` | `20` | Лимит размера видео для inline-поиска в МБ. Файлы больше этого порога уходят как фото-плитка. |
| `TRUST_CF_HEADER` | `false` | Читать IP клиента для лимитов из `CF-Connecting-IP`. Включайте только если бот закрыт Cloudflare целиком. |
| `BOT_VERSION` | `latest` | Тег Docker-образа из `ghcr.io` для `docker-compose.yml`. |
| `BOT_UID`, `BOT_GID` | `101` | UID и GID пользователя внутри контейнера бота для `docker-compose.yml`. |

Часть параметров проверяется при запуске бота:

- `MEDIA_LINK_TTL` не может быть меньше `INLINE_CACHE_TIME` + 120.
- `ORIGINAL_LINK_TTL` должен быть равен `0` или быть не меньше `MEDIA_LINK_TTL`.
- `MEDIA_PUBLIC_URL` и `ORIGINAL_PUBLIC_URL` должны начинаться с `https://`.

При нарушении этих условий бот завершает работу и выводит список проблемных переменных в лог.


## Nominatim

По умолчанию за обратное геокодирование отвечает Immich. Для вывода адресов на языке выбранной локали подключите Nominatim:

```ini
GEOCODER=nominatim
NOMINATIM_URL=https://nominatim.openstreetmap.org
NOMINATIM_USER_AGENT=telegram-immich-drop/1.0 (admin@example.com)
```

Публичный API OpenStreetMap требует контакт владельца в `User-Agent`, поэтому при `GEOCODER=nominatim` переменная `NOMINATIM_USER_AGENT` обязательна. Если у вас развернут свой сервер Nominatim, укажите его адрес в `NOMINATIM_URL`.

## Ротация MEDIA_SIGNING_SECRET

Перенесите текущее значение в `MEDIA_SIGNING_SECRET_OLD`, задайте новый `MEDIA_SIGNING_SECRET` и перезапустите бота. Ссылки со старым секретом продолжат работать, пока заполнена `MEDIA_SIGNING_SECRET_OLD`. Удалить ее можно после истечения `ORIGINAL_LINK_TTL` (или позже, если срок жизни не ограничен).
