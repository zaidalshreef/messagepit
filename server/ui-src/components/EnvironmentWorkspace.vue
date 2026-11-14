<script setup>
import { ref, watch } from "vue";
import EnvironmentHTTPMocks from "./EnvironmentHTTPMocks.vue";
import EnvironmentEmailTemplates from "./EnvironmentEmailTemplates.vue";
import EmailAddressCheck from "./EmailAddressCheck.vue";
import ProjectInbox from "./ProjectInbox.vue";
import ScheduledEmails from "./ScheduledEmails.vue";
import { t } from "../stores/locale";

const props = defineProps({
	environment: { type: Object, required: true },
	canDelete: { type: Boolean, default: false },
	canManageAi: { type: Boolean, default: false },
	integrationRoute: { type: Object, required: true },
	view: { type: String, default: "captures" },
});
const emit = defineEmits(["update:view"]);
const templatesOpened = ref(props.view === "templates");
const templateEditor = ref(null);
defineExpose({ confirmScopeChange: () => templateEditor.value?.confirmScopeChange() !== false });
watch(
	() => props.view,
	(view) => {
		if (view === "templates") templatesOpened.value = true;
	},
);
function selectView(view) {
	if (view === "templates") templatesOpened.value = true;
	emit("update:view", view);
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
				@click="selectView('captures')"
			>
				{{ t("Captured data") }}
			</button>
			<button
				type="button"
				:class="{ active: view === 'scheduled' }"
				:aria-pressed="view === 'scheduled'"
				aria-controls="environment-scheduled"
				@click="selectView('scheduled')"
			>
				{{ t("Scheduled emails") }}
			</button>
			<button
				type="button"
				:class="{ active: view === 'mocks' }"
				:aria-pressed="view === 'mocks'"
				aria-controls="environment-mocks"
				@click="selectView('mocks')"
			>
				{{ t("API mocks") }}
			</button>
			<button
				type="button"
				:class="{ active: view === 'templates' }"
				:aria-pressed="view === 'templates'"
				aria-controls="environment-templates"
				@click="selectView('templates')"
			>
				{{ t("Email templates") }}
			</button>
			<button
				type="button"
				:class="{ active: view === 'address-check' }"
				:aria-pressed="view === 'address-check'"
				aria-controls="environment-address-check"
				@click="selectView('address-check')"
			>
				{{ t("Check email addresses") }}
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
		<div v-show="view === 'scheduled'" id="environment-scheduled">
			<ScheduledEmails
				v-if="view === 'scheduled'"
				:key="environment.id"
				:environment="environment.id"
				:can-write="canDelete"
			/>
		</div>
		<div v-show="view === 'mocks'" id="environment-mocks">
			<EnvironmentHTTPMocks
				v-if="view === 'mocks'"
				:key="environment.id"
				:environment="environment"
				:can-write="canDelete"
				:integration-route="integrationRoute"
			/>
		</div>
		<div v-show="view === 'templates'" id="environment-templates">
			<EnvironmentEmailTemplates
				v-if="templatesOpened"
				ref="templateEditor"
				:key="environment.id"
				:environment="environment"
				:can-write="canDelete"
			/>
		</div>
		<div v-show="view === 'address-check'" id="environment-address-check">
			<EmailAddressCheck v-if="view === 'address-check'" :key="environment.id" :environment="environment.id" />
		</div>
	</div>
</template>
