# Brand

`icon.svg` is the source of the app icon, and `resources/icon.png` is its
rendered 1024×1024 PNG. MyGo derives the macOS `.icns` and the Windows `.ico`
from the PNG at build time, so the PNG is the file the application uses.

## The mark

A lens holds a bookmark: find what you saved. The rounded tile uses the
product gradient, `#3B41B5 → #5A4CD4 → #7E52E6`, and the white glyph is the
same family as the in-app mark.

## Editing

Keep the 1024×1024 canvas and its transparent margin: the 824×824 squircle
starts at (100,100), as macOS app icons do. Render the SVG with a transparent
background after any change:

```bash
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  --headless=new --disable-gpu --hide-scrollbars \
  --default-background-color=00000000 \
  --screenshot=/tmp/icon.png --window-size=1024,1024 \
  "file://$PWD/docs/brand/icon.svg"
cp /tmp/icon.png resources/icon.png
```

Then check the small sizes: the lens and its bookmark should stay readable at
16 and 32 px.
