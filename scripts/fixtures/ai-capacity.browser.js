/* Run only against the isolated synthetic runtime on 8052 and fixture provider on 19052. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8052", "This test requires the isolated runtime on port 8052.");
	const control = "http://127.0.0.1:19052";
	const state = async () => {
		const response = await page.request.get(control + "/__fixture/state");
		check(response.ok(), "Synthetic provider control is unavailable.");
		const data = await response.json();
		check(data.fixture === "synthetic-ai-capacity", "Unexpected provider fixture.");
		return data;
	};
	check((await state()).started === 0, "Use a fresh synthetic provider.");
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + "/projects");
	await page.getByRole("button", { name: /Synthetic AI capacity/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Synthetic AI capacity" }).waitFor();
	await detail.locator("#ai-provider").selectOption("default");
	await detail.locator("#ai-model").selectOption("synthetic-model");
	const environment = new URL(page.url()).searchParams.get("environment");
	check(Boolean(environment), "No synthetic environment selected.");
	const list = await page.request.get(origin + `/api/v1/environments/${encodeURIComponent(environment)}/messages`);
	const messages = (await list.json()).messages.filter((message) => message.Subject === "Synthetic AI capacity");
	check(messages.length === 1, "Expected exactly one synthetic capture.");
	const base = origin + `/api/v1/environments/${encodeURIComponent(environment)}/messages/${encodeURIComponent(messages[0].ID)}/`;
	const choice = { provider: "default", model: "synthetic-model" };
	const contrast = async (locator) => locator.evaluate((node) => {
		const foreground = getComputedStyle(node).color;
		let ancestor = node, background = "transparent";
		while (ancestor) {
			const value = getComputedStyle(ancestor).backgroundColor;
			if (value !== "rgba(0, 0, 0, 0)" && value !== "transparent") { background = value; break; }
			ancestor = ancestor.parentElement;
		}
		const luminance = (value) => {
			const colors = value.match(/[\d.]+/g).slice(0, 3).map(Number).map((channel) => {
				const c = channel / 255;
				return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
			});
			return 0.2126 * colors[0] + 0.7152 * colors[1] + 0.0722 * colors[2];
		};
		const a = luminance(foreground), b = luminance(background);
		return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
	});
	const pending = Array.from({ length: 4 }, (_, index) => page.request.post(base + (index % 2 ? "test-ideas" : "summary"), { data: choice, timeout: 20000 }));
	let responses;
	try {
		const deadline = Date.now() + 10000;
		while ((await state()).started < 4 && Date.now() < deadline) await page.waitForTimeout(100);
		check((await state()).started === 4, "Four requests did not reach the synthetic provider.");
		const result = page.waitForResponse((response) => response.url() === base + "summary" && response.status() === 503);
		await detail.getByRole("button", { name: "Summarize with AI" }).click();
		const busy = await result;
		check((await busy.allHeaders())["retry-after"] === "1", "Busy response lacks its retry hint.");
		const lightMessage = detail.getByText("AI is busy. Try again shortly.");
		await lightMessage.waitFor();
		check((await contrast(lightMessage)) >= 4.5, "Busy message has insufficient light-mode contrast.");
		check((await state()).started === 4, "An overloaded request contacted the provider.");
		await page.setViewportSize({ width: 320, height: 900 });
		await page.emulateMedia({ colorScheme: "dark" });
		await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
		const darkMessage = detail.getByText("خدمة الذكاء الاصطناعي مشغولة. حاول مرة أخرى بعد قليل.");
		check(await darkMessage.isVisible(), "Busy state is not localized.");
		check((await contrast(darkMessage)) >= 4.5, "Busy message has insufficient dark-mode contrast.");
		const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
		check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile Arabic dark layout failed.");
		await page.getByRole("button", { name: "Switch to English" }).click();
	} finally {
		await page.request.post(control + "/__fixture/release");
		responses = await Promise.allSettled(pending);
	}
	check(responses.every((result) => result.status === "fulfilled" && result.value.status() === 200), "An admitted AI request did not finish.");
	await detail.getByRole("button", { name: "Summarize with AI" }).click();
	await detail.getByText("Synthetic AI result", { exact: true }).waitFor();
	check((await state()).started === 5, "Retry did not reach the provider after capacity recovered.");
	return { result: "PASS", checks: ["four live provider requests", "busy response and retry hint", "localized inbox feedback", "mobile RTL dark", "successful retry"] };
}
