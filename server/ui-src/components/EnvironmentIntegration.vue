<script setup>
import { computed, ref, watch } from "vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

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
const copyFeedback = ref(null);
const copyFeedbackText = computed(() => {
	if (!copyFeedback.value) return "";
	return copyFeedback.value.failed
		? t("Could not copy. Select the value and copy it manually.")
		: t("{field} copied.", { field: t(copyFeedback.value.label) });
});
let copyVersion = 0;

watch(
	() => props.environment.id,
	() => {
		copyVersion++;
		copyFeedback.value = null;
	},
);

async function copy(value, label) {
	const version = ++copyVersion;
	copyFeedback.value = null;
	try {
		await navigator.clipboard.writeText(value);
		if (version === copyVersion) copyFeedback.value = { label, failed: false };
	} catch {
		if (version === copyVersion) copyFeedback.value = { failed: true };
	}
}
</script>

<template>
	<div class="devlab-connection-guide small mt-3">
		<p v-if="openWorkspace">{{ t("This workspace accepts captures and API requests without credentials.") }}</p>
		<p v-else>
			{{
				t(
					"Use an environment-scoped developer credential to send captures. A viewer credential can read captures but cannot send them.",
				)
			}}
		</p>
		<RouterLink
			v-if="!openWorkspace && canManage && credentialsRoute"
			:to="credentialsRoute"
			class="btn btn-sm btn-outline-primary"
		>
			{{ t("Manage service credentials") }}
		</RouterLink>
		<button
			v-else-if="!openWorkspace && canManage"
			type="button"
			class="btn btn-sm btn-outline-primary"
			@click="$emit('manage-credentials')"
		>
			{{ t("Manage service credentials") }}
		</button>
		<p v-else-if="!openWorkspace">{{ t("Ask a project administrator to issue a service credential.") }}</p>

		<h3 class="h6 mt-4">{{ t("Connection details") }}</h3>
		<div v-for="field in connectionFields" :key="field.label" class="devlab-connection-row">
			<label>
				<span>{{ t(field.label) }}</span>
				<input
					:value="field.value"
					:aria-label="t(field.label)"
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
				:aria-label="t(field.copyLabel)"
				@click="copy(field.value, field.label)"
			>
				{{ t("Copy") }}
			</button>
		</div>
		<span class="devlab-copy-feedback text-muted" role="status">{{ copyFeedbackText }}</span>
		<p v-if="!canCopy" class="text-muted">
			{{ t("Copy controls require HTTPS or localhost. Select the value to copy it manually.") }}
		</p>
		<p>
			{{
				t(
					"Capture listeners may use different addresses and ports from the API. Ask your administrator for the listener address and TLS settings.",
				)
			}}
		</p>

		<h3 class="h6 mt-4">{{ t("Email (SMTP)") }}</h3>
		<p v-if="openWorkspace">
			{{ t("For SMTP, configure") }} <bdi dir="ltr"><code>MP_OPEN_CAPTURE_ENVIRONMENT</code></bdi>
			{{ t("on the server and restart it. Without a configured ID, captures go to the default environment.") }}
		</p>
		<p v-else>
			{{ t("Use") }} <bdi dir="ltr"><code>mpt_&lt;credential-id&gt;</code></bdi>
			{{ t("as the username and the issued credential as the password.") }}
		</p>
		<details>
			<summary>{{ t("Laravel 11 and Senaei SMTP") }}</summary>
			<div class="mt-2">
				<p>
					{{ t("Set") }} <bdi dir="ltr"><code>MAIL_MAILER=smtp</code></bdi
					>, <bdi dir="ltr"><code>MAIL_HOST</code></bdi> {{ t("and") }}
					<bdi dir="ltr"><code>MAIL_PORT</code></bdi
					>. {{ t("When using separate settings, leave") }} <bdi dir="ltr"><code>MAIL_URL</code></bdi>
					{{ t("unset; a URL overrides them and an empty value can fail.") }}
				</p>
				<p>
					{{ t("In the tested Laravel 11/Symfony 7.3 client,") }}
					<bdi dir="ltr"><code>MAIL_ENCRYPTION=tls</code></bdi>
					{{
						t(
							"alone does not require TLS. To require STARTTLS, trust the listener's certificate and use a URL with",
						)
					}}
					<bdi dir="ltr"><code>require_tls=1</code></bdi
					>:
				</p>
				<p v-if="openWorkspace" class="text-break">
					<bdi dir="ltr"><code>smtp://&lt;host&gt;:&lt;port&gt;?require_tls=1</code></bdi>
				</p>
				<p v-else class="text-break">
					<bdi dir="ltr"
						><code
							>smtp://mpt_&lt;credential-id&gt;:&lt;url-encoded-credential&gt;@&lt;host&gt;:&lt;port&gt;?require_tls=1</code
						></bdi
					>
				</p>
				<p class="mb-2">
					{{
						t(
							"After changing settings, rebuild Laravel's configuration cache if used and restart queue workers. Protect the URL and cached configuration when they contain credentials.",
						)
					}}
				</p>
			</div>
		</details>

		<h3 class="h6 mt-4">{{ t("HTTP captures") }}</h3>
		<p v-if="openWorkspace">
			{{ t("For HTTP captures, set") }} <bdi dir="ltr"><code>X-DevLab-Environment</code></bdi>
			{{ t("to this environment ID.") }}
		</p>
		<p v-else>
			{{
				t(
					"SendGrid, OurSMS and webhooks use a bearer credential; Twilio uses the account SID from the request path as the Basic Auth username and the credential as the password.",
				)
			}}
		</p>

		<h3 class="h6 mt-4">{{ t("Email (Mailgun)") }}</h3>
		<details>
			<summary>{{ t("Mailgun API setup") }}</summary>
			<div class="mt-2">
				<p>
					{{ t("Send a multipart request to the email API listener at") }}
					<bdi dir="ltr"><code>/v3/&lt;test-domain&gt;/messages</code></bdi
					>.
				</p>
				<p>
					{{ t("For a prebuilt MIME message, send to") }}
					<bdi dir="ltr"><code>/v3/&lt;test-domain&gt;/messages.mime</code></bdi>
					{{ t("with to and message form fields.") }}
				</p>
				<p v-if="openWorkspace">
					{{
						t(
							"Open workspace does not check the Mailgun key. Use a test value if your client requires one.",
						)
					}}
				</p>
				<p v-else>
					{{
						t(
							"Use HTTP Basic authentication with username api and an environment-scoped developer credential as the password.",
						)
					}}
				</p>
				<p>
					{{
						t(
							"Messages are captured without delivery. Templates, scheduling and tracking are not supported.",
						)
					}}
				</p>
				<h4 class="h6 mt-3">{{ t("Compass CMS") }}</h4>
				<p>{{ t("For the inspected Compass mailer, set these application runtime values:") }}</p>
				<ul class="list-unstyled">
					<li>
						<bdi dir="ltr"><code>EMAIL_TRANSPORT=mailgun</code></bdi>
					</li>
					<li>
						<bdi dir="ltr"><code>EMAIL_MAILGUN_HOST=&lt;listener-host&gt;</code></bdi>
					</li>
					<li>
						<bdi dir="ltr"><code>EMAIL_MAILGUN_DOMAIN=&lt;test-domain&gt;</code></bdi>
					</li>
					<li v-if="openWorkspace">
						<bdi dir="ltr"><code>EMAIL_MAILGUN_API_KEY=&lt;test-value&gt;</code></bdi>
					</li>
					<li v-else>
						<bdi dir="ltr"><code>EMAIL_MAILGUN_API_KEY=&lt;developer-credential&gt;</code></bdi>
					</li>
				</ul>
				<p>
					{{
						t(
							"This Compass client uses HTTPS on port 443. Route that host to the email API listener and trust its certificate.",
						)
					}}
				</p>
				<p v-if="openWorkspace">
					{{ t("If the application cannot send an environment header, set") }}
					<bdi dir="ltr"><code>MP_OPEN_CAPTURE_ENVIRONMENT</code></bdi>
					{{ t("to this environment ID on DevLab and restart it.") }}
					{{ t("This default also applies to SMTP and HTTP captures that do not select an environment.") }}
				</p>
			</div>
		</details>

		<h3 class="h6 mt-4">{{ t("Email (Postmark)") }}</h3>
		<details>
			<summary>{{ t("Postmark API setup") }}</summary>
			<div class="mt-2">
				<p>
					{{ t("Send one message to") }} <bdi dir="ltr"><code>/email</code></bdi> {{ t("or a batch to") }}
					<bdi dir="ltr"><code>/email/batch</code></bdi>
					{{ t("on the email API listener.") }}
				</p>
				<p v-if="openWorkspace">
					{{ t("Select this environment with the HTTP capture header or the configured default.") }}
				</p>
				<p v-else>
					{{ t("Set the environment-scoped developer credential in") }}
					<bdi dir="ltr"><code>X-Postmark-Server-Token</code></bdi
					>.
				</p>
				<p>
					{{
						t(
							"Messages are captured locally. Check each batch result for errors; templates and tracking are not supported yet.",
						)
					}}
				</p>
				<p>{{ t("Application metadata is shown with the capture and is not included in the raw email.") }}</p>
			</div>
		</details>

		<h3 class="h6 mt-4">{{ t("SMS (Senaei)") }}</h3>
		<details>
			<summary>{{ t("Senaei SMS setup") }}</summary>
			<div class="mt-2">
				<p>
					{{
						t(
							"For the inspected Senaei QA service, set these application runtime values and restart its workers.",
						)
					}}
				</p>
				<ul class="list-unstyled">
					<li>
						<bdi dir="ltr"><code>SMS_DRIVER=oursms</code></bdi>
					</li>
					<li>
						<bdi dir="ltr"><code>SMS_BASE_URL=&lt;listener-url&gt;/msgs/sms</code></bdi>
					</li>
					<li>
						<bdi dir="ltr"><code>SMS_SRC=&lt;test-sender&gt;</code></bdi>
					</li>
					<li v-if="openWorkspace">
						<bdi dir="ltr"><code>SMS_TOKEN=&lt;optional test value&gt;</code></bdi>
					</li>
					<li v-else>
						<bdi dir="ltr"><code>SMS_TOKEN=&lt;developer credential&gt;</code></bdi>
					</li>
				</ul>
				<p v-if="openWorkspace">
					{{
						t(
							"Open workspace does not check the SMS token. Use a test value if the application requires one.",
						)
					}}
				</p>
				<p v-else>{{ t("Use an environment-scoped developer credential as the SMS token.") }}</p>
				<p v-if="openWorkspace">
					{{ t("If the application cannot send an environment header, set") }}
					<bdi dir="ltr"><code>MP_OPEN_CAPTURE_ENVIRONMENT</code></bdi>
					{{ t("to this environment ID on DevLab and restart it.") }}
					{{ t("This default also applies to SMTP and HTTP captures that do not select an environment.") }}
				</p>
			</div>
		</details>

		<h3 class="h6 mt-4">{{ t("SMS (MIM applications)") }}</h3>
		<details>
			<summary>{{ t("MIM SMS setup") }}</summary>
			<div class="mt-2">
				<p>
					{{
						t(
							"For the inspected MIM SMS clients, set these runtime values, rebuild the Laravel configuration cache if used, and restart workers.",
						)
					}}
				</p>
				<ul class="list-unstyled">
					<li>
						<bdi dir="ltr"><code>SMS_DRIVER=mim</code></bdi>
					</li>
					<li>
						<bdi dir="ltr"><code>SMS_BASE_URL=&lt;listener-url&gt;/msgs/mim</code></bdi>
					</li>
					<li v-if="openWorkspace">
						<bdi dir="ltr"><code>SMS_TOKEN=&lt;optional test value&gt;</code></bdi>
					</li>
					<li v-else>
						<bdi dir="ltr"><code>SMS_TOKEN=&lt;developer credential&gt;</code></bdi>
					</li>
				</ul>
				<p v-if="openWorkspace">
					{{
						t(
							"Open workspace does not check the SMS token. Use a test value if the application requires one.",
						)
					}}
				</p>
				<p v-else>
					{{
						t(
							"Use an environment-scoped developer credential as the SMS token. The client sends it in X-API-Key.",
						)
					}}
				</p>
				<p v-if="openWorkspace">
					{{ t("If the application cannot send an environment header, set") }}
					<bdi dir="ltr"><code>MP_OPEN_CAPTURE_ENVIRONMENT</code></bdi>
					{{ t("to this environment ID on DevLab and restart it.") }}
					{{ t("This default also applies to SMTP and HTTP captures that do not select an environment.") }}
				</p>
				<p>
					{{
						t(
							"The client supplies no sender. DevLab ignores its username and captures messages without sending SMS.",
						)
					}}
				</p>
			</div>
		</details>

		<h3 class="h6 mt-4">{{ t("Read captures in CI") }}</h3>
		<p v-if="openWorkspace" class="mb-0">
			{{ t("Append") }} <bdi dir="ltr"><code>/messages</code></bdi
			>, <bdi dir="ltr"><code>/sms</code></bdi> {{ t("or") }} <bdi dir="ltr"><code>/webhooks</code></bdi>
			{{ t("to the API base.") }}
		</p>
		<p v-else class="mb-0">
			{{ t("Append") }} <bdi dir="ltr"><code>/messages</code></bdi
			>, <bdi dir="ltr"><code>/sms</code></bdi> {{ t("or") }} <bdi dir="ltr"><code>/webhooks</code></bdi>
			{{ t("to the API base and use a bearer credential. Credentials expire within 24 hours.") }}
		</p>
	</div>
</template>
