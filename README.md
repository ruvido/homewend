<p align="center">
  <a href="https://homewend.app/?src=github">
    <img src="docs/assets/logo.svg" alt="Homewend" width="96" />
  </a>
</p>

<h1 align="center">Homewend</h1>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0" /></a>
  <img src="https://img.shields.io/badge/platform-Linux%20%7C%20Mac%20and%20Windows%20soon-lightgrey.svg" alt="Platform: Linux; Mac and Windows soon" />
  <a href="https://scorecard.dev/viewer/?uri=github.com/ruvido/homewend"><img src="https://api.scorecard.dev/projects/github.com/ruvido/homewend/badge" alt="OpenSSF Scorecard" /></a>
  <a href="https://github.com/ruvido/homewend/actions/workflows/codeql.yml"><img src="https://github.com/ruvido/homewend/actions/workflows/codeql.yml/badge.svg" alt="CodeQL" /></a>
</p>

<p align="center">
  <strong>All your photos, at home.</strong>
</p>

<p align="center">
  A desktop app that brings your whole Google Photos library to your own disk,<br />
  puts it in order with your cards and old folders, and checks that it all arrived.
</p>

<p align="center">
  <a href="https://github.com/ruvido/homewend/releases/latest/download/Homewend-linux-x86_64.AppImage"><img src="https://img.shields.io/badge/Download_for_Linux-AppImage-2f6feb?style=for-the-badge&amp;logo=linux&amp;logoColor=white" alt="Download for Linux" height="40" /></a>
</p>

<p align="center">
  Mac and Windows coming soon · <a href="https://homewend.app/?src=github">homewend.app</a>
</p>

Free and open source. Your photos go from Google to your disk, and never pass through our servers.

> **Homewend is in beta testing.** Keep a second copy of your photos. Something wrong? [Open an issue](https://github.com/ruvido/homewend/issues).

## ✨ What it does

- **Google Photos, brought home.** Sign in to Google in your own browser and press one button. Homewend asks Google Takeout for the export, waits while Google prepares it, downloads every archive and unpacks it. If the connection drops or the computer sleeps, it carries on where it stopped.
- **Checked.** Every file is counted against the list Google puts in the export; anything missing is named.
- **One library.** Cards, old folders and a Takeout you already downloaded go into the same library, without duplicates: a photo already there is not copied again. Your card is never touched.
- **Plain folders.** By year and month, albums beside them, readable without Homewend, on any computer.
- **A library you can see.** Browse it by year, month and album, and check with your own eyes that it is all there.
- **Untouched.** Your photos are never modified.

## 🚀 Coming soon

- **Mac and Windows.**
- **A phone app** that backs up your phone to this library at home and frees up space on the phone, with your whole library still on it.

## ⬇️ Install

**Linux.** Download `Homewend-linux-x86_64.AppImage` from the [latest release](https://github.com/ruvido/homewend/releases/latest), then:

```sh
chmod +x Homewend-*.AppImage
./Homewend-*.AppImage
```

The first time it opens, Homewend adds itself to your application menu. Sign-in needs Chrome, Chromium, Brave or Edge installed: Google's sign-in opens in a window of its own, never inside the app.

Thumbnails of videos need ffmpeg: `sudo apt install ffmpeg` on Ubuntu, `sudo dnf install ffmpeg-free` on Fedora. Without it videos come in all the same, with no picture in the grid.

**Mac and Windows:** coming soon.

The first steps, two Google accounts, takeouts and updates: [the desktop app guide](docs/desktop.md).

## Homewend vs. Takeout by hand

| | Google Takeout by hand | Homewend |
|---|---|---|
| **A big library** | A list of Download buttons, one per zip, to click by hand one by one. A 344 GB library came as 159 zips. | Homewend downloads them all, one after another. |
| **The connection drops** | No resume: you click Download and start that zip again. | It carries on from where it stopped. |
| **What you get** | Zips, with photos and Google's `.json` files mixed together. | Photos in folders by date, and by album. |
| **Did everything arrive?** | Hard to tell: Google's list has over 100,000 lines. | Every file is checked against Google's list. Anything missing is named. |

## Command line

The same engine, in the terminal, on macOS and Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/ruvido/homewend/main/install.sh | sh
homewend login          # sign in to Google, once
homewend takeout 2025   # one year, to try it
homewend takeout        # then everything
```

On Windows, in PowerShell: `irm https://raw.githubusercontent.com/ruvido/homewend/main/install.ps1 | iex`

[install.sh](install.sh) downloads the binary from the [latest release](https://github.com/ruvido/homewend/releases/latest) and checks it against the release's checksums before installing it in `~/.local/bin`; no root needed. Or download the binary yourself and check its signature as [SECURITY.md](SECURITY.md#checking-a-release) shows. From source: `go build ./cmd/homewend` (Go 1.25+).

Good to know:

- Google needs time to prepare your photos: minutes for a year, hours for everything. Leave it running and the download starts by itself; if you close the terminal, run the same command later and it picks up where it left off.
- The first time, Google asks for your password once more, in a browser window: **type it there**.
- You need Chrome, Chromium, Brave or Edge, and room for your library plus one zip. Homewend checks before it starts.

### Commands

| Command | What it does |
|---|---|
| `login` | Sign in to Google, in a window that belongs to Homewend |
| `logout` | Sign out and forget the Google sign-in |
| `status` | Show the account, the export and the library |
| `takeout [YEAR]` | Ask Google for an export, download it, check it; `--list` lists the exports on your Google Takeout |
| `verify [DIR]` | Count a library again against its export |
| `update` | Install the latest Homewend |
| `version` | Show the version |
| `help <command>` | Flags and examples |

`--json` on `login`, `status`, `takeout` and `verify` prints JSON, for scripts; `--yes` on `takeout` answers its questions. `--library DIR` puts the photos somewhere else for one run.
Once a day, at the end of a command, Homewend asks GitHub whether a newer release is out and says so in one line; `homewend update` installs it.
Exit codes: `0` done · `1` error · `2` files missing, named · `3` not signed in or session expired: run `homewend login`.

## On your disk

```
Homewend/
├── ron/
│   ├── 2019/
│   │   ├── 07/
│   │   │   └── IMG_1234.jpg
│   │   └── unknown-month/
│   ├── albums/
│   │   └── Greece 2019/
│   │       └── IMG_1234.jpg
│   ├── messaging/
│   └── undated/
├── sam/
└── .homewend/
```

- One folder per profile: whose photos they are. Each Google account belongs to one, named after its address; two accounts can share one.
- Inside, one folder per year and month. `unknown-month/` when only the year is known, from Google or a folder's name.
- Albums link to the same photos: no extra space, where the disk allows links. A photo two profiles both have is stored once.
- `messaging/` keeps the pictures that came through WhatsApp, Signal or Telegram apart from your photos.
- `undated/` for photos with no date at all. When you import a folder, photos whose camera wrote no date can take one from their file's name, the day the file was saved, or their folder's name: you choose, folder by folder.
- `unassigned/`, only while a download is going on: photos that have arrived and still wait for their date. It empties as the dates arrive, and is gone at the end.
- `.homewend/` keeps Google's `.json` files, the catalogue and the progress.
- A library made by an older Homewend is moved into its profile the first time a new one opens it.

## How Homewend works with Google

- It uses **Google Takeout**, Google's own export of your data.
- You sign in **in your own browser**. Homewend never sees your password.
- It proves everything Google put in the export reached your disk. It cannot prove Google exported your whole library; nobody outside Google can.

## License

[AGPL-3.0](LICENSE): free to use on your computer or NAS; run a changed version as a service and you publish your changes.
Not affiliated with Google. Google Photos is a trademark of Google LLC.
