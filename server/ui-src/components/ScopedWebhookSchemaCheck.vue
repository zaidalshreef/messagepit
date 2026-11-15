<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

const props = defineProps({ url: { type: String, required: true } });
const schema = ref("");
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
watch(schema, clear);
watch(
	() => props.url,
	() => {
		clear();
		schema.value = "";
	},
);
onBeforeUnmount(clear);

async function check() {
	clear();
	const current = new AbortController();
	controller = current;
	pending.value = true;
	try {
		const response = await axios.post(props.url, { schema_json: schema.value }, { signal: current.signal });
		const data = response.data;
		if (
			!data ||
			typeof data.matched !== "boolean" ||
			!["match", "mismatch"].includes(data.reason) ||
			data.matched !== (data.reason === "match")
		) {
			throw new Error("invalid assertion result");
		}
		if (!current.signal.aborted) result.value = data.reason;
	} catch (failure) {
		if (!current.signal.aborted) {
			switch (failure.response?.status) {
				case 400:
					error.value = "Enter a valid, supported JSON schema.";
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
		<summary>{{ t("Check a JSON schema") }}</summary>
		<p id="webhook-schema-help" class="small text-muted mt-2 mb-3">
			{{
				t("Check the captured body against supported JSON Schema 2020-12 keywords. References are not fetched.")
			}}
			{{
				t(
					"Supports types, properties, required fields, items, scalar choices, and size and number limits. Patterns, formats, and combinations are unavailable.",
				)
			}}
			{{ t("Captured bodies must be at most 64 KiB.") }}
		</p>
		<form @submit.prevent="check">
			<label class="form-label small" for="webhook-schema">{{ t("JSON schema") }}</label>
			<textarea
				id="webhook-schema"
				v-model="schema"
				class="form-control form-control-sm"
				rows="5"
				maxlength="8192"
				placeholder='{"type":"object","required":["event"]}'
				dir="ltr"
				aria-describedby="webhook-schema-help"
				required
			></textarea>
			<button type="submit" class="btn btn-sm btn-outline-primary mt-2" :disabled="pending || !schema.trim()">
				{{ t(pending ? "Checking…" : "Check schema") }}
			</button>
		</form>
		<p
			v-if="result"
			class="small mt-2 mb-0"
			:class="result === 'match' ? 'text-success-emphasis' : 'text-danger-emphasis'"
			role="status"
		>
			{{ t(result === "match" ? "Body matches the schema." : "Body does not match the schema.") }}
		</p>
		<p v-if="error" class="small text-danger-emphasis mt-2 mb-0" role="status">{{ t(error) }}</p>
	</details>
</template>
