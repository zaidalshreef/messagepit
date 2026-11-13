<script setup>
import EnvironmentHTTPMocks from "./EnvironmentHTTPMocks.vue";
import ProjectInbox from "./ProjectInbox.vue";
import { t } from "../stores/locale";

defineProps({
	environment: { type: Object, required: true },
	canDelete: { type: Boolean, default: false },
	canManageAi: { type: Boolean, default: false },
	integrationRoute: { type: Object, required: true },
	view: { type: String, default: "captures" },
});
defineEmits(["update:view"]);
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
				:class="{ active: view === 'mocks' }"
				:aria-pressed="view === 'mocks'"
				aria-controls="environment-mocks"
				@click="$emit('update:view', 'mocks')"
			>
				{{ t("API mocks") }}
			</button>
		</div>
		<ProjectInbox
			v-show="view === 'captures'"
			id="environment-captures"
			:environment="environment"
			:can-delete="canDelete"
			:can-manage-ai="canManageAi"
			:integration-route="integrationRoute"
		/>
		<div v-show="view === 'mocks'" id="environment-mocks">
			<EnvironmentHTTPMocks
				v-if="view === 'mocks'"
				:key="environment.id"
				:environment="environment"
				:can-write="canDelete"
				:integration-route="integrationRoute"
			/>
		</div>
	</div>
</template>
