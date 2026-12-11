[English](README.md) | [Русский](README.ru.md)

# Immich Telegram bot

Telegram-бот для удобной загрузки медиа в Immich. Просто отправьте или перешлите ему фото, видео или архив - файл сохранится в вашу библиотеку с оригинальной датой съёмки, подписью и геолокацией. Если в самом файле нет GPS-меток, бот автоматически подтянет координаты из вашего трекера или возьмёт местоположение из предыдущей загрузки, близкой по времени съёмки.

Бот работает через локальный сервер Telegram Bot API, поэтому принимает файлы до 2 ГБ. Файлы больше 2 ГБ бот не скачивает и пишет об этом в чат.

| Карточка загрузки | Альбом | Публичная ссылка | Настройки |
|---|---|---|---|
| <img src="doc/screenshots/ru-upload-result-card.jpg" width="200"> | <img src="doc/screenshots/ru-album.jpg" width="200"> | <img src="doc/screenshots/ru-share-link.jpg" width="200"> | <img src="doc/screenshots/ru-bot-settings.jpg" width="200"> |

## Возможности

- Фото, видео, кружки, GIF, документы и пересланные сообщения. Форматы JPG, PNG, HEIC/HEIF, AVIF, WebP, TIFF, RAW (DNG, CR2, CR3, NEF, ARW и другие), MOV, MP4, MKV, WebM, AVI, 3GP.
- Архивы zip, rar, 7z и tar (в том числе gz, bz2, xz).
- Live Photo с iPhone и пары файлов с одинаковым именем склеиваются в Immich в одно живое фото.
- Чтение даты съемки из EXIF, метаданных видео и имени файла. Часовой пояс бот вычисляет по координатам GPS.
- Определение геолокации по GPS-меткам в файле, данным трекера, трансляции геопозиции в Telegram или соседнего по времени снимка. Проверка на подмену GPS.
- Работа с альбомами: добавление в свои и общие альбомы, быстрый повтор последнего выбора и автозагрузка в выбранный альбом на заданный срок (например, на время поездки). Также прямо из бота можно создавать, переименовывать и удалять альбомы, управлять участниками, настраивать публичные ссылки с короткими адресами и получать уведомления о приглашениях.
- Разметка людей из Immich. Позволяет подписать кластеры лиц, указать дату рождения, выбрать главное фото, скрыть лишние профили и объединить дубликаты.
- У каждого пользователя свой API-ключ Immich (хранится в зашифрованном виде), поэтому файлы попадают в библиотеку отправителя. Для GPS-трекера выдается отдельная персональная ссылка.
- Умный поиск по своей библиотеке Immich: через `/search` или ввод `@bot` в любом чате.
- Локализация. Из коробки доступны английский и русский.


## Быстрый старт

### Что нужно

- Docker и Docker Compose v2 на amd64 или arm64.
- Сервер Immich версии 3.x с сетевым доступом из контейнера бота.
- Go 1.26, если собираете образ из исходников.

### Токены

1. `BOT_TOKEN`: у [@BotFather](https://t.me/BotFather), команда `/newbot`.
2. `TELEGRAM_API_ID` и `TELEGRAM_API_HASH` — получите на [my.telegram.org](https://my.telegram.org) в разделе API development tools.

### docker-compose.yml

```yaml
services:
  telegram-bot-api:
    image: aiogram/telegram-bot-api:latest
    restart: unless-stopped
    environment:
      TELEGRAM_API_ID: ${TELEGRAM_API_ID}
      TELEGRAM_API_HASH: ${TELEGRAM_API_HASH}
      # локальный режим снимает лимит 20 МБ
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
    # telegram-bot-api пишет файлы как 101:101, бот должен читать их под тем же uid
    user: "${BOT_UID:-101}:${BOT_GID:-101}"
    env_file: .env
    depends_on:
      telegram-bot-api:
        condition: service_healthy
    ports:
      - "8080:8080"
    volumes:
      # общий volume с telegram-bot-api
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

Бот подключается к стандартной `immich_default` от контейнеров Immich. При другом имени сети поменяйте его в `networks.immich.name`.

Порт 8080 работает по HTTP. Для GPS-трекеров и inline-ссылок Telegram нужен HTTPS, поэтому перед ботом ставят reverse proxy (примеры есть в [doc/reverse-proxy.ru.md](doc/reverse-proxy.ru.md)). В Nginx или Caddy достаточно направить трафик всего домена на этот порт.

### .env

```ini
BOT_TOKEN=123456:ABC...
TELEGRAM_API_ID=1234567
TELEGRAM_API_HASH=abcdef0123456789

# адрес Immich из контейнера бота
IMMICH_URL=http://immich-server:2283

# публичный HTTPS-адрес бота
PUBLIC_URL=https://track.example.com

# ваш Telegram ID, можно перечислить несколько админов через запятую
ADMIN_IDS=123456789

# openssl rand -base64 32
ENCRYPTION_KEY=
```

Ключ для `ENCRYPTION_KEY` сгенерируйте командой `openssl rand -base64 32` и вставьте результат в `.env`. Остальные переменные необязательны.

### Запуск

```bash
mkdir -p data && sudo chown -R 101:101 data
docker compose up -d
docker compose logs -f telegram-immich-drop
```

`telegram-bot-api` сохраняет скачанные файлы от пользователя 101:101 с правами 750. Бот работает под теми же uid и gid и читает файлы из общего volume. Каталог `./data` тоже должен принадлежать 101:101.

При первом старте бот один раз вызывает `logOut` на облачном Bot API. Без этого локальный сервер не получает обновления.

### Первая настройка

1. Отправьте боту `/start`. Telegram ID из `ADMIN_IDS` получает доступ автоматически.
2. Создайте API-ключ Immich по инструкции ниже и отправьте его боту.
3. Ссылка для трекера и остальные настройки находятся в `/settings`.
4. Другим пользователям выдайте доступ через `/invite`.

### Inline-поиск

Включите режим у [@BotFather](https://t.me/BotFather): отправьте `/setinline`, выберите бота и задайте подсказку (например, `Поиск по фото...`). После этого ввод `@bot запрос` в любом чате показывает фото и видео из библиотеки того пользователя, который делает запрос. Поиск работает только для зарегистрированных в боте пользователей.

## Ключ Immich

1. Войдите в Immich под своим пользователем. Ключ принадлежит аккаунту, файлы попадут в его библиотеку.
2. Аватар в правом верхнем углу, Account Settings.
3. API Keys, New API Key.
4. Отметьте права из списка ниже.
5. Создайте ключ и скопируйте его сразу, второй раз Immich его не покажет.

<details>
<summary>Права ключа</summary>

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

Если прав не хватает, бот сохранит ключ и покажет список недостающих.

Пользователям без доступа от администратора или инвайта бот вообще не отвечает.

Тем, кому доступ открыт, без API-ключа доступна только команда `/start`. 

После 10 неверных ключей подряд бот блокирует пользователя на 12 часов.

## Геолокация и трекеры

Бот определяет координаты в строгом порядке: GPS-метки из самого файла, трекер автора пересылки, ваш личный трекер или соседний по времени снимок с геолокацией. Все входящие точки проходят проверку на подмену GPS.

Точки принимаются из Traccar Client, OwnTracks и трансляции геопозиции Telegram. Пошаговая настройка каждого: [doc/trackers.ru.md](doc/trackers.ru.md). Адреса мест через Nominatim: [doc/configuration.ru.md](doc/configuration.ru.md#nominatim).


## Конфигурация

### Обязательные переменные

| Переменная | Значение |
|---|---|
| `BOT_TOKEN` | Токен бота от [@BotFather](https://t.me/BotFather). |
| `TELEGRAM_API_ID` | Положительное целое число из my.telegram.org. |
| `TELEGRAM_API_HASH` | Хэш приложения из my.telegram.org. |
| `IMMICH_URL` | Адрес Immich внутри сети контейнеров, например `http://immich-server:2283`. |
| `PUBLIC_URL` | Публичный HTTPS-адрес бота, например `https://track.example.com`. Принимает точки трекеров и отдает ссылки `/m/` и `/o/`. |
| `ADMIN_IDS` | Telegram ID администраторов через запятую. Они получают доступ автоматически. |
| `ENCRYPTION_KEY` | Ключ длиной 32 байта в base64 (`openssl rand -base64 32`). Шифрует ключи Immich в базе. |

Остальные переменные необязательны, список с описаниями: [doc/configuration.ru.md](doc/configuration.ru.md).


## Локализация

Инструкция по добавлению нового языка находится в [doc/localization.ru.md](doc/localization.ru.md).


## Команды

| Команда | Назначение |
|---|---|
| `/start` | Проверка доступа, ввод ключа Immich и приветствие. |
| `/settings` | Ключ Immich, ссылка трекера, окна гео, карта, альбом на период и язык. |
| `/status` | Информация о последней загрузке, активном альбоме и точке трекера. |
| `/albums` | Управление альбомами, участниками и публичными ссылками. |
| `/search` | Умный поиск фото и видео в библиотеке Immich. |
| `/face` | Разметка людей, настройка имен, дат рождения, обложек и слияние профилей. |
| `/help` | Справка. |
| `/forget` | Удаление истории точек трекера. |
| `/invite` | Одноразовая ссылка-приглашение на 24 часа (только для админов). |
| `/users` | Список пользователей бота (только для админов). |
| `/allow <id>`, `/deny <id>` | Выдача или отзыв доступа по Telegram ID (только для админов). |
| `/gpx` | Выгрузка точек трекера за период в файл GPX (работает при `DEBUG=true`). |

Новый пользователь без приглашения получает сообщение со своим Telegram ID, который нужно передать администратору.

Приглашение срабатывает один раз по ссылке вида `https://t.me/<bot>?start=inv_...`.


## Обслуживание

### Бэкап

База лежит в `./data/bot.db`, там же каталог `./data/tmp` для распаковки архивов. Копируйте `./data` и `.env`.

Без `ENCRYPTION_KEY` сохранённые ключи Immich не прочитать. Копирование базы через `cp` при работающем боте рискованно из-за WAL. Делайте снимок файловой системы или остановите контейнер на время копирования.

Один архив может временно занять до 2 ГБ в `./data/tmp`, распакованные файлы до 8 ГБ. Держите столько свободного места на диске с `./data`.

### Обновление

```bash
docker compose pull
docker compose up -d
```

Миграции базы применяются при старте. Перед обновлением сделайте копию `./data`.

### Если что-то не работает

- `permission denied` на скачанном файле: бот и `telegram-bot-api` пишут в один volume. Задайте `BOT_UID` и `BOT_GID` равными владельцу файлов в volume.
- Бот молчит после перехода на локальный API: проверьте, что `logOut` прошёл и в `.env` стоит `TELEGRAM_API_URL=http://telegram-bot-api:8081`.
- Дата сдвинута на несколько часов: в EXIF нет offset, а точка трекера не нашлась. Поправьте дату кнопкой на карточке.
- Фото пришло без EXIF: Telegram сжимает фото. Отправляйте файлом.
- `permission not allowed` от Immich: ключу не хватает права из списка выше.
- Inline-результаты пустые или плитки не грузятся: проверьте `PUBLIC_URL` или `MEDIA_PUBLIC_URL` снаружи. Адрес должен быть HTTPS и доступен Telegram.
- Бот завершается при старте с ошибкой про `MEDIA_LINK_TTL`: поднимите значение до `INLINE_CACHE_TIME` + 120 или больше.
- Ответ пропал через несколько секунд: это служебное сообщение об ошибке, они удаляются через 20 секунд. Экраны и карточки остаются.
- Бот перестал ждать имя альбома, ключ Immich или запрос поиска: ввод сбросила новая команда. Повторите шаг.

## Ограничения

- Зашифрованная нагрузка OwnTracks не поддерживается.
- Одна дата и одно гео на сообщение-альбом. Файлы из разных мест правятся кнопками карточки.
- Удалённые ассеты попадают в корзину Immich и восстанавливаются.

## Безопасность

См. [SECURITY.md](SECURITY.md).

## Лицензия

MIT

Лицензии Go-модулей: [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
