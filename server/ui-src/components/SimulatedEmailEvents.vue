<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({
	environment: { type: String, required: true },
	messageId: { type: String, required: true },
	initialRecipient: { type: String, default: "" },
});
const emit = defineEmits(["queued"]);
const { resolve } = useCommon();
const recipient = ref(props.initialRecipient);
const destination = ref("");
const eventFormat = ref("array");
const scenario = ref("delivered");
const pending = ref(false);
const message = ref("");
const messageError = ref(false);
let controller = null;
const scenarios = [
	["delivered", "Delivered"],
	["deferred", "Deferred"],
	["bounce", "Bounced"],
	["blocked", "Blocked"],
	["dropped", "Dropped"],
	["open", "Opened"],
	["click", "Clicked"],
	["spamreport", "Spam report"],
	["unsubscribe", "Unsubscribed"],
	["group_unsubscribe", "Group unsubscribed"],
	["group_resubscribe", "Group resubscribed"],
];
const availableScenarios = computed(() =>
	eventFormat.value === "object"
		? scenarios.filter(([value]) => value === "delivered" || value === "bounce")
		: scenarios,
);

function changeFormat() {
	message.value = "";
	if (eventFormat.value === "object" && !["delivered", "bounce"].includes(scenario.value)) {
		scenario.value = "delivered";
	}
}

async function submit() {
	if (pending.value) return;
	controller = new AbortController();
	const current = controller;
	pending.value = true;
	message.value = "";
	messageError.value = false;
	const payload = { recipient: recipient.value, callback_url: destination.value, scenario: scenario.value };
	if (eventFormat.value === "object") payload.event_format = "object";
	try {
		const response = await axios.post(
			resolve(
				`/api/v1/environments/${encodeURIComponent(props.environment)}/messages/${encodeURIComponent(props.messageId)}/simulate-events`,
			),
			payload,
			{ signal: current.signal },
		);
		if (current.signal.aborted) return;
		if (typeof response.data?.id !== "string" || !response.data.id) throw new Error("invalid response");
		message.value = "Simulation queued. Check callback activity for the receiver's response.";
		emit("queued");
	} catch (error) {
		if (current.signal.aborted) return;
		messageError.value = true;
		switch (error.response?.status) {
			case 400:
				message.value = "Check the recipient and scenario, then try again.";
				break;
			case 403:
				message.value = "This receiver is not approved for email events in this environment.";
				break;
			case 409:
				message.value = "This email changed before the simulation was queued. Refresh it and try again.";
				break;
			case 413:
			case 422:
				message.value = "The captured email cannot be used for this simulation.";
				break;
			case 503:
				message.value = "Email event simulation is unavailable. Check the receiver policy and try again.";
				break;
			default:
				message.value = "Could not confirm the simulation. Check callback activity before trying again.";
		}
	} finally {
		if (!current.signal.aborted) pending.value = false;
	}
}

onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<details class="mt-3 mb-3 border-top pt-3">
		<summary class="fw-semibold">{{ t("Simulate email events") }}</summary>
		<p id="email-events-disclosure" class="small text-muted mt-2 mb-3">
			{{
				t(
					"Send simulated events to an approved receiver. The chosen recipient and application event metadata are included; the email body and attachments are not sent automatically.",
				)
			}}
		</p>
		<form class="row g-3" aria-describedby="email-events-disclosure" @submit.prevent="submit">
			<div class="col-md-6">
				<label class="form-label" for="email-events-recipient">{{ t("Recipient for this simulation") }}</label>
				<input
					id="email-events-recipient"
					v-model="recipient"
					class="form-control"
					dir="ltr"
					inputmode="email"
					maxlength="320"
					autocomplete="off"
					required
					:disabled="pending"
				/>
			</div>
			<div class="col-md-6">
				<label class="form-label" for="email-events-format">{{ t("Event format") }}</label>
				<select
					id="email-events-format"
					v-model="eventFormat"
					class="form-select"
					:disabled="pending"
					@change="changeFormat"
				>
					<option value="array">{{ t("Event array") }}</option>
					<option value="object">{{ t("Single event object") }}</option>
				</select>
			</div>
			<div class="col-md-6">
				<label class="form-label" for="email-events-scenario">{{ t("Delivery scenario") }}</label>
				<select
					id="email-events-scenario"
					v-model="scenario"
					class="form-select"
					:aria-describedby="eventFormat === 'object' ? 'email-events-object-disclosure' : undefined"
					:disabled="pending"
				>
					<option v-for="[value, label] in availableScenarios" :key="value" :value="value">
						{{ t(label) }}
					</option>
				</select>
			</div>
			<div
				v-if="eventFormat === 'object'"
				id="email-events-object-disclosure"
				class="col-12 small text-muted"
				role="status"
			>
				{{ t("Only delivery and bounce scenarios are available in single-object format.") }}
				{{
					t(
						"The single-object event is unsigned. It may include the captured sender, subject, one tag and application metadata. This simulation does not change suppression or confirm delivery.",
					)
				}}
			</div>
			<div class="col-12">
				<label class="form-label" for="email-events-url">{{ t("Approved receiver URL") }}</label>
				<input
					id="email-events-url"
					v-model="destination"
					class="form-control"
					dir="ltr"
					type="url"
					maxlength="2048"
					autocomplete="off"
					required
					:disabled="pending"
				/>
			</div>
			<div class="col-12">
				<button class="btn btn-primary btn-sm" :disabled="pending">
					{{ t(pending ? "Queuing…" : "Queue simulation") }}
				</button>
				<p
					v-if="message"
					class="small mt-2 mb-0"
					:class="messageError ? 'text-danger' : 'text-muted'"
					role="status"
				>
					{{ t(message) }}
				</p>
			</div>
		</form>
	</details>
</template>
