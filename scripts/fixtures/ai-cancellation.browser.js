/* Run only against the disposable open workspace on 8053 and synthetic provider on 19053. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8053", "Use only the disposable AI cancellation workspace.");
	const control = "http://127.0.0.1:19053";
	const state = async () => {
		const response = await page.request.get(control + "/__fixture/state");
		check(response.ok(), "Synthetic provider is unavailable.");
		const value = await response.json();
		check(value.fixture === "synthetic-ai-capacity", "Unexpected provider fixture.");
		return value;
	};
	const waitFor = async (predicate, timeout = 4000) => {
		const deadline = Date.now() + timeout;
		while (Date.now() < deadline) {
			if (await predicate()) return true;
			await page.waitForTimeout(50);
		}
		return false;
	};
	check((await state()).started === 0, "Use a fresh synthetic provider.");
	const aborted = [];
	page.on("requestfailed", (request) => {
		if (request.method() === "POST" && /\/(summary|test-ideas)$/.test(request.url())) aborted.push(request.url());
	});
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.goto(origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: /Synthetic AI A/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Synthetic AI A" }).waitFor();
	await detail.locator("#ai-provider").selectOption("default");
	await detail.locator("#ai-model").selectOption("synthetic-model");
	const environment = new URL(page.url()).searchParams.get("environment");
	const list = await page.request.get(origin + `/api/v1/environments/${encodeURIComponent(environment)}/messages`);
	const messages = (await list.json()).messages;
	const selected = messages.find((message) => message.Subject === "Synthetic AI B");
	check(selected && messages.filter((message) => /^Synthetic AI [AB]$/.test(message.Subject)).length === 2, "Expected two synthetic captures.");
	const base = origin + `/api/v1/environments/${encodeURIComponent(environment)}/messages/${encodeURIComponent(selected.ID)}/`;
	const choice = { provider: "default", model: "synthetic-model" };
	const failures = [];
	const pending = [];
	let results;
	try {
		await detail.getByRole("button", { name: "Summarize with AI" }).click();
		check(await waitFor(async () => (await state()).started === 1), "The first request did not reach the provider.");
		const cancel = detail.getByRole("button", { name: "Cancel AI request", exact: true });
		if (await cancel.count()) {
			await cancel.focus();
			await page.keyboard.press("Enter");
			check(await waitFor(async () => aborted.length === 1), "The explicit cancel did not abort the browser request.");
			await detail.getByText("AI request canceled.", { exact: true }).waitFor();
			check(await detail.getByRole("button", { name: "Summarize with AI" }).isEnabled(), "The canceled request left actions disabled.");
			check(await detail.getByRole("button", { name: "Summarize with AI" }).evaluate((node) => document.activeElement === node), "Keyboard focus was not returned after cancellation.");
			await detail.getByRole("button", { name: "Suggest test ideas" }).click();
			check(await waitFor(async () => (await state()).started === 2), "A new request did not start after cancellation.");
			check(await detail.getByText("Contacting the selected AI service…").isVisible(), "An old cancellation cleared the new pending state.");
		} else {
			failures.push("The pending AI request has no cancel action.");
		}
		const startedBeforeSwitch = (await state()).started;
		const abortsBeforeSwitch = aborted.length;
		await page.getByRole("button", { name: /Synthetic AI B/ }).click();
		await detail.getByRole("heading", { name: "Synthetic AI B" }).waitFor();
		if (!(await waitFor(async () => aborted.length > abortsBeforeSwitch, 2000))) failures.push("Switching captures did not abort the pending request.");
		if (await cancel.count() === 0 && failures.length === 0) {
			await page.setViewportSize({ width: 320, height: 900 });
			await page.emulateMedia({ colorScheme: "dark" });
			await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
			const dimensions = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
			check(dimensions.scroll <= dimensions.width && dimensions.dir === "rtl" && dimensions.theme === "dark", "Arabic dark mobile layout failed.");
			check(await detail.getByText("قد يستمر مزوّد الخدمة في معالجة البيانات المرسلة حتى عند إلغاء الطلب.").isVisible(), "The cancellation limit is not localized.");
			await detail.getByRole("button", { name: "تلخيص بالذكاء الاصطناعي" }).click();
			check(await waitFor(async () => (await state()).started === startedBeforeSwitch + 1), "The mobile AI request did not start.");
			const mobileCancel = detail.getByRole("button", { name: "إلغاء طلب الذكاء الاصطناعي", exact: true });
			check(await mobileCancel.isVisible(), "The mobile cancel action is missing.");
			const beforeMobileCancel = aborted.length;
			await mobileCancel.click();
			check(await waitFor(async () => aborted.length > beforeMobileCancel), "The mobile cancel did not abort the request.");
			await detail.getByText("أُلغي طلب الذكاء الاصطناعي.", { exact: true }).waitFor();
			await page.getByRole("button", { name: "Switch to English" }).click();
			await page.setViewportSize({ width: 1440, height: 1000 });
		}
		const startedBeforeCapacity = (await state()).started;
		for (let index = 0; index < 4; index++) {
			pending.push(page.request.post(base + (index % 2 ? "test-ideas" : "summary"), { data: choice, timeout: 20000 }));
		}
		if (!(await waitFor(async () => (await state()).started === startedBeforeCapacity + 4))) failures.push("The old request retained AI capacity after switching captures.");
	} finally {
		await page.request.post(control + "/__fixture/release");
		results = await Promise.allSettled(pending);
	}
	if (results.length !== 4 || results.some((result) => result.status !== "fulfilled" || result.value.status() !== 200)) failures.push("The four replacement requests were not all admitted.");
	check((await detail.getByText("Synthetic AI result", { exact: true }).count()) === 0, "A result from an earlier capture appeared on the new capture.");
	if (failures.length) throw new Error(failures.join(" "));
	await detail.locator("#ai-provider").selectOption("default");
	await detail.locator("#ai-model").selectOption("synthetic-model");
	await page.route("**/summary", (route) => route.fulfill({ status: 502, body: "Synthetic provider failure" }));
	await detail.getByRole("button", { name: "Summarize with AI" }).click();
	await detail.getByText("Unable to get a response from the selected AI service.").waitFor();
	check(await detail.getByRole("button", { name: "Summarize with AI" }).isEnabled(), "A provider failure left AI actions disabled.");
	await page.unroute("**/summary");
	await detail.getByRole("button", { name: "Summarize with AI" }).click();
	await detail.getByText("Synthetic AI result", { exact: true }).waitFor();
	return { result: "PASS", checks: ["keyboard cancellation", "focus and retry", "cancel on capture switch", "Arabic dark mobile", "released server capacity", "no stale result", "provider failure recovery"] };
}
