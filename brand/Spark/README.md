# Spark · brand files

The app's look comes from the Spark A08 brand package, version 2.0
(`Spark-A08-Assets-v2.zip`). Only the files the app uses are in this
repository, each where the build or the page reads it:

| From the package | In this repository | What for |
| --- | --- | --- |
| `Flame/A08-16.png` … `A08-256.png` (16, 20, 24, 32, 40, 48, 64, 128, 256) | `build/windows/icon.ico` | the Windows program's icon: the flame without the tile, so the taskbar shows through it |
| `Desktop/Mac.png` | `build/appicon.png` | the picture Wails makes the Mac icon from |
| `Desktop/Spark.icns` | `build/darwin/Spark.icns` | the Mac icon, put over the one Wails made (`tools/mac/release.sh`, the Jenkinsfile) |
| `Motion/efp-flame.js`, `Motion/efp-flame.d.ts` | `frontend/src/assets/spark/` | the flame: one web component, `<efp-flame>`, for every state and shape |
| `Logo/Wordmark-light.svg` | `frontend/src/assets/spark/wordmark.svg` | the name on the start screen, drawn in the text's colour in either theme |

Left out: `Desktop/Spark.ico`, whose white tile the Windows taskbar showed
(the ICO here is made of the flame's PNGs instead: keep it so when taking a
newer package), the other PNG sizes (the ICO and ICNS hold them), the 90 standalone
animated SVGs (the component draws the same states, and one page loading many
of them would cost far more), the lockups and the font licence (the wordmark's
letters are outlines, so no font is shipped).

Which state the flame shows when is in `frontend/src/brand.tsx`. To take a
newer version of the package, copy the same files to the same places and keep
the component's tag, `efp-flame`.
