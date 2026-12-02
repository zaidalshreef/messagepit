<script setup>
import { onMounted, ref } from "vue";
import axios from "axios";
import { ArrowLeft } from "lucide-vue-next";
import AppLayout from "../components/AppLayout.vue";
import AccountSecurity from "../components/AccountSecurity.vue";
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
		<main class="devlab-workspace overflow-y-auto px-3 py-4 md:px-6">
			<RouterLink to="/settings" class="devlab-back-link"
				><ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
				{{ t("Workspace settings") }}</RouterLink
			>
			<div class="devlab-page-heading">
				<h1>{{ t("Accounts") }}</h1>
				<p>{{ t(user?.admin ? "Manage local users and passwords." : "Change your password.") }}</p>
			</div>
			<div
				v-if="error"
				class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				{{ t(error) }}
			</div>
			<p v-else-if="!localAuth" class="text-sm text-muted-foreground">
				{{ t("Local accounts are not enabled in this workspace.") }}
			</p>
			<template v-else-if="user">
				<LocalAccounts :admin="user.admin" />
				<AccountSecurity />
			</template>
		</main>
	</AppLayout>
</template>
