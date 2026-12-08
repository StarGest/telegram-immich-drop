ARG GO_VERSION=1.26

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bot ./cmd/bot

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata exiftool

# same uid as telegram-bot-api, files in the shared volume are 750
RUN addgroup -S -g 101 bot && adduser -S -u 101 -G bot bot \
    && mkdir -p /data && chown bot:bot /data

WORKDIR /app
COPY --from=build /out/bot /app/bot
# locales are read from disk, mount your own over /app/locales
COPY locales /app/locales
# host umask may leave the files unreadable for the bot user
RUN chmod -R a+rX /app/locales

ENV DB_PATH=/data/bot.db
ENV LOCALES_DIR=/app/locales
VOLUME ["/data"]
EXPOSE 8080

USER bot
ENTRYPOINT ["/app/bot"]
