<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

const props = defineProps({ url: { type: String, required: true } });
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
	<details class="devlab-webhook-section">
		<summary>{{ t("Replay request") }}</summary>
		<p id="webhook-replay-help" class="small text-muted mt-2 mb-3">
			{{
				t(
					"Send the captured method, content type and body to an approved receiver. The original path and query are not added.",
				)
			}}
		</p>
		<form aria-describedby="webhook-replay-help" @submit.prevent="replay">
			<label class="form-label small" for="webhook-replay-url">{{ t("Approved receiver URL") }}</label>
			<input
				id="webhook-replay-url"
				v-model="destination"
				class="form-control form-control-sm"
				type="url"
				dir="ltr"
				maxlength="2048"
				autocomplete="off"
				:disabled="pending"
				required
			/>
			<div class="form-check mt-3">
				<input
					id="webhook-replay-headers"
					v-model="includeHeaders"
					class="form-check-input"
					type="checkbox"
					:disabled="pending"
					aria-describedby="webhook-replay-headers-help"
				/>
				<label class="form-check-label small" for="webhook-replay-headers">{{
					t("Include captured headers")
				}}</label>
			</div>
			<p id="webhook-replay-headers-help" class="small text-muted mt-1">
				{{
					t("Authorization, cookies and connection headers are excluded. Other headers may contain secrets.")
				}}
			</p>
			<button type="submit" class="btn btn-sm btn-outline-primary" :disabled="pending || !destination">
				{{ t(pending ? "Replaying…" : "Replay request") }}
			</button>
		</form>
		<p v-if="status !== null" class="small mt-2 mb-0" role="status">
			{{ t("Receiver response: HTTP {status}.", { status }) }}
		</p>
		<p v-if="error" class="small text-danger mt-2 mb-0" role="status">{{ t(error) }}</p>
	</details>
</template>
