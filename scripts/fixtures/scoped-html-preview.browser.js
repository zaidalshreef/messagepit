/* Run with playwright-cli run-code --filename against an isolated synthetic workspace. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => {
		if (!condition) throw new Error(message);
	};
	const current = new URL(page.url());
	check(current.hostname === "127.0.0.1", "This test requires a loopback application.");
	await page.setViewportSize({ width: 1440, height: 1000 });
	await page.goto(current.origin + "/projects");
	const english = page.getByRole("button", { name: "Switch to English" });
	if (await english.isVisible()) await english.click();
	await page.getByRole("button", { name: /Synthetic security preview/ }).click();
	let frame = page.frameLocator('iframe[title="Email preview"]');
	await frame.getByRole("heading", { name: "Visual preview marker" }).waitFor();
	const frameState = await frame.locator("body").evaluate((body) => {
		let parentAccessible;
		try {
			parentAccessible = Boolean(window.parent.document);
		} catch {
			parentAccessible = false;
		}
		return {
			origin: window.origin,
			parentAccessible,
			activeElements: body.querySelectorAll("script, form, iframe, object, button, input, select, textarea")
				.length,
			links: body.querySelectorAll("a[href], area[href]").length,
			eventHandlers: body.querySelectorAll("[onerror], [onclick], [onload]").length,
			color: getComputedStyle(body.querySelector(".headline")).color,
		};
	});
	check(frameState.origin === "null" && !frameState.parentAccessible, "Preview is not isolated from its parent.");
	check(
		frameState.activeElements === 0 && frameState.links === 0 && frameState.eventHandlers === 0,
		"Active email content was retained.",
	);
	check(frameState.color === "rgb(16, 91, 75)", "Inline email styling was lost.");
	check(!(await page.evaluate(() => window.previewEscaped === true)), "Email script executed in the workspace.");
	await page.getByRole("button", { name: "Plain text", exact: true }).click();
	check(await page.getByText("Synthetic plain-text version.").isVisible(), "Plain text is unavailable.");
	check((await page.getByText(/This text was generated from HTML/).count()) === 0, "Authored text was labeled as generated.");
	check((await page.locator('iframe[title="Email preview"]').count()) === 0, "Preview remains active in text view.");
	await page.getByRole("button", { name: "HTML source", exact: true }).click();
	check(
		(await page.locator("#project-capture-detail pre").textContent()).includes("<script>"),
		"HTML source is unavailable.",
	);
	check(
		(await page.locator("#project-capture-detail script").count()) === 0,
		"HTML source became executable markup.",
	);
	await page.getByRole("button", { name: /HTML-only message/ }).click();
	frame = page.frameLocator('iframe[title="Email preview"]');
	await frame.getByRole("heading", { name: "HTML-only marker" }).waitFor();
	const image = frame.getByRole("img", { name: "Inline sample" });
	const imageState = await image.evaluate(async (element) => {
		if (!element.complete) {
			await new Promise((resolve) => {
				element.addEventListener("load", resolve, { once: true });
				element.addEventListener("error", resolve, { once: true });
				setTimeout(resolve, 2000);
			});
		}
		return { width: element.naturalWidth };
	});
	check(imageState.width === 1, "Inline data image did not load.");
	await page.getByRole("button", { name: "Plain text", exact: true }).click();
	check(await page.getByText(/This text was generated from HTML/).isVisible(), "Generated text was not identified.");
	await page.getByRole("button", { name: /Plain text fixture/ }).click();
	await page.locator("#project-capture-detail").getByText("Only plain text is available.").waitFor();
	check(await page.locator("#project-capture-detail").getByText("Only plain text is available.").isVisible(), "Plain-only email is not readable.");
	check(
		(await page.getByRole("button", { name: "Preview", exact: true }).count()) === 0,
		"Plain-only email offered HTML preview.",
	);
	await page.getByRole("button", { name: /Large HTML message/ }).click();
	await page.getByText("This HTML is too large to preview. View the source or download the raw email.").waitFor();
	check(
		await page
			.getByText("This HTML is too large to preview. View the source or download the raw email.")
			.isVisible(),
		"Oversized HTML was not bounded.",
	);
	check((await page.locator('iframe[title="Email preview"]').count()) === 0, "Oversized HTML was rendered.");
	await page.getByRole("button", { name: "HTML source", exact: true }).click();
	check(
		await page.locator("#project-capture-detail pre").evaluate((element) => element.textContent.length > 1_000_000),
		"Oversized HTML source is unavailable.",
	);
	check(
		(await page.getByRole("link", { name: "Download raw email" }).getAttribute("href")).includes("/raw?dl=1"),
		"Raw email download is unavailable.",
	);
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: "Back to captures" }).click();
	await page.getByRole("button", { name: /HTML-only message/ }).click();
	await page.waitForFunction(() => {
		const top = document.querySelector("#project-capture-detail").getBoundingClientRect().top;
		return top >= 0 && top < window.innerHeight / 2 && document.activeElement.id === "project-capture-detail";
	});
	await page.getByRole("button", { name: "Back to captures" }).click();
	check(
		await page.getByRole("button", { name: /HTML-only message/ }).evaluate((button) => document.activeElement === button),
		"Returning to captures did not restore focus to the selected message.",
	);
	await page.getByRole("button", { name: /HTML-only message/ }).click();
	await page.waitForFunction(() => {
		const top = document.querySelector("#project-capture-detail").getBoundingClientRect().top;
		return top >= 0 && top < window.innerHeight / 2;
	});
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({
		width: document.documentElement.clientWidth,
		scrollWidth: document.documentElement.scrollWidth,
		direction: document.documentElement.dir,
		theme: document.documentElement.getAttribute("data-bs-theme"),
	}));
	check(
		layout.scrollWidth <= layout.width && layout.direction === "rtl" && layout.theme === "dark",
		"Mobile RTL or dark layout failed.",
	);
	check(
		(await page.locator('iframe[title="معاينة البريد الإلكتروني"]').count()) === 1,
		"Arabic preview label is missing.",
	);
	return {
		result: "PASS",
		checks: ["isolated HTML", "text and source", "inline image", "plain-only", "size limit", "mobile selection", "RTL dark"],
	};
}
