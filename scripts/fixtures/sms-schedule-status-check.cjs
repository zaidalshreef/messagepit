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
const queueSource = path.resolve("server/ui-src/components/SMSQueueStatus.vue");
const queueParsed = parse(fs.readFileSync(queueSource, "utf8"), { filename: queueSource });
assert.equal(queueParsed.errors.length, 0);
const queueScript = compileScript(queueParsed.descriptor, { id: "sms-queue-status", inlineTemplate: true });
const queueCode = queueScript.content.replace('"../stores/locale"', JSON.stringify(localePath));
const queueTarget = path.resolve("sms-queue-component-check.cjs");
fs.writeFileSync(queueTarget, transformSync(queueCode, { format: "cjs", loader: "js" }).code);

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
	const queueComponent = require(queueTarget).default;
	const renderQueue = (queue, detailed = false) =>
		renderToString(createSSRApp({ render: () => h(queueComponent, { queue, detailed }) }));
	locale.value = "en";
	for (const [state, label] of [
		["pending", "Waiting for scheduled release"],
		["queued", "In simulated SMS queue"],
		["handed_off", "Released from simulated SMS queue"],
		["expired", "Expired in simulated SMS queue"],
		["canceled", "Simulated SMS queue canceled"],
		["stopped", "Simulated SMS queue stopped"],
		["unknown", "SMS queue status unavailable"],
		["constructor", "SMS queue status unavailable"],
	]) {
		const html = await renderQueue({ state, validity_seconds: 60, deadline: due });
		assert.ok(html.includes(label));
		assert.equal(html.includes('datetime="2030-01-01T10:00:00Z"'), ["queued", "expired"].includes(state));
		assert.ok(!html.includes("Queue validity:"));
	}
	const details = await renderQueue(
		{ state: "expired", validity_seconds: 60, entered_at: due, deadline: due, resolved_at: due, error_code: 30036 },
		true,
	);
	for (const phrase of ["Queue validity:", "Queue entered:", "Queue expiry:", "Queue resolved:", "30036"])
		assert.ok(details.includes(phrase));
	assert.ok(!(await renderQueue(null)).includes("SMS queue"));
	assert.ok(!(await renderQueue({ state: "queued", deadline: "invalid" })).includes("<time"));
	locale.value = "ar";
	const arabicQueue = await renderQueue({ state: "expired", validity_seconds: 60, deadline: due }, true);
	assert.ok(arabicQueue.includes("انتهت صلاحية الرسالة في قائمة الانتظار المحاكاة"));
	assert.ok(arabicQueue.includes("مدة صلاحية قائمة الانتظار"));
	console.log("PASS: scheduled and queued SMS states, timestamps, details and Arabic");
}

main().catch((error) => {
	console.error(error.message);
	process.exitCode = 1;
});
