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
	initialRecipient: { type: String, default: "" },
});
const emit = defineEmits(["queued"]);
const { resolve } = useCommon();
const recipient = ref(props.initialRecipient);
const destination = ref("");
const testLink = ref("");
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
const objectScenarios = new Set([
	"delivered",
	"bounce",
	"open",
	"click",
	"spamreport",
	"unsubscribe",
	"group_resubscribe",
]);
const availableScenarios = computed(() =>
	eventFormat.value === "object"
		? scenarios
				.filter(([value]) => objectScenarios.has(value))
				.map(([value, label]) => [value, value === "group_resubscribe" ? "Resubscribed" : label])
		: scenarios,
);

function changeFormat() {
	message.value = "";
	if (eventFormat.value === "object" && !objectScenarios.has(scenario.value)) {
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
	if (scenario.value === "click" && testLink.value) payload.link_url = testLink.value;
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
				message.value = "Check the recipient, scenario and test link, then try again.";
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
	<component
		:is="embedded ? 'section' : 'details'"
		:class="embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card'"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Simulate email events") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Simulate email events") }}</h4>
				<p id="email-events-disclosure" class="text-xs text-muted-foreground">
					{{
						t(
							"Send simulated events to an approved receiver. The chosen recipient is included; application event metadata may be included. The email body and attachments are not sent automatically.",
						)
					}}
					{{
						t(
							"Device and location details are simulated. This does not change the suppression list or confirm delivery.",
						)
					}}
				</p>
			</component>
			<form class="grid gap-3" aria-describedby="email-events-disclosure" @submit.prevent="submit">
				<div class="grid gap-3 sm:grid-cols-2">
					<div class="grid gap-1.5">
						<Label for="email-events-recipient">{{ t("Recipient for this simulation") }}</Label>
						<Input
							id="email-events-recipient"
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
						<Label for="email-events-format">{{ t("Event format") }}</Label>
						<select
							id="email-events-format"
							v-model="eventFormat"
							class="flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50"
							:disabled="pending"
							@change="changeFormat"
						>
							<option value="array">{{ t("Event array") }}</option>
							<option value="object">{{ t("Single event object") }}</option>
						</select>
					</div>
					<div class="grid gap-1.5">
						<Label for="email-events-scenario">{{ t("Delivery scenario") }}</Label>
						<select
							id="email-events-scenario"
							v-model="scenario"
							class="flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50"
							:aria-describedby="eventFormat === 'object' ? 'email-events-object-disclosure' : undefined"
							:disabled="pending"
							@change="message = ''"
						>
							<option v-for="[value, label] in availableScenarios" :key="value" :value="value">
								{{ t(label) }}
							</option>
						</select>
					</div>
				</div>
				<div
					v-if="eventFormat === 'object'"
					id="email-events-object-disclosure"
					class="rounded-md border border-border bg-muted/50 px-3 py-2 text-xs text-muted-foreground"
					role="status"
				>
					{{
						t(
							"The single-object event is unsigned. It may include the captured sender, subject, one tag and application metadata.",
						)
					}}
				</div>
				<div v-if="scenario === 'click'" class="grid gap-1.5">
					<Label for="email-events-link">{{ t("Test link (optional)") }}</Label>
					<Input
						id="email-events-link"
						v-model.trim="testLink"
						dir="ltr"
						type="url"
						maxlength="2048"
						placeholder="https://example.com/"
						autocomplete="off"
						aria-describedby="email-events-link-help"
						:disabled="pending"
					/>
					<p id="email-events-link-help" class="text-xs text-muted-foreground">
						{{
							t(
								"Use an HTTP or HTTPS link, or leave blank for a sample. The approved receiver gets the link; DevLab does not open it.",
							)
						}}
					</p>
				</div>
				<div class="grid gap-1.5">
					<Label for="email-events-url">{{ t("Approved receiver URL") }}</Label>
					<Input
						id="email-events-url"
						v-model="destination"
						dir="ltr"
						type="url"
						maxlength="2048"
						autocomplete="off"
						required
						:disabled="pending"
					/>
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
