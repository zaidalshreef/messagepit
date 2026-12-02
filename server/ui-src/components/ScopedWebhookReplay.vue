<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
const props = defineProps({ embedded: { type: Boolean, default: false }, url: { type: String, required: true } });
const destination = ref("");
const includeHeaders = ref(false);
const pending = ref(false);
const status = ref(null);
const error = ref("");
let controller = null;

function clear() {
	controller?.abort();
	controller = null;
	pending.value = false;
	status.value = null;
	error.value = "";
}

watch(
	() => props.url,
	() => {
		clear();
		destination.value = "";
		includeHeaders.value = false;
	},
);
onBeforeUnmount(clear);

async function replay() {
	if (pending.value) return;
	const current = new AbortController();
	controller = current;
	pending.value = true;
	status.value = null;
	error.value = "";
	try {
		const response = await axios.post(
			props.url,
			{ url: destination.value, include_headers: includeHeaders.value },
			{ signal: current.signal },
		);
		if (!Number.isInteger(response.data?.status) || response.data.status < 100 || response.data.status > 599)
			throw new Error("invalid response");
		if (!current.signal.aborted) status.value = response.data.status;
	} catch (failure) {
		if (!current.signal.aborted) {
			error.value =
				failure.response?.status === 403
					? "This receiver is not approved for webhook replay in this environment."
					: failure.response?.status === 413 || failure.response?.status === 422
						? "This captured request cannot be replayed."
						: "Could not confirm the replay. Check the receiver before trying again.";
		}
	} finally {
		if (controller === current) {
			controller = null;
			pending.value = false;
		}
	}
}
</script>

<template>
	<component
		:is="embedded ? 'section' : 'details'"
		:class="['devlab-webhook-section', embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card']"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Replay request") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Replay request") }}</h4>
				<p id="webhook-replay-help" class="text-xs text-muted-foreground">
					{{
						t(
							"Send the captured method, content type and body to an approved receiver. The original path and query are not added.",
						)
					}}
				</p>
			</component>
			<form class="grid gap-3" aria-describedby="webhook-replay-help" @submit.prevent="replay">
				<div class="grid gap-1.5">
					<Label for="webhook-replay-url">{{ t("Approved receiver URL") }}</Label>
					<Input
						id="webhook-replay-url"
						v-model="destination"
						type="url"
						dir="ltr"
						maxlength="2048"
						autocomplete="off"
						:disabled="pending"
						required
					/>
				</div>
				<div class="grid gap-1.5">
					<div class="flex items-center gap-2">
						<input
							id="webhook-replay-headers"
							v-model="includeHeaders"
							class="size-4 shrink-0 rounded-sm border border-input accent-primary"
							type="checkbox"
							:disabled="pending"
							aria-describedby="webhook-replay-headers-help"
						/>
						<Label for="webhook-replay-headers">{{ t("Include captured headers") }}</Label>
					</div>
					<p id="webhook-replay-headers-help" class="text-xs text-muted-foreground">
						{{
							t(
								"Authorization, cookies and connection headers are excluded. Other headers may contain secrets.",
							)
						}}
					</p>
				</div>
				<div>
					<Button type="submit" size="sm" :disabled="pending || !destination">
						{{ t(pending ? "Replaying…" : "Replay request") }}
					</Button>
				</div>
			</form>
			<p
				v-if="status !== null"
				class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
				role="status"
			>
				{{ t("Receiver response: HTTP {status}.", { status }) }}
			</p>
			<p
				v-if="error"
				class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="status"
			>
				{{ t(error) }}
			</p>
		</div>
	</component>
</template>
