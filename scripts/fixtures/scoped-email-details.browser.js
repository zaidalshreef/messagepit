/* Run with playwright-cli run-code --filename against the synthetic preview workspace. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => {
		if (!condition) throw new Error(message);
	};
	const current = new URL(page.url());
	check(current.hostname === "127.0.0.1", "This test requires a loopback application.");
	await page.goto(current.origin + "/projects");
	await page.getByRole("button", { name: /Synthetic delivery details/ }).click();
	const detail = page.locator("#project-capture-detail");
	await detail.getByRole("heading", { name: "Synthetic delivery details" }).waitFor();
	const text = await detail.innerText();
	for (const value of [
		"Sender <img id=synthetic-unsafe>", "sender@example.test", "ليلى", "layla@example.test",
		"QA Two", "qa2@example.test", "Copy QA", "copy@example.test", "Blind QA", "blind@example.test",
		"envelope@example.test", "Support <reply@example.test>", "QA Two <qa2@example.test>", "Attachments", "Embedded files", "29 B", "34 B",
		"External images, links and forms are disabled in this preview.",
	]) {
		check(text.includes(value), `Email details did not show ${value}.`);
	}
	check((await detail.locator("#synthetic-unsafe").count()) === 0, "A display name became HTML.");
	for (const [name, expectedType, expectedContent] of [
		["café.txt", "text/plain", "Synthetic attachment content"],
		["logo.gif", "image/gif", "GIF89a"],
	]) {
		const link = detail.getByRole("link", { name, exact: true });
		check(await link.isVisible(), `${name} was not offered for download.`);
		const href = await link.getAttribute("href");
		check(href.includes("/api/v1/environments/") && href.includes("/part/"), "Download link is not scoped.");
		const destination = new URL(href, current.origin);
		check(destination.origin === current.origin, "Download link left the loopback workspace.");
		const response = await page.request.get(destination.href);
		const content = await response.body();
		check(response.status() === 200 && response.headers()["content-disposition"].startsWith("attachment;"), "Part was not a download.");
		check(response.headers()["content-type"].startsWith(expectedType), "Part type changed.");
		check(content.toString().includes(expectedContent), "Downloaded part content changed.");
	}
	await page.getByRole("button", { name: /Missing recipient headers/ }).click();
	await detail.getByRole("heading", { name: "Missing recipient headers" }).waitFor();
	const missingText = await detail.innerText();
	check(missingText.includes("No address available") && missingText.includes("hidden@example.test"), "Missing To or envelope recipient was misleading.");
	check((await detail.getByText("Embedded files", { exact: true }).count()) === 0, "Previous attachments leaked into the next record.");
	await page.setViewportSize({ width: 320, height: 900 });
	await page.emulateMedia({ colorScheme: "dark" });
	await page.getByRole("button", { name: /Synthetic delivery details/ }).click();
	await detail.getByRole("heading", { name: "Synthetic delivery details" }).waitFor();
	await page.getByRole("button", { name: "التبديل إلى العربية" }).click();
	const layout = await page.evaluate(() => ({
		width: document.documentElement.clientWidth,
		scrollWidth: document.documentElement.scrollWidth,
		direction: document.documentElement.dir,
		theme: document.documentElement.getAttribute("data-bs-theme"),
	}));
	check(layout.scrollWidth <= layout.width && layout.direction === "rtl" && layout.theme === "dark", "Mobile RTL or dark layout failed.");
	const arabic = await detail.innerText();
	check(arabic.includes("نسخة مخفية") && arabic.includes("الملفات المضمنة") && arabic.includes("envelope@example.test"), "Localized recipient or file details are missing.");
	return { result: "PASS", checks: ["recipients", "blind envelope", "safe names", "scoped downloads", "missing headers", "mobile RTL dark"] };
}
