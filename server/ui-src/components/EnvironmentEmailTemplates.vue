<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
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
const editing = ref(false);
const baseline = ref("");
const form = reactive({ name: "", reference: "", subject: "", text: "", html: "" });
const sample = ref('{\n  "name": "Sample user"\n}');
const rendered = ref(null);
const previewView = ref("preview");
const editorHeading = ref(null);
const variableExample = ["{{", "name", "}}"].join("");
const loopExample = ["{{#each items}}", "{{this.name}}", "{{else}}", "{{empty_message}}", "{{/each}}"].join("");
const templateData = () => ({
	name: form.name,
	reference: form.reference,
	subject: form.subject,
	text: form.text,
	html: form.html,
});
const dirty = computed(() => editing.value && JSON.stringify(templateData()) !== baseline.value);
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

function choose(item, discard = false) {
	if (busy.value || (!discard && dirty.value && !window.confirm(t("Discard unsaved template changes?")))) return;
	selectedID.value = item?.id || "";
	revision.value = item?.revision || 0;
	historyOpen.value = false;
	history.value = [];
	viewingRevision.value = 0;
	Object.assign(
		form,
		item
			? {
					name: item.name,
					reference: item.reference || "",
					subject: item.subject,
					text: item.text,
					html: item.html,
				}
			: { name: "", reference: "", subject: "", text: "", html: "" },
	);
	baseline.value = JSON.stringify(templateData());
	rendered.value = null;
	error.value = "";
	notice.value = "";
	editing.value = true;
	nextTick(() => editorHeading.value?.focus());
}

async function save() {
	if (!props.canWrite || busy.value) return;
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
		Object.assign(form, {
			name: item.name,
			reference: item.reference || "",
			subject: item.subject,
			text: item.text,
			html: item.html,
		});
		baseline.value = JSON.stringify(templateData());
		notice.value = "Template saved. Use its ID or application reference in your test application.";
	} catch (failure) {
		if (!controller.signal.aborted)
			error.value =
				failure.response?.status === 409 &&
				typeof failure.response.data === "string" &&
				failure.response.data.trim() === "Email template reference already used"
					? "This reference is already used in this environment. Choose another."
					: failure.response?.status === 409 && selectedID.value
						? "This template changed elsewhere. Reload it before saving."
						: failure.response?.status === 400 || failure.response?.status === 409
							? "Unable to save the template. Check the fields and try again."
							: "The save could not be confirmed. Reload templates before retrying.";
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
			subject: item.subject,
			text: item.text,
			html: item.html,
		});
		viewingRevision.value = item.revision;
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
	if (!props.canWrite || !selectedID.value || busy.value || !window.confirm(t("Delete this email template?"))) return;
	busy.value = true;
	error.value = "";
	try {
		await axios.delete(`${endpoint}/${encodeURIComponent(selectedID.value)}`, { signal: controller.signal });
		items.value = items.value.filter((entry) => entry.id !== selectedID.value);
		selectedID.value = "";
		editing.value = false;
		rendered.value = null;
		notice.value = "Template deleted.";
	} catch {
		if (!controller.signal.aborted)
			error.value = "The deletion could not be confirmed. Reload templates before retrying.";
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
		const body = `{"template":${JSON.stringify(templateData())},"data":${sample.value}}`;
		const response = await axios.post(`${endpoint}/preview`, body, {
			signal: controller.signal,
			headers: { "Content-Type": "application/json" },
		});
		rendered.value = response.data.rendered;
		previewView.value = rendered.value.html ? "preview" : "text";
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to render this template. Check its syntax and test data.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

function protectDraft(event) {
	if (!dirty.value && !busy.value) return;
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
defineExpose({ confirmScopeChange });
window.addEventListener("beforeunload", protectDraft);
onBeforeRouteLeave(confirmScopeChange);
onBeforeUnmount(() => {
	window.removeEventListener("beforeunload", protectDraft);
	controller.abort();
});
load();
</script>

<template>
	<section class="card devlab-inbox mt-3" aria-labelledby="email-templates-title">
		<div class="card-body">
			<div class="devlab-inbox-toolbar">
				<div>
					<h2 id="email-templates-title" class="h5 mb-1">{{ t("Email templates") }}</h2>
					<p class="small text-muted mb-0">
						{{ t("Create reusable messages and test them in this environment.") }}
					</p>
				</div>
				<button
					v-if="canWrite"
					type="button"
					class="btn btn-primary btn-sm"
					:disabled="loading || busy"
					@click="choose(null)"
				>
					<i class="bi bi-plus-lg me-1" aria-hidden="true"></i>{{ t("New template") }}
				</button>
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
					<h3 class="h6">{{ t("Saved templates") }}</h3>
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
					<p v-if="!editing" class="text-muted">{{ t("Select a template to inspect and preview it.") }}</p>
					<template v-else>
						<h3 ref="editorHeading" class="h6" tabindex="-1">
							{{ t(selectedID ? "Edit template" : "New template") }}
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
						<form @submit.prevent="save">
							<div class="mb-3">
								<label for="template-name" class="form-label">{{ t("Template name") }}</label
								><input
									id="template-name"
									v-model="form.name"
									class="form-control"
									maxlength="256"
									required
									:disabled="!canWrite || busy"
								/>
							</div>
							<div class="mb-3">
								<label for="template-reference" class="form-label">{{
									t("Application reference (optional)")
								}}</label>
								<input
									id="template-reference"
									v-model="form.reference"
									class="form-control"
									maxlength="128"
									dir="ltr"
									aria-describedby="template-reference-help"
									:disabled="!canWrite || busy"
								/>
								<p id="template-reference-help" class="form-text">
									{{
										t(
											"Use your application's template key or positive numeric ID. Keys start with an English letter and can include digits, dots, hyphens and underscores. IDs cannot start with zero.",
										)
									}}
								</p>
							</div>
							<div class="mb-3">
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
								<button type="submit" class="btn btn-primary btn-sm" :disabled="busy || !dirty">
									{{ t("Save template") }}
								</button>
								<button
									v-if="selectedID"
									type="button"
									class="btn btn-outline-danger btn-sm"
									:disabled="busy"
									@click="remove"
								>
									{{ t("Delete template") }}
								</button>
							</div>
						</form>
						<div class="border-top pt-3">
							<h4 class="h6">{{ t("Test a preview") }}</h4>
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
								:disabled="busy || !form.name.trim() || !form.subject.trim()"
								@click="preview"
							>
								{{ t(busy ? "Working…" : "Render preview") }}
							</button>
							<div v-if="rendered" class="mt-3">
								<p>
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
