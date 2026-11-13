/* Run only against the disposable synthetic open workspace on port 8054. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8054", "This test requires the isolated runtime on port 8054.");
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.emulateMedia({ colorScheme: "light" });
	await page.goto(origin + "/projects");
	await page.getByRole("button", { name: "Webhooks", exact: true }).click();
	await page.getByRole("button", { name: /POST \/synthetic-json/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByText("Check a JSON value", { exact: true }).click();
	const pointer = detail.getByLabel("JSON pointer", { exact: true });
	const expected = detail.getByLabel("Expected JSON value", { exact: true });
	const submit = detail.getByRole("button", { name: "Check value", exact: true });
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
	await pointer.fill("/event/status");
	await expected.fill('"delivered"');
	const responsePromise = page.waitForResponse((response) => response.url().endsWith("/assert-json") && response.status() === 200);
	await submit.click();
	const response = await responsePromise;
	const raw = await response.text();
	check(!raw.includes("synthetic-secret") && !raw.includes("delivered"), "The check returned captured or expected content.");
	await detail.getByText("Value matches.", { exact: true }).waitFor();
	check((await contrast(detail.getByText("Value matches.", { exact: true }))) >= 4.5, "Match text has insufficient light-mode contrast.");
	await expected.fill('"failed"');
	await submit.click();
	await detail.getByText("Value does not match.", { exact: true }).waitFor();
	await pointer.fill("/event/missing");
	await expected.fill("null");
	await submit.click();
	await detail.getByText("No value exists at this pointer.", { exact: true }).waitFor();
	await pointer.fill("/event/id");
	await expected.fill("9007199254740992");
	await submit.click();
	await detail.getByText("Value does not match.", { exact: true }).waitFor();
	await expected.fill("9007199254740993");
	await submit.click();
	await detail.getByText("Value matches.", { exact: true }).waitFor();
	await expected.fill("not-json");
	await submit.click();
	await detail.getByText("Enter a valid JSON pointer and expected JSON value.").waitFor();
	await page.route("**/assert-json", (route) => route.fulfill({ json: { matched: true, reason: "<img src=x onerror=window.syntheticAssertionExecuted=true>" } }));
	await expected.fill("1");
	await submit.click();
	await detail.getByText("Unable to check this webhook. It may no longer be available.").waitFor();
	check((await detail.locator("img, script").count()) === 0 && !(await page.evaluate(() => window.syntheticAssertionExecuted)), "An untrusted result became markup.");
	await page.unroute("**/assert-json");
	let release, started, settled;
	const gate = new Promise((resolve) => { release = resolve; });
	const requestStarted = new Promise((resolve) => { started = resolve; });
	const requestSettled = new Promise((resolve) => { settled = resolve; });
	await page.route("**/assert-json", async (route) => { started(); await gate; try { await route.fulfill({ json: { matched: true, reason: "match" } }); } catch { /* The browser canceled the request. */ } finally { settled(); } });
	await submit.click();
	await requestStarted;
	await page.getByRole("button", { name: /POST \/synthetic-text/ }).click();
	release();
	await requestSettled;
	check((await detail.getByText("Value matches.").count()) === 0, "A stale result appeared on another webhook.");
	await page.unroute("**/assert-json");
	await detail.getByText("Check a JSON value", { exact: true }).click();
	await detail.getByLabel("Expected JSON value").fill("null");
	await detail.getByRole("button", { name: "Check value" }).click();
	await detail.getByText("The captured body is not valid or supported JSON.").waitFor();
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: /POST \/synthetic-json/ }).click();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	await detail.getByText("فحص قيمة JSON", { exact: true }).click();
	await detail.getByLabel("مؤشر JSON", { exact: true }).fill("/event/status");
	await detail.getByLabel("قيمة JSON المتوقعة", { exact: true }).fill('"delivered"');
	await detail.getByRole("button", { name: "فحص القيمة", exact: true }).click();
	await detail.getByText("القيمة متطابقة.", { exact: true }).waitFor();
	check((await contrast(detail.getByText("القيمة متطابقة.", { exact: true }))) >= 4.5, "Match text has insufficient dark-mode contrast.");
	const escapes = detail.locator("#webhook-json-pointer-help bdi");
	check((await escapes.count()) === 2 && (await escapes.first().getAttribute("dir")) === "ltr" && (await escapes.first().textContent()) === "~1 = /", "Pointer escapes are not isolated left to right.");
	const layout = await page.evaluate(() => ({ width: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth, dir: document.documentElement.dir, theme: document.documentElement.getAttribute("data-bs-theme") }));
	check(layout.scroll <= layout.width && layout.dir === "rtl" && layout.theme === "dark", "Mobile Arabic dark layout failed.");
	return { result: "PASS", checks: ["matching, mismatching and missing values", "exact large numbers", "invalid inputs", "safe result handling", "canceled stale check", "mobile Arabic dark"] };
}
