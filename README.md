<p align="center">
  <a href="https://homewend.app/?src=github">
    <img src="docs/assets/logo.svg" alt="Homewend" width="96" />
  </a>
</p>

<h1 align="center">Homewend</h1>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="License: AGPL-3.0" /></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux-lightgrey.svg" alt="Platform: macOS | Linux" />
  <a href="https://scorecard.dev/viewer/?uri=github.com/ruvido/homewend"><img src="https://api.scorecard.dev/projects/github.com/ruvido/homewend/badge" alt="OpenSSF Scorecard" /></a>
  <a href="https://github.com/ruvido/homewend/actions/workflows/codeql.yml"><img src="https://github.com/ruvido/homewend/actions/workflows/codeql.yml/badge.svg" alt="CodeQL" /></a>
</p>

<p align="center">
  <strong>Google Photos, on your own disk.</strong>
</p>

<p align="center">
  Proudly in the terminal. <a href="https://homewend.app/?src=github#join">Desktop app soon.</a>
</p>

<p align="center">
  <a href="https://homewend.app/guides/?src=github"><strong>Guides »</strong></a>
  ·
  <a href="https://homewend.app/faq/?src=github">FAQ</a>
</p>

<p align="center">
  <img src="docs/demo.webp" alt="homewend login, then homewend takeout, in a terminal" width="800" />
</p>

Google Photos to your disk in one click: no zips to babysit, no download to restart by hand. Homewend does the heavy lifting; you get your photos in plain folders, sorted by date and album. Open source, and nothing passes through our servers.

## 🚀 What's next

- **Windows version.**
- **[Desktop app](https://homewend.app/?src=github#join):** one click, pick your albums, see your library.

## ✨ Features

- **One command, start to finish.** Asks Google Takeout for the export, waits, downloads, unpacks, checks.
- **Resumes.** Lose the network or put the computer to sleep: it carries on by itself. After a restart, run the same command again: it picks up from the byte where it stopped.
- **Plain folders.** By date, albums beside them, readable without Homewend.
- **Verified.** Every file checked against its checksum once on your disk, and counted against the list Google puts in the export; anything missing is named.
- **Untouched.** Photos are never modified; Google's `.json` is kept beside them, never written into them.
- **Private.** Google → your disk, no server between.

## ⚡ Quick start

Install Homewend. On macOS or Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/ruvido/homewend/main/install.sh | sh
```

On Windows, download `homewend_windows_amd64.exe` from the
[latest release](https://github.com/ruvido/homewend/releases/latest) and
double-click it: it asks which year, and the first time where, and does the rest. Or, in
PowerShell:

```powershell
irm https://raw.githubusercontent.com/ruvido/homewend/main/install.ps1 | iex
```

Read it first if you like: [install.sh](install.sh) and [install.ps1](install.ps1) download the binary from the [latest release](https://github.com/ruvido/homewend/releases/latest) and check it against the release's checksums before installing. Or download the binary yourself and check its signature as [SECURITY.md](SECURITY.md#checking-a-release) shows.

Sign in to Google. A small window opens; you sign in there, once:

```bash
homewend login
```

Bring home one year of photos, to try it. The first time, Homewend asks where your photos go, and remembers it. It says what it is about to ask Google, and waits for your yes:

```bash
homewend takeout 2025
```

Then everything:

```bash
homewend takeout
```

Good to know:

- Google needs time to prepare your photos: minutes for a year, hours for everything. Leave it running and the download starts by itself; if you have to close the terminal, run the same command later and it picks up where it left off.
- If the computer restarts, run the same command again. Sleep is fine: it carries on when the computer wakes.
- The first time, Google asks for your password once more, in a browser window: **type it there**. Only once.
- You need Chrome, Chromium, Brave or Edge.
- Windows support is new: the parts that do not need a Google account are tested on every build, a full run on Windows is not yet confirmed.
- On Windows, SmartScreen may warn about an unsigned download: "More info", then "Run anyway". Signing costs more than this project has.
- You need room for your library plus one zip. Homewend checks before it starts.
- The installer checks the download and puts `homewend` in `~/.local/bin`, or in `%LOCALAPPDATA%\Programs\homewend` on Windows. No root or administrator needed.
- From source: `go build ./cmd/homewend` (Go 1.25+).

## Homewend vs. Takeout by hand

| | Google Takeout by hand | Homewend |
|---|---|---|
| **A big library** | A list of Download buttons, one per zip, to click by hand one by one. A 344 GB library came as 159 zips. | One command downloads them all, one after another. |
| **The connection drops** | No resume: you click Download and start that zip again. | It carries on from where it stopped. |
| **What you get** | Zips, with photos and Google's `.json` files mixed together. | Photos in folders by date, and by album. |
| **Did everything arrive?** | Hard to tell: Google's list has over 100,000 lines. | Every file is checked against Google's list. Anything missing is named. |

## Commands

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
