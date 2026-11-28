<script setup>
import { computed, ref, watch } from "vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import ReceiverSettings from "./ReceiverSettings.vue";

const props = defineProps({
	environment: { type: Object, required: true },
	openWorkspace: { type: Boolean, default: false },
	canManage: { type: Boolean, default: false },
	canManageReceivers: { type: Boolean, default: false },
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
const emailExample = JSON.stringify(
	{
		from: { email: "sender@example.test" },
		personalizations: [{ to: [{ email: "recipient@example.test" }] }],
		subject: "Test message",
		content: [{ type: "text/plain", value: "Hello from a test." }],
	},
	null,
	2,
);
const smsExample = JSON.stringify({ src: "TEST", dests: ["+15550000001"], body: "Hello from a test." }, null, 2);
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
	<div class="devlab-connection-guide mt-3 text-sm" data-connection-guide="body">
		<p data-connection-guide="framing">
			{{ t("Email and SMS are captured for testing; they are not delivered.") }}
		</p>
		<p v-if="openWorkspace">{{ t("This workspace accepts captures and API requests without credentials.") }}</p>
		<p v-else>
			{{
				t(
					"Use an environment-scoped developer credential to send captures. A viewer credential can read captures but cannot send them.",
				)
			}}
		</p>
		<Button
			v-if="!openWorkspace && canManage"
			type="button"
			variant="outline"
			size="sm"
			@click="$emit('manage-credentials')"
		>
			{{ t("Manage service credentials") }}
		</Button>
		<p v-else-if="!openWorkspace">{{ t("Ask a project administrator to issue a service credential.") }}</p>

		<h3 class="mt-4 text-sm font-semibold tracking-tight">{{ t("Connection details") }}</h3>
		<div v-for="field in connectionFields" :key="field.label" class="devlab-connection-row">
			<label>
				<span>{{ t(field.label) }}</span>
				<Input
					:model-value="field.value"
					:aria-label="t(field.label)"
					class="font-mono text-xs"
					dir="ltr"
					readonly
					spellcheck="false"
					translate="no"
					@click="$event.target.select()"
				/>
			</label>
			<Button
				v-if="canCopy"
				type="button"
				variant="outline"
				size="sm"
				:aria-label="t(field.copyLabel)"
				@click="copy(field.value, field.label)"
			>
				{{ t("Copy") }}
			</Button>
		</div>
		<span class="devlab-copy-feedback text-muted-foreground" role="status">{{ copyFeedbackText }}</span>
		<p v-if="!canCopy" class="text-muted-foreground">
			{{ t("Copy controls require HTTPS or localhost. Select the value to copy it manually.") }}
		</p>
		<p>
			{{
				t(
					"Capture listeners may use different addresses and ports from the API. Ask your administrator for the listener address and TLS settings.",
				)
			}}
		</p>

		<p v-if="openWorkspace">
			{{ t("For HTTP captures, select this environment using the request header:") }}
			<bdi dir="ltr" class="devlab-connection-value"
				><code>X-DevLab-Environment: &lt;environment-id&gt;</code></bdi
			>
		</p>
		<p v-else>
			{{
				t(
					"For the email and SMS JSON examples and webhook capture, send the developer credential as a bearer token:",
				)
			}}
			<bdi dir="ltr" class="devlab-connection-value"
				><code>Authorization: Bearer &lt;developer-credential&gt;</code></bdi
			>
		</p>

		<div class="devlab-connection-methods">
			<section class="devlab-connection-method" role="region" :aria-label="t('Email')">
				<h4>{{ t("Email") }}</h4>
				<details open>
					<summary>{{ t("SMTP") }}</summary>
					<p>{{ t("Use the SMTP listener address and port in your application.") }}</p>
					<p>{{ t("Choose the listener's configured connection mode: plain, STARTTLS or TLS.") }}</p>
					<p>
						{{
							t(
								"Add up to 10 application metadata headers, with names up to 20 characters and values up to 80. For example:",
							)
						}}
						<bdi dir="ltr" class="devlab-connection-value"
							><code>X-PM-Metadata-scenario: test-run</code></bdi
						>
						{{ t("These headers remain in the captured raw email.") }}
					</p>
					<p>
						{{ t("Add an optional tag header to group captured emails:") }}
						<bdi dir="ltr"><code>X-PM-Tag: release-check</code></bdi>
					</p>
					<p v-if="openWorkspace">
						{{
							t(
								"SMTP captures use the server's configured default environment. Ask an administrator to select it.",
							)
						}}
					</p>
					<p v-else>
						{{ t("Use") }} <bdi dir="ltr"><code>mpt_&lt;credential-id&gt;</code></bdi>
						{{ t("as the username and the issued credential as the password.") }}
						{{
							t(
								"If your client requires the same value for both fields, use the full credential for each.",
							)
						}}
					</p>
				</details>
				<details>
					<summary>{{ t("HTTP API") }}</summary>
					<p>
						{{ t("Send JSON to the email listener:") }}
						<bdi dir="ltr">POST <code>/v3/mail/send</code></bdi>
					</p>
					<p>{{ t("Example request body") }}</p>
					<pre dir="ltr"><code>{{ emailExample }}</code></pre>
				</details>
				<details>
					<summary>{{ t("Simulated email events") }}</summary>
					<p>
						{{
							t(
								"An administrator can approve event destinations for this environment. Events are simulated and do not send email.",
							)
						}}
					</p>
					<p>{{ t("Open a captured email and view callback activity to check the outcome.") }}</p>
					<ReceiverSettings v-if="canManageReceivers" :environment="environment.id" kind="email-event" />
				</details>
				<p>
					{{
						t(
							"To test incoming email, an administrator must separately approve your application receiver. Then open a captured email and use the simulation action.",
						)
					}}
				</p>
				<ReceiverSettings v-if="canManageReceivers" :environment="environment.id" kind="incoming-email" />
			</section>

			<section class="devlab-connection-method" role="region" :aria-label="t('SMS')">
				<h4>{{ t("SMS") }}</h4>
				<p>
					{{ t("Send JSON to the SMS listener:") }}
					<bdi dir="ltr">POST <code>/msgs/sms</code></bdi>
				</p>
				<details>
					<summary>{{ t("Example request body") }}</summary>
					<pre dir="ltr"><code>{{ smsExample }}</code></pre>
				</details>
				<p>
					{{
						t(
							"To test incoming SMS, an administrator must separately approve your application receiver. Then use the simulation action in the SMS inbox.",
						)
					}}
				</p>
				<ReceiverSettings v-if="canManageReceivers" :environment="environment.id" kind="incoming-sms" />
				<p class="mt-3">
					{{ t("For simulated status events, send form fields to:") }}
					<bdi dir="ltr">POST <code>/2010-04-01/Accounts/{account-id}/Messages.json</code></bdi
					>.
					{{ t("Include the approved receiver URL as StatusCallback along with the message fields.") }}
				</p>
				<p v-if="openWorkspace">
					{{ t("No credentials are required for this endpoint. Use the environment header shown above.") }}
				</p>
				<p v-else>
					{{
						t(
							"Use HTTP Basic authentication. The username must match the account ID in the path; use an environment-scoped developer credential as the password.",
						)
					}}
				</p>
				<ReceiverSettings v-if="canManageReceivers" :environment="environment.id" kind="sms-status" />
			</section>

			<section class="devlab-connection-method" role="region" :aria-label="t('Webhooks')">
				<h4>{{ t("Webhooks") }}</h4>
				<p>{{ t("Send an HTTP request to any path on the webhook listener to capture it.") }}</p>
				<ReceiverSettings v-if="canManageReceivers" :environment="environment.id" kind="webhook-replay" />
				<p v-else>{{ t("A workspace administrator can approve receivers for webhook replay.") }}</p>
			</section>

			<section class="devlab-connection-method" role="region" :aria-label="t('Read captures')">
				<h4>{{ t("Read captures") }}</h4>
				<p v-if="openWorkspace">
					{{ t("Append") }} <bdi dir="ltr"><code>/messages</code></bdi
					>, <bdi dir="ltr"><code>/sms</code></bdi> {{ t("or") }} <bdi dir="ltr"><code>/webhooks</code></bdi>
					{{ t("to the API base.") }}
				</p>
				<p v-else>
					{{ t("Append") }} <bdi dir="ltr"><code>/messages</code></bdi
					>, <bdi dir="ltr"><code>/sms</code></bdi> {{ t("or") }}
					<bdi dir="ltr"><code>/webhooks</code></bdi>
					{{
						t(
							"to the API base and use a bearer credential. Credentials expire after the selected lifetime.",
						)
					}}
				</p>
			</section>
		</div>
	</div>
</template>
