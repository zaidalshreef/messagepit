<script setup>
import { onMounted, ref } from "vue";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import AuditLog from "../components/AuditLog.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const { resolve } = useCommon();
const localAuth = document.getElementById("app")?.dataset.localAuth === "true";
const openWorkspace = document.getElementById("app")?.dataset.openWorkspace === "true";
const mailboxAccess = document.getElementById("app")?.dataset.mailboxAccess !== "false";
const user = ref(null);
const error = ref("");

onMounted(async () => {
	try {
		user.value = (await axios.get(resolve("/api/v1/me"))).data;
	} catch {
		error.value = "Unable to load settings. Refresh and try again.";
	}
});
</script>

<template>
	<AppLayout active-tab="settings" offcanvas-id="settingsOffcanvas" :show-sidebar="false">
		<main class="container-fluid devlab-workspace overflow-y-auto">
			<div class="devlab-workspace-intro">
				<div>
					<h1>{{ t("Workspace settings") }}</h1>
					<p>{{ t("Projects, access and your account in one place.") }}</p>
				</div>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert">{{ t(error) }}</div>
			<div class="devlab-settings-list">
				<RouterLink to="/settings/projects" class="devlab-settings-item"
					><span class="devlab-settings-icon"><i class="bi bi-folder2-open" aria-hidden="true"></i></span
					><span
						><strong>{{ t("Projects and environments") }}</strong
						><small>{{
							t(
								user?.admin || openWorkspace
									? "Create projects and manage environments, access and credentials."
									: "View project access, environments and connections.",
							)
						}}</small></span
					><i class="bi bi-chevron-right devlab-project-arrow" aria-hidden="true"></i
				></RouterLink>
				<RouterLink :to="{ path: '/settings/projects', hash: '#integration' }" class="devlab-settings-item"
					><span class="devlab-settings-icon"><i class="bi bi-plug" aria-hidden="true"></i></span
					><span
						><strong>{{ t("Integration") }}</strong
						><small>{{ t("Connect applications and CI to a project environment.") }}</small></span
					><i class="bi bi-chevron-right devlab-project-arrow" aria-hidden="true"></i
				></RouterLink>
				<RouterLink to="/groups" class="devlab-settings-item"
					><span class="devlab-settings-icon"><i class="bi bi-people" aria-hidden="true"></i></span
					><span
						><strong>{{ t("Groups and members") }}</strong
						><small>{{
							t(
								user?.admin || openWorkspace
									? "Organize projects and manage group membership."
									: "View your groups and their members.",
							)
						}}</small></span
					><i class="bi bi-chevron-right devlab-project-arrow" aria-hidden="true"></i
				></RouterLink>
				<RouterLink v-if="localAuth" to="/settings/accounts" class="devlab-settings-item"
					><span class="devlab-settings-icon"><i class="bi bi-person-gear" aria-hidden="true"></i></span
					><span
						><strong>{{ t("Accounts") }}</strong
						><small>{{
							t(user?.admin ? "Manage local users and passwords." : "Change your password.")
						}}</small></span
					><i class="bi bi-chevron-right devlab-project-arrow" aria-hidden="true"></i
				></RouterLink>
				<RouterLink v-if="user?.admin || openWorkspace" to="/settings/ai" class="devlab-settings-item"
					><span class="devlab-settings-icon"><i class="bi bi-stars" aria-hidden="true"></i></span
					><span
						><strong>{{ t("AI providers") }}</strong
						><small>{{ t("Manage approved AI providers and models.") }}</small></span
					><i class="bi bi-chevron-right devlab-project-arrow" aria-hidden="true"></i
				></RouterLink>
			</div>
			<section v-if="mailboxAccess" class="devlab-instance-section" aria-labelledby="instance-captures-title">
				<h2 id="instance-captures-title">{{ t("Instance-wide captures") }}</h2>
				<p>
					{{
						t(
							openWorkspace
								? "View captures across this open workspace."
								: "View the instance-wide mailboxes available to administrators.",
						)
					}}
				</p>
				<div class="devlab-instance-links">
					<RouterLink to="/mailbox" class="btn btn-outline-primary"
						><i class="bi bi-envelope" aria-hidden="true"></i> {{ t("Email") }}</RouterLink
					>
					<RouterLink to="/sms" class="btn btn-outline-primary"
						><i class="bi bi-chat-left-text" aria-hidden="true"></i> {{ t("SMS") }}</RouterLink
					>
					<RouterLink to="/webhooks" class="btn btn-outline-primary"
						><i class="bi bi-arrow-left-right" aria-hidden="true"></i> {{ t("Webhooks") }}</RouterLink
					>
				</div>
			</section>
			<AuditLog v-if="user?.admin && !openWorkspace" />
		</main>
	</AppLayout>
</template>
