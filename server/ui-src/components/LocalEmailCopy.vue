<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { ChevronDown } from "lucide-vue-next";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
const props = defineProps({
	embedded: { type: Boolean, default: false },
	environment: { type: String, required: true },
	messageId: { type: String, required: true },
});
const emit = defineEmits(["created", "interrupted"]);
const { resolve } = useCommon();
const recipientText = ref("");
const pending = ref(false);
const status = ref("");
let controller = null;
let pendingEnvironment = "";

function reset() {
	if (controller) emit("interrupted", pendingEnvironment);
	controller?.abort();
	controller = null;
	pendingEnvironment = "";
	pending.value = false;
	recipientText.value = "";
	status.value = "";
}

watch(() => [props.environment, props.messageId], reset, { flush: "sync" });
onBeforeUnmount(reset);

async function submit() {
	if (pending.value) return;
	const recipients = recipientText.value
		.split(/\r?\n/)
		.map((item) => item.trim())
		.filter(Boolean);
	if (!recipients.length) {
		status.value = "Enter at least one envelope recipient.";
		return;
	}
	const environment = props.environment;
	const messageId = props.messageId;
	const current = new AbortController();
	controller = current;
	pendingEnvironment = environment;
	pending.value = true;
	status.value = "";
	try {
		const response = await axios.post(
			resolve(
				`/api/v1/environments/${encodeURIComponent(environment)}/messages/${encodeURIComponent(messageId)}/copies`,
			),
			{ recipients },
			{ signal: current.signal },
		);
		if (current.signal.aborted || controller !== current) return;
		if (
			response.status !== 201 ||
			typeof response.data?.id !== "string" ||
			!/^[A-Za-z0-9_-]{1,128}$/.test(response.data.id) ||
			response.data.id === "latest"
		) {
			throw new Error("invalid copy response");
		}
		emit("created", { id: response.data.id, environment, messageId });
	} catch (error) {
		if (current.signal.aborted || controller !== current) return;
		const code = error.response?.status;
		status.value =
			code === 400 || code === 422
				? "Check the envelope recipients and try again."
				: code === 401 || code === 403 || code === 404
					? "This email or your access is no longer available."
					: code === 413
						? "This request or email is too large to copy."
						: code === 409
							? "This email changed before the copy was created. Refresh the inbox and try again."
							: "Could not confirm the copy. Check the inbox before trying again; another attempt creates another copy.";
	} finally {
		if (controller === current) {
			controller = null;
			pendingEnvironment = "";
			pending.value = false;
		}
	}
}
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
			{{ t("Create local copy") }}
			<ChevronDown
				class="size-4 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Create local copy") }}</h4>
				<p id="local-email-copy-disclosure" class="text-xs text-muted-foreground">
					{{
						t(
							"This creates another capture in this environment. The original body, headers and Message-ID remain unchanged and may contain previous recipients or codes.",
						)
					}}
					{{
						t(
							"No email, HTTP callback or Web Push notification is sent. A copy does not satisfy correlation assertions.",
						)
					}}
				</p>
			</component>
			<form
				class="grid gap-3"
				aria-describedby="local-email-copy-disclosure"
				:aria-busy="pending"
				@submit.prevent="submit"
			>
				<div class="grid gap-1.5">
					<Label for="local-email-copy-recipients">{{
						t("New local envelope recipients, one per line")
					}}</Label>
					<Textarea
						id="local-email-copy-recipients"
						v-model="recipientText"
						dir="ltr"
						inputmode="email"
						rows="3"
						maxlength="524288"
						autocomplete="off"
						required
						:disabled="pending"
					/>
				</div>
				<div class="grid gap-2">
					<div>
						<Button type="submit" size="sm" :disabled="pending">
							{{ t(pending ? "Creating copy…" : "Create copy") }}
						</Button>
					</div>
					<p
						v-if="status"
						class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
						role="status"
					>
						{{ t(status) }}
					</p>
				</div>
			</form>
		</div>
	</component>
</template>
