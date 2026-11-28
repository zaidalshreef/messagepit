<script setup>
import { onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";

const props = defineProps({
	targetEnvironment: { type: String, required: true },
	disabled: { type: Boolean, default: false },
});
const emit = defineEmits(["choose"]);
const { resolve } = useCommon();
const controller = new AbortController();
const groups = ref([]);
const projects = ref([]);
const environments = ref([]);
const templates = ref([]);
const group = ref("");
const project = ref("");
const environment = ref("");
const template = ref("");
const loading = ref(false);
const error = ref("");
const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

async function list(path, key) {
	loading.value = true;
	error.value = "";
	try {
		const response = await axios.get(resolve(path), { signal: controller.signal, timeout: 10000 });
		if (!Array.isArray(response.data?.[key])) throw new Error("Invalid list");
		return response.data[key];
	} catch {
		if (!controller.signal.aborted) error.value = "Unable to load source choices. Try again.";
		return [];
	} finally {
		if (!controller.signal.aborted) loading.value = false;
	}
}

async function loadGroups() {
	group.value = project.value = environment.value = template.value = "";
	projects.value = environments.value = templates.value = [];
	groups.value = await list("/api/v1/groups", "groups");
}

async function loadProjects() {
	project.value = environment.value = template.value = "";
	projects.value = environments.value = templates.value = [];
	if (group.value)
		projects.value = await list(`/api/v1/groups/${encodeURIComponent(group.value)}/projects`, "projects");
}

async function loadEnvironments() {
	environment.value = template.value = "";
	environments.value = templates.value = [];
	if (project.value) {
		const items = await list(`/api/v1/projects/${encodeURIComponent(project.value)}/environments`, "environments");
		environments.value = items.filter((item) => item.id !== props.targetEnvironment);
	}
}

async function loadTemplates() {
	template.value = "";
	templates.value = [];
	if (environment.value)
		templates.value = await list(
			`/api/v1/environments/${encodeURIComponent(environment.value)}/email-templates`,
			"templates",
		);
}

function choose() {
	if (!props.disabled && !loading.value && environment.value && template.value)
		emit("choose", { environment: environment.value, template: template.value });
}

onBeforeUnmount(() => controller.abort());
loadGroups();
</script>

<template>
	<div
		id="email-template-source-picker"
		class="mt-3 grid gap-4 rounded-lg border border-border bg-muted/30 p-4"
		:aria-busy="loading || disabled"
	>
		<p class="text-sm text-muted-foreground">
			{{ t("Choose a template or layout you can read. The copy will be an unsaved draft in this environment.") }}
		</p>
		<p
			v-if="error"
			class="flex flex-wrap items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
			role="alert"
		>
			{{ t(error) }}
			<Button type="button" variant="link" size="xs" :disabled="loading || disabled" @click="loadGroups">
				{{ t("Retry") }}
			</Button>
		</p>
		<div class="grid gap-3 sm:grid-cols-2">
			<div class="grid gap-1.5">
				<Label for="template-source-group">{{ t("Source group") }}</Label>
				<select
					id="template-source-group"
					v-model="group"
					:class="selectClass"
					:disabled="loading || disabled"
					@change="loadProjects"
				>
					<option value="">{{ t("Select a group") }}</option>
					<option v-for="item in groups" :key="item.id" :value="item.id">{{ item.name }}</option>
				</select>
			</div>
			<div class="grid gap-1.5">
				<Label for="template-source-project">{{ t("Source project") }}</Label>
				<select
					id="template-source-project"
					v-model="project"
					:class="selectClass"
					:disabled="loading || disabled || !group"
					@change="loadEnvironments"
				>
					<option value="">{{ t("Select a project") }}</option>
					<option v-for="item in projects" :key="item.id" :value="item.id">{{ item.name }}</option>
				</select>
			</div>
			<div class="grid gap-1.5">
				<Label for="template-source-environment">{{ t("Source environment") }}</Label>
				<select
					id="template-source-environment"
					v-model="environment"
					:class="selectClass"
					:disabled="loading || disabled || !project"
					@change="loadTemplates"
				>
					<option value="">{{ t("Select an environment") }}</option>
					<option v-for="item in environments" :key="item.id" :value="item.id">{{ item.name }}</option>
				</select>
			</div>
			<div class="grid gap-1.5">
				<Label for="template-source-item">{{ t("Source template or layout") }}</Label>
				<select
					id="template-source-item"
					v-model="template"
					:class="selectClass"
					:disabled="loading || disabled || !environment"
				>
					<option value="">{{ t("Select a template or layout") }}</option>
					<option v-for="item in templates" :key="item.id" :value="item.id">
						{{ item.name }} ({{ t(item.kind === "Layout" ? "Layout" : "Message template") }})
						{{ item.reference ? `— ${item.reference}` : "" }}
					</option>
				</select>
			</div>
		</div>
		<p v-if="loading || disabled" class="text-sm text-muted-foreground" role="status">
			{{ t(disabled ? "Working…" : "Loading…") }}
		</p>
		<p v-else-if="project && !environments.length && !error" class="text-sm text-muted-foreground">
			{{ t("No other environments are available in this project.") }}
		</p>
		<p v-else-if="environment && !templates.length && !error" class="text-sm text-muted-foreground">
			{{ t("No templates are available in the source environment.") }}
		</p>
		<div>
			<Button type="button" size="sm" :disabled="loading || disabled || !template" @click="choose">
				{{ t("Copy into draft") }}
			</Button>
		</div>
	</div>
</template>
