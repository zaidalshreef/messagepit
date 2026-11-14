// Run only in an isolated bundled component browser fixture.
import { createApp, h, nextTick, ref } from "vue";
import ScopedEmailMetadata from "../../server/ui-src/components/ScopedEmailMetadata.vue";
import { setLocale } from "../../server/ui-src/stores/locale";

const host = document.querySelector("#test-host");
const report = document.querySelector("#test-result");
const current = ref({ ID: "capture-123", MessageID: "mime-message-999", To: [] });
const root = { render: () => h(ScopedEmailMetadata, { message: current.value }) };
let mode = "success";
let resolveCopy;
let copied = "";
Object.defineProperty(navigator, "clipboard", {
	configurable: true,
	value: {
		writeText(value) {
			copied = value;
			if (mode === "failure") return Promise.reject(new Error("synthetic failure"));
			if (mode === "pending")
				return new Promise((resolve) => {
					resolveCopy = resolve;
				});
			return Promise.resolve();
		},
	},
});

function check(condition, message) {
	if (!condition) throw new Error(message);
}
function row(label) {
	return [...host.querySelectorAll("dl > div")].find(
		(item) => item.querySelector("dt")?.textContent.trim() === label,
	);
}
async function show(message) {
	current.value = message;
	await nextTick();
}
async function settle() {
	await Promise.resolve();
	await nextTick();
}

async function run() {
	setLocale("en");
	document.documentElement.setAttribute("data-bs-theme", "light");
	const app = createApp(root);
	app.mount(host);
	await nextTick();
	check(row("Capture ID")?.textContent.includes("capture-123"), "The capture ID is missing.");
	check(
		!row("Source domain") && !host.textContent.includes("mime-message-999"),
		"Missing domain or MIME ID was misrepresented.",
	);
	let idButton = host.querySelector('button[aria-label="Copy capture ID"]');
	idButton.focus();
	check(document.activeElement === idButton, "The copy action is not keyboard focusable.");
	idButton.click();
	await settle();
	check(
		copied === "capture-123" && host.querySelector('[role="status"]')?.textContent.includes("Capture ID copied."),
		"Capture ID copy feedback is incorrect.",
	);
	await show({ ID: "capture-456", SourceDomain: "test.example", To: [] });
	check(!host.querySelector('[role="status"]'), "The previous copy status leaked to another capture.");
	check(row("Source domain")?.textContent.includes("test.example"), "The source domain is missing.");
	check(
		row("Source domain").querySelector('bdi[dir="ltr"][translate="no"]'),
		"The source domain lacks LTR isolation.",
	);
	mode = "failure";
	host.querySelector('button[aria-label="Copy source domain"]').click();
	await settle();
	check(
		host
			.querySelector('[role="status"]')
			?.textContent.includes("Could not copy. Select the value and copy it manually."),
		"Clipboard failure was not reported.",
	);
	mode = "pending";
	idButton = host.querySelector('button[aria-label="Copy capture ID"]');
	idButton.click();
	await show({ ID: "capture-789", SourceDomain: "other.example", To: [] });
	resolveCopy();
	await settle();
	check(!host.querySelector('[role="status"]'), "A late copy result appeared for a different capture.");
	setLocale("ar");
	document.documentElement.setAttribute("data-bs-theme", "dark");
	await nextTick();
	check(row("معرّف السجل")?.textContent.includes("capture-789"), "Arabic capture label is missing.");
	check(row("نطاق المصدر")?.textContent.includes("other.example"), "Arabic domain label is missing.");
	check(host.querySelector('button[aria-label="نسخ نطاق المصدر"]'), "Arabic copy action is missing.");
	mode = "success";
	host.querySelector('button[aria-label="نسخ نطاق المصدر"]').click();
	await settle();
	check(
		copied === "other.example" &&
			host.querySelector('[role="status"]')?.textContent.includes("تم نسخ نطاق المصدر."),
		"Arabic copy feedback is incorrect.",
	);
	const hostile = "<img src=x onerror=window.sourceProbe=true>";
	await show({ ID: "capture-safe", SourceDomain: hostile, To: [] });
	check(row("نطاق المصدر")?.textContent.includes(hostile), "Source value was not shown as text.");
	check(!host.querySelector("img, a, script") && !window.sourceProbe, "Source value became active content.");
	check(
		document.documentElement.scrollWidth <= document.documentElement.clientWidth,
		"The Arabic mobile layout overflows.",
	);
	app.unmount();
	Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined });
	const withoutClipboard = createApp(root);
	withoutClipboard.mount(host);
	await nextTick();
	check(
		!host.querySelector("button") && row("معرّف السجل")?.textContent.includes("capture-safe"),
		"The no-clipboard fallback is not selectable text.",
	);
	withoutClipboard.unmount();
	report.textContent =
		"PASS: capture ID, optional domain, copy success/failure/race, Arabic RTL and no-clipboard fallback";
	document.documentElement.dataset.testResult = "pass";
}
run().catch((error) => {
	report.textContent = `FAIL: ${error.message}`;
	document.documentElement.dataset.testResult = "fail";
});
