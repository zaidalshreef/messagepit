<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
const props = defineProps({ embedded: { type: Boolean, default: false }, url: { type: String, required: true } });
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
	<component
		:is="embedded ? 'section' : 'details'"
		:class="['devlab-webhook-section', embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card']"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Check a JSON schema") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Check a JSON schema") }}</h4>
				<p id="webhook-schema-help" class="text-xs text-muted-foreground">
					{{
						t(
							"Check the captured body against supported JSON Schema 2020-12 keywords. References are not fetched.",
						)
					}}
					{{
						t(
							"Supports types, properties, required fields, items, scalar choices, and size and number limits. Patterns, formats, and combinations are unavailable.",
						)
					}}
					{{ t("Captured bodies must be at most 64 KiB.") }}
				</p>
			</component>
			<form class="grid gap-3" @submit.prevent="check">
				<div class="grid gap-1.5">
					<Label for="webhook-schema">{{ t("JSON schema") }}</Label>
					<Textarea
						id="webhook-schema"
						v-model="schema"
						class="font-mono text-xs"
						rows="5"
						maxlength="8192"
						placeholder='{"type":"object","required":["event"]}'
						dir="ltr"
						aria-describedby="webhook-schema-help"
						required
					/>
				</div>
				<div>
					<Button type="submit" size="sm" :disabled="pending || !schema.trim()">
						{{ t(pending ? "Checking…" : "Check schema") }}
					</Button>
				</div>
			</form>
			<p
				v-if="result"
				class="rounded-md border px-3 py-2 text-sm"
				:class="result === 'match' ? 'border-border bg-muted/50' : 'border-destructive/40 bg-destructive/10'"
				role="status"
			>
				{{ t(result === "match" ? "Body matches the schema." : "Body does not match the schema.") }}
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
