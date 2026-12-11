[English](reverse-proxy.md) | [Русский](reverse-proxy.ru.md)

# HTTPS and reverse proxy

The bot listens for HTTP on port 8080. It must be exposed outside through a reverse proxy over HTTPS: Traccar Client and OwnTracks do not send coordinates over an unencrypted connection.

Do not publish port 8080 to the internet directly. Put any reverse proxy in front of the bot (for example, Nginx, Caddy or Traefik).

One domain covers all routes: receiving tracker coordinates, media links `/m/` and `/o/`, and the `/healthz` check. Separating them into different domains is needed only in the special cases below.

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

The `access_log off` directive is optional. But the URL carries an access token to media files, so such requests are better kept out of logs.

## Caddy

```
track.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Caddy gets the certificate by itself. Caddy keeps default timeouts for large files.

## Nginx Proxy Manager

1. Create a Proxy Host. Domain Names: `track.example.com`.
2. Forward Hostname: the IP of the docker host, Forward Port: `8080`. The container name may not resolve if NPM lives in another docker network.
3. SSL tab: Request a new certificate, Force SSL, HTTP/2.
4. Advanced tab:

```nginx
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
access_log off;
```

5. Set `PUBLIC_URL=https://track.example.com` in `.env` and restart the bot.

## Separate domains for media

Sometimes Telegram servers cannot connect directly to the IP address of the main domain because of network restrictions. In this case media links can move to a separate domain with a CDN or proxy (for example, through Cloudflare):

```ini
PUBLIC_URL=https://track.example.com
MEDIA_PUBLIC_URL=https://tgm.example.com
ORIGINAL_PUBLIC_URL=https://orig.example.com
```

`MEDIA_PUBLIC_URL` serves tiles and videos for inline search
`ORIGINAL_PUBLIC_URL` serves originals through the "Original" button.

Both addresses must start with `https://`.

When using Cloudflare Free for `MEDIA_PUBLIC_URL`, it is better to move `ORIGINAL_PUBLIC_URL` to a direct domain without the CDN proxy.

For the domain (`MEDIA_PUBLIC_URL`) open the Advanced tab in Nginx Proxy Manager and allow only `/m/` paths and the Let's Encrypt certificate check (`/.well-known/acme-challenge/`):

```nginx
if ($uri !~ ^/(m/|\.well-known/)) { return 404; }
proxy_buffering off;
proxy_request_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
client_max_body_size 1k;
access_log off;
```

For the originals domain (`ORIGINAL_PUBLIC_URL`) replace `/m/` with `/o/`. The `.well-known` block is needed for the HTTP challenge to issue and renew the certificate.

## Cloudflare

Cloudflare can be put in front of the media domain to hide the server IP address. The free plan prohibits serving heavy video files, so only `MEDIA_PUBLIC_URL` should go through Cloudflare.

1. In the DNS section enable proxying for the record (orange cloud), and in SSL/TLS choose the `Full (strict)` mode.
2. In Caching -> Cache Rules create a rule for this host with the `Bypass cache` action. Links are signed and change constantly, so they do not need caching.
3. Turn off Rocket Loader, Email Obfuscation (Scrape Shield) and Browser Integrity Check for this host.
4. If Security Events block requests with the User-Agent `TelegramBot (like TwitterBot)`, turn off Bot Fight Mode in Security -> Bots. On the Free plan you cannot add an exception for a specific User-Agent.
5. Turn on `TRUST_CF_HEADER=true` only if all traffic to the bot goes strictly through Cloudflare. If the main domain or port is open directly without the Cloudflare proxy, anyone can fake the `CF-Connecting-IP` header and bypass request limits.


Do not send large originals through Cloudflare: the free plan is not meant for serving heavy video files and reduces download speed. A separate domain without the Cloudflare proxy is better for `/o/`.
