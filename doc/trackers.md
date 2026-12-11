[English](trackers.md) | [Русский](trackers.ru.md)

# Trackers

The bot determines coordinates from tracker data (Traccar, OwnTracks) or a Telegram location. The upload card always shows the source of the coordinates. If there is no suitable point close in time, the bot looks at photos already in Immich, then substitutes a location tag from a neighbouring upload or marks coordinates set manually.

The personal tracker link can be copied in `/settings`. It must be reachable from outside over HTTPS (more in [reverse-proxy.md](reverse-proxy.md)). When the link is reissued, the old address stops working at once, so it must be updated in the app settings.

## Telegram location

A regular location sent through the paperclip fixes one point. A live location saves coordinates as you move while it is active.

## Traccar Client

1. Install Traccar Client from [Google Play](https://play.google.com/store/apps/details?id=org.traccar.client) or the [App Store](https://apps.apple.com/app/traccar-client/id843156974).
2. Device identifier: any name, the bot does not use it.
3. Server URL: the link from `/settings`.
4. Turn on "Continuous tracking".
5. Location accuracy: High or Highest.
6. Use platform location: off. Otherwise the phone trusts raw GPS, and where GPS is spoofed the track jumps by tens of kilometres.
7. Interval: 60 to 300 seconds, distance: 50 to 100 metres.
8. Turn on saving points without a network and stop detection.
9. Permissions:
   - Android: precise location in "Always" mode, battery optimization is off for the app.
   - iOS: location access "Always", "Precise Location" is on, "Background App Refresh" is allowed.

## OwnTracks

1. Install OwnTracks.
2. Preferences, Mode: HTTP.
3. URL: the link from `/settings`.
4. Payload encryption: off, the bot does not decrypt the payload.
5. Turn on significant changes or background reporting.
6. Device ID can be anything, routing uses the token in the link.
