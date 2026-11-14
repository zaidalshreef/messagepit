// Run only from the disposable UI verifier.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { parse, compileScript } = require("@vue/compiler-sfc");
const { transformSync } = require("esbuild");

if (process.env.DEVLAB_SMS_SCHEDULE_UI_FIXTURE !== "1") throw new Error("Use the disposable UI verifier.");
global.window = { localStorage: { getItem: () => "en" }, addEventListener: () => {} };
global.document = { documentElement: {}, createElement: () => ({ content: {} }) };

const source = path.resolve("server/ui-src/components/SMSScheduleStatus.vue");
const localePath = path.resolve("server/ui-src/stores/locale.js");
const parsed = parse(fs.readFileSync(source, "utf8"), { filename: source });
assert.equal(parsed.errors.length, 0);
const script = compileScript(parsed.descriptor, { id: "sms-schedule-status", inlineTemplate: true });
const code = script.content.replace('"../stores/locale"', JSON.stringify(localePath));
const compiled = transformSync(code, { format: "cjs", loader: "js" }).code;
const target = path.resolve("sms-schedule-component-check.cjs");
fs.writeFileSync(target, compiled);

async function main() {
	const { createSSRApp, h } = require("vue");
	const { renderToString } = require("@vue/server-renderer");
	const { locale } = require(localePath);
	const component = require(target).default;
	const render = (schedule) => renderToString(createSSRApp({ render: () => h(component, { schedule }) }));
	const due = "2030-01-01T10:00:00Z";
	for (const [state, label] of [
		["scheduled", "Scheduled SMS"],
		["canceled", "Canceled scheduled SMS"],
		["failed", "Scheduled SMS stopped"],
		["released", "Simulated SMS released"],
		["unknown", "Schedule status unavailable"],
	]) {
		const html = await render({ state, due });
		assert.ok(html.includes(label));
		assert.ok(html.includes('datetime="2030-01-01T10:00:00Z"'));
	}
	locale.value = "ar";
	const arabic = await render({ state: "canceled", due });
	assert.ok(arabic.includes("رسالة نصية مجدولة ملغاة"));
	assert.ok(arabic.includes("الوقت المجدول"));
	const invalid = await render({ state: "scheduled", due: "invalid" });
	assert.ok(!invalid.includes("<time"));
	assert.ok(!(await render(null)).includes("Scheduled SMS"));
	console.log("PASS: scheduled SMS indicator states, due time, invalid dates and Arabic");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
