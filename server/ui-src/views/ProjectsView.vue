<script setup>
import { computed, nextTick, onMounted, ref, watch } from "vue";
import axios from "axios";
import { useRoute, useRouter } from "vue-router";
import AppLayout from "../components/AppLayout.vue";
import EnvironmentCredentials from "../components/EnvironmentCredentials.vue";
import EnvironmentIntegration from "../components/EnvironmentIntegration.vue";
import EnvironmentRetention from "../components/EnvironmentRetention.vue";
import EnvironmentSMSQueueSettings from "../components/EnvironmentSMSQueueSettings.vue";
import EnvironmentEmailStreams from "../components/EnvironmentEmailStreams.vue";
import EnvironmentWorkspace from "../components/EnvironmentWorkspace.vue";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";
import { workspaceSelection } from "../stores/workspace";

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
const environmentSettings = ref(null);
const integrationSettings = ref(null);
const environmentWorkspace = ref(null);
const emailStreams = ref(null);
const environmentCredentials = ref(null);
const smsQueueSettings = ref(null);
const scopeReady = ref(false);
const scopeExpanded = ref(false);
const workspaceView = ref("captures");
const integrationFocusPending = ref(route.hash === "#integration");

const environment = computed(() => environments.value.find((item) => item.id === environmentID.value));
const activeGroup = computed(() => groups.value.find((item) => item.id === groupID.value));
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

function changeProject(event) {
	if (event.target.value === (project.value?.id || "")) return;
	if (!confirmScopeChange()) {
		event.target.value = project.value?.id || "";
		return;
	}
	const selected = projects.value.find((entry) => entry.id === event.target.value);
	if (selected) selectProject(selected);
	else {
		project.value = null;
		environments.value = [];
		environmentID.value = "";
	}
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
	router.replace({ path: route.path, query, hash: route.hash });
}

watch(
	() => route.hash,
	(hash) => {
		integrationFocusPending.value = hash === "#integration";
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
	busy.value = true;
	try {
		const [identity, groupResult] = await Promise.all([
			axios.get(resolve("/api/v1/me")),
			axios.get(resolve("/api/v1/groups")),
		]);
		user.value = identity.data;
		groups.value = groupResult.data.groups;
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
		if (route.hash === "#environment-settings" && canManage.value) {
			await nextTick();
			openEnvironmentSettings();
		}
	}
});
</script>

<template>
	<AppLayout
		:active-tab="manage ? 'settings' : 'projects'"
		offcanvas-id="projectsOffcanvas"
		:show-sidebar="false"
		:loading="busy ? 1 : 0"
	>
		<main class="container-fluid devlab-workspace overflow-y-auto" :class="{ 'devlab-inbox-workspace': !manage }">
			<RouterLink v-if="manage" to="/settings" class="devlab-back-link"
				><i class="bi bi-arrow-left" aria-hidden="true"></i> {{ t("Workspace settings") }}</RouterLink
			>
			<div class="devlab-page-heading">
				<div>
					<h1>{{ t(manage ? "Projects and environments" : "Inbox") }}</h1>
					<p>
						{{
							t(
								manage
									? "Manage project access, environments and connections."
									: "Inspect captured activity in your selected environment.",
							)
						}}
					</p>
					<p v-if="locale === 'ar'" class="mt-1">
						{{ t("Some settings, errors and legacy pages are available in English only.") }}
					</p>
				</div>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert" dir="auto">{{ t(error) }}</div>
			<template v-if="!manage">
				<div class="devlab-scope-bar" :class="{ 'is-expanded': scopeExpanded || !environment }">
					<div class="devlab-scope-summary">
						<div class="devlab-scope-current">
							<span>{{ t("Current context") }}</span>
							<strong v-if="environment"
								><template v-if="activeGroup"
									><span class="visually-hidden">{{ t("Group") }}: </span
									><bdi dir="auto">{{ activeGroup.name }}</bdi>
									<span class="devlab-scope-divider" aria-hidden="true">/</span> </template
								><span class="visually-hidden">{{ t("Project") }}: </span
								><bdi dir="auto">{{ project.name }}</bdi>
								<span class="devlab-scope-divider" aria-hidden="true">/</span>
								<span class="visually-hidden">{{ t("Environment") }}: </span>
								<bdi dir="auto">{{ environment.name }}</bdi></strong
							>
							<strong v-else>{{ t(project ? "Select an environment" : "Select a project") }}</strong>
						</div>
						<button
							v-if="environment"
							type="button"
							class="btn btn-sm btn-outline-primary"
							:aria-expanded="scopeExpanded"
							aria-controls="inbox-scope-fields"
							@click="scopeExpanded = !scopeExpanded"
						>
							{{ t(scopeExpanded ? "Done" : "Change") }}
						</button>
					</div>
					<div id="inbox-scope-fields" class="devlab-scope-fields">
						<div>
							<label for="inbox-group">{{ t("Group") }}</label
							><select
								id="inbox-group"
								:value="groupID"
								class="form-select"
								:disabled="busy || !groups.length"
								@change="changeGroup"
							>
								<option v-if="!groups.length" value="">{{ t("No groups available") }}</option>
								<option v-for="group in groups" :key="group.id" :value="group.id" dir="auto">
									{{ group.name }}
								</option>
							</select>
						</div>
						<div>
							<label for="inbox-project">{{ t("Project") }}</label
							><select
								id="inbox-project"
								class="form-select"
								:value="project?.id || ''"
								:disabled="busy || !projects.length"
								@change="changeProject"
							>
								<option value="">{{ t("Select a project") }}</option>
								<option v-for="item in projects" :key="item.id" :value="item.id" dir="auto">
									{{ item.name }}
								</option>
							</select>
						</div>
						<div>
							<label for="inbox-environment">{{ t("Environment") }}</label
							><select
								id="inbox-environment"
								:value="environmentID"
								class="form-select"
								:disabled="busy || !environments.length"
								@change="changeEnvironment"
							>
								<option v-if="!environments.length" value="">
									{{ t("No environments available") }}
								</option>
								<option v-else-if="!environmentID" value="">{{ t("Select an environment") }}</option>
								<option v-for="item in environments" :key="item.id" :value="item.id" dir="auto">
									{{ item.name }}
								</option>
							</select>
						</div>
						<RouterLink
							:to="{
								path: '/settings/projects',
								query: { group: groupID, project: project?.id, environment: environmentID },
							}"
							class="devlab-scope-settings"
							>{{ t("Project settings") }} <i class="bi bi-arrow-right" aria-hidden="true"></i
						></RouterLink>
					</div>
				</div>
				<EnvironmentWorkspace
					v-if="environment"
					ref="environmentWorkspace"
					v-model:view="workspaceView"
					:environment="environment"
					:can-delete="canWrite"
					:can-manage-ai="!!user?.admin || openWorkspace"
					:integration-route="integrationRoute"
				/>
				<div v-else-if="!busy" class="devlab-workspace-empty">
					<i class="bi bi-inbox" aria-hidden="true"></i>
					<h2>{{ t(project ? "Select an environment" : "Select a project") }}</h2>
					<p>{{ t("Choose a project and environment to inspect captured activity.") }}</p>
					<RouterLink to="/settings/projects" class="btn btn-outline-primary">{{
						t("Manage projects")
					}}</RouterLink>
				</div>
			</template>
			<div v-else class="row g-3 g-xl-4 devlab-project-layout">
				<div class="col-lg-3">
					<section class="card devlab-project-sidebar" aria-labelledby="project-list-title">
						<div class="card-body">
							<label for="project-group" class="form-label fw-semibold">{{ t("Group") }}</label>
							<select
								id="project-group"
								:value="groupID"
								class="form-select mb-3"
								:disabled="busy || !groups.length"
								@change="changeGroup"
							>
								<option v-if="!groups.length" value="">{{ t("No groups available") }}</option>
								<option v-for="group in groups" :key="group.id" :value="group.id" dir="auto">
									{{ group.name }}
								</option>
							</select>
							<div class="d-flex justify-content-between align-items-center mb-2">
								<h2 id="project-list-title" class="h6 mb-0">{{ t("Projects") }}</h2>
								<span class="devlab-project-count">{{ projects.length }}</span>
							</div>
							<p v-if="!projects.length" class="text-muted small">
								{{ t("No projects have been shared with you in this group.") }}
							</p>
							<div v-else class="list-group devlab-project-list mb-3">
								<button
									v-for="item in projects"
									:key="item.id"
									class="list-group-item list-group-item-action text-start"
									:class="{ active: project?.id === item.id }"
									:aria-pressed="project?.id === item.id"
									:disabled="busy"
									@click="selectProjectFromList(item)"
								>
									<i class="bi bi-folder2" aria-hidden="true"></i
									><bdi dir="auto">{{ item.name }}</bdi>
									<i
										v-if="project?.id === item.id"
										class="bi bi-chevron-right devlab-selection-icon"
										aria-hidden="true"
									></i>
								</button>
							</div>
							<form v-if="user?.admin && groupID" class="d-flex gap-2" @submit.prevent="createProject">
								<label class="visually-hidden" for="new-project">{{ t("New project") }}</label
								><input
									id="new-project"
									v-model="projectName"
									class="form-control"
									maxlength="100"
									:placeholder="t('Project name')"
									dir="auto"
									required
								/><button class="btn btn-outline-primary text-nowrap" :disabled="busy">
									{{ t("Create") }}
								</button>
							</form>
						</div>
					</section>
				</div>
				<div class="col-lg-9">
					<template v-if="project">
						<section class="card devlab-project-overview">
							<div class="card-body">
								<div class="devlab-project-heading">
									<div>
										<h2>
											<bdi dir="auto">{{ project.name }}</bdi>
										</h2>
										<p>{{ t("Captured data and test settings for this project.") }}</p>
										<p v-if="roleLabel" class="mt-1">
											{{ t("Your role: {role}", { role: roleLabel }) }}
										</p>
									</div>
									<div class="devlab-environment-picker">
										<label for="project-environment" class="form-label">{{
											t("Environment")
										}}</label>
										<select
											id="project-environment"
											:value="environmentID"
											class="form-select"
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
									<form
										v-if="canManage"
										class="d-flex gap-2 mt-3"
										@submit.prevent="createEnvironment"
									>
										<label class="visually-hidden" for="new-environment">{{
											t("New environment")
										}}</label
										><input
											id="new-environment"
											v-model="environmentName"
											class="form-control"
											maxlength="100"
											:placeholder="t('Environment name')"
											dir="auto"
											required
										/><button class="btn btn-outline-primary text-nowrap" :disabled="busy">
											{{ t("Add environment") }}
										</button>
									</form>
									<p v-if="!openWorkspace" class="small text-muted mt-2">
										{{ t("Group members need a separate project role.") }}
									</p>
									<ul v-if="!openWorkspace" class="list-group list-group-flush">
										<li
											v-for="member in projectMembers"
											:key="member.issuer + member.subject"
											class="list-group-item d-flex justify-content-between align-items-center gap-2 px-0"
										>
											<span class="text-break"
												><bdi dir="auto">{{ member.subject }}</bdi>
												<span class="text-muted small"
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
											><button
												v-if="canManage"
												class="btn btn-sm btn-outline-danger"
												:disabled="busy"
												@click="revoke(member)"
											>
												{{ t("Remove") }}
											</button>
										</li>
									</ul>
									<form
										v-if="canManage && !openWorkspace"
										class="row g-2 mt-1"
										@submit.prevent="grant"
									>
										<div class="col-md-6">
											<label for="project-member" class="visually-hidden">{{
												t("Group member")
											}}</label
											><select
												id="project-member"
												v-model="memberSubject"
												class="form-select"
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
										<div class="col-md-4">
											<label for="project-role" class="visually-hidden">{{
												t("Project role")
											}}</label
											><select id="project-role" v-model="memberRole" class="form-select">
												<option value="viewer">{{ t("Viewer") }}</option>
												<option value="developer">{{ t("Developer") }}</option>
												<option value="admin">{{ t("Administrator") }}</option>
											</select>
										</div>
										<div class="col-md-2">
											<button class="btn btn-outline-primary w-100" :disabled="busy">
												{{ t("Grant") }}
											</button>
										</div>
									</form>
								</details>
								<details
									v-show="environment"
									id="integration"
									ref="integrationSettings"
									class="devlab-project-access"
								>
									<summary>
										{{ t("Integration") }}
									</summary>
									<p v-if="environment" class="small text-muted mt-3 mb-0">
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
					<div v-else class="card devlab-empty-project">
						<div class="card-body">
							<i class="bi bi-folder2-open" aria-hidden="true"></i>
							<h2>{{ t("Select a project") }}</h2>
							<p>{{ t("Choose a project from the list to open its environments and captured data.") }}</p>
						</div>
					</div>
				</div>
			</div>
		</main>
	</AppLayout>
</template>
