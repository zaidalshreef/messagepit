<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
const props = defineProps({ embedded: { type: Boolean, default: false }, url: { type: String, required: true } });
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
	<component
		:is="embedded ? 'section' : 'details'"
		:class="['devlab-webhook-section', embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card']"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Check a header") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Check a header") }}</h4>
				<p id="webhook-header-check-help" class="text-xs text-muted-foreground">
					{{ t("Header names ignore case. A value matches if any captured value matches exactly.") }}
					{{
						t(
							"Host checks use the recorded request authority when available; older captures may not have it.",
						)
					}}
					{{ t("These headers cannot be checked:") }} <bdi dir="ltr">Authorization</bdi>,
					<bdi dir="ltr">Cookie</bdi>, <bdi dir="ltr">Proxy-Authorization</bdi>.
				</p>
			</component>
			<form class="grid gap-3" @submit.prevent="check">
				<div class="grid gap-1.5">
					<Label for="webhook-header-name">{{ t("Header name") }}</Label>
					<Input
						id="webhook-header-name"
						v-model="name"
						class="font-mono text-xs"
						maxlength="256"
						placeholder="X-Trace-Id"
						autocomplete="off"
						dir="ltr"
						aria-describedby="webhook-header-check-help"
						required
					/>
				</div>
				<div class="flex items-center gap-2">
					<input
						id="webhook-header-compare"
						v-model="compareValue"
						class="size-4 shrink-0 rounded-sm border border-input accent-primary"
						type="checkbox"
					/>
					<Label for="webhook-header-compare">{{ t("Compare an exact value") }}</Label>
				</div>
				<div v-if="compareValue" class="grid gap-1.5">
					<Label for="webhook-header-value">{{ t("Expected header value") }}</Label>
					<Input id="webhook-header-value" v-model="value" maxlength="2048" autocomplete="off" dir="auto" />
				</div>
				<div>
					<Button type="submit" size="sm" :disabled="pending || !name.trim()">
						{{ t(pending ? "Checking…" : "Check header") }}
					</Button>
				</div>
			</form>
			<p
				v-if="result"
				class="rounded-md border px-3 py-2 text-sm"
				:class="result === 'match' ? 'border-border bg-muted/50' : 'border-destructive/40 bg-destructive/10'"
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
