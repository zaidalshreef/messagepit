<script setup>
import { onBeforeUnmount, ref } from "vue";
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
	initialRecipient: { type: String, default: "" },
});
const emit = defineEmits(["queued"]);
const { resolve } = useCommon();
const recipient = ref(props.initialRecipient);
const destination = ref("");
const pending = ref(false);
const message = ref("");
const messageError = ref(false);
let controller = null;

async function submit() {
	if (pending.value) return;
	controller = new AbortController();
	const current = controller;
	pending.value = true;
	message.value = "";
	messageError.value = false;
	try {
		const response = await axios.post(
			resolve(
				`/api/v1/environments/${encodeURIComponent(props.environment)}/messages/${encodeURIComponent(props.messageId)}/incoming`,
			),
			{ recipient: recipient.value, callback_url: destination.value },
			{ signal: current.signal },
		);
		if (current.signal.aborted) return;
		if (typeof response.data?.id !== "string" || !response.data.id) throw new Error("invalid response");
		message.value = "Simulation queued. Check callback activity for the receiver's response.";
		emit("queued");
	} catch (error) {
		if (current.signal.aborted) return;
		messageError.value = true;
		message.value =
			error.response?.status === 400
				? "Check the recipient and email contents, then try again."
				: error.response?.status === 403
					? "This receiver is not approved for incoming email in this environment."
					: error.response?.status === 413
						? "This email is too large to simulate."
						: error.response?.status === 503
							? "Incoming email simulation is unavailable. Check the receiver policy and try again."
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
			{{ t("Simulate incoming email") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Simulate incoming email") }}</h4>
				<p id="incoming-email-disclosure" class="text-xs text-muted-foreground">
					{{
						t(
							"Send this email's headers, body and attachments to an approved application receiver. No email is sent.",
						)
					}}
				</p>
			</component>
			<form class="grid gap-3" aria-describedby="incoming-email-disclosure" @submit.prevent="submit">
				<div class="grid gap-3 sm:grid-cols-2">
					<div class="grid gap-1.5">
						<Label for="incoming-email-recipient">{{ t("Original recipient") }}</Label>
						<Input
							id="incoming-email-recipient"
							v-model="recipient"
							dir="ltr"
							inputmode="email"
							maxlength="320"
							autocomplete="off"
							required
							:disabled="pending"
						/>
					</div>
					<div class="grid gap-1.5">
						<Label for="incoming-email-url">{{ t("Approved receiver URL") }}</Label>
						<Input
							id="incoming-email-url"
							v-model="destination"
							dir="ltr"
							type="url"
							maxlength="2048"
							autocomplete="off"
							required
							:disabled="pending"
						/>
					</div>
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
