<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import axios from "axios";
import { useRoute, useRouter } from "vue-router";
import { Check, ChevronDown, ChevronRight } from "lucide-vue-next";
import { buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";
import { workspaceSelection } from "../stores/workspace";

const { resolve } = useCommon();
const route = useRoute();
const router = useRouter();

const openTier = ref(""); // "group" | "project" | "environment" | ""
const busy = ref(false);
const error = ref("");
const groups = ref([]);
const projects = ref([]);
const environments = ref([]);
const groupID = ref(workspaceSelection.groupID || "");
const projectID = ref(workspaceSelection.projectID || "");
const environmentID = ref(workspaceSelection.environmentID || "");
const projectNames = ref({});
const environmentNames = ref({});
const groupNames = ref({});
const filterQuery = ref("");
const rootEl = ref(null);
const groupTrigger = ref(null);
const projectTrigger = ref(null);
const environmentTrigger = ref(null);
const groupMenu = ref(null);
const projectMenu = ref(null);
const environmentMenu = ref(null);
const liveMessage = ref("");
// The URL asked for a group/project/environment that is not available: show "Select …"
// instead of silently falling back, so the breadcrumb matches the workspace error state.
const invalidScope = ref(false);

function matchesFilter(name) {
	const q = filterQuery.value.trim().toLocaleLowerCase();
	if (!q) return true;
	return String(name || "")
		.toLocaleLowerCase()
		.includes(q);
}

const filteredGroups = computed(() => groups.value.filter((item) => matchesFilter(item.name)));
const filteredProjects = computed(() => projects.value.filter((item) => matchesFilter(item.name)));
const filteredEnvironments = computed(() => environments.value.filter((item) => matchesFilter(item.name)));

const activeGroupName = computed(
	() => groupNames.value[groupID.value] || groups.value.find((item) => item.id === groupID.value)?.name || "",
);
const activeProjectName = computed(
	() => projectNames.value[projectID.value] || projects.value.find((item) => item.id === projectID.value)?.name || "",
);
const activeEnvironmentName = computed(
	() =>
		environmentNames.value[environmentID.value] ||
		environments.value.find((item) => item.id === environmentID.value)?.name ||
		"",
);
const captureChannel = computed(() => {
	const value = typeof route.query.channel === "string" ? route.query.channel : "";
	return ["email", "sms", "webhooks", "runs"].includes(value) ? value : "email";
});

function capturePath(query = {}) {
	if (route.path === "/settings/projects") return { path: route.path, query, hash: route.hash };
	return {
		path: "/projects",
		query: {
			channel: captureChannel.value,
			...query,
		},
	};
}

function triggerFor(tier) {
	if (tier === "group") return groupTrigger.value;
	if (tier === "project") return projectTrigger.value;
	return environmentTrigger.value;
}

function menuFor(tier) {
	if (tier === "group") return groupMenu.value;
	if (tier === "project") return projectMenu.value;
	return environmentMenu.value;
}

async function loadGroups() {
	const response = await axios.get(resolve("/api/v1/groups"));
	groups.value = response.data.groups || [];
	for (const group of groups.value) groupNames.value[group.id] = group.name;
	if (!groups.value.some((group) => group.id === groupID.value)) {
		if (groupID.value && route.query.group === groupID.value) invalidScope.value = true;
		groupID.value = groups.value[0]?.id || "";
	}
}

async function loadProjects() {
	projects.value = [];
	if (!groupID.value) return;
	const response = await axios.get(resolve(`/api/v1/groups/${encodeURIComponent(groupID.value)}/projects`));
	projects.value = response.data.projects || [];
	for (const project of projects.value) projectNames.value[project.id] = project.name;
	if (!projects.value.some((project) => project.id === projectID.value)) {
		if (projectID.value && route.query.project === projectID.value) invalidScope.value = true;
		projectID.value = invalidScope.value ? "" : projects.value[0]?.id || "";
	}
}

async function loadEnvironments() {
	environments.value = [];
	if (!projectID.value) {
		if (invalidScope.value) environmentID.value = "";
		return;
	}
	const response = await axios.get(resolve(`/api/v1/projects/${encodeURIComponent(projectID.value)}/environments`));
	environments.value = response.data.environments || [];
	for (const environment of environments.value) environmentNames.value[environment.id] = environment.name;
	if (!environments.value.some((item) => item.id === environmentID.value)) {
		if (environmentID.value && route.query.environment === environmentID.value) invalidScope.value = true;
		environmentID.value = invalidScope.value ? "" : environments.value[0]?.id || "";
	}
}

async function refreshCatalog() {
	busy.value = true;
	error.value = "";
	try {
		await loadGroups();
		await loadProjects();
		await loadEnvironments();
		workspaceSelection.groupID = groupID.value;
		workspaceSelection.projectID = projectID.value;
		workspaceSelection.environmentID = environmentID.value;
	} catch {
		error.value = "Unable to load projects. Refresh and try again.";
	} finally {
		busy.value = false;
	}
}

function announce() {
	const parts = [activeGroupName.value, activeProjectName.value, activeEnvironmentName.value].filter(Boolean);
	liveMessage.value = parts.length ? `${t("Switched context")}: ${parts.join(", ")}` : t("Select a project");
}

function applySelection() {
	workspaceSelection.groupID = groupID.value;
	workspaceSelection.projectID = projectID.value;
	workspaceSelection.environmentID = environmentID.value;
	const query = {};
	if (groupID.value) query.group = groupID.value;
	if (projectID.value) query.project = projectID.value;
	if (environmentID.value) query.environment = environmentID.value;
	announce();
	openTier.value = "";
	router.push(capturePath(query));
}

async function selectGroup(id) {
	if (busy.value || !id || id === groupID.value) {
		openTier.value = "";
		return;
	}
	invalidScope.value = false;
	groupID.value = id;
	projectID.value = "";
	environmentID.value = "";
	busy.value = true;
	error.value = "";
	try {
		await loadProjects();
		await loadEnvironments();
		applySelection();
	} catch {
		error.value = "Unable to load projects. Refresh and try again.";
		openTier.value = "";
	} finally {
		busy.value = false;
	}
}

async function selectProject(id) {
	if (busy.value || !id || id === projectID.value) {
		openTier.value = "";
		return;
	}
	invalidScope.value = false;
	projectID.value = id;
	environmentID.value = "";
	busy.value = true;
	error.value = "";
	try {
		await loadEnvironments();
		applySelection();
	} catch {
		error.value = "Unable to load projects. Refresh and try again.";
		openTier.value = "";
	} finally {
		busy.value = false;
	}
}

function selectEnvironment(id) {
	if (busy.value || !id) {
		openTier.value = "";
		return;
	}
	invalidScope.value = false;
	environmentID.value = id;
	applySelection();
}

async function toggleTier(tier) {
	if (openTier.value === tier) {
		openTier.value = "";
		filterQuery.value = "";
		return;
	}
	openTier.value = tier;
	filterQuery.value = "";
	if (!groups.value.length || (tier !== "group" && !projects.value.length)) {
		await refreshCatalog();
	}
	await nextTick();
	const search = menuFor(tier)?.querySelector("input");
	if (search) search.focus();
	else menuFor(tier)?.querySelector('[role="option"], button, a')?.focus();
}

function onDocumentClick(event) {
	if (!openTier.value) return;
	if (rootEl.value && !rootEl.value.contains(event.target)) openTier.value = "";
}

function onKeydown(event) {
	if (event.key === "Escape" && openTier.value) {
		const tier = openTier.value;
		openTier.value = "";
		triggerFor(tier)?.focus();
	}
}

// The URL is the source of truth for the active scope; read it before any fallback selection.
function readRouteSelection() {
	invalidScope.value = false;
	const { group, project, environment } = route.query;
	if (typeof group === "string" && group) groupID.value = group;
	if (typeof project === "string" && project) projectID.value = project;
	if (typeof environment === "string" && environment) environmentID.value = environment;
}

let catalogSync = Promise.resolve();
function syncCatalog() {
	catalogSync = catalogSync.then(async () => {
		try {
			if (!groups.value.length) await loadGroups();
			if (groupID.value && !projects.value.some((project) => project.id === projectID.value))
				await loadProjects();
			if (projectID.value && !environments.value.some((item) => item.id === environmentID.value))
				await loadEnvironments();
		} catch {
			error.value = "Unable to load projects. Refresh and try again.";
		}
	});
	return catalogSync;
}

watch(
	() => [workspaceSelection.groupID, workspaceSelection.projectID, workspaceSelection.environmentID],
	([group, project, environment]) => {
		if (group && group !== groupID.value) {
			groupID.value = group;
			projects.value = [];
		}
		if (project && project !== projectID.value) {
			projectID.value = project;
			environments.value = [];
		}
		if (environment) environmentID.value = environment;
		syncCatalog();
	},
);

watch(
	() => [route.query.group, route.query.project, route.query.environment],
	() => {
		const previousGroup = groupID.value;
		const previousProject = projectID.value;
		readRouteSelection();
		if (groupID.value !== previousGroup) projects.value = [];
		if (projectID.value !== previousProject) environments.value = [];
		syncCatalog();
	},
);

readRouteSelection();

onMounted(async () => {
	document.addEventListener("click", onDocumentClick);
	document.addEventListener("keydown", onKeydown);
	try {
		await refreshCatalog();
	} catch {
		/* banner stays Select a project */
	}
});

onBeforeUnmount(() => {
	document.removeEventListener("click", onDocumentClick);
	document.removeEventListener("keydown", onKeydown);
});
</script>

<template>
	<nav
		ref="rootEl"
		class="devlab-context-switcher"
		data-shell-context="workspace"
		:data-locale="locale"
		:aria-label="t('Project context')"
	>
		<div class="devlab-context-cascade" role="group" :aria-label="t('Workspace context')">
			<!-- Group switcher -->
			<div class="devlab-context-tier" data-context-part="group">
				<button
					ref="groupTrigger"
					type="button"
					class="devlab-context-trigger mp-press"
					:aria-expanded="openTier === 'group'"
					aria-haspopup="listbox"
					:aria-controls="openTier === 'group' ? 'devlab-context-group-menu' : undefined"
					:aria-label="`${t('Group')}: ${activeGroupName || t('Select group')}`"
					:disabled="busy && openTier !== 'group'"
					@click="toggleTier('group')"
				>
					<span class="devlab-context-eyebrow">{{ t("Group") }}</span>
					<strong class="devlab-context-value"
						><bdi dir="auto">{{ activeGroupName || t("Select group") }}</bdi></strong
					>
					<ChevronDown class="size-3.5 devlab-context-caret" aria-hidden="true" />
				</button>
				<div
					v-if="openTier === 'group'"
					id="devlab-context-group-menu"
					ref="groupMenu"
					class="devlab-context-menu"
					role="listbox"
					:aria-label="t('Group')"
				>
					<div class="devlab-context-menu-search">
						<label class="sr-only" for="devlab-context-group-filter">{{ t("Search groups") }}</label>
						<Input
							id="devlab-context-group-filter"
							v-model="filterQuery"
							class="h-8"
							:placeholder="t('Search groups')"
							autocomplete="off"
							spellcheck="false"
							@keydown.stop
						/>
					</div>
					<p v-if="error" class="devlab-context-error" role="alert">{{ t(error) }}</p>
					<button
						v-if="!groups.length"
						type="button"
						class="devlab-context-option"
						role="option"
						aria-disabled="true"
						disabled
					>
						{{ t("No groups available") }}
					</button>
					<button
						v-else-if="!filteredGroups.length"
						type="button"
						class="devlab-context-option"
						role="option"
						aria-disabled="true"
						disabled
					>
						{{ t("No matches") }}
					</button>
					<button
						v-for="group in filteredGroups"
						:key="group.id"
						type="button"
						class="devlab-context-option mp-press"
						role="option"
						:aria-selected="group.id === groupID"
						:class="{active: group.id === groupID }"
						@click="selectGroup(group.id)"
					>
						<span class="devlab-context-option-label"
							><bdi dir="auto">{{ group.name }}</bdi></span
						>
						<Check
							v-if="group.id === groupID"
							class="size-4 text-primary devlab-context-option-check"
							aria-hidden="true"
						/>
					</button>
				</div>
			</div>

			<ChevronRight class="size-3.5 shrink-0 opacity-60 rtl:-scale-x-100 devlab-context-sep" aria-hidden="true" />

			<!-- Project switcher — accessible name kept for fixtures -->
			<div class="devlab-context-tier" data-context-part="project">
				<button
					ref="projectTrigger"
					type="button"
					class="devlab-context-trigger mp-press"
					:aria-expanded="openTier === 'project'"
					aria-haspopup="listbox"
					:aria-controls="openTier === 'project' ? 'devlab-context-project-menu' : undefined"
					:aria-label="t('Project context')"
					:disabled="busy && openTier !== 'project'"
					@click="toggleTier('project')"
				>
					<span class="devlab-context-eyebrow">{{ t("Project") }}</span>
					<strong class="devlab-context-value"
						><bdi dir="auto">{{ activeProjectName || t("Select a project") }}</bdi></strong
					>
					<ChevronDown class="size-3.5 devlab-context-caret" aria-hidden="true" />
				</button>
				<div
					v-if="openTier === 'project'"
					id="devlab-context-project-menu"
					ref="projectMenu"
					class="devlab-context-menu"
					role="listbox"
					:aria-label="t('Project')"
				>
					<div class="devlab-context-menu-search">
						<label class="sr-only" for="devlab-context-project-filter">{{ t("Search projects") }}</label>
						<Input
							id="devlab-context-project-filter"
							v-model="filterQuery"
							class="h-8"
							:placeholder="t('Search projects')"
							autocomplete="off"
							spellcheck="false"
							@keydown.stop
						/>
					</div>
					<p v-if="error" class="devlab-context-error" role="alert">{{ t(error) }}</p>
					<button
						v-if="!projects.length"
						type="button"
						class="devlab-context-option"
						role="option"
						aria-disabled="true"
						disabled
					>
						{{ t(groupID ? "No projects have been shared with you in this group." : "Select a project") }}
					</button>
					<button
						v-else-if="!filteredProjects.length"
						type="button"
						class="devlab-context-option"
						role="option"
						aria-disabled="true"
						disabled
					>
						{{ t("No matches") }}
					</button>
					<button
						v-for="project in filteredProjects"
						:key="project.id"
						type="button"
						class="devlab-context-option mp-press"
						role="option"
						:aria-selected="project.id === projectID"
						:class="{active: project.id === projectID }"
						@click="selectProject(project.id)"
					>
						<span class="devlab-context-option-label"
							><bdi dir="auto">{{ project.name }}</bdi></span
						>
						<Check
							v-if="project.id === projectID"
							class="size-4 text-primary devlab-context-option-check"
							aria-hidden="true"
						/>
					</button>
					<div class="devlab-context-menu-footer">
						<RouterLink
							:class="buttonVariants({ variant: 'outline', size: 'xs' })"
							to="/workspace"
							@click="
								openTier = '';
								filterQuery = '';
							"
							>{{ t("Browse all projects") }}</RouterLink
						>
						<RouterLink
							:class="buttonVariants({ variant: 'outline', size: 'xs' })"
							to="/settings/projects"
							@click="
								openTier = '';
								filterQuery = '';
							"
							>{{ t("Manage projects") }}</RouterLink
						>
					</div>
				</div>
			</div>

			<ChevronRight class="size-3.5 shrink-0 opacity-60 rtl:-scale-x-100 devlab-context-sep" aria-hidden="true" />

			<!-- Environment switcher — selection applies immediately -->
			<div class="devlab-context-tier" data-context-part="environment">
				<button
					ref="environmentTrigger"
					type="button"
					class="devlab-context-trigger mp-press"
					:aria-expanded="openTier === 'environment'"
					aria-haspopup="listbox"
					:aria-controls="openTier === 'environment' ? 'devlab-context-environment-menu' : undefined"
					:aria-label="`${t('Environment')}: ${activeEnvironmentName || t('Select an environment')}`"
					:disabled="busy && openTier !== 'environment'"
					@click="toggleTier('environment')"
				>
					<span class="devlab-context-eyebrow">{{ t("Environment") }}</span>
					<strong class="devlab-context-value"
						><bdi dir="auto">{{ activeEnvironmentName || t("Select an environment") }}</bdi></strong
					>
					<ChevronDown class="size-3.5 devlab-context-caret" aria-hidden="true" />
				</button>
				<div
					v-if="openTier === 'environment'"
					id="devlab-context-environment-menu"
					ref="environmentMenu"
					class="devlab-context-menu"
					role="listbox"
					:aria-label="t('Environment')"
				>
					<div class="devlab-context-menu-search">
						<label class="sr-only" for="devlab-context-environment-filter">{{
							t("Search environments")
						}}</label>
						<Input
							id="devlab-context-environment-filter"
							v-model="filterQuery"
							class="h-8"
							:placeholder="t('Search environments')"
							autocomplete="off"
							spellcheck="false"
							@keydown.stop
						/>
					</div>
					<p v-if="error" class="devlab-context-error" role="alert">{{ t(error) }}</p>
					<button
						v-if="!environments.length"
						type="button"
						class="devlab-context-option"
						role="option"
						aria-disabled="true"
						disabled
					>
						{{ t(projectID ? "No environments available" : "Select a project") }}
					</button>
					<button
						v-else-if="!filteredEnvironments.length"
						type="button"
						class="devlab-context-option"
						role="option"
						aria-disabled="true"
						disabled
					>
						{{ t("No matches") }}
					</button>
					<button
						v-for="environment in filteredEnvironments"
						:key="environment.id"
						type="button"
						class="devlab-context-option mp-press"
						role="option"
						:aria-selected="environment.id === environmentID"
						:class="{active: environment.id === environmentID }"
						@click="selectEnvironment(environment.id)"
					>
						<span class="devlab-context-option-label"
							><bdi dir="auto">{{ environment.name }}</bdi></span
						>
						<Check
							v-if="environment.id === environmentID"
							class="size-4 text-primary devlab-context-option-check"
							aria-hidden="true"
						/>
					</button>
				</div>
			</div>
		</div>
		<p class="sr-only" aria-live="polite">{{ liveMessage }}</p>
	</nav>
</template>
