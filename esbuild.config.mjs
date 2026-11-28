import * as esbuild from "esbuild";
import pluginVue from "esbuild-plugin-vue-next";
import { sassPlugin } from "esbuild-sass-plugin";
import path from "node:path";
import { fileURLToPath } from "node:url";

const doWatch = process.env.WATCH === "true";
const doMinify = process.env.MINIFY === "true";
const uiSrc = path.join(path.dirname(fileURLToPath(import.meta.url)), "server/ui-src");

const ctx = await esbuild.context({
	entryPoints: ["server/ui-src/app.js", "server/ui-src/docs.js"],
	bundle: true,
	minify: doMinify,
	sourcemap: false,
	define: {
		__VUE_OPTIONS_API__: "false",
		__VUE_PROD_DEVTOOLS__: "false",
		__VUE_PROD_HYDRATION_MISMATCH_DETAILS__: "false",
	},
	outdir: "server/ui/dist/",
	alias: {
		"@": uiSrc,
	},
	plugins: [
		pluginVue(),
		sassPlugin({
			silenceDeprecations: ["import"],
			quietDeps: true,
		}),
	],
	loader: {
		".png": "file",
		".svg": "file",
		".woff": "file",
		".woff2": "file",
	},
	logLevel: "info",
});

if (doWatch) {
	await ctx.watch();
} else {
	await ctx.rebuild();
	ctx.dispose();
}
