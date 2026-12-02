<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
const props = defineProps({
	embedded: { type: Boolean, default: false },
	environment: { type: String, required: true },
});
const emit = defineEmits(["queued"]);
const { resolve } = useCommon();
const from = ref("");
const to = ref("");
const body = ref("");
const media = ref([]);
let nextMediaId = 0;
const account = ref("AC00000000000000000000000000000000");
const destination = ref("");
const pending = ref(false);
const message = ref("");
const messageError = ref(false);
const bodyLength = computed(() => Array.from(body.value).length);
let controller = null;

function addMedia() {
	media.value.push({ id: nextMediaId++, url: "", contentType: "" });
}

async function submit() {
	if (pending.value || bodyLength.value > 1600 || (!body.value.trim() && media.value.length === 0)) return;
	controller = new AbortController();
	const current = controller;
	pending.value = true;
	message.value = "";
	messageError.value = false;
	try {
		const response = await axios.post(
			resolve(`/api/v1/environments/${encodeURIComponent(props.environment)}/sms/incoming`),
			{
				from: from.value,
				to: to.value,
				body: body.value,
				media: media.value.map((item) => ({ url: item.url, content_type: item.contentType })),
				account_id: account.value,
				callback_url: destination.value,
			},
			{ signal: current.signal },
		);
		if (current.signal.aborted) return;
		if (typeof response.data?.id !== "string" || !response.data.id) throw new Error("invalid response");
		body.value = "";
		media.value = [];
		message.value = "Simulation queued. Check callback activity for the receiver's response.";
		emit("queued", response.data.id);
	} catch (error) {
		if (current.signal.aborted) return;
		messageError.value = true;
		message.value =
			error.response?.status === 400
				? "Check the message details and try again."
				: error.response?.status === 403
					? "This receiver is not approved for incoming SMS in this environment."
					: error.response?.status === 503
						? "Incoming SMS simulation is unavailable. Check the receiver policy and try again."
						: "Could not confirm the simulation. Check the inbox before trying again.";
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
			{{ t("Simulate incoming SMS") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Simulate incoming SMS") }}</h4>
				<p class="text-xs text-muted-foreground">
					{{ t("Send a simulated incoming message to an approved application receiver. No SMS is sent.") }}
				</p>
			</component>
			<form class="grid gap-3" @submit.prevent="submit">
				<div class="grid gap-3 sm:grid-cols-2">
					<div class="grid gap-1.5">
						<Label for="incoming-sms-from">{{ t("Sender") }}</Label>
						<Input
							id="incoming-sms-from"
							v-model="from"
							dir="ltr"
							maxlength="256"
							required
							:disabled="pending"
						/>
					</div>
					<div class="grid gap-1.5">
						<Label for="incoming-sms-to">{{ t("Recipient") }}</Label>
						<Input
							id="incoming-sms-to"
							v-model="to"
							dir="ltr"
							maxlength="256"
							required
							:disabled="pending"
						/>
					</div>
				</div>
				<div class="grid gap-1.5">
					<Label for="incoming-sms-body">{{ t("Message") }}</Label>
					<Textarea
						id="incoming-sms-body"
						v-model="body"
						dir="auto"
						rows="3"
						maxlength="3200"
						:required="media.length === 0"
						:disabled="pending"
						aria-describedby="incoming-sms-length"
					/>
					<p
						id="incoming-sms-length"
						class="text-xs"
						:class="bodyLength > 1600 ? 'text-destructive' : 'text-muted-foreground'"
					>
						{{ t("{count} of 1600 characters", { count: bodyLength }) }}
					</p>
				</div>
				<div class="grid gap-3">
					<p class="text-xs text-muted-foreground">
						{{ t("Media URLs are sent to the receiver. DevLab does not fetch or verify media.") }}
					</p>
					<fieldset
						v-for="(item, index) in media"
						:key="item.id"
						class="m-0 grid min-w-0 gap-3 rounded-md border border-border p-3"
					>
						<legend class="float-none w-auto px-1 text-xs font-medium">
							{{ t("Media {number}", { number: index + 1 }) }}
						</legend>
						<div class="grid gap-3 sm:grid-cols-[minmax(0,7fr)_minmax(0,3fr)_auto] sm:items-end">
							<div class="grid gap-1.5">
								<Label :for="`incoming-media-url-${item.id}`">{{ t("Media URL") }}</Label>
								<Input
									:id="`incoming-media-url-${item.id}`"
									v-model="item.url"
									type="url"
									dir="ltr"
									maxlength="8192"
									required
									:disabled="pending"
									autocomplete="off"
								/>
							</div>
							<div class="grid gap-1.5">
								<Label :for="`incoming-media-type-${item.id}`">{{ t("Content type") }}</Label>
								<Input
									:id="`incoming-media-type-${item.id}`"
									v-model="item.contentType"
									dir="ltr"
									maxlength="255"
									placeholder="image/jpeg"
									required
									:disabled="pending"
								/>
							</div>
							<Button
								type="button"
								variant="outline"
								size="sm"
								:disabled="pending"
								:aria-label="t('Remove media {number}', { number: index + 1 })"
								@click="media.splice(index, 1)"
							>
								{{ t("Remove") }}
							</Button>
						</div>
					</fieldset>
					<div>
						<Button
							type="button"
							variant="outline"
							size="sm"
							:disabled="pending || media.length >= 10"
							@click="addMedia"
						>
							{{ t("Add media URL") }}
						</Button>
					</div>
				</div>
				<div class="grid gap-3 sm:grid-cols-2">
					<div class="grid gap-1.5">
						<Label for="incoming-sms-account">{{ t("Account ID") }}</Label>
						<Input
							id="incoming-sms-account"
							v-model="account"
							class="font-mono text-xs"
							dir="ltr"
							translate="no"
							maxlength="256"
							required
							:disabled="pending"
						/>
					</div>
					<div class="grid gap-1.5">
						<Label for="incoming-sms-url">{{ t("Approved receiver URL") }}</Label>
						<Input
							id="incoming-sms-url"
							v-model="destination"
							dir="ltr"
							type="url"
							maxlength="2048"
							required
							:disabled="pending"
							autocomplete="off"
						/>
					</div>
				</div>
				<div class="grid gap-2">
					<div>
						<Button
							type="submit"
							size="sm"
							:disabled="pending || bodyLength > 1600 || (!body.trim() && media.length === 0)"
						>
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
