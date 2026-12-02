<script setup>
import { nextTick, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import {
	AlertCircle,
	Braces,
	Download,
	History,
	Pencil,
	Plus,
	RotateCcw,
	Trash2,
	Upload,
} from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { Textarea } from "@/components/ui/textarea";

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";
const fileClass =
	"flex h-8 w-full min-w-0 rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out file:me-2 file:border-0 file:bg-transparent file:p-0 file:text-xs file:font-medium focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";
const monoArea = "font-mono text-xs";
const helpClass = "text-xs text-muted-foreground";
const legendClass = "float-none mb-1 w-full p-0 text-sm font-semibold tracking-tight";
const rowGrid = "grid grid-cols-1 items-end gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)_auto]";
const fieldGrid = "grid grid-cols-1 gap-x-3 gap-y-2 sm:grid-cols-12";
const fieldStack = "grid gap-1.5";
const bodyPre =
	"mb-0 mt-1 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-muted/40 p-2 font-mono text-xs";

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
const historyOpen = ref(false);
const history = ref([]);
const historyBusy = ref(false);
const historyRuleID = ref("");
const restoringID = ref("");
const newStep = () => ({
	status: 500,
	content_type: "text/plain",
	body: "later",
	headers: [],
	delay_ms: 0,
});
const newForm = () => ({
	method: "GET",
	path: "/api/example",
	status: 200,
	content_type: "application/json",
	body: '{"message":"Hello from MIM DevLab"}',
	headers: [],
	delay_ms: 0,
	matchers: { query: [], header: [] },
	scenarios: [],
});
const form = ref(newForm());

function focusCreate() {
	const el = createButton.value;
	(el?.$el || el)?.focus?.();
}

function stepFields(step) {
	return {
		status: step.status,
		content_type: step.content_type,
		body: step.body,
		headers: (step.headers || []).map(({ name, value }) => ({ name, value })),
		delay_ms: step.delay_ms ?? 0,
	};
}

function matcherFields(matchers) {
	return {
		query: (matchers?.query || []).map(({ name, value }) => ({ name, value })),
		header: (matchers?.header || []).map(({ name, value }) => ({ name, value })),
	};
}

function apiRuleFields(rule) {
	return {
		method: rule.method,
		path: rule.path,
		status: rule.status,
		content_type: rule.content_type,
		body: rule.body,
		headers: (rule.headers || []).map(({ name, value }) => ({ name, value })),
		delay_ms: rule.delay_ms ?? 0,
		matchers: matcherFields(rule.matchers),
		scenarios: Array.isArray(rule.scenarios) ? rule.scenarios.map(stepFields) : [],
	};
}

function editorFields(rule) {
	const fields = apiRuleFields(rule);
	const steps = fields.scenarios;
	return {
		...fields,
		scenarios: steps.length >= 2 ? steps.slice(1) : [],
	};
}

function clearHistory() {
	historyOpen.value = false;
	history.value = [];
	historyRuleID.value = "";
	restoringID.value = "";
}

async function openForm(rule = null) {
	if (saving.value || deleting.value || editing.value || fixtureBusy.value || historyBusy.value) return;
	editingID.value = rule?.id || "";
	expected.value = rule ? apiRuleFields(rule) : null;
	form.value = rule ? editorFields(rule) : newForm();
	editing.value = true;
	error.value = "";
	notice.value = "";
	clearHistory();
	await nextTick();
	editorHeading.value?.focus();
}

async function cancelForm() {
	if (saving.value || historyBusy.value || restoringID.value) return;
	const reload = !!editingID.value;
	editing.value = false;
	editingID.value = "";
	expected.value = null;
	error.value = "";
	clearHistory();
	if (reload) await load();
	await nextTick();
	focusCreate();
}

async function toggleHistory(rule) {
	if (historyBusy.value || saving.value || !!deleting.value || fixtureBusy.value) return;
	if (historyOpen.value && historyRuleID.value === rule.id) {
		clearHistory();
		return;
	}
	historyBusy.value = true;
	error.value = "";
	try {
		const response = await axios.get(`${endpoint}/${encodeURIComponent(rule.id)}/history`, {
			signal: controller.signal,
		});
		history.value = response.data.history || [];
		historyRuleID.value = rule.id;
		historyOpen.value = true;
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to load mock history. Try again.";
	} finally {
		if (!controller.signal.aborted) historyBusy.value = false;
	}
}

async function restoreHistory(entry) {
	if (!props.canWrite || !historyRuleID.value || historyBusy.value || saving.value || restoringID.value) return;
	const rule = rules.value.find((item) => item.id === historyRuleID.value);
	if (!rule) {
		error.value = "This mock is no longer available or your access has changed. Cancel to refresh.";
		return;
	}
	restoringID.value = entry.id;
	error.value = "";
	notice.value = "";
	try {
		const response = await axios.post(
			`${endpoint}/${encodeURIComponent(historyRuleID.value)}/history/${encodeURIComponent(String(entry.id))}/restore`,
			{ expected: apiRuleFields(rule) },
			{ signal: controller.signal },
		);
		rules.value = rules.value.map((item) => (item.id === historyRuleID.value ? response.data.rule : item));
		if (editing.value && editingID.value === historyRuleID.value) {
			expected.value = apiRuleFields(response.data.rule);
			form.value = editorFields(response.data.rule);
		}
		notice.value = "Prior mock configuration restored.";
		const listed = await axios.get(`${endpoint}/${encodeURIComponent(historyRuleID.value)}/history`, {
			signal: controller.signal,
		});
		history.value = listed.data.history || [];
	} catch (failure) {
		if (!controller.signal.aborted) error.value = messageFor(failure, true);
	} finally {
		if (!controller.signal.aborted) restoringID.value = "";
	}
}

function messageFor(error, isEdit = false) {
	if (isEdit && !error?.response)
		return "Could not confirm whether the mock was updated. Cancel to reload its current response.";
	if (error?.response?.status === 409 && isEdit)
		return "This mock changed since it was opened, or another mock already uses this method and path. Change the match or cancel and reopen to refresh.";
	if (error?.response?.status === 409)
		return "A mock already uses this method and path, or this environment has reached its limit of 100 rules.";
	if (error?.response?.status === 400)
		return "Check the method, path, matchers, response status, content type, delay, headers and scenarios, then try again.";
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
	const delayMS = Number(form.value.delay_ms);
	if (!Number.isInteger(delayMS) || delayMS < 0 || delayMS > 10000) {
		error.value = "Response delay must be a whole number from 0 to 10,000 milliseconds.";
		return;
	}
	if ([204, 205, 304].includes(Number(form.value.status)) && form.value.body) {
		error.value = "This response status requires an empty body.";
		return;
	}
	const matchers = form.value.matchers || { query: [], header: [] };
	if ((matchers.query || []).length > 8 || (matchers.header || []).length > 8) {
		error.value = "A mock can have at most 8 query matchers and 8 header matchers.";
		return;
	}
	const extraSteps = form.value.scenarios || [];
	if (extraSteps.length > 15) {
		error.value = "A mock can have at most 16 sequential response steps.";
		return;
	}
	for (const step of extraSteps) {
		const stepDelay = Number(step.delay_ms);
		if (!Number.isInteger(stepDelay) || stepDelay < 0 || stepDelay > 10000) {
			error.value = "Each scenario delay must be a whole number from 0 to 10,000 milliseconds.";
			return;
		}
		if (new TextEncoder().encode(step.body || "").length > 4096) {
			error.value = "Each scenario body must be 4,096 bytes or less.";
			return;
		}
		if ([204, 205, 304].includes(Number(step.status)) && step.body) {
			error.value = "This response status requires an empty body.";
			return;
		}
	}
	saving.value = true;
	const isEdit = !!editingID.value;
	try {
		const primary = {
			status: Number(form.value.status),
			content_type: form.value.content_type,
			body: form.value.body,
			headers: form.value.headers,
			delay_ms: delayMS,
		};
		const scenarios =
			extraSteps.length === 0
				? []
				: [
						primary,
						...extraSteps.map((step) => ({
							...step,
							status: Number(step.status),
							delay_ms: Number(step.delay_ms),
						})),
					];
		const input = {
			method: form.value.method,
			path: form.value.path,
			...primary,
			matchers: {
				query: (matchers.query || []).filter((item) => item.name || item.value),
				header: (matchers.header || []).filter((item) => item.name || item.value),
			},
			scenarios,
		};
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
			: "Mock created. Requests matching its method, path and matchers will receive this response.";
		await nextTick();
		focusCreate();
	} catch (failure) {
		if (!controller.signal.aborted) error.value = messageFor(failure, isEdit);
	} finally {
		if (!controller.signal.aborted) saving.value = false;
	}
}

async function remove(rule) {
	if (saving.value || deleting.value || editing.value || fixtureBusy.value || historyBusy.value) return;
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
	<section
		class="mp-card mt-3 p-[var(--density-card)] text-card-foreground sm:p-4"
		data-settings-panel="http-mocks"
		data-settings-locale="body-localized"
		aria-labelledby="mocks-title"
	>
		<div class="grid gap-3">
			<div class="flex flex-wrap items-start justify-between gap-3">
				<div class="grid min-w-0 flex-1 gap-1">
					<h2 id="mocks-title" class="text-sm font-semibold tracking-tight">{{ t("API mocks") }}</h2>
					<p class="text-sm text-muted-foreground">
						{{ t("Return a response for a request while keeping its capture in this environment.") }}
					</p>
					<p class="text-xs text-muted-foreground" data-settings-locale="body-localized">
						{{
							t(
								"Advanced tool bodies are localized. Audit action or status codes and analysis finding text may remain English.",
							)
						}}
					</p>
					<p class="text-xs text-muted-foreground" data-settings-locale="en-pending">
						{{
							t(
								"Residual English: audit action or status codes, and spam or HTML-check finding text from analysis services.",
							)
						}}
					</p>
				</div>
				<Button
					v-if="canWrite && !editing"
					ref="createButton"
					type="button"
					size="sm"
					:disabled="loading || !!deleting || fixtureBusy || historyBusy"
					@click="openForm()"
				>
					<Plus class="size-4" aria-hidden="true" />{{ t("Create mock") }}
				</Button>
			</div>
			<p class="text-xs text-muted-foreground">
				{{
					t(
						"Rules match the exact method and path; query parameters are ignored. Other requests receive the default response.",
					)
				}}
				<RouterLink
					:to="integrationRoute"
					class="align-baseline text-xs font-medium text-primary underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
				>
					{{ t("Connection details") }}
				</RouterLink>
			</p>
			<div class="grid gap-3 border-t border-border pt-3">
				<div class="grid gap-1">
					<h3 class="text-sm font-semibold tracking-tight">{{ t("Reuse mocks") }}</h3>
					<p id="mock-fixture-help" class="text-xs text-muted-foreground">
						{{
							t(
								"Fixtures include response bodies and headers. Use synthetic data before sharing. Import adds all rules or none; existing matches are never replaced.",
							)
						}}
					</p>
				</div>
				<div class="flex flex-wrap items-end gap-2">
					<Button
						type="button"
						variant="outline"
						size="sm"
						:disabled="loading || fixtureBusy || editing || saving || !!deleting"
						@click="exportFixture"
					>
						<Download class="size-4" aria-hidden="true" />{{ t("Export fixture") }}
					</Button>
					<form v-if="canWrite" class="flex min-w-0 flex-1 flex-wrap items-end gap-2" @submit.prevent="importFixture">
						<div :class="[fieldStack,'min-w-0 flex-1 basis-60 md:max-w-md']">
							<Label for="mock-fixture-file">{{ t("Fixture file") }}</Label>
							<input
								id="mock-fixture-file"
								ref="fixtureInput"
								type="file"
								accept=".json,application/json"
								:class="fileClass"
								aria-describedby="mock-fixture-help"
								:disabled="loading || fixtureBusy || editing || saving || !!deleting"
								@change="fixtureFile = $event.target.files?.[0] || null"
							/>
						</div>
						<Button
							type="submit"
							variant="outline"
							size="sm"
							:disabled="!fixtureFile || loading || fixtureBusy || editing || saving || !!deleting"
						>
							<Upload class="size-4" aria-hidden="true" />{{ t(fixtureBusy ? "Processing…" : "Import fixture") }}
						</Button>
					</form>
				</div>
			</div>
			<div
				v-if="error"
				class="flex flex-wrap items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				<AlertCircle class="size-4 shrink-0 text-destructive" aria-hidden="true" />
				<span class="min-w-0 flex-1">{{ t(error) }}</span>
				<Button v-if="!editing && !fixtureBusy" type="button" variant="outline" size="sm" @click="load">
					{{ t("Retry") }}
				</Button>
			</div>
			<p v-if="notice" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t(notice) }}
			</p>
			<form
				v-if="editing && canWrite"
				class="grid gap-3 rounded-lg border border-border bg-muted/30 p-3 sm:p-4"
				@submit.prevent="save"
			>
				<h3 ref="editorHeading" class="text-sm font-semibold tracking-tight outline-none" tabindex="-1">
					{{ t(editingID ? "Edit mock response" : "New mock response") }}
				</h3>
				<div :class="fieldGrid">
					<div :class="[fieldStack,'sm:col-span-4 lg:col-span-3']">
						<Label for="mock-method">{{ t("Method") }}</Label>
						<select id="mock-method" v-model="form.method" :class="selectClass" dir="ltr">
							<option
								v-for="method in ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD']"
								:key="method"
								:value="method"
							>
								{{ method }}
							</option>
						</select>
					</div>
					<div :class="[fieldStack,'sm:col-span-8 lg:col-span-9']">
						<Label for="mock-path">{{ t("Request path") }}</Label>
						<Input
							id="mock-path"
							v-model="form.path"
							dir="ltr"
							type="text"
							maxlength="2048"
							required
							spellcheck="false"
							placeholder="/api/example"
						/>
					</div>
					<div :class="[fieldStack,'sm:col-span-4 lg:col-span-3']">
						<Label for="mock-status">{{ t("Response status") }}</Label>
						<Input
							id="mock-status"
							v-model="form.status"
							dir="ltr"
							type="number"
							min="200"
							max="599"
							required
						/>
					</div>
					<div :class="[fieldStack,'sm:col-span-8 lg:col-span-9']">
						<Label for="mock-content-type">{{ t("Content type") }}</Label>
						<Input
							id="mock-content-type"
							v-model="form.content_type"
							dir="ltr"
							type="text"
							maxlength="256"
							required
							spellcheck="false"
						/>
					</div>
					<div :class="[fieldStack,'sm:col-span-4 lg:col-span-3']">
						<Label for="mock-delay">{{ t("Response delay (ms)") }}</Label>
						<Input
							id="mock-delay"
							v-model="form.delay_ms"
							dir="ltr"
							type="number"
							min="0"
							max="10000"
							step="1"
							required
							aria-describedby="mock-delay-help"
						/>
						<p id="mock-delay-help" :class="helpClass">
							{{
								t(
									"Wait before returning the response. Use 0 for an immediate response; maximum 10,000 ms.",
								)
							}}
						</p>
					</div>
					<div class="sm:col-span-12">
						<fieldset class="min-w-0 rounded-lg border border-border p-3" aria-describedby="mock-matchers-help">
							<legend :class="legendClass">{{ t("Request matchers") }}</legend>
							<p id="mock-matchers-help" class="mb-3 text-xs text-muted-foreground">
								{{
									t(
										"Optional equals checks on query parameters and ordinary request headers. Leave empty to match any request for the method and path. Cookie, Host and Authorization cannot be matched. At most 8 of each.",
									)
								}}
							</p>
							<div class="mb-3 grid gap-2">
								<h4 class="text-xs font-semibold tracking-tight text-muted-foreground">
									{{ t("Query matchers") }}
								</h4>
								<div
									v-for="(matcher, index) in form.matchers.query"
									:key="`query-${index}`"
									:class="rowGrid"
								>
									<div :class="fieldStack">
										<Label :for="`mock-query-name-${index}`">{{
											t("Query name {number}", { number: index + 1 })
										}}</Label>
										<Input
											:id="`mock-query-name-${index}`"
											v-model="matcher.name"
											dir="ltr"
											type="text"
											maxlength="128"
											required
											spellcheck="false"
										/>
									</div>
									<div :class="fieldStack">
										<Label :for="`mock-query-value-${index}`">{{
											t("Query value {number}", { number: index + 1 })
										}}</Label>
										<Input
											:id="`mock-query-value-${index}`"
											v-model="matcher.value"
											dir="ltr"
											type="text"
											maxlength="1024"
											spellcheck="false"
										/>
									</div>
									<Button
										type="button"
										variant="outline"
										size="sm"
										:aria-label="t('Remove query matcher {number}', { number: index + 1 })"
										@click="form.matchers.query.splice(index, 1)"
									>
										{{ t("Remove") }}
									</Button>
								</div>
								<Button
									type="button"
									variant="outline"
									size="sm"
									class="justify-self-start"
									:disabled="form.matchers.query.length >= 8"
									@click="form.matchers.query.push({ name: '', value: '' })"
								>
									<Plus class="size-4" aria-hidden="true" />{{ t("Add query matcher") }}
								</Button>
							</div>
							<div class="grid gap-2">
								<h4 class="text-xs font-semibold tracking-tight text-muted-foreground">
									{{ t("Header matchers") }}
								</h4>
								<div
									v-for="(matcher, index) in form.matchers.header"
									:key="`header-${index}`"
									:class="rowGrid"
								>
									<div :class="fieldStack">
										<Label :for="`mock-matcher-header-name-${index}`">{{
											t("Matcher header name {number}", { number: index + 1 })
										}}</Label>
										<Input
											:id="`mock-matcher-header-name-${index}`"
											v-model="matcher.name"
											dir="ltr"
											type="text"
											maxlength="128"
											required
											spellcheck="false"
										/>
									</div>
									<div :class="fieldStack">
										<Label :for="`mock-matcher-header-value-${index}`">{{
											t("Matcher header value {number}", { number: index + 1 })
										}}</Label>
										<Input
											:id="`mock-matcher-header-value-${index}`"
											v-model="matcher.value"
											dir="ltr"
											type="text"
											maxlength="1024"
											spellcheck="false"
										/>
									</div>
									<Button
										type="button"
										variant="outline"
										size="sm"
										:aria-label="t('Remove header matcher {number}', { number: index + 1 })"
										@click="form.matchers.header.splice(index, 1)"
									>
										{{ t("Remove") }}
									</Button>
								</div>
								<Button
									type="button"
									variant="outline"
									size="sm"
									class="justify-self-start"
									:disabled="form.matchers.header.length >= 8"
									@click="form.matchers.header.push({ name: '', value: '' })"
								>
									<Plus class="size-4" aria-hidden="true" />{{ t("Add header matcher") }}
								</Button>
							</div>
						</fieldset>
					</div>
					<div :class="[fieldStack,'sm:col-span-12']">
						<Label for="mock-body">{{ t("Response body") }}</Label>
						<Textarea
							id="mock-body"
							v-model="form.body"
							:class="monoArea"
							dir="ltr"
							rows="4"
							spellcheck="false"
							aria-describedby="mock-body-help"
						/>
						<p id="mock-body-help" :class="helpClass">
							{{
								t(
									"Text up to 4,096 bytes. Leave empty for status 204, 205 or 304. Optional placeholders request.method, request.path, request.query, request.query.NAME and request.header.NAME (each inside double curly braces) echo the matched request; the expanded body must stay within 4,096 bytes.",
								)
							}}
						</p>
					</div>
					<div class="sm:col-span-12">
						<fieldset
							class="min-w-0 rounded-lg border border-border p-3"
							aria-describedby="mock-scenarios-help"
						>
							<legend :class="legendClass">{{ t("Later responses") }}</legend>
							<p id="mock-scenarios-help" class="mb-3 text-xs text-muted-foreground">
								{{
									t(
										"Optional later responses for the same method and path. The first match uses the fields above; later matches walk these steps and then repeat the last one. At most 16 steps including the first. Saving resets the match counter.",
									)
								}}
							</p>
							<div
								v-for="(step, index) in form.scenarios"
								:key="index"
								class="mb-3 grid gap-3 rounded-lg border border-border bg-background p-3"
							>
								<div class="flex items-center justify-between gap-2">
									<h4 class="text-sm font-semibold tracking-tight">
										{{ t("Step {number}", { number: index + 2 }) }}
									</h4>
									<Button
										type="button"
										variant="outline"
										size="sm"
										:aria-label="t('Remove step {number}', { number: index + 2 })"
										@click="form.scenarios.splice(index, 1)"
									>
										{{ t("Remove") }}
									</Button>
								</div>
								<div :class="fieldGrid">
									<div :class="[fieldStack,'sm:col-span-4 lg:col-span-3']">
										<Label :for="`mock-step-status-${index}`">{{ t("Response status") }}</Label>
										<Input
											:id="`mock-step-status-${index}`"
											v-model="step.status"
											dir="ltr"
											type="number"
											min="200"
											max="599"
											required
										/>
									</div>
									<div :class="[fieldStack,'sm:col-span-8 lg:col-span-9']">
										<Label :for="`mock-step-content-type-${index}`">{{ t("Content type") }}</Label>
										<Input
											:id="`mock-step-content-type-${index}`"
											v-model="step.content_type"
											dir="ltr"
											type="text"
											maxlength="256"
											required
											spellcheck="false"
										/>
									</div>
									<div :class="[fieldStack,'sm:col-span-4 lg:col-span-3']">
										<Label :for="`mock-step-delay-${index}`">{{ t("Response delay (ms)") }}</Label>
										<Input
											:id="`mock-step-delay-${index}`"
											v-model="step.delay_ms"
											dir="ltr"
											type="number"
											min="0"
											max="10000"
											step="1"
											required
										/>
									</div>
									<div :class="[fieldStack,'sm:col-span-12']">
										<Label :for="`mock-step-body-${index}`">{{ t("Response body") }}</Label>
										<Textarea
											:id="`mock-step-body-${index}`"
											v-model="step.body"
											:class="monoArea"
											dir="ltr"
											rows="3"
											spellcheck="false"
										/>
									</div>
								</div>
							</div>
							<Button
								type="button"
								variant="outline"
								size="sm"
								:disabled="form.scenarios.length >= 15"
								@click="form.scenarios.push(newStep())"
							>
								<Plus class="size-4" aria-hidden="true" />{{ t("Add later response") }}
							</Button>
						</fieldset>
					</div>
					<div class="sm:col-span-12">
						<fieldset class="min-w-0 rounded-lg border border-border p-3" aria-describedby="mock-headers-help">
							<legend :class="legendClass">{{ t("Response headers") }}</legend>
							<p id="mock-headers-help" class="mb-3 text-xs text-muted-foreground">
								{{
									t(
										"Up to 32 headers and 8,192 bytes in total. Ordinary values may use the same request placeholders as the body. Set-Cookie is allowed as a host-only cookie (no Domain), must not use placeholders or messagepit_session, and needs an isolated test hostname. Transport, CORS and DevLab headers remain reserved; set content type above.",
									)
								}}
							</p>
							<div class="grid gap-2">
								<div v-for="(header, index) in form.headers" :key="index" :class="rowGrid">
									<div :class="fieldStack">
										<Label :for="`mock-header-name-${index}`">{{
											t("Header name {number}", { number: index + 1 })
										}}</Label>
										<Input
											:id="`mock-header-name-${index}`"
											v-model="header.name"
											dir="ltr"
											type="text"
											maxlength="128"
											required
											spellcheck="false"
										/>
									</div>
									<div :class="fieldStack">
										<Label :for="`mock-header-value-${index}`">{{
											t("Header value {number}", { number: index + 1 })
										}}</Label>
										<Input
											:id="`mock-header-value-${index}`"
											v-model="header.value"
											dir="ltr"
											type="text"
											maxlength="4096"
											spellcheck="false"
										/>
									</div>
									<Button
										type="button"
										variant="outline"
										size="sm"
										:aria-label="t('Remove header {number}', { number: index + 1 })"
										@click="form.headers.splice(index, 1)"
									>
										{{ t("Remove") }}
									</Button>
								</div>
								<Button
									type="button"
									variant="outline"
									size="sm"
									class="justify-self-start"
									:disabled="form.headers.length >= 32"
									@click="form.headers.push({ name: '', value: '' })"
								>
									<Plus class="size-4" aria-hidden="true" />{{ t("Add header") }}
								</Button>
							</div>
						</fieldset>
					</div>
				</div>
				<div class="flex gap-2 border-t border-border pt-3">
					<Button type="submit" size="sm" :disabled="saving">
						{{ t(saving ? "Saving…" : editingID ? "Save changes" : "Save mock") }}
					</Button>
					<Button type="button" variant="outline" size="sm" :disabled="saving" @click="cancelForm">
						{{ t("Cancel") }}
					</Button>
				</div>
			</form>
			<p v-if="loading" class="text-xs text-muted-foreground" role="status">{{ t("Loading…") }}</p>
			<div v-else-if="rules.length" class="divide-y divide-border rounded-lg border border-border">
				<article v-for="rule in rules" :key="rule.id" class="min-w-0 px-3 py-2">
					<div class="flex min-h-8 flex-wrap items-center justify-between gap-2">
						<div class="flex min-w-0 items-center gap-2" dir="ltr">
							<Badge variant="secondary" class="shrink-0 font-mono">{{ rule.method }}</Badge>
							<code class="min-w-0 break-all text-sm">{{ rule.path }}</code>
						</div>
						<div class="flex flex-wrap items-center gap-2">
							<span class="text-xs text-muted-foreground"
								>{{ t("Status") }} <bdi dir="ltr">{{ rule.status }}</bdi></span
							>
							<Button
								type="button"
								variant="outline"
								size="sm"
								:disabled="!!deleting || saving || editing || fixtureBusy || historyBusy"
								:aria-expanded="historyOpen && historyRuleID === rule.id"
								:aria-controls="`mock-history-${rule.id}`"
								:aria-label="
									t('Mock history for {method} {path}', { method: rule.method, path: rule.path })
								"
								@click="toggleHistory(rule)"
							>
								<History class="size-4" aria-hidden="true" />{{ t("History") }}
							</Button>
							<Button
								v-if="canWrite"
								type="button"
								variant="outline"
								size="sm"
								:disabled="!!deleting || saving || editing || fixtureBusy || historyBusy"
								:aria-label="t('Edit mock {method} {path}', { method: rule.method, path: rule.path })"
								@click="openForm(rule)"
							>
								<Pencil class="size-4" aria-hidden="true" />{{ t("Edit") }}
							</Button>
							<Button
								v-if="canWrite"
								type="button"
								variant="outline"
								size="sm"
								:disabled="!!deleting || saving || editing || fixtureBusy || historyBusy"
								:aria-label="t('Delete mock {method} {path}', { method: rule.method, path: rule.path })"
								@click="remove(rule)"
							>
								<Trash2 class="size-4" aria-hidden="true" />{{ t("Delete") }}
							</Button>
						</div>
					</div>
				<div
					v-if="historyOpen && historyRuleID === rule.id"
					:id="`mock-history-${rule.id}`"
					class="my-2 rounded-lg border border-border bg-muted/30 p-3 text-xs"
				>
					<p class="mb-2 text-muted-foreground">
						{{
							t("Up to 20 prior configurations are kept after updates. Fixtures do not include history.")
						}}
					</p>
					<p v-if="!history.length" class="mb-0 text-muted-foreground">
						{{ t("No prior configurations yet.") }}
					</p>
					<ul v-else class="m-0 list-none divide-y divide-border p-0">
						<li
							v-for="entry in history"
							:key="entry.id"
							class="flex flex-wrap items-center justify-between gap-2 py-2"
						>
							<div class="min-w-0">
								<Badge variant="secondary" class="me-1 font-mono">{{ entry.method }}</Badge>
								<code dir="ltr" class="break-all">{{ entry.path }}</code>
								<span class="ms-2 text-muted-foreground"
									>{{ t("Status") }} <bdi dir="ltr">{{ entry.status }}</bdi></span
								>
								<span class="ms-2 text-muted-foreground" dir="ltr">{{
									new Date(entry.created_at).toLocaleString()
								}}</span>
								<details class="mt-1">
									<summary class="cursor-pointer">{{ t("View prior response") }}</summary>
									<pre :class="bodyPre" dir="ltr">{{ entry.body || t("Empty response body") }}</pre>
								</details>
							</div>
							<Button
								v-if="canWrite"
								type="button"
								variant="outline"
								size="sm"
								:disabled="!!restoringID || historyBusy || saving || editing || fixtureBusy"
								@click="restoreHistory(entry)"
							>
								<RotateCcw class="size-4" aria-hidden="true" />{{
									t(restoringID === entry.id ? "Restoring…" : "Restore")
								}}
							</Button>
						</li>
					</ul>
				</div>
				<details class="pb-2 pt-1 text-xs">
					<summary class="cursor-pointer text-muted-foreground">{{ t("View response") }}</summary>
					<p class="mb-1 mt-2 text-muted-foreground">
						{{ t("Content type") }}: <bdi dir="ltr">{{ rule.content_type }}</bdi>
					</p>
					<p v-if="rule.delay_ms" class="mb-2 text-muted-foreground">
						{{ t("Response delay") }}: <bdi dir="ltr">{{ rule.delay_ms }} ms</bdi>
					</p>
					<div v-if="rule.matchers?.query?.length || rule.matchers?.header?.length" class="mb-2">
						<span class="text-muted-foreground">{{ t("Request matchers") }}</span>
						<ul class="m-0 list-none p-0" dir="ltr">
							<li
								v-for="(matcher, index) in rule.matchers?.query || []"
								:key="`q-${index}`"
								class="break-words"
							>
								{{ t("Query") }} <code>{{ matcher.name }}</code
								>={{ matcher.value }}
							</li>
							<li
								v-for="(matcher, index) in rule.matchers?.header || []"
								:key="`h-${index}`"
								class="break-words"
							>
								{{ t("Header") }} <code>{{ matcher.name }}</code
								>: {{ matcher.value }}
							</li>
						</ul>
					</div>
					<p v-if="rule.scenarios?.length" class="mb-2 text-muted-foreground">
						{{ t("Sequential steps") }}:
						<bdi dir="ltr">{{ rule.scenarios.length }}</bdi>
						<span v-if="rule.call_count" class="ms-2"
							>{{ t("Matches so far") }}: <bdi dir="ltr">{{ rule.call_count }}</bdi></span
						>
					</p>
					<div v-if="rule.headers?.length" class="mb-2">
						<span class="text-muted-foreground">{{ t("Response headers") }}</span>
						<ul class="m-0 list-none p-0" dir="ltr">
							<li v-for="(header, index) in rule.headers" :key="index" class="break-words">
								<code>{{ header.name }}</code
								>: {{ header.value }}
							</li>
						</ul>
					</div>
					<pre :class="bodyPre" dir="ltr">{{ rule.body || t("Empty response body") }}</pre>
				</details>
			</article>
		</div>
		<div
			v-else-if="!error"
			class="flex flex-col items-center gap-1.5 rounded-md border border-dashed border-border px-4 py-6 text-center"
		>
			<span class="grid size-8 place-items-center rounded-md bg-primary/10 text-primary">
				<Braces class="size-4" aria-hidden="true" />
			</span>
			<h3 class="text-sm font-semibold tracking-tight">{{ t("No API mocks yet") }}</h3>
			<p class="max-w-md text-xs text-muted-foreground">
				{{
					t("Create a mock to test how your application handles a response without calling another service.")
				}}
			</p>
		</div>
		<p v-if="!canWrite" class="text-xs text-muted-foreground">
			{{ t("Ask a project developer to manage mocks.") }}
		</p>
		</div>
	</section>
</template>
