# tgm2memo

[English README](../../README.md)

Бот сохраняет новые сообщения из одной группы Telegram в виде Markdown-заметок в хранилище Obsidian. Он переносит оформление сообщений и статей, добавляет свойства Obsidian и сохраняет каждый фотоальбом в одной заметке.

Фотографии, аудио, голосовые сообщения и документы сохраняются в папке `_resources` хранилища. Obsidian показывает фотографии и воспроизводит поддерживаемые форматы аудио прямо в заметке. Ссылки на документы подписаны исходными именами файлов. Для файла больше 20 МБ бот сохраняет заметку с пояснением.

## Настройка

Понадобятся Docker Compose и токен бота от [@BotFather](https://t.me/BotFather).

1. Отключите режим приватности бота в BotFather командой `/setprivacy`, затем добавьте бота в группу. Если он уже в группе, удалите его и добавьте снова.
2. Узнайте числовой ID группы.
3. В каталоге проекта создайте `.env` и заполните указанные ниже поля.

<details>
<summary>Как узнать ID группы</summary>

Остановите бота, если он запущен, отправьте в группу сообщение `tgm2memo setup` и выполните команду на машине с Bash, curl и jq.

```bash
bash <<'BASH'
set -o pipefail
read -r -s -p 'Токен Telegram-бота: ' token </dev/tty || exit
printf '\n' >/dev/tty
printf 'url = "https://api.telegram.org/bot%s/getUpdates"\n' "$token" |
  curl -q -fsS --config - |
  jq -r '.result[] | .message | select(.text == "tgm2memo setup") | .chat |
    select(.type == "group" or .type == "supergroup") | .id'
BASH
```

</details>

```sh
test -e .env || install -m 600 .env.example .env
```

| Переменная | Значение |
| --- | --- |
| `TELEGRAM_BOT_TOKEN` | Токен от BotFather |
| `TELEGRAM_CHAT_ID` | Числовой ID группы со знаком минус |
| `OBSIDIAN_NOTES_DIR` | Абсолютный путь к папке заметок на сервере |
| `OBSIDIAN_RESOURCES_DIR` | Абсолютный путь к папке `_resources` в корне хранилища |
| `BOT_UID`, `BOT_GID` | UID и GID пользователя контейнера, по умолчанию `1000:1000` |

Обе папки должны существовать и быть доступны на запись указанному пользователю. Если синхронизация хранилища работает от `www-data`, используйте значения из `id -u www-data` и `id -g www-data`.

```sh
docker compose pull
docker compose up -d
docker compose logs -f tgm2memo
```

Отправьте сообщение или фото в группу и откройте новую заметку в Obsidian. Чтобы открывать документы во внешних приложениях, включите **Показывать все типы файлов** в разделе **Файлы и ссылки** настроек Obsidian.

[Лицензия MIT](../../LICENSE)
