<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
const props = defineProps({
	embedded: { type: Boolean, default: false },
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
	<component
		:is="embedded ? 'section' : 'details'"
		:class="embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card'"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Simulate SMS status") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Simulate SMS status") }}</h4>
				<p id="sms-status-disclosure" class="text-xs text-muted-foreground">
					{{
						t(
							"Send simulated status events to an approved receiver. The message ID, account and phone numbers are included; no SMS is sent.",
						)
					}}
				</p>
				<p class="text-xs text-muted-foreground">
					{{
						t(
							"This does not change the capture's status. The configured simulator key signs events when set.",
						)
					}}
				</p>
			</component>
			<form class="grid gap-3" aria-describedby="sms-status-disclosure" @submit.prevent="submit">
				<div class="grid gap-3 sm:grid-cols-2">
					<div class="grid gap-1.5">
						<Label for="sms-status-account">{{ t("Account ID") }}</Label>
						<Input
							id="sms-status-account"
							v-model="account"
							class="font-mono text-xs"
							dir="ltr"
							translate="no"
							maxlength="256"
							autocomplete="off"
							required
							:disabled="pending"
						/>
					</div>
					<div class="grid gap-1.5">
						<Label for="sms-status-scenario">{{ t("Delivery scenario") }}</Label>
						<select
							id="sms-status-scenario"
							v-model="scenario"
							class="flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50"
							:disabled="pending"
						>
							<option v-for="[value, label] in scenarios" :key="value" :value="value">
								{{ t(label) }}
							</option>
						</select>
					</div>
				</div>
				<div class="grid gap-1.5">
					<Label for="sms-status-url">{{ t("Approved receiver URL") }}</Label>
					<Input
						id="sms-status-url"
						v-model="destination"
						dir="ltr"
						type="url"
						maxlength="2048"
						autocomplete="off"
						required
						:disabled="pending"
					/>
				</div>
				<div v-if="hasReceipt" class="grid gap-1.5 sm:max-w-[calc(50%-0.375rem)]">
					<Label for="sms-status-receipt">{{ t("Receipt time (UTC, optional)") }}</Label>
					<Input
						id="sms-status-receipt"
						v-model="receiptTime"
						type="datetime-local"
						dir="ltr"
						min="2000-01-01T00:00"
						max="2099-12-31T23:59"
						step="60"
						:disabled="pending"
						aria-describedby="sms-status-receipt-help"
					/>
					<p id="sms-status-receipt-help" class="text-xs text-muted-foreground">
						{{ t("Use a synthetic UTC time for the delivery receipt sent to your test receiver.") }}
					</p>
				</div>
				<div class="grid gap-2">
					<div>
						<Button type="submit" size="sm" :disabled="pending">
							{{ t(pending ? "Queuing…" : "Queue simulation") }}
						</Button>
					</div>
					<p
						v-if="message"
						class="rounded-md border px-3 py-2 text-sm"
						:class="messageError ? 'border-destructive/40 bg-destructive/10' : 'border-border bg-muted/50'"
						role="status"
					>
						{{ t(message) }}
					</p>
				</div>
			</form>
		</div>
	</component>
</template>
