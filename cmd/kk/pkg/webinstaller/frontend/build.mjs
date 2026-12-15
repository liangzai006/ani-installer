import { build } from "esbuild";

await build({
  entryPoints: ["src/app.jsx"],
  bundle: true,
  minify: true,
  format: "esm",
  target: ["es2020"],
  outdir: "../static/assets",
  define: { "process.env.NODE_ENV": '"production"' },
  legalComments: "linked",
});
