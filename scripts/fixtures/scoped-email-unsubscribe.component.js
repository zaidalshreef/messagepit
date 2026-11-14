// Run in an isolated browser against the bundled component fixture.
import { createApp, h, nextTick, ref } from "vue";
import ScopedEmailMetadata from "../../server/ui-src/components/ScopedEmailMetadata.vue";
import { setLocale } from "../../server/ui-src/stores/locale";

const host = document.querySelector("#test-host");
const report = document.querySelector("#test-result");
const current = ref({ ID: "empty", To: [] });
let calls = 0;
window.fetch = () => {
	calls++;
	throw new Error("Unexpected network request");
};

function check(condition, message) {
	if (!condition) throw new Error(message);
}

function show(message) {
	current.value = message;
	return nextTick();
}

function contrast(element) {
	const luminance = (value) => {
		const channels = value
			.match(/[\d.]+/g)
			?.slice(0, 3)
			.map(Number);
		check(channels?.length === 3, "Could not read the theme colors.");
		const linear = channels.map((channel) => {
			const normalized = channel / 255;
			return normalized <= 0.04045 ? normalized / 12.92 : ((normalized + 0.055) / 1.055) ** 2.4;
		});
		return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
	};
	const foreground = luminance(getComputedStyle(element).color);
	const background = luminance(getComputedStyle(document.body).backgroundColor);
	return (Math.max(foreground, background) + 0.05) / (Math.min(foreground, background) + 0.05);
}

async function run() {
	setLocale("en");
	document.documentElement.setAttribute("data-bs-theme", "light");
	createApp({ render: () => h(ScopedEmailMetadata, { message: current.value }) }).mount(host);
	await nextTick();
	check(!host.querySelector("details"), "Messages without a header should not show the disclosure.");
	const first = "https://example.invalid/unsubscribe?test=1";
	await show({
		ID: "first",
		To: [],
		ListUnsubscribe: {
			Header: `<${first}>, <mailto:remove@example.invalid>`,
			Links: [first, "mailto:remove@example.invalid"],
			Errors: "",
			HeaderPost: "List-Unsubscribe=One-Click",
		},
	});
	let disclosure = host.querySelector("details");
	check(disclosure && !disclosure.open, "The disclosure should be collapsed initially.");
	const summary = disclosure.querySelector("summary");
	summary.focus();
	check(document.activeElement === summary, "The disclosure is not keyboard focusable.");
	check(contrast(summary) >= 4.5, "The light-mode disclosure contrast is insufficient.");
	summary.click();
	check(disclosure.open, "The native disclosure did not open.");
	check(disclosure.textContent.includes(first), "The parsed address is missing.");
	check(disclosure.textContent.includes("List-Unsubscribe=One-Click"), "The post header is missing.");
	check(!disclosure.querySelector("a, img, iframe, script"), "A value became active content.");
	check(!disclosure.textContent.includes("Results are incomplete"), "A successful parse appeared incomplete.");

	const hostile = "<img src=x onerror=window.unsubscribeExecuted=true>";
	await show({
		ID: "second",
		To: [],
		ListUnsubscribe: { Header: hostile, Links: [hostile], Errors: "synthetic parse error", HeaderPost: hostile },
	});
	disclosure = host.querySelector("details");
	check(disclosure && !disclosure.open, "Changing the selected message kept the earlier disclosure open.");
	check(!disclosure.textContent.includes(first), "A previous message's data remained visible.");
	disclosure.querySelector("summary").click();
	check(disclosure.textContent.includes("Results are incomplete"), "The parser error was not marked incomplete.");
	check(disclosure.textContent.includes(hostile), "The hostile value was not displayed as text.");
	check(
		!disclosure.querySelector("a, img, iframe, script") && !window.unsubscribeExecuted,
		"Hostile markup became active.",
	);

	await show({
		ID: "bad-shape",
		To: [],
		ListUnsubscribe: { Header: "<https://example.invalid>", Links: [12], Errors: "" },
	});
	disclosure = host.querySelector("details");
	disclosure.querySelector("summary").click();
	check(disclosure.textContent.includes("Results are incomplete"), "A malformed parser result looked complete.");
	await show({
		ID: "long",
		To: [],
		ListUnsubscribe: { Header: "a".repeat(5000), Links: [], Errors: "", HeaderPost: "" },
	});
	disclosure = host.querySelector("details");
	disclosure.querySelector("summary").click();
	check(disclosure.textContent.includes("Some values are shortened"), "The truncation notice is missing.");
	check(!disclosure.textContent.includes("a".repeat(2049)), "A long value was not bounded.");

	setLocale("ar");
	document.documentElement.setAttribute("data-bs-theme", "dark");
	await nextTick();
	check(document.documentElement.dir === "rtl", "Arabic direction is missing.");
	check(
		disclosure.querySelector("summary").textContent.includes("معلومات إلغاء الاشتراك"),
		"The disclosure is not translated.",
	);
	check(contrast(disclosure.querySelector("summary")) >= 4.5, "The dark-mode disclosure contrast is insufficient.");
	check(disclosure.textContent.includes("اختُصرت بعض القيم"), "The shortened-value notice is not translated.");
	check(host.scrollWidth <= host.clientWidth, "Narrow RTL layout overflows its container.");
	check(document.documentElement.scrollWidth <= document.documentElement.clientWidth, "Narrow RTL layout overflows.");
	check(calls === 0, "The component contacted a destination.");
	report.textContent = "PASS: scoped email unsubscribe component";
	document.body.dataset.testResult = "pass";
}

run().catch((error) => {
	report.textContent = `FAIL: ${error.message}`;
	document.body.dataset.testResult = "fail";
});
