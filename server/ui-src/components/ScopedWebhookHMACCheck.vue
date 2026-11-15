<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

const props = defineProps({ url: { type: String, required: true } });
const header = ref("");
const prefix = ref("");
const secret = ref("");
const encoding = ref("hex");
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

watch([header, prefix], clear);
watch(encoding, () => {
	clear();
	secret.value = "";
});
watch(
	() => props.url,
	() => {
		clear();
		header.value = "";
		prefix.value = "";
		secret.value = "";
		encoding.value = "hex";
	},
);
onBeforeUnmount(() => {
	clear();
	secret.value = "";
});

async function check() {
	clear();
	const current = new AbortController();
	controller = current;
	pending.value = true;
	const request = {
		header: header.value.trim(),
		prefix: prefix.value,
		secret: secret.value,
		encoding: encoding.value,
	};
	secret.value = "";
	try {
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
					error.value = "Enter a valid signature header, prefix, and test secret.";
					break;
				case 422:
					error.value = "The captured request is not supported for this signature check.";
					break;
				case 503:
					error.value = "Signature check is busy. Try again shortly.";
					break;
				default:
					error.value = "Unable to check this webhook. It may no longer be available.";
			}
		}
	} finally {
		request.secret = "";
		if (controller === current) {
			controller = null;
			pending.value = false;
		}
	}
}
</script>

<template>
	<details class="devlab-webhook-section devlab-webhook-json-check">
		<summary>{{ t("Check a signature") }}</summary>
		<p id="webhook-hmac-help" class="small text-muted mt-2 mb-3">
			{{ t("Check one HMAC-SHA256 signature against the captured body.") }}
			{{ t("The test secret is sent to this workspace, then cleared from this form.") }}
		</p>
		<form @submit.prevent="check">
			<label class="form-label small" for="webhook-hmac-header">{{ t("Signature header") }}</label>
			<input
				id="webhook-hmac-header"
				v-model="header"
				class="form-control form-control-sm mb-2"
				maxlength="256"
				placeholder="X-Signature"
				autocomplete="off"
				dir="ltr"
				aria-describedby="webhook-hmac-help"
				required
			/>
			<label class="form-label small" for="webhook-hmac-encoding">{{ t("Signature encoding") }}</label>
			<select id="webhook-hmac-encoding" v-model="encoding" class="form-select form-select-sm mb-2">
				<option value="hex">{{ t("Hexadecimal") }}</option>
				<option value="base64">{{ t("Base64 (standard, padded)") }}</option>
			</select>
			<label class="form-label small" for="webhook-hmac-prefix">{{ t("Signature prefix (optional)") }}</label>
			<input
				id="webhook-hmac-prefix"
				v-model="prefix"
				class="form-control form-control-sm mb-2"
				maxlength="128"
				placeholder="sha256="
				autocomplete="off"
				dir="ltr"
			/>
			<label class="form-label small" for="webhook-hmac-secret">{{ t("Test secret") }}</label>
			<input
				id="webhook-hmac-secret"
				v-model="secret"
				class="form-control form-control-sm mb-2"
				type="password"
				maxlength="1024"
				autocomplete="off"
				spellcheck="false"
				dir="auto"
				required
				@input="clear"
			/>
			<button
				type="submit"
				class="btn btn-sm btn-outline-primary"
				:disabled="pending || !header.trim() || !secret"
			>
				{{ t(pending ? "Checking…" : "Check signature") }}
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
						? "Signature matches."
						: result === "missing"
							? "Signature header is missing."
							: "Signature does not match.",
				)
			}}
		</p>
		<p v-if="error" class="small text-danger-emphasis mt-2 mb-0" role="status">{{ t(error) }}</p>
	</details>
</template>
