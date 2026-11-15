<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({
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
	<details class="mt-3 mb-3 border-top pt-3">
		<summary class="fw-semibold">{{ t("Create local copy") }}</summary>
		<p id="local-email-copy-disclosure" class="small text-muted mt-2 mb-3">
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
		<form aria-describedby="local-email-copy-disclosure" :aria-busy="pending" @submit.prevent="submit">
			<label class="form-label" for="local-email-copy-recipients">{{
				t("New local envelope recipients, one per line")
			}}</label>
			<textarea
				id="local-email-copy-recipients"
				v-model="recipientText"
				class="form-control"
				dir="ltr"
				inputmode="email"
				rows="3"
				maxlength="524288"
				autocomplete="off"
				required
				:disabled="pending"
			></textarea>
			<button class="btn btn-primary btn-sm mt-2" :disabled="pending">
				{{ t(pending ? "Creating copy…" : "Create copy") }}
			</button>
			<p v-if="status" class="small text-danger mt-2 mb-0" role="status">{{ t(status) }}</p>
		</form>
	</details>
</template>
