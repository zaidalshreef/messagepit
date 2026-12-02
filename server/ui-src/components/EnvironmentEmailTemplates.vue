<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import axios from "axios";
import { FileText, Plus } from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { signedOut, signOutPending, signOutUnknown, suppressSignOutUnload } from "../stores/session";
import EmailTemplateSourcePicker from "./EmailTemplateSourcePicker.vue";
import ScopedEmailBody from "./ScopedEmailBody.vue";

const props = defineProps({
	environment: { type: Object, required: true },
	canWrite: { type: Boolean, default: false },
});
const { resolve } = useCommon();
const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";
const inputClass =
	"flex h-8 w-full min-w-0 rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs transition-[color,box-shadow,border-color] duration-150 ease-out outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";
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
const sourcePickerOpen = ref(false);
const chooseLayoutValue = "__choose_destination_layout__";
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
const layoutChoicePending = computed(() => form.kind === "Standard" && form.layout_id === chooseLayoutValue);
const missingLayout = computed(
	() =>
		form.kind === "Standard" &&
		!!form.layout_id &&
		!layoutChoicePending.value &&
		!layouts.value.some((item) => item.id === form.layout_id),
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

async function copyFromEnvironment(source) {
	if (
		!props.canWrite ||
		busy.value ||
		source.environment === props.environment.id ||
		(dirty.value && !window.confirm(t("Discard unsaved template changes?")))
	)
		return;
	busy.value = true;
	error.value = "";
	notice.value = "";
	try {
		const response = await axios.get(
			resolve(
				`/api/v1/environments/${encodeURIComponent(source.environment)}/email-templates/${encodeURIComponent(source.template)}`,
			),
			{ signal: controller.signal, timeout: 10000 },
		);
		const item = response.data?.template;
		if (
			!item ||
			item.id !== source.template ||
			!["Standard", "Layout"].includes(item.kind) ||
			![item.name, item.reference, item.layout_id, item.subject, item.text, item.html].every(
				(value) => typeof value === "string",
			)
		)
			throw new Error("Invalid template");
		if (controller.signal.aborted || !props.canWrite) return;
		busy.value = false;
		choose(null, true, item.kind);
		Object.assign(form, {
			name: item.name,
			reference: item.reference,
			kind: item.kind,
			layout_id: item.kind === "Standard" && item.layout_id ? chooseLayoutValue : "",
			subject: item.subject,
			text: item.text,
			html: item.html,
		});
		sourcePickerOpen.value = false;
		notice.value = layoutChoicePending.value
			? "Draft copied. Choose a destination layout or no layout before saving."
			: "Draft copied from another environment. Review it before saving.";
		nextTick(() => nameInput.value?.focus());
	} catch {
		if (!controller.signal.aborted)
			error.value = "Unable to copy the source. It may have changed or your access may have ended.";
	} finally {
		if (!controller.signal.aborted) busy.value = false;
	}
}

async function save() {
	if (!props.canWrite || busy.value || missingLayout.value || layoutChoicePending.value) return;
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
	if (busy.value || layoutChoicePending.value) return;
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
		class="mt-3 rounded-lg border border-border bg-card shadow-xs"
		aria-labelledby="email-templates-title"
		:inert="signOutPending || signedOut || signOutUnknown"
	>
		<div class="grid gap-4 p-4">
			<div class="flex flex-wrap items-start justify-between gap-3">
				<div class="grid min-w-0 flex-1 gap-1">
					<h2 id="email-templates-title" class="text-sm font-semibold tracking-tight">
						{{ t("Email templates") }}
					</h2>
					<p class="text-sm text-muted-foreground">
						{{ t("Create reusable messages and test them in this environment.") }}
					</p>
				</div>
				<div v-if="canWrite" class="flex flex-wrap gap-2">
					<Button type="button" size="sm" :disabled="loading || busy" @click="choose(null)">
						<Plus class="size-4" aria-hidden="true" />{{ t("New template") }}
					</Button>
					<Button
						type="button"
						variant="outline"
						size="sm"
						:disabled="loading || busy"
						@click="choose(null, false, 'Layout')"
					>
						<Plus class="size-4" aria-hidden="true" />{{ t("New layout") }}
					</Button>
					<Button
						type="button"
						variant="outline"
						size="sm"
						:disabled="loading || busy"
						:aria-expanded="sourcePickerOpen"
						aria-controls="email-template-source-picker"
						@click="sourcePickerOpen = !sourcePickerOpen"
					>
						{{ t("Copy from another environment") }}
					</Button>
				</div>
			</div>
			<EmailTemplateSourcePicker
				v-if="canWrite && sourcePickerOpen"
				:target-environment="environment.id"
				:disabled="busy"
				@choose="copyFromEnvironment"
			/>
			<div
				v-if="error"
				class="flex flex-wrap items-center gap-x-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				{{ t(error) }}
				<Button v-if="loading === false && !editing" type="button" variant="link" size="xs" @click="load">
					{{ t("Retry") }}
				</Button>
				<Button
					v-if="selectedID && error === 'This template changed elsewhere. Reload it before saving.'"
					type="button"
					variant="link"
					size="xs"
					@click="reloadSelected"
				>
					{{ t("Reload saved version") }}
				</Button>
				<Button
					v-if="
						error === 'The save could not be confirmed. Reload templates before retrying.' ||
						error === 'The deletion could not be confirmed. Reload templates before retrying.'
					"
					type="button"
					variant="link"
					size="xs"
					@click="load"
				>
					{{ t("Reload templates") }}
				</Button>
			</div>
			<p v-if="notice" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t(notice) }}
			</p>
			<p v-if="loading" class="text-sm text-muted-foreground" role="status">{{ t("Loading templates…") }}</p>
			<div v-else class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
				<div class="grid content-start gap-3">
					<h3 class="text-sm font-semibold tracking-tight">{{ t("Saved templates and layouts") }}</h3>
					<div v-if="items.length > 6" class="grid gap-1.5">
						<Label for="template-search">{{ t("Find a template") }}</Label>
						<Input id="template-search" v-model="query" type="search" />
					</div>
					<div
						v-if="!items.length"
						class="flex flex-col items-center gap-2 rounded-lg border border-dashed border-border p-8 text-center"
					>
						<span class="grid size-10 place-items-center rounded-lg bg-primary/10 text-primary">
							<FileText class="size-5" aria-hidden="true" />
						</span>
						<p class="text-sm text-muted-foreground">
							{{
								t(
									canWrite
										? "No templates yet. Create one to test a reusable message."
										: "No templates are available in this environment.",
								)
							}}
						</p>
					</div>
					<p v-else-if="!filteredItems.length" class="text-sm text-muted-foreground">
						{{ t("No templates match your search.") }}
					</p>
					<div v-else class="divide-y divide-border overflow-hidden rounded-lg border border-border">
						<button
							v-for="item in filteredItems"
							:key="item.id"
							type="button"
							class="flex w-full items-center gap-3 px-3 py-2.5 text-start text-sm transition-colors hover:bg-muted/50 disabled:cursor-not-allowed disabled:opacity-50"
							:class="{'bg-primary/10': selectedID === item.id }"
							:aria-pressed="selectedID === item.id"
							:disabled="busy"
							@click="choose(item)"
						>
							<span class="grid min-w-0 flex-1">
								<span class="break-words font-medium" dir="auto">{{ item.name }}</span>
								<span
									v-if="item.reference"
									class="truncate font-mono text-xs text-muted-foreground"
									dir="ltr"
									translate="no"
									:title="item.reference"
								>
									{{ t("Reference") }}: {{ item.reference }}
								</span>
								<span
									class="truncate font-mono text-xs text-muted-foreground"
									dir="ltr"
									translate="no"
									:title="item.id"
									>{{ item.id }}</span
								>
							</span>
							<Badge variant="secondary">{{
								t(item.kind === "Layout" ? "Layout" : "Message template")
							}}</Badge>
						</button>
					</div>
				</div>
				<div class="grid min-w-0 content-start gap-4">
					<p v-if="!editing" class="text-sm text-muted-foreground">
						{{ t("Select a template or layout to inspect and preview it.") }}
					</p>
					<template v-else>
						<div class="grid gap-1.5">
							<h3 ref="editorHeading" class="text-sm font-semibold tracking-tight" tabindex="-1">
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
							<p v-if="selectedID" class="break-words text-sm text-muted-foreground">
								{{ t("Template ID") }}:
								<code class="font-mono text-xs" dir="ltr" translate="no">{{ selectedID }}</code>
							</p>
						</div>
						<div v-if="selectedID" class="grid gap-3">
							<div>
								<Button
									type="button"
									variant="outline"
									size="sm"
									:disabled="busy"
									:aria-expanded="historyOpen"
									aria-controls="template-history"
									@click="toggleHistory"
								>
									{{ t("Version history") }}
								</Button>
							</div>
							<div
								v-if="historyOpen"
								id="template-history"
								class="grid gap-3 rounded-lg border border-border bg-muted/30 p-4"
							>
								<p class="text-sm text-muted-foreground">
									{{
										t(
											"The 20 most recent saved versions are kept. Earlier versions of existing templates may not be available.",
										)
									}}
								</p>
								<ul class="divide-y divide-border rounded-lg border border-border bg-card">
									<li
										v-for="item in history"
										:key="item.revision"
										class="flex flex-wrap items-center gap-3 px-3 py-2.5 text-sm transition-colors hover:bg-muted/50"
									>
										<span>{{ t("Version") }} {{ item.revision }}</span>
										<span class="text-xs text-muted-foreground"
											><time :datetime="item.updated_at">{{
												new Date(item.updated_at).toLocaleString()
											}}</time></span
										>
										<Badge v-if="item.revision === history[0].revision" variant="secondary">{{
											t("Latest saved")
										}}</Badge>
										<Button
											type="button"
											variant="outline"
											size="xs"
											class="ms-auto"
											:disabled="busy"
											:aria-label="
												t(canWrite ? 'Load version {version}' : 'View version {version}', {
													version: item.revision,
												})
											"
											@click="loadVersion(item.revision)"
										>
											{{ t(canWrite ? "Load version" : "View version") }}
										</Button>
									</li>
								</ul>
							</div>
							<p v-if="viewingRevision" class="text-sm text-muted-foreground">
								{{ t("Loaded version") }}: {{ viewingRevision }}
							</p>
						</div>
						<div class="grid gap-1.5 text-sm text-muted-foreground">
							<p>
								{{ t("Use variables such as") }} <code>{{ variableExample }}</code
								>.
								{{ t("Test data is used only for this preview.") }}
							</p>
							<p>
								{{ t("For a list, repeat content with:") }}
								<code class="break-words" dir="ltr">{{ loopExample }}</code>
							</p>
							<p>
								{{ t("For a nested object, use:") }}
								<code class="break-words" dir="ltr">{{ objectExample }}</code>
							</p>
						</div>
						<form class="grid gap-4 rounded-lg border border-border bg-muted/30 p-4" @submit.prevent="save">
							<div class="grid gap-1.5">
								<Label for="template-kind">{{ t("Template type") }}</Label>
								<select
									id="template-kind"
									v-model="form.kind"
									:class="selectClass"
									:disabled="!canWrite || busy || !!selectedID"
									aria-describedby="template-kind-help"
								>
									<option value="Standard">{{ t("Message template") }}</option>
									<option value="Layout">{{ t("Layout") }}</option>
								</select>
								<p id="template-kind-help" class="text-xs text-muted-foreground">
									{{ t("The type cannot be changed after creation.") }}
								</p>
							</div>
							<div class="grid gap-4 sm:grid-cols-2">
								<div class="grid content-start gap-1.5">
									<Label for="template-name">{{
										t(form.kind === "Layout" ? "Layout name" : "Template name")
									}}</Label>
									<input
										id="template-name"
										ref="nameInput"
										v-model="form.name"
										:class="inputClass"
										maxlength="256"
										required
										:disabled="!canWrite || busy"
									/>
								</div>
								<div class="grid content-start gap-1.5">
									<Label for="template-reference">{{
										t(
											form.kind === "Layout"
												? "Layout reference (required)"
												: "Application reference (optional)",
										)
									}}</Label>
									<Input
										id="template-reference"
										v-model="form.reference"
										maxlength="128"
										dir="ltr"
										aria-describedby="template-reference-help"
										:required="form.kind === 'Layout'"
										:disabled="!canWrite || busy"
									/>
									<p id="template-reference-help" class="text-xs text-muted-foreground">
										{{
											t(
												form.kind === "Layout"
													? "Layout references start with an English letter and can include digits, dots, hyphens and underscores."
													: "Use your application's template key or positive numeric ID. Keys start with an English letter and can include digits, dots, hyphens and underscores. IDs cannot start with zero.",
											)
										}}
									</p>
								</div>
							</div>
							<div v-if="form.kind === 'Standard'" class="grid gap-1.5">
								<Label for="template-layout">{{ t("Layout") }}</Label>
								<select
									id="template-layout"
									v-model="form.layout_id"
									:class="selectClass"
									:disabled="!canWrite || busy"
									aria-describedby="template-layout-help"
								>
									<option v-if="layoutChoicePending" :value="chooseLayoutValue" disabled>
										{{ t("Choose a destination layout") }}
									</option>
									<option value="">{{ t("No layout") }}</option>
									<option v-if="missingLayout" :value="form.layout_id" disabled>
										{{ t("Layout unavailable in the loaded list") }}
									</option>
									<option v-for="layout in layouts" :key="layout.id" :value="layout.id">
										{{ layout.name }} ({{ layout.reference }})
									</option>
								</select>
								<p id="template-layout-help" class="text-xs text-muted-foreground">
									{{
										t("A layout wraps matching text or HTML bodies; other bodies remain unchanged.")
									}}
								</p>
								<p
									v-if="layoutChoicePending"
									class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
									role="alert"
								>
									{{
										t(
											"The source uses a layout. Choose a layout in this environment or select no layout.",
										)
									}}
								</p>
								<p
									v-if="missingLayout"
									class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
									role="alert"
								>
									{{
										t(
											"The selected layout is unavailable in the loaded list. Reload templates or choose an available layout before saving.",
										)
									}}
								</p>
								<div v-if="missingLayout">
									<Button type="button" variant="outline" size="sm" :disabled="busy" @click="load">
										{{ t("Reload templates") }}
									</Button>
								</div>
							</div>
							<div
								v-if="form.kind === 'Layout'"
								class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
								role="note"
							>
								{{ t("Include this placeholder exactly once in each body you provide:") }}
								<code dir="ltr">{{ contentExample }}</code
								>.
								{{ t("The message body replaces it when a template uses this layout.") }}
							</div>
							<div v-if="form.kind === 'Standard'" class="grid gap-1.5">
								<Label for="template-subject">{{ t("Email subject") }}</Label>
								<Input
									id="template-subject"
									v-model="form.subject"
									maxlength="4096"
									required
									:disabled="!canWrite || busy"
								/>
							</div>
							<div class="grid gap-1.5">
								<Label for="template-text">{{ t("Plain text body") }}</Label>
								<Textarea
									id="template-text"
									v-model="form.text"
									rows="4"
									dir="auto"
									:disabled="!canWrite || busy"
								/>
							</div>
							<div class="grid gap-1.5">
								<Label for="template-html">{{ t("HTML body") }}</Label>
								<Textarea
									id="template-html"
									v-model="form.html"
									class="font-mono text-xs"
									rows="5"
									dir="ltr"
									spellcheck="false"
									:disabled="!canWrite || busy"
								/>
								<p class="text-xs text-muted-foreground">
									{{ t("Provide at least a plain text or HTML body.") }}
								</p>
							</div>
							<div v-if="canWrite" class="flex flex-wrap gap-2">
								<Button
									type="submit"
									size="sm"
									:disabled="busy || !dirty || missingLayout || layoutChoicePending"
								>
									{{ t(form.kind === "Layout" ? "Save layout" : "Save template") }}
								</Button>
								<Button
									v-if="selectedID"
									type="button"
									variant="outline"
									size="sm"
									:disabled="busy"
									@click="duplicateDraft"
								>
									{{ t("Duplicate as draft") }}
								</Button>
								<Button
									v-if="selectedID"
									type="button"
									variant="ghost"
									size="sm"
									class="text-destructive hover:text-destructive"
									:disabled="busy"
									@click="remove"
								>
									{{ t(form.kind === "Layout" ? "Delete layout" : "Delete template") }}
								</Button>
							</div>
						</form>
						<div class="grid gap-3 border-t border-border pt-4">
							<h4 class="text-sm font-semibold tracking-tight">{{ t("Test a preview") }}</h4>
							<p v-if="form.kind === 'Layout'" class="text-sm text-muted-foreground">
								{{ t("The preview shows a sample placeholder where the message body will appear.") }}
							</p>
							<div class="grid gap-1.5">
								<Label for="template-data">{{ t("Test data (JSON)") }}</Label>
								<Textarea
									id="template-data"
									v-model="sample"
									class="font-mono text-xs"
									rows="4"
									dir="ltr"
									spellcheck="false"
									:disabled="busy"
								/>
							</div>
							<div>
								<Button
									type="button"
									variant="outline"
									size="sm"
									:disabled="
										busy ||
										layoutChoicePending ||
										!form.name.trim() ||
										(form.kind === 'Standard' && !form.subject.trim())
									"
									@click="preview"
								>
									{{ t(busy ? "Working…" : "Render preview") }}
								</Button>
							</div>
							<div v-if="rendered" class="grid gap-3">
								<p v-if="form.kind === 'Standard'" class="text-sm">
									<strong class="me-1">{{ t("Email subject") }}:</strong>
									<span dir="auto">{{ rendered.subject }}</span>
								</p>
								<div class="flex gap-2" role="group" :aria-label="t('Preview format')">
									<Button
										v-if="rendered.html"
										type="button"
										:variant="previewView === 'preview' ? 'secondary' : 'outline'"
										size="sm"
										:aria-pressed="previewView === 'preview'"
										@click="previewView = 'preview'"
									>
										{{ t("HTML preview") }}
									</Button>
									<Button
										v-if="rendered.text"
										type="button"
										:variant="previewView === 'text' ? 'secondary' : 'outline'"
										size="sm"
										:aria-pressed="previewView === 'text'"
										@click="previewView = 'text'"
									>
										{{ t("Plain text") }}
									</Button>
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
