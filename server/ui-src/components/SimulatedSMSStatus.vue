<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({
	environment: { type: String, required: true },
	messageId: { type: String, required: true },
	initialAccount: { type: String, default: "" },
});
const emit = defineEmits(["queued"]);
const { resolve } = useCommon();
const account = ref(props.initialAccount);
const destination = ref("");
const scenario = ref("delivered");
const receiptTime = ref("");
const hasReceipt = computed(() => ["delivered", "unreachable", "unknown", "landline"].includes(scenario.value));
const pending = ref(false);
const message = ref("");
const messageError = ref(false);
let controller = null;
const scenarios = [
	["delivered", "Delivered"],
	["failed", "Failed"],
	["unreachable", "Unreachable handset"],
	["unknown", "Unknown handset"],
	["landline", "Landline or unreachable carrier"],
	["sent", "Sent without delivery confirmation"],
];

async function submit() {
	if (pending.value) return;
	controller = new AbortController();
	const current = controller;
	pending.value = true;
	message.value = "";
	messageError.value = false;
	try {
		const payload = { account_id: account.value, callback_url: destination.value, scenario: scenario.value };
		if (hasReceipt.value && receiptTime.value) payload.receipt_time_utc = receiptTime.value;
		const response = await axios.post(
			resolve(
				`/api/v1/environments/${encodeURIComponent(props.environment)}/sms/${encodeURIComponent(props.messageId)}/simulate-status`,
			),
			payload,
			{ signal: current.signal },
		);
		if (current.signal.aborted) return;
		if (response.data?.id !== props.messageId) throw new Error("invalid response");
		message.value = "Simulation queued. Check callback activity for the receiver's response.";
		emit("queued");
	} catch (error) {
		if (current.signal.aborted) return;
		messageError.value = true;
		message.value =
			error.response?.status === 400
				? "Check the account, scenario and receipt time, then try again."
				: error.response?.status === 403
					? "This receiver is not approved for SMS status events in this environment."
					: error.response?.status === 409
						? "A callback is already in progress for this message. Check activity and try again when it finishes."
						: error.response?.status === 503
							? "SMS status simulation is unavailable. Check the receiver policy and try again."
							: "Could not confirm the simulation. Check callback activity before trying again.";
	} finally {
		if (!current.signal.aborted) pending.value = false;
	}
}

onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<details class="mt-3 mb-3 border-top pt-3">
		<summary class="fw-semibold">{{ t("Simulate SMS status") }}</summary>
		<p id="sms-status-disclosure" class="small text-muted mt-2 mb-3">
			{{
				t(
					"Send simulated status events to an approved receiver. The message ID, account and phone numbers are included; no SMS is sent.",
				)
			}}
		</p>
		<p class="small text-muted">
			{{ t("This does not change the capture's status. The configured simulator key signs events when set.") }}
		</p>
		<form class="row g-3" aria-describedby="sms-status-disclosure" @submit.prevent="submit">
			<div class="col-md-6">
				<label class="form-label" for="sms-status-account">{{ t("Account ID") }}</label>
				<input
					id="sms-status-account"
					v-model="account"
					class="form-control"
					dir="ltr"
					maxlength="256"
					autocomplete="off"
					required
					:disabled="pending"
				/>
			</div>
			<div class="col-md-6">
				<label class="form-label" for="sms-status-scenario">{{ t("Delivery scenario") }}</label>
				<select id="sms-status-scenario" v-model="scenario" class="form-select" :disabled="pending">
					<option v-for="[value, label] in scenarios" :key="value" :value="value">{{ t(label) }}</option>
				</select>
			</div>
			<div class="col-12">
				<label class="form-label" for="sms-status-url">{{ t("Approved receiver URL") }}</label>
				<input
					id="sms-status-url"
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
			<div v-if="hasReceipt" class="col-12 col-md-6">
				<label class="form-label" for="sms-status-receipt">{{ t("Receipt time (UTC, optional)") }}</label>
				<input
					id="sms-status-receipt"
					v-model="receiptTime"
					class="form-control"
					type="datetime-local"
					dir="ltr"
					min="2000-01-01T00:00"
					max="2099-12-31T23:59"
					step="60"
					:disabled="pending"
					aria-describedby="sms-status-receipt-help"
				/>
				<div id="sms-status-receipt-help" class="form-text">
					{{ t("Use a synthetic UTC time for the delivery receipt sent to your test receiver.") }}
				</div>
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
