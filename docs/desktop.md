<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->

# The desktop app

> **Not released yet.** This guide is for when it is: until then there is no
> app to download. [Join the waitlist](https://homewend.app/?src=github#join)
> to hear when it is out; the [command line](../README.md) works today.

The same Homewend as the command line, in a window: sign in, choose what to
bring home, and watch your library fill.

## Install it (Linux)

1. Download `Homewend-<version>.AppImage` from the
   [latest release](https://github.com/ruvido/homewend/releases/latest).
2. Make it executable and open it:

   ```sh
   chmod +x Homewend-*.AppImage
   ./Homewend-*.AppImage
   ```

The first time it opens, Homewend adds itself to your desktop's application
menu. If you move the file, open it once from its new place and the menu
follows.

## Install it (Mac)

1. Download, from the
   [latest release](https://github.com/ruvido/homewend/releases/latest),
   `Homewend-<version>-arm64.dmg` for a Mac with Apple silicon (M1 or later),
   `Homewend-<version>-x64.dmg` for a Mac with Intel (Apple menu > About This
   Mac says which). macOS 12 or later.
2. Open it and drag **Homewend** into **Applications**.
3. Open Homewend. The app is not notarized by Apple, so the first time macOS
   refuses to open it. Choose **Apple menu > System Settings > Privacy &
   Security**, scroll down to **Security**, click **Open Anyway**, and
   confirm with your password. The button is there for about an hour after
   you tried to open the app; from then on Homewend opens like any other app.

If macOS says instead that Homewend "is damaged and can't be opened", take
away the mark it put on the downloaded app, then open it again:

```sh
xattr -dr com.apple.quarantine /Applications/Homewend.app
```

## Install it (Windows)

1. Download `Homewend-Setup-<version>.exe` from the
   [latest release](https://github.com/ruvido/homewend/releases/latest)
   and open it.
2. The installer is not signed yet, so Windows may stop it with "Windows
   protected your PC". Click **More info**, then **Run anyway**.

On every system, sign-in needs Chrome, Chromium, Brave or Edge installed:
Google's sign-in opens in a window of its own, never inside the app.

## The first time

1. **Sign in to Google.** A browser window opens on Google's sign-in. Homewend
   never sees your password.
2. **Say whose photos they are.** The name is the folder of your library the
   photos go in, proposed from your address. It is asked once per account.
3. **Choose what to bring home:** one year, everything, or a takeout you
   already made on Google.
4. **Leave it.** Google prepares the takeout, minutes for a year and a few
   hours for everything; Homewend downloads it by itself when it is ready,
   part by part, and picks up where it was if the computer sleeps.

## Where your photos go

Into the library folder you chose, one folder per person, then by year and
month:

```text
<library>/<name>/2025/07/IMG_4471.HEIC
<library>/<name>/albums/Greece 2019/
```

Right-click a year, an album or a photo to open its folder or copy where it
is. Drag a photo out of the window to drop the original file anywhere.

## Two Google accounts

Use **Add a Google account**, beside the account on the screen where you
choose what to bring home (**New takeout**). Each account signs in on its own and
is asked whose photos it holds: give both the same name to keep them in one
folder, or different names to keep them apart. The library shows every
account; the boxes beside the accounts in the sidebar choose which ones you
see.

## Imports

Imports lists every takeout and every folder or card you imported, newest
first. Click one to see the photos and videos it brought into your library;
the ones you already had are not part of it. Folders and cards imported with
an earlier version are not listed, nor are takeouts imported then from zips
you downloaded yourself.

A takeout says what Google holds for the account, and what of it is already
on your disk:

- **All here**: every file the takeout lists was found in your library.
- **Paused**: part of it is here; Resume carries on where it stopped.
- **Missing**: some files are not here; while Google still keeps the takeout,
  Retry downloads it again, and what you already have stays as it is.
- **Ready**: on Google, not downloaded yet.

## Updates

When a new version is out, Homewend says so in a strip under its title bar and
with a notification. Nothing is downloaded until you press **Update** or click
the notification; then it installs the new version and opens again.

On the Mac it does not say so or update itself yet: download the new `.dmg`
from the [latest release](https://github.com/ruvido/homewend/releases/latest)
and replace the app in **Applications**.
