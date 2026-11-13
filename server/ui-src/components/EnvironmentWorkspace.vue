<script setup>
import { nextTick, ref } from "vue";
import EnvironmentIntegration from "./EnvironmentIntegration.vue";
import ProjectInbox from "./ProjectInbox.vue";
import { locale, t } from "../stores/locale";

defineProps({
	environment: { type: Object, required: true },
	canDelete: { type: Boolean, default: false },
	canManageAi: { type: Boolean, default: false },
	openWorkspace: { type: Boolean, default: false },
	canManage: { type: Boolean, default: false },
	credentialsRoute: { type: Object, default: null },
	view: { type: String, default: "captures" },
});
const emit = defineEmits(["update:view"]);
const integrationTitle = ref(null);

async function showIntegration() {
	emit("update:view", "integration");
	await nextTick();
	integrationTitle.value?.focus();
}
</script>

<template>
	<div>
		<div class="devlab-workspace-tabs" role="group" :aria-label="t('Environment workspace')">
			<button
				type="button"
				:class="{ active: view === 'captures' }"
				:aria-pressed="view === 'captures'"
				aria-controls="environment-captures"
				@click="$emit('update:view', 'captures')"
			>
				{{ t("Captured data") }}
			</button>
			<button
				type="button"
				:class="{ active: view === 'integration' }"
				:aria-pressed="view === 'integration'"
				aria-controls="environment-integration"
				@click="$emit('update:view', 'integration')"
			>
				{{ t("Integration") }}
			</button>
		</div>
		<ProjectInbox
			v-show="view === 'captures'"
			id="environment-captures"
			:environment="environment"
			:can-delete="canDelete"
			:can-manage-ai="canManageAi"
			@show-integration="showIntegration"
		/>
		<section
			v-show="view === 'integration'"
			id="environment-integration"
			class="card devlab-inbox mt-3"
			aria-labelledby="integration-title"
		>
			<div class="card-body">
				<h2 id="integration-title" ref="integrationTitle" class="h5 mb-1" tabindex="-1">
					{{ t("Connect an application or CI") }}
				</h2>
				<p class="small text-muted mb-0">
					{{ t("Connection instructions for") }} <bdi dir="auto">{{ environment.name }}</bdi
					>.
					<span v-if="locale === 'ar'">{{ t("Available in English") }}.</span>
				</p>
				<EnvironmentIntegration
					:environment="environment"
					:open-workspace="openWorkspace"
					:can-manage="canManage"
					:credentials-route="credentialsRoute"
				/>
			</div>
		</section>
	</div>
</template>
