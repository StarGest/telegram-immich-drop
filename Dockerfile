ARG GO_VERSION=1.26

# go cross compiles, only the small runtime stage runs under qemu
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/bot ./cmd/bot

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata exiftool

# same uid as telegram-bot-api, files in the shared volume are 750
RUN addgroup -S -g 101 bot && adduser -S -u 101 -G bot bot \
    && mkdir -p /data && chown bot:bot /data

WORKDIR /app
COPY --from=build /out/bot /app/bot
# locales are read from disk, mount your own over /app/locales
COPY locales /app/locales
COPY LICENSE THIRD_PARTY_LICENSES.md /app/
# host umask may leave the files unreadable for the bot user
RUN chmod -R a+rX /app/locales

ENV DB_PATH=/data/bot.db
ENV LOCALES_DIR=/app/locales
VOLUME ["/data"]
EXPOSE 8080

USER bot
ENTRYPOINT ["/app/bot"]
