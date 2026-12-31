#!/usr/bin/env -S uv run --script
# /// script
# dependencies = ["ds-store==1.3.1"]
# ///
"""Write DS_Store, which has how the Finder shows the disk image of the app: the
app on the left, and the Applications folder that it is dragged to on the right.
scripts/release.sh puts it into the image. Run this again after a change here.
"""

from pathlib import Path

from ds_store import DSStore

WIDTH, HEIGHT, ICON = 540, 340, 112

path = Path(__file__).with_name("DS_Store")
path.unlink(missing_ok=True)
with DSStore.open(str(path), "w+") as d:
    d["."]["vSrn"] = ("long", 1)
    d["."]["bwsp"] = {
        "ContainerShowSidebar": False,
        "ShowPathbar": False,
        "ShowSidebar": False,
        "ShowStatusBar": False,
        "ShowTabView": False,
        "ShowToolbar": False,
        "WindowBounds": f"{{{{200, 200}}, {{{WIDTH}, {HEIGHT}}}}}",
    }
    d["."]["icvp"] = {
        "arrangeBy": "none",
        # The Finder's own, which is dark if the Mac is.
        "backgroundType": 0,
        "backgroundColorRed": 1.0,
        "backgroundColorGreen": 1.0,
        "backgroundColorBlue": 1.0,
        "gridOffsetX": 0.0,
        "gridOffsetY": 0.0,
        "gridSpacing": 100.0,
        "iconSize": float(ICON),
        "labelOnBottom": True,
        "showIconPreview": True,
        "showItemInfo": False,
        "textSize": 13.0,
        "viewOptionsVersion": 1,
    }
    d["Polynet.app"]["Iloc"] = (140, 140)
    d["Applications"]["Iloc"] = (WIDTH - 140, 140)
