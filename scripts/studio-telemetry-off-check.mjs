/**
 * v0.1 foundation: ensure anonymous analytics stays off by default for MIM API Studio.
 *
 * Checks:
 *  1. Backend InfraConfig default for ALLOW_ANALYTICS_COLLECTION is false
 *  2. PostHog client only initializes when that flag is the string "true"
 *  3. deploy env example does not set analytics collection to true
 *
 * Public policy: self-hosted / offline-capable — no mandatory external telemetry.
 * Usage: node scripts/studio-telemetry-off-check.mjs
 */
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const helper = path.join(
	root,
	"companions/mim-api-studio/packages/hoppscotch-backend/src/infra-config/helper.ts",
);
const posthog = path.join(
	root,
	"companions/mim-api-studio/packages/hoppscotch-backend/src/posthog/posthog.service.ts",
);
const envExample = path.join(root, "deploy/mim-api-studio.env.example");

function fail(msg) {
	console.error("FAIL studio-telemetry-off-check:", msg);
	process.exit(1);
}

if (!fs.existsSync(helper)) fail(`missing ${helper}`);
if (!fs.existsSync(posthog)) fail(`missing ${posthog}`);

const helperSrc = fs.readFileSync(helper, "utf8");
if (
	!/ALLOW_ANALYTICS_COLLECTION[\s\S]{0,120}?value:\s*false\.toString\(\)/.test(
		helperSrc,
	)
) {
	fail("InfraConfig default ALLOW_ANALYTICS_COLLECTION must be false.toString()");
}

const posthogSrc = fs.readFileSync(posthog, "utf8");
if (!posthogSrc.includes("ALLOW_ANALYTICS_COLLECTION") || !posthogSrc.includes("=== 'true'")) {
	fail("PostHogService must gate init on ALLOW_ANALYTICS_COLLECTION === 'true'");
}
if (/new PostHog\(/.test(posthogSrc) && !/ALLOW_ANALYTICS_COLLECTION/.test(posthogSrc)) {
	fail("PostHog constructed without analytics gate");
}

if (fs.existsSync(envExample)) {
	const env = fs.readFileSync(envExample, "utf8");
	if (/ALLOW_ANALYTICS_COLLECTION\s*=\s*true/i.test(env)) {
		fail("deploy/mim-api-studio.env.example must not enable analytics");
	}
	if (!/ALLOW_ANALYTICS_COLLECTION\s*=\s*false/i.test(env)) {
		fail("deploy/mim-api-studio.env.example must document ALLOW_ANALYTICS_COLLECTION=false");
	}
}

console.log("PASS studio-telemetry-off-check (analytics default off; PostHog gated)");
