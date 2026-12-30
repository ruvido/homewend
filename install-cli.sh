#!/bin/sh
# homewend — Copyright (C) 2026 ruvido
# SPDX-License-Identifier: AGPL-3.0-or-later

# Installs the command line alone, as on a server: install.sh with --cli.
#
#   curl -fsSL https://homewend.app/install-cli | sh
set -eu

script="$(curl -fsSL https://raw.githubusercontent.com/ruvido/homewend/main/install.sh)"
printf '%s\n' "$script" | sh -s -- --cli
