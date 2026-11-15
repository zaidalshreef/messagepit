<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

const props = defineProps({ url: { type: String, required: true } });
const name = ref("");
const compareValue = ref(false);
const value = ref("");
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

watch([name, compareValue, value], clear);
watch(
	() => props.url,
	() => {
		clear();
		name.value = "";
		compareValue.value = false;
		value.value = "";
	},
);
onBeforeUnmount(clear);

async function check() {
	clear();
	const current = new AbortController();
	controller = current;
	pending.value = true;
	try {
		const request = { name: name.value.trim() };
		if (compareValue.value) request.value = value.value;
		const response = await axios.post(props.url, request, { signal: current.signal });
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
					error.value = "Enter a valid header name and value. Credential headers cannot be checked.";
					break;
				case 422:
					error.value = "The captured headers are not supported for this check.";
					break;
				case 503:
					error.value = "Header check is busy. Try again shortly.";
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
		<summary>{{ t("Check a header") }}</summary>
		<p id="webhook-header-check-help" class="small text-muted mt-2 mb-3">
			{{ t("Header names ignore case. A value matches if any captured value matches exactly.") }}
			{{ t("Host checks use the recorded request authority when available; older captures may not have it.") }}
			{{ t("These headers cannot be checked:") }} <bdi dir="ltr">Authorization</bdi>, <bdi dir="ltr">Cookie</bdi>,
			<bdi dir="ltr">Proxy-Authorization</bdi>.
		</p>
		<form @submit.prevent="check">
			<label class="form-label small" for="webhook-header-name">{{ t("Header name") }}</label>
			<input
				id="webhook-header-name"
				v-model="name"
				class="form-control form-control-sm"
				maxlength="256"
				placeholder="X-Trace-Id"
				autocomplete="off"
				dir="ltr"
				aria-describedby="webhook-header-check-help"
				required
			/>
			<div class="d-flex align-items-center gap-2 mt-3 mb-2">
				<input
					id="webhook-header-compare"
					v-model="compareValue"
					class="form-check-input m-0 flex-shrink-0"
					type="checkbox"
				/>
				<label class="form-check-label small" for="webhook-header-compare">{{
					t("Compare an exact value")
				}}</label>
			</div>
			<template v-if="compareValue">
				<label class="form-label small" for="webhook-header-value">{{ t("Expected header value") }}</label>
				<input
					id="webhook-header-value"
					v-model="value"
					class="form-control form-control-sm mb-2"
					maxlength="2048"
					autocomplete="off"
					dir="auto"
				/>
			</template>
			<button type="submit" class="btn btn-sm btn-outline-primary" :disabled="pending || !name.trim()">
				{{ t(pending ? "Checking…" : "Check header") }}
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
						? "Header matches."
						: result === "missing"
							? "Header is missing."
							: "Header value does not match.",
				)
			}}
		</p>
		<p v-if="error" class="small text-danger-emphasis mt-2 mb-0" role="status">{{ t(error) }}</p>
	</details>
</template>
