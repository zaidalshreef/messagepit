<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { signedOut, signOutPending, signOutUnknown, suppressSignOutUnload } from "../stores/session";
import ScopedEmailBody from "./ScopedEmailBody.vue";

const props = defineProps({
	environment: { type: Object, required: true },
	canWrite: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const endpoint = resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}/email-templates`);
const controller = new AbortController();
const items = ref([]);
const query = ref("");
const loading = ref(true);
const busy = ref(false);
const error = ref("");
const notice = ref("");
const selectedID = ref("");
const revision = ref(0);
const historyOpen = ref(false);
const history = ref([]);
const viewingRevision = ref(0);
const loadedVersion = ref("");
const editing = ref(false);
const baseline = ref("");
const form = reactive({ name: "", reference: "", kind: "Standard", layout_id: "", subject: "", text: "", html: "" });
const sample = ref('{\n  "name": "Sample user"\n}');
const rendered = ref(null);
const previewView = ref("preview");
const editorHeading = ref(null);
const nameInput = ref(null);
const variableExample = ["{{", "name", "}}"].join("");
const loopExample = ["{{#each items}}", "{{this.name}}", "{{else}}", "{{empty_message}}", "{{/each}}"].join("");
const objectExample = ["{{#with user}}", "{{this.name}}", "{{else}}", "{{empty_message}}", "{{/with}}"].join("");
const contentExample = "{{{ @content }}}";
const templateData = () => ({
	name: form.name,
	reference: form.reference,
	kind: form.kind,
	layout_id: form.kind === "Layout" ? "" : form.layout_id,
	subject: form.kind === "Layout" ? "" : form.subject,
	text: form.text,
	html: form.html,
});
const dirty = computed(() => editing.value && JSON.stringify(templateData()) !== baseline.value);
const layouts = computed(() => items.value.filter((item) => item.kind === "Layout"));
const missingLayout = computed(
	() => form.kind === "Standard" && !!form.layout_id && !layouts.value.some((item) => item.id === form.layout_id),
);
const filteredItems = computed(() => {
	const search = query.value.trim().toLocaleLowerCase();
	return search
		? items.value.filter((item) => `${item.name} ${item.reference} ${item.id}`.toLocaleLowerCase().includes(search))
		: items.value;
});

watch(
	[form, sample],
	() => {
		rendered.value = null;
	},
	{ deep: true },
);

async function load() {
	loading.value = true;
	error.value = "";
	try {
		const response = await axios.get(endpoint, { signal: controller.signal });
		items.value = response.data.templates;
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to load email templates. Try again.";
	} finally {
		if (!controller.signal.aborted) loading.value = false;
	}
}

function choose(item, discard = false, kind = "Standard") {
	if (busy.value || (!discard && dirty.value && !window.confirm(t("Discard unsaved template changes?")))) return;
	selectedID.value = item?.id || "";
	revision.value = item?.revision || 0;
	historyOpen.value = false;
	history.value = [];
	viewingRevision.value = 0;
	loadedVersion.value = "";
	Object.assign(
		form,
		item
			? {
					name: item.name,
					reference: item.reference || "",
					kind: item.kind || "Standard",
					layout_id: item.layout_id || "",
					subject: item.subject,
					text: item.text,
					html: item.html,
				}
			: { name: "", reference: "", kind, layout_id: "", subject: "", text: "", html: "" },
	);
	baseline.value = JSON.stringify(templateData());
	rendered.value = null;
	error.value = "";
	notice.value = "";
	editing.value = true;
	nextTick(() => editorHeading.value?.focus());
}

function duplicateDraft() {
	if (!props.canWrite || !selectedID.value || busy.value) return;
	const copied = templateData();
	choose(null, true, copied.kind);
	Object.assign(form, copied, { name: "", reference: "" });
	notice.value = copied.layout_id
		? "Draft copied. Enter a new name; the selected layout uses its current version."
		: "Draft copied. Enter a new name before saving.";
	nextTick(() => nameInput.value?.focus());
}

async function save() {
	if (!props.canWrite || busy.value || missingLayout.value) return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		const response = selectedID.value
			? await axios.put(
					`${endpoint}/${encodeURIComponent(selectedID.value)}`,
					{ revision: revision.value, template: templateData() },
					{ signal: controller.signal },
				)
			: await axios.post(endpoint, templateData(), { signal: controller.signal });
		const item = response.data.template;
		items.value = [...items.value.filter((entry) => entry.id !== item.id), item].sort((a, b) =>
			a.name.localeCompare(b.name),
		);
		selectedID.value = item.id;
		revision.value = item.revision;
		historyOpen.value = false;
		history.value = [];
		viewingRevision.value = 0;
		loadedVersion.value = "";
		Object.assign(form, {
			name: item.name,
			reference: item.reference || "",
			kind: item.kind || "Standard",
			layout_id: item.layout_id || "",
			subject: item.subject,
			text: item.text,
			html: item.html,
		});
		baseline.value = JSON.stringify(templateData());
		notice.value =
			item.kind === "Layout"
				? "Layout saved. Select it in a message template to reuse its content."
				: "Template saved. Use its ID or application reference in your test application.";
	} catch (failure) {
		if (!controller.signal.aborted) {
			const status = failure.response?.status;
			const detail = typeof failure.response?.data === "string" ? failure.response.data.trim() : "";
			if (status === 409 && detail === "Email template reference already used") {
				error.value = "This reference is already used in this environment. Choose another.";
			} else if (status === 409 && selectedID.value) {
				error.value = "This template changed elsewhere. Reload it before saving.";
			} else if (status === 400 && detail === "Email layout unavailable") {
				error.value = "The selected layout is unavailable. Reload templates and select an available layout.";
			} else if (status === 400 || status === 409) {
				error.value =
					form.kind === "Layout"
						? "Unable to save the layout. Check its reference and content placeholders."
						: "Unable to save the template. Check the fields and try again.";
			} else {
				error.value = "The save could not be confirmed. Reload templates before retrying.";
			}
		}
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

async function toggleHistory() {
	if (busy.value || !selectedID.value) return;
	if (historyOpen.value) {
		historyOpen.value = false;
		return;
	}
	busy.value = true;
	error.value = "";
	try {
		const response = await axios.get(`${endpoint}/${encodeURIComponent(selectedID.value)}/revisions`, {
			signal: controller.signal,
		});
		history.value = response.data.revisions;
		historyOpen.value = true;
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to load version history. Try again.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

async function loadVersion(version) {
	if (busy.value || (dirty.value && !window.confirm(t("Discard unsaved template changes?")))) return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		const response = await axios.get(`${endpoint}/${encodeURIComponent(selectedID.value)}/revisions/${version}`, {
			signal: controller.signal,
		});
		const item = response.data.template;
		Object.assign(form, {
			name: item.name,
			reference: item.reference || "",
			kind: item.kind || "Standard",
			layout_id: item.layout_id || "",
			subject: item.subject,
			text: item.text,
			html: item.html,
		});
		viewingRevision.value = item.revision;
		loadedVersion.value = JSON.stringify(templateData());
		if (!props.canWrite) baseline.value = JSON.stringify(templateData());
		notice.value = !props.canWrite
			? "Version loaded for preview."
			: dirty.value
				? "Version loaded. Save the template to apply it as a new version."
				: "This version matches the saved template.";
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to load this version. It may no longer be available.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

async function reloadSelected() {
	if (!selectedID.value || busy.value) return;
	busy.value = true;
	try {
		const response = await axios.get(`${endpoint}/${encodeURIComponent(selectedID.value)}`, {
			signal: controller.signal,
		});
		const item = response.data.template;
		items.value = items.value.map((entry) => (entry.id === item.id ? item : entry));
		busy.value = false;
		choose(item, true);
		notice.value = "Saved template reloaded.";
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to reload this template. It may have been deleted.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

async function remove() {
	if (
		!props.canWrite ||
		!selectedID.value ||
		busy.value ||
		!window.confirm(t(form.kind === "Layout" ? "Delete this layout?" : "Delete this email template?"))
	)
		return;
	busy.value = true;
	error.value = "";
	try {
		await axios.delete(`${endpoint}/${encodeURIComponent(selectedID.value)}`, { signal: controller.signal });
		items.value = items.value.filter((entry) => entry.id !== selectedID.value);
		selectedID.value = "";
		editing.value = false;
		rendered.value = null;
		notice.value = form.kind === "Layout" ? "Layout deleted." : "Template deleted.";
	} catch (failure) {
		if (!controller.signal.aborted)
			error.value =
				failure.response?.status === 409 &&
				typeof failure.response.data === "string" &&
				failure.response.data.trim() === "Email layout is in use"
					? "This layout is used by a template. Remove the association before deleting it."
					: "The deletion could not be confirmed. Reload templates before retrying.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

async function preview() {
	if (busy.value) return;
	error.value = "";
	notice.value = "";
	let data;
	try {
		data = JSON.parse(sample.value);
		if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error("object required");
	} catch {
		error.value = "Test data must be a JSON object.";
		return;
	}
	busy.value = true;
	try {
		// Keep the original JSON text so the server can reject duplicate keys.
		const historical =
			selectedID.value && viewingRevision.value && JSON.stringify(templateData()) === loadedVersion.value;
		const body = historical
			? `{"revision":${viewingRevision.value},"data":${sample.value}}`
			: `{"template":${JSON.stringify(templateData())},"data":${sample.value}}`;
		const target = historical
			? `${endpoint}/${encodeURIComponent(selectedID.value)}/preview`
			: `${endpoint}/preview`;
		const response = await axios.post(target, body, {
			signal: controller.signal,
			headers: { "Content-Type": "application/json" },
		});
		rendered.value = response.data.rendered;
		previewView.value = rendered.value.html ? "preview" : "text";
	} catch {
		if (!controller.signal.aborted)
			error.value = form.layout_id
				? "Unable to render. Check the template, selected layout, and test data."
				: "Unable to render this template. Check its syntax and test data.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

function protectDraft(event) {
	if (!dirty.value && !busy.value) return;
	if (suppressSignOutUnload(event)) return;
	event.preventDefault();
	event.returnValue = "";
}
function confirmScopeChange() {
	if (busy.value) {
		notice.value = "Working…";
		return false;
	}
	return !dirty.value || window.confirm(t("Discard unsaved template changes?"));
}
function beforeSignOut(event) {
	if (!event.defaultPrevented && !confirmScopeChange()) event.preventDefault();
}
defineExpose({ confirmScopeChange });
window.addEventListener("beforeunload", protectDraft);
window.addEventListener("devlab-before-sign-out", beforeSignOut);
onBeforeRouteLeave(confirmScopeChange);
onBeforeUnmount(() => {
	window.removeEventListener("beforeunload", protectDraft);
	window.removeEventListener("devlab-before-sign-out", beforeSignOut);
	controller.abort();
});
load();
</script>

<template>
	<section
		class="card devlab-inbox mt-3"
		aria-labelledby="email-templates-title"
		:inert="signOutPending || signedOut || signOutUnknown"
	>
		<div class="card-body">
			<div class="devlab-inbox-toolbar">
				<div>
					<h2 id="email-templates-title" class="h5 mb-1">{{ t("Email templates") }}</h2>
					<p class="small text-muted mb-0">
						{{ t("Create reusable messages and test them in this environment.") }}
					</p>
				</div>
				<div v-if="canWrite" class="d-flex flex-wrap gap-2">
					<button
						type="button"
						class="btn btn-primary btn-sm"
						:disabled="loading || busy"
						@click="choose(null)"
					>
						<i class="bi bi-plus-lg me-1" aria-hidden="true"></i>{{ t("New template") }}
					</button>
					<button
						type="button"
						class="btn btn-outline-primary btn-sm"
						:disabled="loading || busy"
						@click="choose(null, false, 'Layout')"
					>
						<i class="bi bi-plus-lg me-1" aria-hidden="true"></i>{{ t("New layout") }}
					</button>
				</div>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert">
				{{ t(error) }}
				<button v-if="loading === false && !editing" type="button" class="btn btn-link btn-sm" @click="load">
					{{ t("Retry") }}
				</button>
				<button
					v-if="selectedID && error === 'This template changed elsewhere. Reload it before saving.'"
					type="button"
					class="btn btn-link btn-sm"
					@click="reloadSelected"
				>
					{{ t("Reload saved version") }}
				</button>
				<button
					v-if="
						error === 'The save could not be confirmed. Reload templates before retrying.' ||
						error === 'The deletion could not be confirmed. Reload templates before retrying.'
					"
					type="button"
					class="btn btn-link btn-sm"
					@click="load"
				>
					{{ t("Reload templates") }}
				</button>
			</div>
			<p v-if="notice" class="small text-success-emphasis" role="status">{{ t(notice) }}</p>
			<p v-if="loading" class="text-muted" role="status">{{ t("Loading templates…") }}</p>
			<div v-else class="row g-4">
				<div class="col-lg-4">
					<h3 class="h6">{{ t("Saved templates and layouts") }}</h3>
					<div v-if="items.length > 6" class="mb-2">
						<label for="template-search" class="form-label small">{{ t("Find a template") }}</label>
						<input
							id="template-search"
							v-model="query"
							type="search"
							class="form-control form-control-sm"
						/>
					</div>
					<p v-if="!items.length" class="small text-muted">
						{{
							t(
								canWrite
									? "No templates yet. Create one to test a reusable message."
									: "No templates are available in this environment.",
							)
						}}
					</p>
					<p v-else-if="!filteredItems.length" class="small text-muted">
						{{ t("No templates match your search.") }}
					</p>
					<div v-else class="list-group">
						<button
							v-for="item in filteredItems"
							:key="item.id"
							type="button"
							class="list-group-item list-group-item-action text-start"
							:class="{ active: selectedID === item.id }"
							:aria-pressed="selectedID === item.id"
							:disabled="busy"
							@click="choose(item)"
						>
							<span class="fw-semibold text-break" dir="auto">{{ item.name }}</span>
							<span class="badge text-bg-secondary ms-2">{{
								t(item.kind === "Layout" ? "Layout" : "Message template")
							}}</span>
							<small
								v-if="item.reference"
								class="d-block text-truncate"
								dir="ltr"
								:title="item.reference"
							>
								{{ t("Reference") }}: {{ item.reference }}
							</small>
							<small class="d-block text-truncate" dir="ltr" :title="item.id">{{ item.id }}</small>
						</button>
					</div>
				</div>
				<div class="col-lg-8">
					<p v-if="!editing" class="text-muted">
						{{ t("Select a template or layout to inspect and preview it.") }}
					</p>
					<template v-else>
						<h3 ref="editorHeading" class="h6" tabindex="-1">
							{{
								t(
									form.kind === "Layout"
										? selectedID
											? "Edit layout"
											: "New layout"
										: selectedID
											? "Edit template"
											: "New template",
								)
							}}
						</h3>
						<p v-if="selectedID" class="small text-muted text-break">
							{{ t("Template ID") }}: <code dir="ltr">{{ selectedID }}</code>
						</p>
						<div v-if="selectedID" class="mb-3">
							<button
								type="button"
								class="btn btn-outline-secondary btn-sm"
								:disabled="busy"
								:aria-expanded="historyOpen"
								aria-controls="template-history"
								@click="toggleHistory"
							>
								{{ t("Version history") }}
							</button>
							<div v-if="historyOpen" id="template-history" class="border rounded p-3 mt-2">
								<p class="small text-muted">
									{{
										t(
											"The 20 most recent saved versions are kept. Earlier versions of existing templates may not be available.",
										)
									}}
								</p>
								<ul class="list-unstyled mb-0">
									<li
										v-for="item in history"
										:key="item.revision"
										class="d-flex flex-wrap align-items-center gap-2 mb-2"
									>
										<span>{{ t("Version") }} {{ item.revision }}</span>
										<small class="text-muted"
											><time :datetime="item.updated_at">{{
												new Date(item.updated_at).toLocaleString()
											}}</time></small
										>
										<span
											v-if="item.revision === history[0].revision"
											class="badge text-bg-secondary"
											>{{ t("Latest saved") }}</span
										>
										<button
											type="button"
											class="btn btn-outline-primary btn-sm"
											:disabled="busy"
											:aria-label="
												t(canWrite ? 'Load version {version}' : 'View version {version}', {
													version: item.revision,
												})
											"
											@click="loadVersion(item.revision)"
										>
											{{ t(canWrite ? "Load version" : "View version") }}
										</button>
									</li>
								</ul>
							</div>
							<p v-if="viewingRevision" class="small text-muted mt-2">
								{{ t("Loaded version") }}: {{ viewingRevision }}
							</p>
						</div>
						<p class="small text-muted">
							{{ t("Use variables such as") }} <code>{{ variableExample }}</code
							>.
							{{ t("Test data is used only for this preview.") }}
						</p>
						<p class="small text-muted">
							{{ t("For a list, repeat content with:") }}
							<code class="text-break" dir="ltr">{{ loopExample }}</code>
						</p>
						<p class="small text-muted">
							{{ t("For a nested object, use:") }}
							<code class="text-break" dir="ltr">{{ objectExample }}</code>
						</p>
						<form @submit.prevent="save">
							<div class="mb-3">
								<label for="template-kind" class="form-label">{{ t("Template type") }}</label>
								<select
									id="template-kind"
									v-model="form.kind"
									class="form-select"
									:disabled="!canWrite || busy || !!selectedID"
									aria-describedby="template-kind-help"
								>
									<option value="Standard">{{ t("Message template") }}</option>
									<option value="Layout">{{ t("Layout") }}</option>
								</select>
								<p id="template-kind-help" class="form-text">
									{{ t("The type cannot be changed after creation.") }}
								</p>
							</div>
							<div class="mb-3">
								<label for="template-name" class="form-label">{{
									t(form.kind === "Layout" ? "Layout name" : "Template name")
								}}</label
								><input
									id="template-name"
									ref="nameInput"
									v-model="form.name"
									class="form-control"
									maxlength="256"
									required
									:disabled="!canWrite || busy"
								/>
							</div>
							<div class="mb-3">
								<label for="template-reference" class="form-label">{{
									t(
										form.kind === "Layout"
											? "Layout reference (required)"
											: "Application reference (optional)",
									)
								}}</label>
								<input
									id="template-reference"
									v-model="form.reference"
									class="form-control"
									maxlength="128"
									dir="ltr"
									aria-describedby="template-reference-help"
									:required="form.kind === 'Layout'"
									:disabled="!canWrite || busy"
								/>
								<p id="template-reference-help" class="form-text">
									{{
										t(
											form.kind === "Layout"
												? "Layout references start with an English letter and can include digits, dots, hyphens and underscores."
												: "Use your application's template key or positive numeric ID. Keys start with an English letter and can include digits, dots, hyphens and underscores. IDs cannot start with zero.",
										)
									}}
								</p>
							</div>
							<div v-if="form.kind === 'Standard'" class="mb-3">
								<label for="template-layout" class="form-label">{{ t("Layout") }}</label>
								<select
									id="template-layout"
									v-model="form.layout_id"
									class="form-select"
									:disabled="!canWrite || busy"
									aria-describedby="template-layout-help"
								>
									<option value="">{{ t("No layout") }}</option>
									<option v-if="missingLayout" :value="form.layout_id" disabled>
										{{ t("Layout unavailable in the loaded list") }}
									</option>
									<option v-for="layout in layouts" :key="layout.id" :value="layout.id">
										{{ layout.name }} ({{ layout.reference }})
									</option>
								</select>
								<p id="template-layout-help" class="form-text">
									{{
										t("A layout wraps matching text or HTML bodies; other bodies remain unchanged.")
									}}
								</p>
								<p v-if="missingLayout" class="alert alert-warning small mt-2" role="alert">
									{{
										t(
											"The selected layout is unavailable in the loaded list. Reload templates or choose an available layout before saving.",
										)
									}}
								</p>
								<button
									v-if="missingLayout"
									type="button"
									class="btn btn-outline-secondary btn-sm"
									:disabled="busy"
									@click="load"
								>
									{{ t("Reload templates") }}
								</button>
							</div>
							<div v-if="form.kind === 'Layout'" class="alert alert-info small" role="note">
								{{ t("Include this placeholder exactly once in each body you provide:") }}
								<code dir="ltr">{{ contentExample }}</code
								>.
								{{ t("The message body replaces it when a template uses this layout.") }}
							</div>
							<div v-if="form.kind === 'Standard'" class="mb-3">
								<label for="template-subject" class="form-label">{{ t("Email subject") }}</label
								><input
									id="template-subject"
									v-model="form.subject"
									class="form-control"
									maxlength="4096"
									required
									:disabled="!canWrite || busy"
								/>
							</div>
							<div class="mb-3">
								<label for="template-text" class="form-label">{{ t("Plain text body") }}</label
								><textarea
									id="template-text"
									v-model="form.text"
									class="form-control"
									rows="4"
									dir="auto"
									:disabled="!canWrite || busy"
								></textarea>
							</div>
							<div class="mb-3">
								<label for="template-html" class="form-label">{{ t("HTML body") }}</label
								><textarea
									id="template-html"
									v-model="form.html"
									class="form-control font-monospace"
									rows="5"
									dir="ltr"
									spellcheck="false"
									:disabled="!canWrite || busy"
								></textarea>
								<p class="form-text">{{ t("Provide at least a plain text or HTML body.") }}</p>
							</div>
							<div v-if="canWrite" class="d-flex flex-wrap gap-2 mb-4">
								<button
									type="submit"
									class="btn btn-primary btn-sm"
									:disabled="busy || !dirty || missingLayout"
								>
									{{ t(form.kind === "Layout" ? "Save layout" : "Save template") }}
								</button>
								<button
									v-if="selectedID"
									type="button"
									class="btn btn-outline-secondary btn-sm"
									:disabled="busy"
									@click="duplicateDraft"
								>
									{{ t("Duplicate as draft") }}
								</button>
								<button
									v-if="selectedID"
									type="button"
									class="btn btn-outline-danger btn-sm"
									:disabled="busy"
									@click="remove"
								>
									{{ t(form.kind === "Layout" ? "Delete layout" : "Delete template") }}
								</button>
							</div>
						</form>
						<div class="border-top pt-3">
							<h4 class="h6">{{ t("Test a preview") }}</h4>
							<p v-if="form.kind === 'Layout'" class="small text-muted">
								{{ t("The preview shows a sample placeholder where the message body will appear.") }}
							</p>
							<label for="template-data" class="form-label">{{ t("Test data (JSON)") }}</label>
							<textarea
								id="template-data"
								v-model="sample"
								class="form-control font-monospace"
								rows="4"
								dir="ltr"
								spellcheck="false"
								:disabled="busy"
							></textarea>
							<button
								type="button"
								class="btn btn-outline-primary btn-sm mt-2"
								:disabled="
									busy || !form.name.trim() || (form.kind === 'Standard' && !form.subject.trim())
								"
								@click="preview"
							>
								{{ t(busy ? "Working…" : "Render preview") }}
							</button>
							<div v-if="rendered" class="mt-3">
								<p v-if="form.kind === 'Standard'">
									<strong class="me-1">{{ t("Email subject") }}:</strong>
									<span dir="auto">{{ rendered.subject }}</span>
								</p>
								<div class="d-flex gap-2 mb-2" role="group" :aria-label="t('Preview format')">
									<button
										v-if="rendered.html"
										type="button"
										class="btn btn-outline-secondary btn-sm"
										:class="{ active: previewView === 'preview' }"
										:aria-pressed="previewView === 'preview'"
										@click="previewView = 'preview'"
									>
										{{ t("HTML preview") }}
									</button>
									<button
										v-if="rendered.text"
										type="button"
										class="btn btn-outline-secondary btn-sm"
										:class="{ active: previewView === 'text' }"
										:aria-pressed="previewView === 'text'"
										@click="previewView = 'text'"
									>
										{{ t("Plain text") }}
									</button>
								</div>
								<ScopedEmailBody :view="previewView" :html="rendered.html" :text="rendered.text" />
							</div>
						</div>
					</template>
				</div>
			</div>
		</div>
	</section>
</template>
