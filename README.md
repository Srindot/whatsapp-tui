<div align="center">

<img src="assets/whatsapp-tui.svg" width="88" alt="">

# whatsapp-tui

**WhatsApp in your terminal, with vim keys.**

Photos, stickers, replies, reactions, polls and search, in Rosé Pine colours.

![A group chat with a photo and reactions](assets/screenshots/chat.png)

</div>

## Features

- **Vim-style keys**: normal, insert and visual modes, `j`/`k`, `gg`/`G`, `/` to search, `:q` to quit
- **Images in the terminal**: photos, profile pictures, animated stickers and GIFs (sharpest in [kitty](https://sw.kovidgoyal.net/kitty/))
- **Everything you do to a message**: reply, react, edit, forward, copy, save and delete
- **Polls**: see the results live and vote
- **Send files**: attach photos and documents, paste screenshots, drag and drop, and send stickers and GIFs
- **Search**: one chat's whole history, or every chat at once
- **Emoji**: type `:cry` for 😢 (the names GitHub and Slack use), or `ctrl+e` for a searchable emoji panel
- **Mentions**: `@name` in groups, with a jump to messages that mention you
- **Read receipts**: ticks for sent, delivered and read; chats you read here are marked read on your phone
- **Notifications** for new messages, one per message
- **Optional local AI** with [Ollama](https://ollama.com): suggestions as you type, and reply drafts. Runs on your machine only.

| Your chats | Polls | Replies |
|---|---|---|
| ![Chat list](assets/screenshots/chats.png) | ![Voting on a poll](assets/screenshots/poll.png) | ![Writing a reply](assets/screenshots/reply.png) |

## Installation

You need **Go** and a **C compiler** (for SQLite).

```bash
git clone https://github.com/Srindot/whatsapp-tui
cd whatsapp-tui
make install
```

This puts `whatsapp-tui` in `~/.local/bin` and adds **WhatsApp TUI** to your app menu and rofi.
Remove it with `make uninstall`.

<details>
<summary>Packages for your system</summary>

| Package | What for | |
|---|---|---|
| Go, gcc | building | required |
| kitty | sharp images and animations | recommended (other terminals show block-character images) |
| ffmpeg | GIFs and making stickers | optional |
| mpv | playing videos | optional |
| yazi | picking files to attach | optional |
| wl-clipboard | clipboard on Wayland | optional |

```bash
# Debian / Ubuntu
sudo apt install golang gcc ffmpeg mpv wl-clipboard
# Arch
sudo pacman -S go gcc ffmpeg mpv yazi wl-clipboard
# Fedora
sudo dnf install golang gcc ffmpeg-free wl-clipboard
# macOS
xcode-select --install && brew install go ffmpeg mpv yazi
```

Windows: use WSL with the Ubuntu line.

</details>

Want to look around first? `make demo` opens the app on made-up chats, without logging in.

## Usage

```bash
whatsapp-tui
```

The first time, scan the QR code on your phone: **WhatsApp → Settings → Linked devices → Link a device**.
Your chats then load in the background.

| Key | What it does |
|---|---|
| `j` `k` | move down / up |
| `enter` | open a chat |
| `i` | write a message · `enter` sends · `esc` stops writing |
| `v` | select messages, then: `enter` reply · `r` react · `e` edit · `f` forward · `y` copy · `d` delete · `space` view / vote |
| `a` | attach a file |
| `s` · `ctrl+s` | stickers and GIFs (`ctrl+s` works while typing) |
| `ctrl+e` · `:cry` | emoji panel · emoji by name while typing |
| `/` · `S` | search this chat · search all chats |
| `backspace` | back to the chat list |
| `?` | every key |
| `:q` | quit |

![The help screen](assets/screenshots/help.png)

The full guide is in [USAGE.md](USAGE.md). Settings live in `~/.config/whatsapp-tui/config.ini`.

**kitty users:** add these two lines to `kitty.conf` so `shift+enter` makes a new line and `ctrl+v` pastes images:

```conf
map --when-focus-on var:whatsapp_tui shift+enter send_text all \x1b\r
map --when-focus-on var:whatsapp_tui ctrl+v
```

## Credits

Built on [whatsmeow](https://github.com/tulir/whatsmeow), and started from [whatscli](https://github.com/normen/whatscli) (MIT).
Colours by [Rosé Pine](https://rosepinetheme.com).

This is an unofficial client, and using it may break WhatsApp's terms of service.
