<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({ environment: { type: String, default: "" } });
const { resolve } = useCommon();
const input = ref("");
const results = ref([]);
const error = ref("");
const pending = ref(false);
let controller = null;

function clear() {
	controller?.abort();
	controller = null;
	results.value = [];
	error.value = "";
	pending.value = false;
}

watch(input, clear);
onBeforeUnmount(clear);

async function check() {
	clear();
	const addresses = input.value
		.split(/\r?\n/)
		.map((line) => line.trim())
		.filter(Boolean);
	if (!addresses.length || addresses.length > 100) {
		error.value = "Enter between 1 and 100 addresses, one per line.";
		return;
	}
	const current = new AbortController();
	controller = current;
	pending.value = true;
	const endpoint = props.environment
		? `/api/v1/environments/${encodeURIComponent(props.environment)}/email-address-check`
		: "/api/v1/email-address-check";
	try {
		const response = await axios.post(resolve(endpoint), { addresses }, { signal: current.signal });
		const checked = response.data?.results;
		if (
			!Array.isArray(checked) ||
			checked.length !== addresses.length ||
			checked.some((item) => typeof item !== "boolean")
		) {
			throw new Error("Invalid address check response");
		}
		if (!current.signal.aborted)
			results.value = addresses.map((address, index) => ({ address, valid: checked[index] }));
	} catch (failure) {
		if (!current.signal.aborted) {
			error.value =
				failure.response?.status === 400
					? "Check the address lengths and try again. Each address can be up to 1,024 bytes."
					: "Unable to check addresses. Try again.";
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
	<section class="card devlab-inbox mt-3" aria-labelledby="email-address-check-title">
		<div class="card-body">
			<h2 id="email-address-check-title" class="h5">{{ t("Check email addresses") }}</h2>
			<p id="email-address-check-help" class="small text-muted">
				{{
					t(
						"Checks email header format locally, including names. It does not contact domains or verify whether a mailbox exists or can receive email.",
					)
				}}
			</p>
			<form @submit.prevent="check">
				<label for="email-address-check-input" class="form-label">{{
					t("Email addresses, one per line")
				}}</label>
				<textarea
					id="email-address-check-input"
					v-model="input"
					class="form-control"
					rows="5"
					maxlength="102400"
					dir="auto"
					autocomplete="off"
					aria-describedby="email-address-check-help"
				/>
				<p class="small text-muted mt-1">{{ t("Enter between 1 and 100 addresses, one per line.") }}</p>
				<button type="submit" class="btn btn-primary btn-sm" :disabled="pending || !input.trim()">
					{{ t(pending ? "Checking…" : "Check addresses") }}
				</button>
			</form>
			<p v-if="error" class="text-danger-emphasis mt-3 mb-0" role="alert">{{ t(error) }}</p>
			<div v-if="results.length" class="mt-3" role="status" aria-live="polite">
				<h3 class="h6">{{ t("Format results") }}</h3>
				<ul class="list-group">
					<li
						v-for="(item, index) in results"
						:key="index"
						class="list-group-item d-flex flex-wrap justify-content-between gap-2"
					>
						<bdi dir="auto" class="text-break">{{ item.address }}</bdi>
						<strong :class="item.valid ? 'text-success-emphasis' : 'text-danger-emphasis'">
							{{ t(item.valid ? "Format recognized" : "Format not recognized") }}
						</strong>
					</li>
				</ul>
			</div>
		</div>
	</section>
</template>
