<script setup>
import { computed, onMounted, ref } from "vue";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import AuditLog from "../components/AuditLog.vue";
import EnvironmentCredentials from "../components/EnvironmentCredentials.vue";
import EnvironmentRetention from "../components/EnvironmentRetention.vue";
import ProjectInbox from "../components/ProjectInbox.vue";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";

const { resolve } = useCommon();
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

const environment = computed(() => environments.value.find((item) => item.id === environmentID.value));
const membershipRole = computed(
	() =>
		projectMembers.value.find(
			(member) => member.issuer === user.value?.issuer && member.subject === user.value?.subject,
		)?.role,
);
const canManage = computed(() => user.value?.admin || membershipRole.value === "admin");
const canWrite = computed(() => user.value?.admin || ["admin", "developer"].includes(membershipRole.value));
const roleLabel = computed(() => {
	if (openWorkspace) return t("Open workspace");
	if (user.value?.admin) return t("System administrator");
	const role = { admin: "Project administrator", developer: "Developer", viewer: "Viewer" }[membershipRole.value];
	return role ? t(role) : "";
});
const environmentAPI = computed(() => {
	if (!environment.value) return "";
	const apiPath = resolve(`/api/v1/environments/${encodeURIComponent(environment.value.id)}`);
	return new URL(apiPath, window.location.origin).href;
});

function openEnvironmentSettings() {
	if (!environmentSettings.value) return;
	environmentSettings.value.open = true;
	environmentSettings.value.querySelector("summary")?.focus();
	environmentSettings.value.scrollIntoView({ block: "start" });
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

async function selectProject(item) {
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
		environmentID.value = environments.value[0]?.id || "";
	} catch (err) {
		if (project.value?.id === item.id) showError(err);
	} finally {
		busy.value = false;
	}
}

async function createProject() {
	if (!projectName.value.trim() || busy.value) return;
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
	if (!environmentName.value.trim() || busy.value) return;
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
	if (!memberSubject.value || busy.value) return;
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
	busy.value = true;
	try {
		const [identity, groupResult] = await Promise.all([
			axios.get(resolve("/api/v1/me")),
			axios.get(resolve("/api/v1/groups")),
		]);
		user.value = identity.data;
		groups.value = groupResult.data.groups;
		groupID.value = groups.value[0]?.id || "";
		await selectGroup();
		if (projects.value.length === 1) await selectProject(projects.value[0]);
	} catch (err) {
		showError(err);
	} finally {
		busy.value = false;
	}
});
</script>

<template>
	<AppLayout active-tab="projects" offcanvas-id="projectsOffcanvas" :show-sidebar="false" :loading="busy ? 1 : 0">
		<main class="container-fluid devlab-workspace overflow-y-auto">
			<div class="devlab-page-heading">
				<div>
					<h1>{{ t("Projects") }}</h1>
					<p>{{ t("Choose a project and environment to inspect captured activity.") }}</p>
					<p v-if="locale === 'ar'" class="mt-1">
						{{ t("Some settings, errors, sign-in and legacy pages are available in English only.") }}
					</p>
				</div>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert" dir="auto">{{ t(error) }}</div>
			<div class="row g-3 g-xl-4 devlab-project-layout">
				<div class="col-lg-3">
					<section class="card devlab-project-sidebar" aria-labelledby="project-list-title">
						<div class="card-body">
							<label for="project-group" class="form-label fw-semibold">{{ t("Group") }}</label>
							<select
								id="project-group"
								v-model="groupID"
								class="form-select mb-3"
								:disabled="busy || !groups.length"
								@change="selectGroup"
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
									@click="selectProject(item)"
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
										<select id="project-environment" v-model="environmentID" class="form-select">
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
								<details v-if="environment" class="devlab-project-access devlab-connection-guide">
									<summary>
										{{ t("Connect an application or CI") }}
										<span v-if="locale === 'ar'" class="text-muted"
											>({{ t("Available in English") }})</span
										>
									</summary>
									<div
										class="small mt-3"
										:lang="locale === 'ar' ? 'en' : undefined"
										:dir="locale === 'ar' ? 'ltr' : undefined"
									>
										<p v-if="openWorkspace">
											This workspace accepts captures and API requests without credentials.
										</p>
										<p v-else>
											Use a credential for this environment to capture and inspect test data.
										</p>
										<dl>
											<dt>Environment ID</dt>
											<dd>
												<code class="text-break">{{ environment.id }}</code>
											</dd>
											<dt>Environment API base</dt>
											<dd>
												<code class="text-break">{{ environmentAPI }}</code>
											</dd>
										</dl>
										<p>
											Capture listeners may use different addresses and ports from the API. Ask
											your administrator for the listener address and TLS settings.
										</p>
										<ul v-if="openWorkspace" class="ps-3">
											<li>
												For HTTP captures, set <code>X-DevLab-Environment</code> to this
												environment ID.
											</li>
											<li>
												For SMTP, configure <code>MP_OPEN_CAPTURE_ENVIRONMENT</code> on the
												server and restart it. Without a configured ID, captures go to the
												default environment.
											</li>
											<li>
												For CI, append <code>/messages</code>, <code>/sms</code> or
												<code>/webhooks</code> to the API base.
											</li>
										</ul>
										<ul v-else class="ps-3">
											<li>
												<strong>Capture:</strong> use an environment-scoped developer
												credential. A viewer credential can read captures but cannot send them.
											</li>
											<li>
												<strong>SMTP:</strong> use <code>mpt_&lt;credential-id&gt;</code> as the
												username and the issued credential as the password.
											</li>
											<li>
												<strong>HTTP:</strong> SendGrid, OurSMS and webhooks use a bearer
												credential; Twilio uses the account SID from the request path as the
												Basic Auth username and the credential as the password.
											</li>
											<li>
												<strong>CI:</strong> append <code>/messages</code>, <code>/sms</code> or
												<code>/webhooks</code> to the API base and use a bearer credential.
												Credentials expire within 24 hours.
											</li>
										</ul>
										<details class="mt-3">
											<summary>Laravel 11 and Senaei SMTP</summary>
											<div class="mt-2">
												<p>
													Set <code>MAIL_MAILER=smtp</code>, <code>MAIL_HOST</code> and
													<code>MAIL_PORT</code>. When using separate settings, leave
													<code>MAIL_URL</code> unset; a URL overrides them and an empty value
													can fail.
												</p>
												<p>
													In the tested Laravel 11/Symfony 7.3 client,
													<code>MAIL_ENCRYPTION=tls</code> alone does not require TLS. To
													require STARTTLS, trust the listener's certificate and use a URL
													with <code>require_tls=1</code>:
												</p>
												<p v-if="openWorkspace" class="text-break">
													<code>smtp://&lt;host&gt;:&lt;port&gt;?require_tls=1</code>
												</p>
												<p v-else class="text-break">
													<code
														>smtp://mpt_&lt;credential-id&gt;:&lt;url-encoded-credential&gt;@&lt;host&gt;:&lt;port&gt;?require_tls=1</code
													>
												</p>
												<p class="mb-2">
													After changing settings, rebuild Laravel's configuration cache if
													used and restart queue workers. Protect the URL and cached
													configuration when they contain credentials.
												</p>
											</div>
										</details>
										<button
											v-if="canManage && !openWorkspace"
											type="button"
											class="btn btn-sm btn-outline-primary"
											@click="openEnvironmentSettings"
										>
											Manage service credentials
										</button>
										<p v-else-if="!openWorkspace" class="mb-0">
											Ask a project administrator to issue a service credential.
										</p>
									</div>
								</details>
							</div>
						</section>
						<ProjectInbox v-if="environment" :environment="environment" :can-delete="canWrite" />
						<details
							v-if="environment && canManage"
							ref="environmentSettings"
							class="devlab-environment-settings mt-3"
						>
							<summary>
								{{ t("Environment settings") }}
								<span v-if="locale === 'ar'" class="text-muted">({{ t("Available in English") }})</span>
							</summary>
							<div :lang="locale === 'ar' ? 'en' : undefined" :dir="locale === 'ar' ? 'ltr' : undefined">
								<EnvironmentCredentials v-if="!openWorkspace" :environment="environment" />
								<EnvironmentRetention :environment="environment" />
							</div>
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
			<div
				v-if="user?.admin && !openWorkspace"
				:lang="locale === 'ar' ? 'en' : undefined"
				:dir="locale === 'ar' ? 'ltr' : undefined"
			>
				<AuditLog />
			</div>
		</main>
	</AppLayout>
</template>
