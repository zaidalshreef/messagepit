<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";
import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";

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
	<details class="devlab-webhook-section devlab-webhook-json-check group rounded-lg border border-border bg-card">
		<summary
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Check a JSON value") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div class="grid gap-3 border-t border-border px-4 py-3">
			<p class="text-xs text-muted-foreground">
				{{ t("Compare a value in this captured body. The check does not contact another service.") }}
			</p>
			<form class="grid gap-3" @submit.prevent="check">
				<div class="grid gap-1.5">
					<Label for="webhook-json-pointer">{{ t("JSON pointer") }}</Label>
					<Input
						id="webhook-json-pointer"
						v-model="pointer"
						class="font-mono text-xs"
						maxlength="512"
						placeholder="/event/status"
						autocomplete="off"
						dir="ltr"
						aria-describedby="webhook-json-pointer-help"
					/>
					<p id="webhook-json-pointer-help" class="text-xs text-muted-foreground">
						{{ t("Leave empty to check the whole body.") }} {{ t("Field-name escapes:") }}
						<bdi dir="ltr">~1 = /</bdi>, <bdi dir="ltr">~0 = ~</bdi>.
					</p>
				</div>
				<div class="grid gap-1.5">
					<Label for="webhook-json-expected">{{ t("Expected JSON value") }}</Label>
					<Textarea
						id="webhook-json-expected"
						v-model="expected"
						class="font-mono text-xs"
						rows="2"
						maxlength="8192"
						placeholder='"delivered"'
						dir="auto"
						aria-describedby="webhook-json-expected-help"
					/>
					<p id="webhook-json-expected-help" class="text-xs text-muted-foreground">
						{{ t("Use JSON syntax: put text in quotes. Numbers and these values need no quotes:") }}
						<bdi dir="ltr">true, false, null</bdi>.
					</p>
				</div>
				<div>
					<Button type="submit" size="sm" :disabled="pending || !expected">
						{{ t(pending ? "Checking…" : "Check value") }}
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
							? "Value matches."
							: result === "missing"
								? "No value exists at this pointer."
								: "Value does not match.",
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
	</details>
</template>
