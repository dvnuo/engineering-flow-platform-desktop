# Appium Inspector, bundled with Spark

Spark's Mobile tab shows the Appium Inspector, the web build of the
[appium-inspector-plugin](https://www.npmjs.com/package/appium-inspector-plugin) npm package
(the `dist-browser` folder), by the Appium developers, under the Apache License 2.0
(`LICENSE-Apache-2.0.txt` here; source: https://github.com/appium/appium-inspector).

The build is not kept in this repository. `frontend/scripts/fetch-inspector.mjs` puts it in
`dist/` here when Spark is built (`npm run build` runs it first), from the npm registry the
machine is set up for, and Go embeds it. The version is pinned in that script.

- `SPARK_INSPECTOR_TGZ=<file>`: use this package tarball instead of fetching one.
- `SPARK_INSPECTOR_SKIP=1`: build without the Inspector; the Mobile tab then says so.

Spark adds its own script to the Inspector's page (`../addon.js`); the Inspector's files are
served as published.
