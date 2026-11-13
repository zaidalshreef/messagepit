/* Run only against the disposable open workspace on 127.0.0.1:8048. */
/* eslint-disable no-unused-expressions */
// prettier-ignore
async (page) => {
	const check = (condition, message) => { if (!condition) throw new Error(message); };
	const origin = new URL(page.url()).origin;
	check(origin === "http://127.0.0.1:8048", "Use only the disposable workspace.");
	await page.evaluate(() => localStorage.removeItem("mim-devlab-locale"));
	await page.addInitScript(() => {
		window.copyFixture = { values: [], fail: false, pending: false, release: null };
		Object.defineProperty(navigator, "clipboard", { configurable: true, value: {
			writeText: async (value) => {
				const state = window.copyFixture;
				if (state.fail) throw new Error("Synthetic clipboard rejection");
				if (state.pending) await new Promise((resolve) => { state.release = resolve; });
				state.values.push(value);
			},
		} });
	});
	const create = async (path, data) => {
		const response = await page.request.post(origin + path, { data, headers: { Origin: origin } });
		check(response.ok(), `Synthetic setup failed (${response.status()}).`);
		return response.json();
	};
	const group = await create("/api/v1/groups", { name: `Copy guide fixture ${Date.now()}` });
	const project = await create(`/api/v1/groups/${group.id}/projects`, { name: "Copy guide project" });
	const response = await page.request.get(`${origin}/api/v1/projects/${project.id}/environments`);
	check(response.ok(), "Could not load the synthetic environment.");
	const first = (await response.json()).environments[0];
	const second = await create(`/api/v1/projects/${project.id}/environments`, { name: "Copy guide QA" });
	await page.goto(`${origin}/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(first.id)}`);
	await page.getByRole("button", { name: "Integration", exact: true }).click();
	const guide = page.locator("#environment-integration .devlab-connection-guide");
	const idField = guide.getByLabel("Environment ID", { exact: true });
	const apiField = guide.getByLabel("Environment API base", { exact: true });
	check((await idField.count()) === 1 && (await apiField.count()) === 1, "Labeled selectable connection fields are missing.");
	check((await idField.inputValue()) === first.id, "The environment ID is wrong.");
	check((await apiField.inputValue()) === `${origin}/api/v1/environments/${encodeURIComponent(first.id)}`, "The API base is wrong.");
	const idCopy = guide.getByRole("button", { name: "Copy environment ID" });
	const apiCopy = guide.getByRole("button", { name: "Copy environment API base" });
	check(await idCopy.isVisible() && await apiCopy.isVisible(), "Copy controls are missing.");
	await idCopy.focus();
	await page.keyboard.press("Enter");
	await guide.getByRole("status").getByText("Environment ID copied.").waitFor();
	check((await page.evaluate(() => window.copyFixture.values.at(-1))) === first.id, "The ID copy used the wrong value.");
	await apiCopy.click();
	await guide.getByRole("status").getByText("Environment API base copied.").waitFor();
	check((await page.evaluate(() => window.copyFixture.values.at(-1))) === await apiField.inputValue(), "The API copy used the wrong value.");
	await page.evaluate(() => { window.copyFixture.fail = true; });
	await apiCopy.click();
	await guide.getByRole("status").getByText("Could not copy. Select the value and copy it manually.").waitFor();
	await page.evaluate(() => { window.copyFixture.fail = false; window.copyFixture.pending = true; });
	await idCopy.click();
	await page.waitForFunction(() => typeof window.copyFixture.release === "function");
	await page.getByRole("button", { name: "Change", exact: true }).click();
	await page.getByLabel("Environment", { exact: true }).selectOption(second.id);
	await page.waitForFunction((id) => document.querySelector('#environment-integration input[aria-label="Environment ID"]')?.value === id, second.id);
	await page.evaluate(() => { window.copyFixture.release(); window.copyFixture.pending = false; });
	await page.waitForFunction(() => window.copyFixture.values.length === 3);
	check((await guide.getByRole("status").innerText()) === "", "A previous environment left stale copy feedback.");
	await idCopy.click();
	await guide.getByRole("status").getByText("Environment ID copied.").waitFor();
	check((await page.evaluate(() => window.copyFixture.values.at(-1))) === second.id, "Copy did not update for the new environment.");
	const unsupported = await page.context().browser().newContext();
	try {
		await unsupported.addInitScript(() => { Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined }); });
		const other = await unsupported.newPage();
		await other.goto(`${origin}/projects?group=${encodeURIComponent(group.id)}&project=${encodeURIComponent(project.id)}&environment=${encodeURIComponent(second.id)}`);
		await other.getByRole("button", { name: "Integration", exact: true }).click();
		const fallback = other.locator("#environment-integration .devlab-connection-guide");
		check((await fallback.getByRole("button", { name: /Copy environment/ }).count()) === 0, "Unavailable clipboard controls were shown.");
		check(await fallback.getByText("Copy controls require HTTPS or localhost. Select the value to copy it manually.").isVisible(), "Manual copy guidance is missing.");
		check((await fallback.getByLabel("Environment ID", { exact: true }).inputValue()) === second.id, "The manual copy field is unavailable.");
	} finally {
		await unsupported.close();
	}
	return { result: "PASS", checks: ["scoped values", "keyboard copy", "clipboard rejection", "environment switch", "manual copy fallback"] };
}
