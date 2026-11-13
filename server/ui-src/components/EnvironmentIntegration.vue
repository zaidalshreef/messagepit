<script setup>
import { computed, ref, watch } from "vue";
import { useCommon } from "../composables/useCommon";
import { locale } from "../stores/locale";

const props = defineProps({
	environment: { type: Object, required: true },
	openWorkspace: { type: Boolean, default: false },
	canManage: { type: Boolean, default: false },
	credentialsRoute: { type: Object, default: null },
});
defineEmits(["manage-credentials"]);
const { resolve } = useCommon();
const environmentAPI = computed(() => {
	const apiPath = resolve(`/api/v1/environments/${encodeURIComponent(props.environment.id)}`);
	return new URL(apiPath, window.location.origin).href;
});
const connectionFields = computed(() => [
	{ label: "Environment ID", copyLabel: "Copy environment ID", value: props.environment.id },
	{ label: "Environment API base", copyLabel: "Copy environment API base", value: environmentAPI.value },
]);
const canCopy = typeof navigator.clipboard?.writeText === "function";
const copyFeedback = ref("");
let copyVersion = 0;

watch(
	() => props.environment.id,
	() => {
		copyVersion++;
		copyFeedback.value = "";
	},
);

async function copy(value, label) {
	const version = ++copyVersion;
	copyFeedback.value = "";
	try {
		await navigator.clipboard.writeText(value);
		if (version === copyVersion) copyFeedback.value = `${label} copied.`;
	} catch {
		if (version === copyVersion) copyFeedback.value = "Could not copy. Select the value and copy it manually.";
	}
}
</script>

<template>
	<div
		class="devlab-connection-guide small mt-3"
		:lang="locale === 'ar' ? 'en' : undefined"
		:dir="locale === 'ar' ? 'ltr' : undefined"
	>
		<p v-if="openWorkspace">This workspace accepts captures and API requests without credentials.</p>
		<p v-else>
			Use an environment-scoped developer credential to send captures. A viewer credential can read captures but
			cannot send them.
		</p>
		<RouterLink
			v-if="!openWorkspace && canManage && credentialsRoute"
			:to="credentialsRoute"
			class="btn btn-sm btn-outline-primary"
		>
			Manage service credentials
		</RouterLink>
		<button
			v-else-if="!openWorkspace && canManage"
			type="button"
			class="btn btn-sm btn-outline-primary"
			@click="$emit('manage-credentials')"
		>
			Manage service credentials
		</button>
		<p v-else-if="!openWorkspace">Ask a project administrator to issue a service credential.</p>

		<h3 class="h6 mt-4">Connection details</h3>
		<div v-for="field in connectionFields" :key="field.label" class="devlab-connection-row">
			<label>
				<span>{{ field.label }}</span>
				<input
					:value="field.value"
					:aria-label="field.label"
					class="form-control form-control-sm"
					dir="ltr"
					readonly
					spellcheck="false"
					translate="no"
					@click="$event.target.select()"
				/>
			</label>
			<button
				v-if="canCopy"
				type="button"
				class="btn btn-sm btn-outline-secondary"
				:aria-label="field.copyLabel"
				@click="copy(field.value, field.label)"
			>
				Copy
			</button>
		</div>
		<span class="devlab-copy-feedback text-muted" role="status">{{ copyFeedback }}</span>
		<p v-if="!canCopy" class="text-muted">
			Copy controls require HTTPS or localhost. Select the value to copy it manually.
		</p>
		<p>
			Capture listeners may use different addresses and ports from the API. Ask your administrator for the
			listener address and TLS settings.
		</p>
		<h3 class="h6 mt-4">Email (SMTP)</h3>
		<p v-if="openWorkspace">
			For SMTP, configure <code>MP_OPEN_CAPTURE_ENVIRONMENT</code> on the server and restart it. Without a
			configured ID, captures go to the default environment.
		</p>
		<p v-else>
			Use <code>mpt_&lt;credential-id&gt;</code> as the username and the issued credential as the password.
		</p>
		<details>
			<summary>Laravel 11 and Senaei SMTP</summary>
			<div class="mt-2">
				<p>
					Set <code>MAIL_MAILER=smtp</code>, <code>MAIL_HOST</code> and <code>MAIL_PORT</code>. When using
					separate settings, leave <code>MAIL_URL</code> unset; a URL overrides them and an empty value can
					fail.
				</p>
				<p>
					In the tested Laravel 11/Symfony 7.3 client,
					<code>MAIL_ENCRYPTION=tls</code> alone does not require TLS. To require STARTTLS, trust the
					listener's certificate and use a URL with <code>require_tls=1</code>:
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
					After changing settings, rebuild Laravel's configuration cache if used and restart queue workers.
					Protect the URL and cached configuration when they contain credentials.
				</p>
			</div>
		</details>
		<h3 class="h6 mt-4">HTTP captures</h3>
		<p v-if="openWorkspace">For HTTP captures, set <code>X-DevLab-Environment</code> to this environment ID.</p>
		<p v-else>
			SendGrid, OurSMS and webhooks use a bearer credential; Twilio uses the account SID from the request path as
			the Basic Auth username and the credential as the password.
		</p>
		<h3 class="h6 mt-4">Read captures in CI</h3>
		<p v-if="openWorkspace" class="mb-0">
			Append <code>/messages</code>, <code>/sms</code> or <code>/webhooks</code> to the API base.
		</p>
		<p v-else class="mb-0">
			Append <code>/messages</code>, <code>/sms</code> or <code>/webhooks</code> to the API base and use a bearer
			credential. Credentials expire within 24 hours.
		</p>
	</div>
</template>
