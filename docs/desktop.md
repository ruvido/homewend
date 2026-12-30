<!-- homewend — Copyright (C) 2026 ruvido -->
<!-- SPDX-License-Identifier: AGPL-3.0-or-later -->

# The desktop app

The same Homewend as the command line, in a window: choose the
library folder, import your photos, and watch your library fill.

> **Homewend is in beta testing.** Keep a second copy of your photos. If
> something goes wrong, [open an issue](https://github.com/ruvido/homewend/issues):
> say what you did and what you saw, and leave out anything private.

## Install it (Linux)

1. In a terminal:

   ```sh
   curl -fsSL https://raw.githubusercontent.com/ruvido/homewend/main/install.sh | sh
   ```

2. Open Homewend from your application menu.

It brings the [command line](../README.md#command-line) too, both in
`~/.local/bin`. Or download `Homewend-linux-x86_64.AppImage` alone from the
[latest release](https://github.com/ruvido/homewend/releases/latest), make it
executable and open it: it adds itself to the menu. If you move the file, open
it once from its new place and the menu follows.

If it says "No suitable fusermount binary found", install `fuse3` with your
system's package manager. Ubuntu and Fedora Workstation come with it.

The app draws the thumbnails of videos with an ffmpeg of its own. The
[command line](../README.md#command-line) alone has none: there they need the
system's.

## Mac and Windows

Coming soon; the [command line](../README.md#command-line) works there today.

## The browser

Sign-in needs Chrome, Chromium, Brave or Edge installed:
Google's sign-in opens in a window of its own, never inside the app.

## The first time

Homewend asks for the library folder: imported photos are saved there, in
folders by year and month. It proposes a `Homewend` folder in your Pictures;
**Change…** picks another, on any disk. Nothing is made until you press
**Create library**. In a folder that holds other files, the library gets a
`Homewend` folder of its own. A folder that already has a Homewend library is
opened as it is.

**Settings** shows the library folder afterwards, and changes it by the same
rules.

## Import your photos

**Import**, in the middle of an empty library and at the top right afterwards,
lists where from: a camera card or a folder, Google Photos, a Google Takeout
already downloaded, an Aperture or iPhoto library.

From Google Photos:

1. **Sign in to Google.** A browser window opens on Google's sign-in. Homewend
   never sees your password.
2. **Say whose photos they are.** The name is the folder of your library the
   photos go in, proposed from your address. It is asked once per account.
3. **Choose what to download:** one year, everything, or an existing Google
   Takeout.
4. **Leave it.** Google prepares the takeout, minutes for a year and a few
   hours for everything; Homewend downloads it by itself when it is ready,
   part by part, and picks up where it was if the computer sleeps.

## The library folder

Imported photos are saved in the library folder, one folder per person, then
by year and month:

```text
<library>/<name>/2025/07/IMG_4471.HEIC
<library>/<name>/albums/Greece 2019/
```

Right-click a year, an album or a photo to open its folder or copy where it
is. Drag a photo out of the window to drop the original file anywhere.

## Two Google accounts

Use **Add a Google account**, beside the account on the screen where you
choose what to download. Each account signs in on its own and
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

- **Complete**: every file the takeout lists was found in your library.
- **Paused**: part of it is here; **Resume** continues where it stopped.
- **Not downloaded**, with how many: some files are not here; while Google still
  keeps the takeout, **Try again** downloads it again, and what you already have stays as it is.
- **Ready**: on Google, not downloaded yet.

## Updates

When a new version is out, Homewend says so in a strip under its title bar and
with a notification. Nothing is downloaded until you press **Update** or click
the notification; then it installs the new version and opens again.
