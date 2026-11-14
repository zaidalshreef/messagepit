<script setup>
import { onMounted, ref } from "vue";
import axios from "axios";
import AppLayout from "../components/AppLayout.vue";
import LocalAccounts from "../components/LocalAccounts.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const { resolve } = useCommon();
const localAuth = document.getElementById("app")?.dataset.localAuth === "true";
const user = ref(null);
const error = ref("");
onMounted(async () => {
	if (!localAuth) return;
	try {
		user.value = (await axios.get(resolve("/api/v1/me"))).data;
	} catch {
		error.value = "Unable to load account settings. Refresh and try again.";
	}
});
</script>

<template>
	<AppLayout active-tab="settings" offcanvas-id="accountsOffcanvas" :show-sidebar="false">
		<main class="container-fluid devlab-workspace overflow-y-auto">
			<RouterLink to="/settings" class="devlab-back-link"
				><i class="bi bi-arrow-left" aria-hidden="true"></i> {{ t("Workspace settings") }}</RouterLink
			>
			<div class="devlab-page-heading">
				<h1>{{ t("Accounts") }}</h1>
				<p>{{ t(user?.admin ? "Manage local users and passwords." : "Change your password.") }}</p>
			</div>
			<div v-if="error" class="alert alert-danger" role="alert">{{ t(error) }}</div>
			<p v-else-if="!localAuth" class="text-muted">
				{{ t("Local accounts are not enabled in this workspace.") }}
			</p>
			<LocalAccounts v-else-if="user" :admin="user.admin" />
		</main>
	</AppLayout>
</template>
