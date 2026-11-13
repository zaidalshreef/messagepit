/* Run only against the disposable MIME fixture on 127.0.0.1:18076. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const origin = new URL(page.url());
	if (origin.hostname !== "127.0.0.1" || origin.port !== "18076") throw new Error("This check requires the disposable MIME fixture.");
	await page.setViewportSize({ width: 320, height: 844 });
	await page.getByRole("button", { name: /Legacy multipart recovery/ }).click();
	const alert = page.getByRole("alert");
	await alert.getByRole("link", { name: "Download raw email" }).waitFor();
	const state = await alert.evaluate((element) => {
		const rect = element.getBoundingClientRect();
		return { visible: rect.top >= 0 && rect.bottom <= innerHeight, focused: document.activeElement === element };
	});
	if (!state.visible || !state.focused) throw new Error("The recovery notice is not visible and focused.");
	await page.keyboard.press("Tab");
	if (!(await alert.getByRole("link", { name: "Download raw email" }).evaluate((element) => document.activeElement === element))) {
		throw new Error("The recovery download is not next in the keyboard order.");
	}
	await page.getByRole("button", { name: /Synthetic recent 19/ }).click();
	await page.getByRole("heading", { name: "Synthetic recent 19" }).waitFor();
	if (await page.getByText("This email has too many parts to preview.").count()) throw new Error("A stale recovery notice remained after selecting another email.");
	return { result: "PASS", checks: ["mobile visibility", "focus", "keyboard download", "selection recovery"] };
}
