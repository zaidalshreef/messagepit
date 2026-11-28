<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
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
	<section
		class="devlab-inbox mt-3 rounded-lg border border-border bg-card shadow-xs"
		aria-labelledby="email-address-check-title"
	>
		<div class="grid gap-3 p-4">
			<div class="grid gap-1">
				<h2 id="email-address-check-title" class="text-sm font-semibold tracking-tight">
					{{ t("Check email addresses") }}
				</h2>
				<p id="email-address-check-help" class="text-xs text-muted-foreground">
					{{
						t(
							"Checks email header format locally, including names. It does not contact domains or verify whether a mailbox exists or can receive email.",
						)
					}}
				</p>
			</div>
			<form class="grid gap-3" @submit.prevent="check">
				<div class="grid gap-1.5">
					<Label for="email-address-check-input">{{ t("Email addresses, one per line") }}</Label>
					<Textarea
						id="email-address-check-input"
						v-model="input"
						rows="5"
						maxlength="102400"
						dir="auto"
						autocomplete="off"
						aria-describedby="email-address-check-help"
					/>
					<p class="text-xs text-muted-foreground">
						{{ t("Enter between 1 and 100 addresses, one per line.") }}
					</p>
				</div>
				<div>
					<Button type="submit" size="sm" :disabled="pending || !input.trim()">
						{{ t(pending ? "Checking…" : "Check addresses") }}
					</Button>
				</div>
			</form>
			<p
				v-if="error"
				class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
				role="alert"
			>
				{{ t(error) }}
			</p>
			<div v-if="results.length" class="grid gap-2" role="status" aria-live="polite">
				<h3 class="text-sm font-semibold tracking-tight">{{ t("Format results") }}</h3>
				<ul class="m-0 list-none divide-y divide-border rounded-lg border border-border p-0">
					<li
						v-for="(item, index) in results"
						:key="index"
						class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
					>
						<bdi dir="auto" class="min-w-0 break-words">{{ item.address }}</bdi>
						<strong class="text-xs font-semibold" :class="item.valid ? 'text-primary' : 'text-destructive'">
							{{ t(item.valid ? "Format recognized" : "Format not recognized") }}
						</strong>
					</li>
				</ul>
			</div>
		</div>
	</section>
</template>
