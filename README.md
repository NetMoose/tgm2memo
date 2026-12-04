# tgm2memo

[Русский README](docs/ru/README.md)

A Telegram bot that saves new messages from one group as Markdown notes in an Obsidian vault. It preserves formatting in messages and rich articles, adds Obsidian properties, and keeps each photo album together in one note.

Photos, audio, voice messages, and documents are stored in the vault’s `_resources` folder. Obsidian displays photos and plays supported audio formats in the note. Document links show the original filename. For files over 20 MB, the bot saves the note with an explanation.

## Setup

You need Docker Compose and a Telegram bot token from [@BotFather](https://t.me/BotFather).

1. Disable the bot’s Group Privacy with `/setprivacy` in BotFather, then add it to your group. If it is already a member, remove it and add it again.
2. Get the group’s numeric chat ID.

<details>
<summary>Find the chat ID</summary>

With the bot stopped, send `tgm2memo setup` to the group and run this command on a machine with Bash, curl, and jq.

```bash
bash <<'BASH'
set -o pipefail
read -r -s -p 'Telegram bot token: ' token </dev/tty || exit
printf '\n' >/dev/tty
printf 'url = "https://api.telegram.org/bot%s/getUpdates"\n' "$token" |
  curl -q -fsS --config - |
  jq -r '.result[] | .message | select(.text == "tgm2memo setup") | .chat |
    select(.type == "group" or .type == "supergroup") | .id'
BASH
```

</details>

### Download and configure

On the server, create a directory for the bot and run these commands from that directory to download [`compose.yaml`](compose.yaml) and [`.env.example`](.env.example).

```sh
curl -fsSLo compose.yaml https://raw.githubusercontent.com/NetMoose/tgm2memo/main/compose.yaml &&
curl -fsSLo .env.example https://raw.githubusercontent.com/NetMoose/tgm2memo/main/.env.example
```

Create `.env` from the template, then open it in a text editor and fill in the values below. If `.env` already exists, edit it in place.

```sh
test -e .env || install -m 600 .env.example .env
```

| Variable | Value |
| --- | --- |
| `TELEGRAM_BOT_TOKEN` | BotFather token |
| `TELEGRAM_CHAT_ID` | Numeric group ID, including the minus sign |
| `OBSIDIAN_NOTES_DIR` | Absolute path to the notes folder on the server |
| `OBSIDIAN_RESOURCES_DIR` | Absolute path to `_resources` at the vault root |
| `BOT_UID`, `BOT_GID` | Container user and group IDs, defaulting to `1000:1000` |

Both folders must already exist and be writable by the configured user. If vault sync runs as `www-data`, use the IDs from `id -u www-data` and `id -g www-data`.

### Start the bot

Once `.env` is filled in, run these commands in the same directory.

```sh
docker compose pull &&
docker compose up -d &&
docker compose logs -f tgm2memo
```

Send a message or photo to the group and open the new note in Obsidian. To open documents in external apps, enable **Show all file types** under **Files and links** in Obsidian.

[MIT License](LICENSE)
