<script setup>
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { ArrowLeft, ChevronRight, Folder, FolderOpen, Inbox } from "lucide-vue-next";
import axios from "axios";
import { useRoute, useRouter } from "vue-router";
import AppLayout from "../components/AppLayout.vue";
import EnvironmentCredentials from "../components/EnvironmentCredentials.vue";
import EnvironmentIntegration from "../components/EnvironmentIntegration.vue";
import EnvironmentRetention from "../components/EnvironmentRetention.vue";
import EnvironmentSMSQueueSettings from "../components/EnvironmentSMSQueueSettings.vue";
import EnvironmentEmailStreams from "../components/EnvironmentEmailStreams.vue";
import EnvironmentWorkspace from "../components/EnvironmentWorkspace.vue";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Badge } from "@/components/ui/badge";
import { buttonVariants } from "@/components/ui/button";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";
import { workspaceSelection } from "../stores/workspace";

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

const props = defineProps({ manage: { type: Boolean, default: false } });
const { resolve } = useCommon();
const route = useRoute();
const router = useRouter();
const openWorkspace = document.getElementById("app")?.dataset.openWorkspace === "true";
const user = ref(null);
const groups = ref([]);
const groupID = ref("");
const groupMembers = ref([]);
const projects = ref([]);
const project = ref(null);
const projectMembers = ref([]);
const environments = ref([]);
const environmentID = ref("");
const projectName = ref("");
const environmentName = ref("");
const memberSubject = ref("");
const memberRole = ref("viewer");
const busy = ref(false);
const error = ref("");
const studioIntegration = ref({ enabled: false, mode: "off" });
const studioIntegrationEnabled = computed(() => !!studioIntegration.value?.enabled);
const studioEmbedMode = computed(() => studioIntegration.value?.mode === "embed");
const studioEmbedUrl = ref("");
const studioEmbedPass = ref("");
const studioEmbedFrame = ref(null);
const environmentSettings = ref(null);
const integrationSettings = ref(null);
const environmentWorkspace = ref(null);
const emailStreams = ref(null);
const environmentCredentials = ref(null);
const smsQueueSettings = ref(null);
const scopeReady = ref(false);
const workspaceViews = new Set(["captures", "scheduled", "mocks", "api-collections", "templates", "address-check"]);
function readWorkspaceView(value) {
	return typeof value === "string" && workspaceViews.has(value) ? value : "captures";
}
const workspaceView = ref(readWorkspaceView(route.query.view));
const captureChannels = new Set(["email", "sms", "webhooks", "runs"]);
function readCaptureChannel(value) {
	return typeof value === "string" && captureChannels.has(value) ? value : "email";
}
const captureChannel = ref(readCaptureChannel(route.query.channel));
const captureActiveTab = computed(() => (props.manage ? "settings" : captureChannel.value));
const captureHeading = computed(() => {
	if (props.manage) return "Projects and environments";
	return (
		{
			email: "Email",
			sms: "SMS",
			webhooks: "Webhooks",
			runs: "Test run",
		}[captureChannel.value] || "Email"
	);
});
const integrationFocusPending = ref(route.hash === "#integration");
const environmentSettingsFocusPending = ref(route.hash === "#environment-settings");

const environment = computed(() => environments.value.find((item) => item.id === environmentID.value));
const integrationRoute = computed(() => ({
	path: "/settings/projects",
	query: { group: groupID.value, project: project.value.id, environment: environmentID.value },
	hash: "#integration",
}));
const membershipRole = computed(
	() =>
		projectMembers.value.find(
			(member) => member.issuer === user.value?.issuer && member.subject === user.value?.subject,
		)?.role,
);
const canManage = computed(() => user.value?.admin || membershipRole.value === "admin");
const canManageQueue = computed(() => !!user.value?.admin || openWorkspace);
const canWrite = computed(() => user.value?.admin || ["admin", "developer"].includes(membershipRole.value));
const roleLabel = computed(() => {
	if (openWorkspace) return t("Open workspace");
	if (user.value?.admin) return t("System administrator");
	const role = { admin: "Project administrator", developer: "Developer", viewer: "Viewer" }[membershipRole.value];
	return role ? t(role) : "";
});
function openEnvironmentSettings() {
	if (!environmentSettings.value) return;
	environmentSettings.value.open = true;
	environmentSettings.value.querySelector("summary")?.focus();
	environmentSettings.value.scrollIntoView({ block: "start" });
}

function closeStudioEmbed() {
	studioEmbedUrl.value = "";
	studioEmbedPass.value = "";
	window.removeEventListener("message", onStudioEmbedMessage);
}

function onStudioEmbedMessage(event) {
	const data = event.data || {};
	if (data.type !== "mim-api-studio:ready") return;
	const frame = studioEmbedFrame.value;
	if (!frame?.contentWindow) return;
	try {
		const studioOrigin = new URL(studioEmbedUrl.value).origin;
		if (event.origin !== studioOrigin) return;
		if (event.source !== frame.contentWindow) return;
		frame.contentWindow.postMessage(
			{ type: "mim-devlab-embed-auth", context_pass: studioEmbedPass.value },
			studioOrigin,
		);
	} catch {
		/* ignore bad embed URL */
	}
}

async function openInStudio() {
	if (!project.value || !studioIntegrationEnabled.value) return;
	busy.value = true;
	error.value = "";
	try {
		const response = await axios.post(
			resolve(`/api/v1/projects/${encodeURIComponent(project.value.id)}/studio-context`),
			{ environment_id: environmentID.value || undefined },
		);
		const launch = response.data?.launch_url;
		const embedSrc = response.data?.embed_url || launch;
		const pass = response.data?.context_pass;
		if (typeof launch !== "string" || !launch) {
			error.value = t("Unable to open MIM API Studio.");
			return;
		}
		if (studioEmbedMode.value) {
			studioEmbedPass.value = typeof pass === "string" ? pass : "";
			studioEmbedUrl.value = typeof embedSrc === "string" ? embedSrc : launch;
			window.removeEventListener("message", onStudioEmbedMessage);
			window.addEventListener("message", onStudioEmbedMessage);
			return;
		}
		window.open(launch, "_blank", "noopener,noreferrer");
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

function confirmScopeChange() {
	return (
		environmentCredentials.value?.confirmScopeChange() !== false &&
		smsQueueSettings.value?.confirmScopeChange() !== false &&
		environmentWorkspace.value?.confirmScopeChange() !== false &&
		emailStreams.value?.confirmScopeChange() !== false
	);
}

function showError(err) {
	const message = err.response?.data;
	error.value = typeof message === "string" ? message.trim() : "Unable to complete this request. Please try again.";
}

async function selectGroup() {
	project.value = null;
	projects.value = [];
	groupMembers.value = [];
	environments.value = [];
	environmentID.value = "";
	error.value = "";
	if (!groupID.value) return;
	const selected = groupID.value;
	busy.value = true;
	try {
		const [projectResult, memberResult] = await Promise.all([
			axios.get(resolve(`/api/v1/groups/${encodeURIComponent(selected)}/projects`)),
			axios.get(resolve(`/api/v1/groups/${encodeURIComponent(selected)}/members`)),
		]);
		if (groupID.value !== selected) return;
		projects.value = projectResult.data.projects;
		groupMembers.value = memberResult.data.members;
	} catch (err) {
		if (groupID.value === selected) showError(err);
	} finally {
		busy.value = false;
	}
}

async function selectProject(item, preferredEnvironment = "", requireEnvironment = false) {
	project.value = item;
	projectMembers.value = [];
	environments.value = [];
	environmentID.value = "";
	error.value = "";
	busy.value = true;
	try {
		const [memberResult, environmentResult] = await Promise.all([
			axios.get(resolve(`/api/v1/projects/${encodeURIComponent(item.id)}/members`)),
			axios.get(resolve(`/api/v1/projects/${encodeURIComponent(item.id)}/environments`)),
		]);
		if (project.value?.id !== item.id) return;
		projectMembers.value = memberResult.data.members;
		environments.value = environmentResult.data.environments;
		const selectedEnvironment = environments.value.find((entry) => entry.id === preferredEnvironment);
		if (requireEnvironment && !selectedEnvironment) {
			error.value = "This environment is unavailable or you no longer have access.";
			return;
		}
		environmentID.value = selectedEnvironment?.id || environments.value[0]?.id || "";
	} catch (err) {
		if (project.value?.id === item.id) showError(err);
	} finally {
		busy.value = false;
	}
}

async function changeGroup(event) {
	if (event.target.value === groupID.value) return;
	if (!confirmScopeChange()) {
		event.target.value = groupID.value;
		return;
	}
	groupID.value = event.target.value;
	await selectGroup();
	if (projects.value.length === 1) await selectProject(projects.value[0]);
}

function selectProjectFromList(item) {
	if (project.value?.id === item.id || !confirmScopeChange()) return;
	selectProject(item);
}

function changeEnvironment(event) {
	if (event.target.value !== environmentID.value && !confirmScopeChange()) {
		event.target.value = environmentID.value;
		return;
	}
	environmentID.value = event.target.value;
	error.value = "";
}

watch(
	[groupID, () => project.value?.id, environmentID],
	([group, selectedProject, selectedEnvironment]) => {
		workspaceSelection.groupID = group || "";
		workspaceSelection.projectID = selectedProject || "";
		workspaceSelection.environmentID = selectedEnvironment || "";
		if (scopeReady.value) updateScopeURL();
	},
	{ flush: "sync" },
);

function updateScopeURL() {
	const query = {};
	if (groupID.value) query.group = groupID.value;
	if (project.value?.id) query.project = project.value.id;
	if (environmentID.value) query.environment = environmentID.value;
	if (!props.manage) {
		query.channel = captureChannel.value;
		if (workspaceView.value && workspaceView.value !== "captures") {
			query.view = workspaceView.value;
		}
	}
	router.replace({ path: route.path, query, hash: route.hash });
}

// The topbar context switcher changes group/project/environment through the URL while this
// view stays mounted, so URL scope changes must drive the same loading path as the sidebar.
let scopeSync = Promise.resolve();
async function applyScopeFromRoute() {
	const read = (value) => (typeof value === "string" ? value : "");
	const wantedGroup = read(route.query.group);
	const wantedProject = read(route.query.project);
	const wantedEnvironment = read(route.query.environment);
	if (
		(!wantedGroup || wantedGroup === groupID.value) &&
		(!wantedProject || wantedProject === project.value?.id) &&
		(!wantedEnvironment || wantedEnvironment === environmentID.value)
	)
		return;
	if (!confirmScopeChange()) {
		updateScopeURL();
		return;
	}
	error.value = "";
	if (wantedGroup && wantedGroup !== groupID.value) {
		if (!groups.value.some((group) => group.id === wantedGroup)) {
			error.value = "This project is unavailable or you no longer have access.";
			return;
		}
		groupID.value = wantedGroup;
		await selectGroup();
	}
	if (wantedProject && wantedProject !== project.value?.id) {
		const selected = projects.value.find((entry) => entry.id === wantedProject);
		if (!selected) {
			error.value = "This project is unavailable or you no longer have access.";
			return;
		}
		await selectProject(selected, wantedEnvironment, Boolean(wantedEnvironment));
		return;
	}
	if (wantedEnvironment && wantedEnvironment !== environmentID.value) {
		if (environments.value.some((entry) => entry.id === wantedEnvironment)) environmentID.value = wantedEnvironment;
		else error.value = "This environment is unavailable or you no longer have access.";
	}
}

watch(
	() => [route.query.group, route.query.project, route.query.environment],
	() => {
		if (!scopeReady.value) return;
		scopeSync = scopeSync.then(applyScopeFromRoute).catch(showError);
	},
);

watch(workspaceView, () => {
	if (!props.manage && scopeReady.value) updateScopeURL();
});

watch(
	() => route.query.channel,
	(value) => {
		if (props.manage) return;
		const next = readCaptureChannel(value);
		if (next !== captureChannel.value) {
			captureChannel.value = next;
			workspaceView.value = "captures";
		}
	},
);

watch(captureChannel, () => {
	if (!props.manage && scopeReady.value) updateScopeURL();
});

watch(
	() => route.hash,
	(hash) => {
		integrationFocusPending.value = hash === "#integration";
		environmentSettingsFocusPending.value = hash === "#environment-settings";
	},
	{ flush: "sync" },
);
watch(
	[scopeReady, () => environment.value?.id, integrationFocusPending],
	async ([ready, selectedEnvironment, pending]) => {
		if (!props.manage || !ready || !selectedEnvironment || !pending) return;
		await nextTick();
		if (!integrationSettings.value || !integrationFocusPending.value) return;
		integrationFocusPending.value = false;
		integrationSettings.value.open = true;
		integrationSettings.value.querySelector("summary")?.focus();
		integrationSettings.value.scrollIntoView({ block: "start" });
	},
	{ flush: "post" },
);
watch(
	[scopeReady, () => environment.value?.id, environmentSettingsFocusPending, canManage],
	async ([ready, selectedEnvironment, pending, manageAccess]) => {
		if (!props.manage || !ready || !selectedEnvironment || !pending || !manageAccess) return;
		await nextTick();
		if (!environmentSettings.value || !environmentSettingsFocusPending.value) return;
		environmentSettingsFocusPending.value = false;
		openEnvironmentSettings();
	},
	{ flush: "post" },
);

async function createProject() {
	if (!projectName.value.trim() || busy.value || !confirmScopeChange()) return;
	busy.value = true;
	try {
		const response = await axios.post(resolve(`/api/v1/groups/${encodeURIComponent(groupID.value)}/projects`), {
			name: projectName.value.trim(),
		});
		projectName.value = "";
		await selectGroup();
		await selectProject(response.data);
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function createEnvironment() {
	if (!environmentName.value.trim() || busy.value || !confirmScopeChange()) return;
	busy.value = true;
	try {
		const response = await axios.post(
			resolve(`/api/v1/projects/${encodeURIComponent(project.value.id)}/environments`),
			{ name: environmentName.value.trim() },
		);
		environments.value.push(response.data);
		environmentID.value = response.data.id;
		environmentName.value = "";
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function grant() {
	if (!memberSubject.value || busy.value || !confirmScopeChange()) return;
	busy.value = true;
	try {
		await axios.post(resolve(`/api/v1/projects/${encodeURIComponent(project.value.id)}/members`), {
			subject: memberSubject.value,
			role: memberRole.value,
		});
		const response = await axios.get(resolve(`/api/v1/projects/${encodeURIComponent(project.value.id)}/members`));
		projectMembers.value = response.data.members;
		memberSubject.value = "";
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

async function revoke(member) {
	if (busy.value || !window.confirm(t("Remove {subject} from this project?", { subject: member.subject }))) return;
	if (!confirmScopeChange()) return;
	busy.value = true;
	try {
		await axios.delete(resolve(`/api/v1/projects/${encodeURIComponent(project.value.id)}/members`), {
			data: { issuer: member.issuer, subject: member.subject },
		});
		await selectProject(project.value);
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
}

onMounted(async () => {
	const linkGroup = typeof route.query.group === "string" ? route.query.group : "";
	const linkProject = typeof route.query.project === "string" ? route.query.project : "";
	const linkEnvironment = typeof route.query.environment === "string" ? route.query.environment : "";
	const wantedGroup = linkGroup || workspaceSelection.groupID;
	const wantedProject = linkProject || workspaceSelection.projectID;
	const wantedEnvironment = linkEnvironment || workspaceSelection.environmentID;
	if (!props.manage) {
		captureChannel.value = readCaptureChannel(route.query.channel);
		workspaceView.value = readWorkspaceView(route.query.view);
	}
	busy.value = true;
	try {
		const [identity, groupResult, integrationResult] = await Promise.all([
			axios.get(resolve("/api/v1/me")),
			axios.get(resolve("/api/v1/groups")),
			axios.get(resolve("/api/v1/studio/integration")).catch(() => null),
		]);
		user.value = identity.data;
		groups.value = groupResult.data.groups;
		if (integrationResult?.data) {
			studioIntegration.value = {
				enabled: !!integrationResult.data.enabled,
				mode: integrationResult.data.mode || "off",
			};
		}
		const groupExists = groups.value.some((group) => group.id === wantedGroup);
		groupID.value = groupExists ? wantedGroup : groups.value[0]?.id || "";
		await selectGroup();
		const selected = projects.value.find((entry) => entry.id === wantedProject);
		if ((linkGroup && !groupExists) || (linkProject && !selected)) {
			error.value = "This project is unavailable or you no longer have access.";
		} else if (selected) {
			await selectProject(selected, wantedEnvironment, Boolean(linkEnvironment));
		} else if (projects.value.length === 1) {
			await selectProject(projects.value[0], wantedEnvironment, Boolean(linkEnvironment));
		}
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
		scopeReady.value = true;
		if (!error.value) updateScopeURL();
		if (route.hash === "#environment-settings") {
			environmentSettingsFocusPending.value = true;
		}
	}
});
</script>

<template>
	<AppLayout
		:active-tab="captureActiveTab"
		offcanvas-id="projectsOffcanvas"
		:show-sidebar="false"
		:loading="busy ? 1 : 0"
	>
		<main
			class="devlab-workspace px-3 md:px-6"
			:class="manage ? 'overflow-y-auto' : 'devlab-inbox-workspace overflow-hidden'"
		>
			<RouterLink v-if="manage" to="/settings" class="devlab-back-link"
				><ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" /> {{ t("Workspace settings") }}</RouterLink
			>
			<div v-if="manage" class="devlab-page-heading">
				<div>
					<h1>{{ t(captureHeading) }}</h1>
					<p>{{ t("Manage project access, environments and connections.") }}</p>
					<p v-if="locale === 'ar'" class="mt-1">
						{{ t("Some settings, errors and legacy pages are available in English only.") }}
					</p>
				</div>
			</div>
			<div
				v-if="error"
				class="mb-3 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
				dir="auto"
			>
				{{ t(error) }}
			</div>
			<template v-if="!manage">
				<div
					v-if="project && studioIntegrationEnabled"
					class="devlab-inbox-studio-actions mb-3"
					data-context-chrome="inbox-studio"
				>
					<Button type="button" size="sm" :disabled="busy" @click="openInStudio">
						{{ t(studioEmbedMode ? "Open MIM API Studio (embedded)" : "Open in MIM API Studio") }}
					</Button>
				</div>
				<EnvironmentWorkspace
					v-if="environment"
					ref="environmentWorkspace"
					v-model:view="workspaceView"
					:environment="environment"
					:can-delete="canWrite"
					:can-manage-ai="!!user?.admin || openWorkspace"
					:integration-route="integrationRoute"
					:channel="captureChannel"
				/>
				<div v-else-if="!busy" v-tilt class="devlab-workspace-empty mp-card mp-enter">
					<Inbox class="size-5" aria-hidden="true" />
					<h2>{{ t(project ? "Select an environment" : "Select a project") }}</h2>
					<p>{{ t("Choose a project and environment to inspect captured activity.") }}</p>
					<RouterLink to="/settings/projects" :class="buttonVariants({ variant: 'outline' })">{{
						t("Manage projects")
					}}</RouterLink>
				</div>
			</template>
			<div
				v-else
				class="devlab-project-layout grid gap-3 lg:grid-cols-[minmax(15rem,1fr)_minmax(0,3fr)] xl:gap-4"
			>
				<div class="min-w-0">
					<section
						class="devlab-project-sidebar mp-card text-card-foreground"
						aria-labelledby="project-list-title"
					>
						<div class="p-3">
							<label for="project-group" class="mb-1 block text-xs font-semibold">{{ t("Group") }}</label>
							<select
								id="project-group"
								:value="groupID"
								:class="[selectClass,'mb-3']"
								:disabled="busy || !groups.length"
								@change="changeGroup"
							>
								<option v-if="!groups.length" value="">{{ t("No groups available") }}</option>
								<option v-for="group in groups" :key="group.id" :value="group.id" dir="auto">
									{{ group.name }}
								</option>
							</select>
							<div class="mb-2 flex items-center justify-between">
								<h2 id="project-list-title" class="mb-0 text-sm font-semibold">{{ t("Projects") }}</h2>
								<Badge variant="secondary" class="font-normal tabular-nums">{{
									projects.length
								}}</Badge>
							</div>
							<p v-if="!projects.length" class="text-muted-foreground text-xs">
								{{ t("No projects have been shared with you in this group.") }}
							</p>
							<div v-else class="devlab-project-list mp-stagger mb-3 flex flex-col gap-1">
								<button
									v-for="(item, index) in projects"
									:key="item.id"
									type="button"
									class="flex min-h-9 w-full items-center gap-2 rounded-md px-2.5 py-2 text-start text-sm transition-[background-color,color] duration-75"
									:class="project?.id === item.id ? 'bg-primary/15 font-semibold text-foreground shadow-[inset_2px_0_0_var(--primary)]'
											: 'hover:bg-accent'
									"
									:style="{ '--mp-i': index }"
									:aria-pressed="project?.id === item.id"
									:disabled="busy"
									@click="selectProjectFromList(item)"
								>
									<Folder class="size-4 text-muted-foreground" aria-hidden="true" />
									<bdi class="min-w-0 flex-1 truncate" dir="auto">{{ item.name }}</bdi>
									<ChevronRight
										v-if="project?.id === item.id"
										class="size-3.5 text-muted-foreground rtl:-scale-x-100"
										aria-hidden="true"
									/>
								</button>
							</div>
							<form v-if="user?.admin && groupID" class="flex gap-2" @submit.prevent="createProject">
								<label class="sr-only" for="new-project">{{ t("New project") }}</label>
								<Input
									id="new-project"
									v-model="projectName"
									class="min-w-0 flex-1"
									:maxlength="100"
									:placeholder="t('Project name')"
									dir="auto"
									required
									autocomplete="off"
									name="new-project"
								/>
								<Button type="submit" variant="outline" class="shrink-0" :disabled="busy">
									{{ t("Create") }}
								</Button>
							</form>
						</div>
					</section>
				</div>
				<div class="min-w-0">
					<template v-if="project">
						<section
							:key="project.id"
							class="devlab-project-overview mp-card mp-enter text-card-foreground"
						>
							<div class="p-4">
								<div class="devlab-project-heading">
									<div>
										<h2 class="text-balance tracking-tight">
											<bdi dir="auto">{{ project.name }}</bdi>
										</h2>
										<p class="text-muted-foreground">
											{{ t("Captured data and test settings for this project.") }}
										</p>
										<p v-if="roleLabel" class="mt-1 text-sm">
											{{ t("Your role: {role}", { role: roleLabel }) }}
										</p>
										<Button
											v-if="studioIntegrationEnabled"
											type="button"
											size="sm"
											class="mt-2"
											:disabled="busy"
											@click="openInStudio"
										>
											{{
												t(
													studioEmbedMode
														? "Open MIM API Studio (embedded)"
														: "Open in MIM API Studio",
												)
											}}
										</Button>
									</div>
									<div class="devlab-environment-picker">
										<label for="project-environment" class="mb-1 block text-xs font-medium">{{
											t("Environment")
										}}</label>
										<select
											id="project-environment"
											:value="environmentID"
											:class="selectClass"
											@change="changeEnvironment"
										>
											<option
												v-for="item in environments"
												:key="item.id"
												:value="item.id"
												dir="auto"
											>
												{{ item.name }}
											</option>
										</select>
									</div>
								</div>
								<details class="devlab-project-access">
									<summary>
										{{ t(openWorkspace ? "Environments" : "Project access and environments") }}
									</summary>
									<form v-if="canManage" class="mt-3 flex gap-2" @submit.prevent="createEnvironment">
										<label class="sr-only" for="new-environment">{{ t("New environment") }}</label>
										<Input
											id="new-environment"
											v-model="environmentName"
											class="min-w-0 flex-1"
											:maxlength="100"
											:placeholder="t('Environment name')"
											dir="auto"
											required
											autocomplete="off"
											name="new-environment"
										/>
										<Button type="submit" variant="outline" class="shrink-0" :disabled="busy">
											{{ t("Add environment") }}
										</Button>
									</form>
									<p v-if="!openWorkspace" class="text-sm text-muted-foreground mt-2">
										{{ t("Group members need a separate project role.") }}
									</p>
									<ul
										v-if="!openWorkspace"
										class="mt-2 divide-y divide-border overflow-hidden rounded-md border border-border"
									>
										<li
											v-for="member in projectMembers"
											:key="member.issuer + member.subject"
											class="flex items-center justify-between gap-2 px-3 py-2"
										>
											<span class="min-w-0 break-words text-sm"
												><bdi dir="auto">{{ member.subject }}</bdi>
												<span class="text-muted-foreground text-xs"
													>·
													{{
														t(
															{
																viewer: "Viewer",
																developer: "Developer",
																admin: "Administrator",
															}[member.role] || member.role,
														)
													}}</span
												></span
											>
											<Button
												v-if="canManage"
												variant="destructive"
												size="sm"
												:disabled="busy"
												@click="revoke(member)"
											>
												{{ t("Remove") }}
											</Button>
										</li>
									</ul>
									<form
										v-if="canManage && !openWorkspace"
										class="mt-2 grid gap-2 md:grid-cols-12"
										@submit.prevent="grant"
									>
										<div class="md:col-span-6">
											<label for="project-member" class="sr-only">{{ t("Group member") }}</label
											><select
												id="project-member"
												v-model="memberSubject"
												:class="selectClass"
												required
											>
												<option value="">{{ t("Select a group member") }}</option>
												<option
													v-for="member in groupMembers"
													:key="member.issuer + member.subject"
													:value="member.subject"
													dir="auto"
												>
													{{ member.subject }}
												</option>
											</select>
										</div>
										<div class="md:col-span-4">
											<label for="project-role" class="sr-only">{{ t("Project role") }}</label
											><select id="project-role" v-model="memberRole" :class="selectClass">
												<option value="viewer">{{ t("Viewer") }}</option>
												<option value="developer">{{ t("Developer") }}</option>
												<option value="admin">{{ t("Administrator") }}</option>
											</select>
										</div>
										<div class="md:col-span-2">
											<Button type="submit" variant="outline" class="w-full" :disabled="busy">
												{{ t("Grant") }}
											</Button>
										</div>
									</form>
								</details>
								<details
									v-show="environment"
									id="integration"
									ref="integrationSettings"
									class="devlab-project-access"
									data-settings-panel="connection"
								>
									<summary>
										{{ t("Connection guide") }}
									</summary>
									<p
										v-if="environment"
										class="text-sm text-muted-foreground mt-3 mb-0"
										data-connection-guide="intro"
									>
										{{ t("Connect an application or CI") }} · {{ t("Connection instructions for") }}
										<bdi dir="auto">{{ environment.name }}</bdi>
									</p>
									<EnvironmentIntegration
										v-if="environment"
										:environment="environment"
										:open-workspace="openWorkspace"
										:can-manage="canManage"
										:can-manage-receivers="!!user?.admin || openWorkspace"
										@manage-credentials="openEnvironmentSettings"
									/>
								</details>
							</div>
						</section>
						<EnvironmentEmailStreams
							v-if="environment"
							ref="emailStreams"
							:key="environment.id"
							:environment="environment"
							:can-write="canWrite || openWorkspace"
							:scope-pending="busy"
						/>
						<details
							v-if="environment && canManage"
							id="environment-settings"
							ref="environmentSettings"
							class="devlab-environment-settings mt-3"
							data-settings-section="environment"
						>
							<summary>{{ t("Environment settings") }}</summary>
							<EnvironmentCredentials
								v-if="!openWorkspace"
								ref="environmentCredentials"
								:environment="environment"
								:scope-pending="busy"
							/>
							<EnvironmentRetention :environment="environment" />
							<EnvironmentSMSQueueSettings
								ref="smsQueueSettings"
								:environment="environment"
								:can-manage="canManageQueue"
								:scope-pending="busy"
							/>
						</details>
					</template>
					<div
						v-else
						class="devlab-empty-project rounded-lg border border-dashed border-border bg-card/50 p-8 text-center"
					>
						<FolderOpen class="size-5" aria-hidden="true" />
						<h2>{{ t("Select a project") }}</h2>
						<p class="text-muted-foreground">
							{{ t("Choose a project from the list to open its environments and captured data.") }}
						</p>
					</div>
				</div>
			</div>
		</main>
		<div
			v-if="studioEmbedUrl"
			class="devlab-studio-embed"
			role="dialog"
			aria-modal="true"
			:aria-label="t('MIM API Studio')"
		>
			<header class="devlab-studio-embed-bar">
				<strong>{{ t("MIM API Studio") }}</strong>
				<span class="text-muted-foreground text-sm">{{
					t("Separate product — postMessage token handoff (no iframe cookie SSO)")
				}}</span>
				<div class="flex gap-2">
					<a
						:class="buttonVariants({ variant: 'outline', size: 'sm' })"
						:href="
							studioEmbedPass
								? `${studioEmbedUrl.split('?')[0]}?devlab_context_pass=${encodeURIComponent(studioEmbedPass)}`
								: studioEmbedUrl
						"
						target="_blank"
						rel="noopener noreferrer"
						>{{ t("Open in new tab") }}</a
					>
					<Button type="button" variant="secondary" size="sm" @click="closeStudioEmbed">
						{{ t("Close") }}
					</Button>
				</div>
			</header>
			<iframe
				ref="studioEmbedFrame"
				class="devlab-studio-embed-frame"
				:src="studioEmbedUrl"
				title="MIM API Studio"
				referrerpolicy="no-referrer"
				sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox allow-downloads"
			></iframe>
		</div>
	</AppLayout>
</template>

<style scoped>
.devlab-studio-embed {
	position: fixed;
	inset: 0;
	z-index: 1080;
	display: flex;
	flex-direction: column;
	background: var(--background);
}
.devlab-studio-embed-bar {
	display: flex;
	flex-wrap: wrap;
	align-items: center;
	justify-content: space-between;
	gap: 0.75rem;
	padding: 0.65rem 1rem;
	border-bottom: 1px solid var(--border);
}
.devlab-studio-embed-frame {
	flex: 1;
	width: 100%;
	border: 0;
}
</style>
