<script setup>
import { computed } from "vue";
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
</script>

<template>
	<div
		class="devlab-connection-guide small mt-3"
		:lang="locale === 'ar' ? 'en' : undefined"
		:dir="locale === 'ar' ? 'ltr' : undefined"
	>
		<p v-if="openWorkspace">This workspace accepts captures and API requests without credentials.</p>
		<p v-else>Use a credential for this environment to capture and inspect test data.</p>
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
			Capture listeners may use different addresses and ports from the API. Ask your administrator for the
			listener address and TLS settings.
		</p>
		<ul v-if="openWorkspace" class="ps-3">
			<li>For HTTP captures, set <code>X-DevLab-Environment</code> to this environment ID.</li>
			<li>
				For SMTP, configure <code>MP_OPEN_CAPTURE_ENVIRONMENT</code> on the server and restart it. Without a
				configured ID, captures go to the default environment.
			</li>
			<li>For CI, append <code>/messages</code>, <code>/sms</code> or <code>/webhooks</code> to the API base.</li>
		</ul>
		<ul v-else class="ps-3">
			<li>
				<strong>Capture:</strong> use an environment-scoped developer credential. A viewer credential can read
				captures but cannot send them.
			</li>
			<li>
				<strong>SMTP:</strong> use <code>mpt_&lt;credential-id&gt;</code> as the username and the issued
				credential as the password.
			</li>
			<li>
				<strong>HTTP:</strong> SendGrid, OurSMS and webhooks use a bearer credential; Twilio uses the account
				SID from the request path as the Basic Auth username and the credential as the password.
			</li>
			<li>
				<strong>CI:</strong> append <code>/messages</code>, <code>/sms</code> or <code>/webhooks</code> to the
				API base and use a bearer credential. Credentials expire within 24 hours.
			</li>
		</ul>
		<details class="mt-3">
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
		<p v-else-if="!openWorkspace" class="mb-0">Ask a project administrator to issue a service credential.</p>
	</div>
</template>
