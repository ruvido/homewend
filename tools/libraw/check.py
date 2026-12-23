# homewend — Copyright (C) 2026 ruvido
# SPDX-License-Identifier: AGPL-3.0-or-later

"""Has a built homewend-raw develop a raw file, a small DNG made here: that it
starts is not enough, its threads are its own too.

Usage: python3 tools/libraw/check.py HELPER
"""

import json
import struct
import subprocess
import sys
import tempfile

W, H = 256, 192
pixels = struct.pack(f"<{W * H}H", *(1000 + 40 * (x + y) for y in range(H) for x in range(W)))

# The TIFF tags a DNG needs: number, type (1 byte, 2 text, 3 short, 4 long,
# 5 and 10 fractions), values.
SHORT, LONG = 3, 4
TAGS = [
    (254, LONG, [0]),  # the whole picture
    (256, LONG, [W]),
    (257, LONG, [H]),
    (258, SHORT, [16]),  # bits
    (259, SHORT, [1]),  # not compressed
    (262, SHORT, [32803]),  # colour filter array
    (271, 2, b"Homewend\0"),
    (272, 2, b"Check\0"),
    (273, LONG, None),  # where the pixels are
    (277, SHORT, [1]),
    (278, LONG, [H]),
    (279, LONG, [len(pixels)]),
    (33421, SHORT, [2, 2]),
    (33422, 1, bytes([0, 1, 1, 2])),  # red, green, green, blue
    (50706, 1, bytes([1, 4, 0, 0])),  # DNG 1.4
    (50708, 2, b"Homewend Check\0"),
    (50717, LONG, [65535]),  # white
    (50721, 10, [1, 1, 0, 1, 0, 1, 0, 1, 1, 1, 0, 1, 0, 1, 0, 1, 1, 1]),  # colours as they are
    (50728, 5, [1, 1, 1, 1, 1, 1]),
]
data = 8 + 2 + 12 * len(TAGS) + 4
extra = b""
entries = b""
for tag, kind, values in TAGS:
    if values is None:
        values = [data]
    raw = values if isinstance(values, bytes) else struct.pack(f"<{len(values)}{'H' if kind == SHORT else 'I'}", *values)
    count = len(values) // (2 if kind in (5, 10) else 1)
    if tag == 273:
        where = len(entries) + 8  # filled in below: the pixels follow the rest
    if len(raw) > 4:
        raw, extra = struct.pack("<I", data + len(extra)), extra + raw + b"\0" * (len(raw) % 2)
    entries += struct.pack("<HHI", tag, kind, count) + raw.ljust(4, b"\0")
entries = entries[:where] + struct.pack("<I", data + len(extra)) + entries[where + 4 :]
dng = b"II*\0" + struct.pack("<IH", 8, len(TAGS)) + entries + struct.pack("<I", 0) + extra + pixels

with tempfile.NamedTemporaryFile(suffix=".dng") as f:
    f.write(dng)
    f.flush()
    out = subprocess.run([sys.argv[1], f.name], stdout=subprocess.PIPE, check=True).stdout
line, _, picture = out.partition(b"\n")
said = json.loads(line)
assert len(picture) == said["width"] * said["height"] * 6 > 0, said
assert len(set(picture)) > 16, "an empty picture"
print("developed", said["width"], "x", said["height"])
