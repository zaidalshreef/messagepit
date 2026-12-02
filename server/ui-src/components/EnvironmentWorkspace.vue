<script setup>
import { computed, ref, watch } from "vue";
import { ArrowLeft } from "lucide-vue-next";
import EnvironmentHTTPMocks from "./EnvironmentHTTPMocks.vue";
import APICollections from "./APICollections.vue";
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
	channel: { type: String, default: "email" },
});
defineEmits(["update:view"]);
/** Rail pages are inbox-only; tool surfaces open from Settings without a tab strip. */
const toolViews = new Set(["scheduled", "mocks", "api-collections", "templates", "address-check"]);
const showInbox = computed(() => !toolViews.has(props.view));
const inboxBackLabel = computed(() =>
	t(
		{
			email: "Back to Email",
			sms: "Back to SMS",
			webhooks: "Back to Webhooks",
			runs: "Back to Test run",
		}[props.channel] || "Back to Email",
	),
);
const inboxBackLink = computed(() => ({ path: "/projects", query: { channel: props.channel } }));
const templatesOpened = ref(props.view === "templates");
const templateEditor = ref(null);
defineExpose({ confirmScopeChange: () => templateEditor.value?.confirmScopeChange() !== false });
watch(
	() => props.view,
	(view) => {
		if (view === "templates") templatesOpened.value = true;
	},
);
</script>

<template>
	<div class="devlab-channel-workspace" :data-channel-page="channel" :data-workspace-view="view">
		<ProjectInbox
			v-if="showInbox"
			id="environment-captures"
			class="devlab-channel-inbox"
			:environment="environment"
			:can-delete="canDelete"
			:can-manage-ai="canManageAi"
			:integration-route="integrationRoute"
			:channel="channel"
		/>
		<div v-else-if="view === 'scheduled'" id="environment-scheduled" class="devlab-channel-tool">
			<RouterLink :to="inboxBackLink" class="devlab-back-link mb-3">
				<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
				{{ inboxBackLabel }}
			</RouterLink>
			<ScheduledEmails :key="environment.id" :environment="environment.id" :can-write="canDelete" />
		</div>
		<div v-else-if="view === 'mocks'" id="environment-mocks" class="devlab-channel-tool">
			<RouterLink :to="inboxBackLink" class="devlab-back-link mb-3">
				<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
				{{ inboxBackLabel }}
			</RouterLink>
			<EnvironmentHTTPMocks
				:key="environment.id"
				:environment="environment"
				:can-write="canDelete"
				:integration-route="integrationRoute"
			/>
		</div>
		<div v-else-if="view === 'api-collections'" id="environment-api-collections" class="devlab-channel-tool">
			<RouterLink :to="inboxBackLink" class="devlab-back-link mb-3">
				<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
				{{ inboxBackLabel }}
			</RouterLink>
			<APICollections :key="environment.id" :project-id="environment.project_id" :can-write="canDelete" />
		</div>
		<div v-else-if="view === 'templates'" id="environment-templates" class="devlab-channel-tool">
			<RouterLink :to="inboxBackLink" class="devlab-back-link mb-3">
				<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
				{{ inboxBackLabel }}
			</RouterLink>
			<EnvironmentEmailTemplates
				v-if="templatesOpened"
				ref="templateEditor"
				:key="environment.id"
				:environment="environment"
				:can-write="canDelete"
			/>
		</div>
		<div v-else-if="view === 'address-check'" id="environment-address-check" class="devlab-channel-tool">
			<RouterLink :to="inboxBackLink" class="devlab-back-link mb-3">
				<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
				{{ inboxBackLabel }}
			</RouterLink>
			<EmailAddressCheck :key="environment.id" :environment="environment.id" />
		</div>
	</div>
</template>
