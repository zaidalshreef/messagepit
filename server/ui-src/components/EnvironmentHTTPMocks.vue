<script setup>
import { nextTick, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({
	environment: { type: Object, required: true },
	canWrite: { type: Boolean, default: false },
	integrationRoute: { type: Object, required: true },
});
const { resolve } = useCommon();
const endpoint = resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/mock-rules`);
const controller = new AbortController();
const rules = ref([]);
const loading = ref(true);
const saving = ref(false);
const deleting = ref("");
const fixtureBusy = ref(false);
const fixtureFile = ref(null);
const fixtureInput = ref(null);
const editing = ref(false);
const editingID = ref("");
const expected = ref(null);
const editorHeading = ref(null);
const createButton = ref(null);
const error = ref("");
const notice = ref("");
const newForm = () => ({
	method: "GET",
	path: "/api/example",
	status: 200,
	content_type: "application/json",
	body: '{"message":"Hello from MIM DevLab"}',
	headers: [],
});
const form = ref(newForm());

function ruleFields(rule) {
	return {
		method: rule.method,
		path: rule.path,
		status: rule.status,
		content_type: rule.content_type,
		body: rule.body,
		headers: (rule.headers || []).map(({ name, value }) => ({ name, value })),
	};
}

async function openForm(rule = null) {
	if (saving.value || deleting.value || editing.value || fixtureBusy.value) return;
	editingID.value = rule?.id || "";
	expected.value = rule ? ruleFields(rule) : null;
	form.value = rule ? ruleFields(rule) : newForm();
	editing.value = true;
	error.value = "";
	notice.value = "";
	await nextTick();
	editorHeading.value?.focus();
}

async function cancelForm() {
	if (saving.value) return;
	const reload = !!editingID.value;
	editing.value = false;
	editingID.value = "";
	expected.value = null;
	error.value = "";
	if (reload) await load();
	await nextTick();
	createButton.value?.focus();
}

function messageFor(error, isEdit = false) {
	if (isEdit && !error?.response)
		return "Could not confirm whether the mock was updated. Cancel to reload its current response.";
	if (error?.response?.status === 409 && isEdit)
		return "This mock changed since it was opened, or another mock already uses this method and path. Change the match or cancel and reopen to refresh.";
	if (error?.response?.status === 409)
		return "A mock already uses this method and path, or this environment has reached its limit of 100 rules.";
	if (error?.response?.status === 400)
		return "Check the method, path, response status, content type and headers, then try again.";
	if (error?.response?.status === 404)
		return isEdit
			? "This mock is no longer available or your access has changed. Cancel to refresh."
			: "This environment is no longer available or your access has changed.";
	return "Unable to update API mocks. Try again.";
}

async function load() {
	loading.value = true;
	error.value = "";
	try {
		const response = await axios.get(endpoint, { signal: controller.signal });
		rules.value = response.data.rules;
		return true;
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to load API mocks. Try again.";
		return false;
	} finally {
		if (!controller.signal.aborted) loading.value = false;
	}
}

async function exportFixture() {
	if (fixtureBusy.value || loading.value || editing.value || saving.value || deleting.value) return;
	fixtureBusy.value = true;
	error.value = "";
	notice.value = "";
	try {
		const response = await axios.get(`${endpoint}/fixture`, { responseType: "blob", signal: controller.signal });
		const url = URL.createObjectURL(response.data);
		const link = document.createElement("a");
		link.href = url;
		link.download = "devlab-mocks.json";
		link.click();
		setTimeout(() => URL.revokeObjectURL(url), 0);
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to export the fixture. Check your access and try again.";
	} finally {
		if (!controller.signal.aborted) fixtureBusy.value = false;
	}
}

async function importFixture() {
	if (!fixtureFile.value || fixtureBusy.value || loading.value || editing.value || saving.value || deleting.value)
		return;
	error.value = "";
	notice.value = "";
	if (fixtureFile.value.size > 12 * 1024 * 1024) {
		error.value = "The fixture must be 12 MiB or less.";
		return;
	}
	fixtureBusy.value = true;
	let requestSent = false;
	try {
		const data = await fixtureFile.value.arrayBuffer();
		if (controller.signal.aborted) return;
		requestSent = true;
		await axios.post(`${endpoint}/fixture`, data, {
			headers: { "Content-Type": "application/json" },
			signal: controller.signal,
		});
		fixtureFile.value = null;
		if (fixtureInput.value) fixtureInput.value.value = "";
		if (await load()) notice.value = "Fixture imported. The mock list is up to date.";
		else if (!controller.signal.aborted)
			error.value = "Fixture imported, but the list could not be refreshed. Retry to reload it.";
	} catch (failure) {
		if (controller.signal.aborted) return;
		if (!requestSent) error.value = "Unable to read the fixture file. Choose another file and try again.";
		else if (failure?.response?.status === 400) error.value = "Invalid fixture. Check the file and try again.";
		else if (failure?.response?.status === 409)
			error.value =
				"No mocks were imported. A method and path already exist, or the environment has reached its limit.";
		else if (failure?.response?.status === 404)
			error.value = "This environment is no longer available or your access has changed.";
		else if (failure?.response?.status === 503) error.value = "Fixture processing is busy. Try again.";
		else error.value = "Could not confirm whether the fixture was imported. Refresh the list before trying again.";
	} finally {
		if (!controller.signal.aborted) fixtureBusy.value = false;
	}
}

async function save() {
	if (saving.value || deleting.value) return;
	error.value = "";
	notice.value = "";
	if (new TextEncoder().encode(form.value.body).length > 4096) {
		error.value = "The response body must be 4,096 bytes or less.";
		return;
	}
	if ([204, 205, 304].includes(Number(form.value.status)) && form.value.body) {
		error.value = "This response status requires an empty body.";
		return;
	}
	saving.value = true;
	const isEdit = !!editingID.value;
	try {
		const input = { ...form.value, status: Number(form.value.status) };
		const response = isEdit
			? await axios.put(
					`${endpoint}/${encodeURIComponent(editingID.value)}`,
					{ rule: input, expected: expected.value },
					{ signal: controller.signal },
				)
			: await axios.post(endpoint, input, { signal: controller.signal });
		if (isEdit) rules.value = rules.value.map((rule) => (rule.id === editingID.value ? response.data.rule : rule));
		else rules.value.push(response.data.rule);
		rules.value.sort((a, b) => a.method.localeCompare(b.method) || a.path.localeCompare(b.path));
		editing.value = false;
		editingID.value = "";
		expected.value = null;
		notice.value = isEdit
			? "Mock updated. Matching requests will use the new response."
			: "Mock created. Requests matching its method and path will receive this response.";
		await nextTick();
		createButton.value?.focus();
	} catch (failure) {
		if (!controller.signal.aborted) error.value = messageFor(failure, isEdit);
	} finally {
		if (!controller.signal.aborted) saving.value = false;
	}
}

async function remove(rule) {
	if (saving.value || deleting.value || editing.value || fixtureBusy.value) return;
	error.value = "";
	notice.value = "";
	deleting.value = rule.id;
	try {
		await axios.delete(`${endpoint}/${encodeURIComponent(rule.id)}`, { signal: controller.signal });
		rules.value = rules.value.filter((item) => item.id !== rule.id);
		notice.value = "Mock deleted. Matching requests now receive the default response.";
	} catch (failure) {
		if (!controller.signal.aborted) error.value = messageFor(failure);
	} finally {
		if (!controller.signal.aborted) deleting.value = "";
	}
}

onBeforeUnmount(() => controller.abort());
load();
</script>

<template>
	<section class="card devlab-inbox mt-3" aria-labelledby="mocks-title">
		<div class="card-body">
			<div class="devlab-inbox-toolbar">
				<div>
					<h2 id="mocks-title" class="h5 mb-1">{{ t("API mocks") }}</h2>
					<p class="small text-muted mb-0">
						{{ t("Return a response for a request while keeping its capture in this environment.") }}
					</p>
				</div>
				<button
					v-if="canWrite && !editing"
					ref="createButton"
					type="button"
					class="btn btn-primary btn-sm"
					:disabled="loading || !!deleting || fixtureBusy"
					@click="openForm()"
				>
					<i class="bi bi-plus-lg me-1" aria-hidden="true"></i>{{ t("Create mock") }}
				</button>
			</div>
			<p class="small text-muted">
				{{
					t(
						"Rules match the exact method and path; query parameters are ignored. Other requests receive the default response.",
					)
				}}
				<RouterLink :to="integrationRoute" class="btn btn-link btn-sm p-0 align-baseline">
					{{ t("Connection details") }}
				</RouterLink>
			</p>
			<div class="border-top pt-3 mb-3">
				<h3 class="h6">{{ t("Reuse mocks") }}</h3>
				<p id="mock-fixture-help" class="small text-muted mb-2">
					{{
						t(
							"Fixtures include response bodies and headers. Use synthetic data before sharing. Import adds all rules or none; existing matches are never replaced.",
						)
					}}
				</p>
				<button
					type="button"
					class="btn btn-outline-secondary btn-sm mb-2"
					:disabled="loading || fixtureBusy || editing || saving || !!deleting"
					@click="exportFixture"
				>
					{{ t("Export fixture") }}
				</button>
				<form v-if="canWrite" class="row g-2 align-items-end" @submit.prevent="importFixture">
					<div class="col-12 col-md-7 col-lg-6">
						<label for="mock-fixture-file" class="form-label small">{{ t("Fixture file") }}</label>
						<input
							id="mock-fixture-file"
							ref="fixtureInput"
							type="file"
							accept=".json,application/json"
							class="form-control form-control-sm"
							aria-describedby="mock-fixture-help"
							:disabled="loading || fixtureBusy || editing || saving || !!deleting"
							@change="fixtureFile = $event.target.files?.[0] || null"
						/>
					</div>
					<div class="col-auto">
						<button
							type="submit"
							class="btn btn-outline-secondary btn-sm"
							:disabled="!fixtureFile || loading || fixtureBusy || editing || saving || !!deleting"
						>
							{{ t(fixtureBusy ? "Processing…" : "Import fixture") }}
						</button>
					</div>
				</form>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert">
				{{ t(error) }}
				<button v-if="!editing && !fixtureBusy" type="button" class="btn btn-link btn-sm" @click="load">
					{{ t("Retry") }}
				</button>
			</div>
			<p v-if="notice" class="small text-success" role="status">{{ t(notice) }}</p>
			<form v-if="editing && canWrite" class="devlab-mock-form mb-4" @submit.prevent="save">
				<h3 ref="editorHeading" class="h6" tabindex="-1">
					{{ t(editingID ? "Edit mock response" : "New mock response") }}
				</h3>
				<div class="row g-3">
					<div class="col-sm-4 col-lg-3">
						<label for="mock-method" class="form-label">{{ t("Method") }}</label>
						<select id="mock-method" v-model="form.method" class="form-select" dir="ltr">
							<option
								v-for="method in ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD']"
								:key="method"
								:value="method"
							>
								{{ method }}
							</option>
						</select>
					</div>
					<div class="col-sm-8 col-lg-9">
						<label for="mock-path" class="form-label">{{ t("Request path") }}</label>
						<input
							id="mock-path"
							v-model="form.path"
							class="form-control"
							dir="ltr"
							type="text"
							maxlength="2048"
							required
							spellcheck="false"
							placeholder="/api/example"
						/>
					</div>
					<div class="col-sm-4 col-lg-3">
						<label for="mock-status" class="form-label">{{ t("Response status") }}</label>
						<input
							id="mock-status"
							v-model="form.status"
							class="form-control"
							dir="ltr"
							type="number"
							min="200"
							max="599"
							required
						/>
					</div>
					<div class="col-sm-8 col-lg-9">
						<label for="mock-content-type" class="form-label">{{ t("Content type") }}</label>
						<input
							id="mock-content-type"
							v-model="form.content_type"
							class="form-control"
							dir="ltr"
							type="text"
							maxlength="256"
							required
							spellcheck="false"
						/>
					</div>
					<div class="col-12">
						<label for="mock-body" class="form-label">{{ t("Response body") }}</label>
						<textarea
							id="mock-body"
							v-model="form.body"
							class="form-control font-monospace"
							dir="ltr"
							rows="4"
							spellcheck="false"
							aria-describedby="mock-body-help"
						></textarea>
						<div id="mock-body-help" class="form-text">
							{{ t("Text up to 4,096 bytes. Leave empty for status 204, 205 or 304.") }}
						</div>
					</div>
					<div class="col-12">
						<fieldset aria-describedby="mock-headers-help">
							<legend class="h6">{{ t("Response headers") }}</legend>
							<p id="mock-headers-help" class="form-text mt-0">
								{{
									t(
										"Up to 32 headers and 8,192 bytes in total. Cookie, transport, CORS and DevLab headers are reserved; set content type above.",
									)
								}}
							</p>
							<div
								v-for="(header, index) in form.headers"
								:key="index"
								class="row g-2 align-items-end mb-2"
							>
								<div class="col-sm-4">
									<label :for="`mock-header-name-${index}`" class="form-label">{{
										t("Header name {number}", { number: index + 1 })
									}}</label>
									<input
										:id="`mock-header-name-${index}`"
										v-model="header.name"
										class="form-control"
										dir="ltr"
										type="text"
										maxlength="128"
										required
										spellcheck="false"
									/>
								</div>
								<div class="col-sm">
									<label :for="`mock-header-value-${index}`" class="form-label">{{
										t("Header value {number}", { number: index + 1 })
									}}</label>
									<input
										:id="`mock-header-value-${index}`"
										v-model="header.value"
										class="form-control"
										dir="ltr"
										type="text"
										maxlength="4096"
										spellcheck="false"
									/>
								</div>
								<div class="col-sm-auto">
									<button
										type="button"
										class="btn btn-outline-secondary btn-sm"
										:aria-label="t('Remove header {number}', { number: index + 1 })"
										@click="form.headers.splice(index, 1)"
									>
										{{ t("Remove") }}
									</button>
								</div>
							</div>
							<button
								type="button"
								class="btn btn-outline-secondary btn-sm"
								:disabled="form.headers.length >= 32"
								@click="form.headers.push({ name: '', value: '' })"
							>
								{{ t("Add header") }}
							</button>
						</fieldset>
					</div>
				</div>
				<div class="d-flex gap-2 mt-3">
					<button type="submit" class="btn btn-primary btn-sm" :disabled="saving">
						{{ t(saving ? "Saving…" : editingID ? "Save changes" : "Save mock") }}
					</button>
					<button
						type="button"
						class="btn btn-outline-secondary btn-sm"
						:disabled="saving"
						@click="cancelForm"
					>
						{{ t("Cancel") }}
					</button>
				</div>
			</form>
			<p v-if="loading" class="small text-muted" role="status">{{ t("Loading…") }}</p>
			<div v-else-if="rules.length" class="devlab-mock-list">
				<article v-for="rule in rules" :key="rule.id" class="devlab-mock-row">
					<div class="devlab-mock-heading">
						<div class="devlab-mock-match" dir="ltr">
							<span class="devlab-mock-method">{{ rule.method }}</span>
							<code>{{ rule.path }}</code>
						</div>
						<div class="devlab-mock-actions">
							<span class="small text-muted"
								>{{ t("Status") }} <bdi dir="ltr">{{ rule.status }}</bdi></span
							>
							<button
								v-if="canWrite"
								type="button"
								class="btn btn-sm btn-outline-secondary"
								:disabled="!!deleting || saving || editing || fixtureBusy"
								:aria-label="t('Edit mock {method} {path}', { method: rule.method, path: rule.path })"
								@click="openForm(rule)"
							>
								{{ t("Edit") }}
							</button>
							<button
								v-if="canWrite"
								type="button"
								class="btn btn-sm btn-outline-secondary"
								:disabled="!!deleting || saving || editing || fixtureBusy"
								:aria-label="t('Delete mock {method} {path}', { method: rule.method, path: rule.path })"
								@click="remove(rule)"
							>
								{{ t("Delete") }}
							</button>
						</div>
					</div>
					<details class="small mt-2">
						<summary>{{ t("View response") }}</summary>
						<p class="text-muted mt-2 mb-1">
							{{ t("Content type") }}: <bdi dir="ltr">{{ rule.content_type }}</bdi>
						</p>
						<div v-if="rule.headers?.length" class="mb-2">
							<span class="text-muted">{{ t("Response headers") }}</span>
							<ul class="list-unstyled mb-0" dir="ltr">
								<li v-for="(header, index) in rule.headers" :key="index" class="text-break">
									<code>{{ header.name }}</code
									>: {{ header.value }}
								</li>
							</ul>
						</div>
						<pre class="devlab-mock-body mb-0" dir="ltr">{{ rule.body || t("Empty response body") }}</pre>
					</details>
				</article>
			</div>
			<div v-else-if="!error" class="devlab-record-empty">
				<i class="bi bi-braces" aria-hidden="true"></i>
				<h3 class="h6">{{ t("No API mocks yet") }}</h3>
				<p>
					{{
						t(
							"Create a mock to test how your application handles a response without calling another service.",
						)
					}}
				</p>
			</div>
			<p v-if="!canWrite" class="small text-muted mt-3 mb-0">
				{{ t("Ask a project developer to manage mocks.") }}
			</p>
		</div>
	</section>
</template>
