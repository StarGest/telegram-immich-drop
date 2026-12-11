[English](localization.md) | [Русский](localization.ru.md)

# Translations

Bot texts are stored in `locales/*.json` as a flat list of `"key": "value"` pairs. `en.json` and `ru.json` are available out of the box.

Files are read from disk at start. The directory path is set by `LOCALES_DIR` (the Docker image uses `/app/locales`).

## How files are loaded

At start the bot reads all `*.json` files from `LOCALES_DIR`. `en.json` is loaded first, and the other translations add to it. If a key is missing in the chosen language, the bot takes the string from the English file.

The bot exits at start if:

- `en.json` is missing;
- there is no file for the language from `BOT_LANG`;
- any file does not parse as JSON.

## Add a language

1. Copy `en.json` to `<code>.json`, for example `de.json`.
2. Set the language name in `lang.name` (it is shown on the button): `"lang.name": "Deutsch"`.
3. Translate the values without changing the keys.
4. Restart the bot. The new language appears in `/settings` for all users at once.

To make a language the default one, set `BOT_LANG` in ENV. A user without a chosen language gets the texts from this file.

## Value format

- Placeholders `%s`, `%d` and `%[1]s` must match `en.json` in set and order.
- Plural forms are separated with the `|` character. English and Germanic languages need two forms (`"file|files"`), Russian and Slavic three (`"файл|файла|файлов"`).
- Messages are sent to Telegram with HTML markup. Closing and opening tags (`<b>`, `<i>`, `<a href="...">`) must be correct and match `en.json`, otherwise the Telegram API rejects the message.

Example:

```json
{
  "lang.name": "Deutsch",
  "upload.unsupported": "Dieser Anhangstyp wird nicht unterstützt.",
  "card.file_plural": "Datei|Dateien"
}
```

## Checking

A JSON error shows in the logs at start, the bot lists the file and the reason. After a fix restart the container:

```bash
docker compose restart telegram-immich-drop
```

If there are many translations, it is easier to keep your own directory outside and mount it over `/app/locales`:

```yaml
volumes:
  - ./locales:/app/locales:ro
```
