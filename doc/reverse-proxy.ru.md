[English](reverse-proxy.md) | [Русский](reverse-proxy.ru.md)

# HTTPS и reverse proxy

Бот слушает HTTP на порту 8080. Наружу его нужно вывести через reverse proxy по HTTPS: Traccar Client и OwnTracks не отправляют координаты по незашифрованному соединению.

Не публикуйте порт 8080 в интернет напрямую. Поставьте перед ботом любой reverse proxy (например, Nginx, Caddy или Traefik).

Один домен закрывает все маршруты: прием координат трекеров, медиассылки `/m/` и `/o/`, а также проверку `/healthz`. Разделять их по разным доменам нужно только в особых сценариях ниже.

## Nginx

```nginx
server {
    listen 443 ssl;
    server_name track.example.com;

    ssl_certificate     /etc/letsencrypt/live/track.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/track.example.com/privkey.pem;

    client_max_body_size 8m;
    access_log off;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        # original files can be large, do not buffer them
        proxy_buffering off;
        proxy_request_buffering off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

Директива `access_log off` необязательна. Но в URL передается токен доступа к медиафайлам, поэтому такие запросы лучше не сохранять в логах.

## Caddy

```
track.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Сертификат Caddy получит сам. Таймауты для больших файлов Caddy держит по умолчанию.

## Nginx Proxy Manager

1. Создайте Proxy Host. Domain Names: `track.example.com`.
2. Forward Hostname: IP docker-хоста, Forward Port: `8080`. Имя контейнера может не резолвиться, если NPM живёт в другой docker-сети.
3. Вкладка SSL: Request a new certificate, Force SSL, HTTP/2.
4. Вкладка Advanced:

```nginx
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
access_log off;
```

5. В `.env` укажите `PUBLIC_URL=https://track.example.com` и перезапустите бота.

## Отдельные домены для медиа

Иногда серверы Telegram не могут напрямую подключиться к IP-адресу основного домена из-за сетевых ограничений. В этом случае ссылки на медиа можно вынести на отдельный домен с CDN или прокси (например, через Cloudflare):

```ini
PUBLIC_URL=https://track.example.com
MEDIA_PUBLIC_URL=https://tgm.example.com
ORIGINAL_PUBLIC_URL=https://orig.example.com
```

`MEDIA_PUBLIC_URL` отдаёт плитки и видео для inline-поиска
`ORIGINAL_PUBLIC_URL` отдаёт оригиналы по кнопке "Оригинал".

Оба адреса должны начинаться с `https://`.

При использовании Cloudflare Free для `MEDIA_PUBLIC_URL` лучше вынести `ORIGINAL_PUBLIC_URL` на прямой домен без прокси CDN.

Для домена (`MEDIA_PUBLIC_URL`) откройте вкладку Advanced в Nginx Proxy Manager и разрешите только пути `/m/` и проверку сертификатов Let's Encrypt (`/.well-known/acme-challenge/`):

```nginx
if ($uri !~ ^/(m/|\.well-known/)) { return 404; }
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
client_max_body_size 1k;
access_log off;
```

Для домена с оригиналами (`ORIGINAL_PUBLIC_URL`) замените `/m/` на `/o/`. Блок `.well-known` нужен, чтобы работал HTTP-челлендж для выпуска и продления сертификата.

## Cloudflare

Cloudflare можно поставить перед доменом медиа, чтобы скрыть IP-адрес сервера. На бесплатном тарифе запрещена раздача тяжелых видеофайлов, поэтому через Cloudflare стоит пускать только `MEDIA_PUBLIC_URL`.

1. В разделе DNS включите проксирование для записи (оранжевое облако), а в SSL/TLS выберите режим `Full (strict)`.
2. В разделе Caching -> Cache Rules создайте правило для этого хоста с действием `Bypass cache`. Ссылки подписаны и постоянно меняются, поэтому кэшировать их не нужно.
3. Отключите Rocket Loader, Email Obfuscation (Scrape Shield) и Browser Integrity Check для этого хоста.
4. Если в Security Events блокируются запросы с User-Agent `TelegramBot (like TwitterBot)`, выключите Bot Fight Mode в разделе Security -> Bots. На тарифе Free нельзя добавить исключение для конкретного User-Agent.
5. Включайте `TRUST_CF_HEADER=true` только если весь трафик к боту идет строго через Cloudflare. Если основной домен или порт открыты напрямую без прокси Cloudflare, любой сможет подделать заголовок `CF-Connecting-IP` и обойти лимиты запросов.


Не пускайте через Cloudflare крупные оригиналы: бесплатный тариф не предназначен для раздачи тяжелых видеофайлов и снижает скорость скачивания. Для `/o/` лучше использовать отдельный домен без прокси Cloudflare.
