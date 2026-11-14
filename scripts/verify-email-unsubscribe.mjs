import { spawnSync } from "node:child_process";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import * as esbuild from "esbuild";
import pluginVue from "esbuild-plugin-vue-next";

const chrome = process.env.DEVLAB_CHROME;
if (!chrome) throw new Error("Set DEVLAB_CHROME to an isolated Chrome or Chromium executable.");
const temp = await mkdtemp(path.join(tmpdir(), "devlab-unsubscribe-"));
try {
	await esbuild.build({
		entryPoints: ["scripts/fixtures/scoped-email-unsubscribe.component.js"],
		bundle: true,
		format: "iife",
		outfile: path.join(temp, "component.js"),
		plugins: [pluginVue()],
		define: {
			__VUE_OPTIONS_API__: "false",
			__VUE_PROD_DEVTOOLS__: "false",
			__VUE_PROD_HYDRATION_MISMATCH_DETAILS__: "false",
		},
		logLevel: "warning",
	});
	const css = pathToFileURL(path.resolve("server/ui/dist/app.css")).href;
	const html = `<!doctype html><html lang="en"><head><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="${css}"><style>body{background:var(--devlab-surface);color:var(--devlab-ink);margin:0}#test-host{padding:1rem;width:min(100%,320px);box-sizing:border-box}</style></head><body><main id="app"><div id="test-host"></div></main><pre id="test-result">RUNNING</pre><script src="component.js"></script></body></html>`;
	const page = path.join(temp, "index.html");
	await writeFile(page, html);
	const result = spawnSync(
		chrome,
		[
			"--headless",
			"--disable-gpu",
			"--disable-extensions",
			"--disable-background-networking",
			"--disable-sync",
			"--disable-component-update",
			"--disable-default-apps",
			"--no-first-run",
			"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost",
			`--user-data-dir=${path.join(temp, "profile")}`,
			"--allow-file-access-from-files",
			"--window-size=320,900",
			"--virtual-time-budget=3000",
			"--dump-dom",
			pathToFileURL(page).href,
		],
		{ encoding: "utf8", timeout: 15000, maxBuffer: 2 << 20 },
	);
	const message = result.stdout?.match(/<pre id="test-result">([^<]+)<\/pre>/)?.[1] || "Browser test did not finish";
	if (result.status !== 0 || !result.stdout?.includes('data-test-result="pass"')) {
		throw new Error(`${message}; browser status: ${result.status}; ${result.error?.message || ""}`);
	}
	process.stdout.write(`${message}\n`);
} finally {
	await rm(temp, { recursive: true, force: true });
}
