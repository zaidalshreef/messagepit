<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

const props = defineProps({ url: { type: String, required: true } });
const pointer = ref("");
const expected = ref("");
const pending = ref(false);
const result = ref("");
const error = ref("");
let controller = null;

function clear() {
	controller?.abort();
	controller = null;
	pending.value = false;
	result.value = "";
	error.value = "";
}

watch([pointer, expected], clear);
onBeforeUnmount(clear);

async function check() {
	clear();
	const current = new AbortController();
	controller = current;
	pending.value = true;
	try {
		const response = await axios.post(
			props.url,
			{ pointer: pointer.value, expected_json: expected.value },
			{ signal: current.signal },
		);
		const data = response.data;
		if (
			!data ||
			typeof data.matched !== "boolean" ||
			!["match", "mismatch", "missing"].includes(data.reason) ||
			data.matched !== (data.reason === "match")
		) {
			throw new Error("invalid assertion result");
		}
		if (!current.signal.aborted) result.value = data.reason;
	} catch (failure) {
		if (!current.signal.aborted) {
			switch (failure.response?.status) {
				case 400:
					error.value = "Enter a valid JSON pointer and expected JSON value.";
					break;
				case 422:
					error.value = "The captured body is not valid or supported JSON.";
					break;
				case 503:
					error.value = "JSON check is busy. Try again shortly.";
					break;
				default:
					error.value = "Unable to check this webhook. It may no longer be available.";
			}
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
	<details class="devlab-webhook-section devlab-webhook-json-check">
		<summary>{{ t("Check a JSON value") }}</summary>
		<p class="small text-muted mt-2 mb-3">
			{{ t("Compare a value in this captured body. The check does not contact another service.") }}
		</p>
		<form @submit.prevent="check">
			<label class="form-label small" for="webhook-json-pointer">{{ t("JSON pointer") }}</label>
			<input
				id="webhook-json-pointer"
				v-model="pointer"
				class="form-control form-control-sm"
				maxlength="512"
				placeholder="/event/status"
				dir="ltr"
				aria-describedby="webhook-json-pointer-help"
			/>
			<p id="webhook-json-pointer-help" class="small text-muted mt-1 mb-3">
				{{ t("Leave empty to check the whole body.") }} {{ t("Field-name escapes:") }}
				<bdi dir="ltr">~1 = /</bdi>, <bdi dir="ltr">~0 = ~</bdi>.
			</p>
			<label class="form-label small" for="webhook-json-expected">{{ t("Expected JSON value") }}</label>
			<textarea
				id="webhook-json-expected"
				v-model="expected"
				class="form-control form-control-sm"
				rows="2"
				maxlength="8192"
				placeholder='"delivered"'
				dir="auto"
				aria-describedby="webhook-json-expected-help"
			></textarea>
			<p id="webhook-json-expected-help" class="small text-muted mt-1 mb-2">
				{{ t("Use JSON syntax: put text in quotes. Numbers and these values need no quotes:") }}
				<bdi dir="ltr">true, false, null</bdi>.
			</p>
			<button type="submit" class="btn btn-sm btn-outline-primary" :disabled="pending || !expected">
				{{ t(pending ? "Checking…" : "Check value") }}
			</button>
		</form>
		<p
			v-if="result"
			class="small mt-2 mb-0"
			:class="result === 'match' ? 'text-success-emphasis' : 'text-danger-emphasis'"
			role="status"
		>
			{{
				t(
					result === "match"
						? "Value matches."
						: result === "missing"
							? "No value exists at this pointer."
							: "Value does not match.",
				)
			}}
		</p>
		<p v-if="error" class="small text-danger-emphasis mt-2 mb-0" role="status">{{ t(error) }}</p>
	</details>
</template>
