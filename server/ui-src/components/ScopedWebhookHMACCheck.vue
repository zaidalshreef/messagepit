<script setup>
import { onBeforeUnmount, ref, watch } from "vue";
import axios from "axios";
import { t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
const props = defineProps({ embedded: { type: Boolean, default: false }, url: { type: String, required: true } });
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
	<component
		:is="embedded ? 'section' : 'details'"
		:class="['devlab-webhook-section', embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card']"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Check a signature") }}
			<ChevronDown
				class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Check a signature") }}</h4>
				<p id="webhook-hmac-help" class="text-xs text-muted-foreground">
					{{ t("Check one HMAC-SHA256 signature against the captured body.") }}
					{{ t("The test secret is sent to this workspace, then cleared from this form.") }}
				</p>
			</component>
			<form class="grid gap-3" @submit.prevent="check">
				<div class="grid gap-1.5">
					<Label for="webhook-hmac-header">{{ t("Signature header") }}</Label>
					<Input
						id="webhook-hmac-header"
						v-model="header"
						class="font-mono text-xs"
						maxlength="256"
						placeholder="X-Signature"
						autocomplete="off"
						dir="ltr"
						aria-describedby="webhook-hmac-help"
						required
					/>
				</div>
				<div class="grid gap-1.5">
					<Label for="webhook-hmac-encoding">{{ t("Signature encoding") }}</Label>
					<select
						id="webhook-hmac-encoding"
						v-model="encoding"
						class="flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50"
					>
						<option value="hex">{{ t("Hexadecimal") }}</option>
						<option value="base64">{{ t("Base64 (standard, padded)") }}</option>
					</select>
				</div>
				<div class="grid gap-1.5">
					<Label for="webhook-hmac-prefix">{{ t("Signature prefix (optional)") }}</Label>
					<Input
						id="webhook-hmac-prefix"
						v-model="prefix"
						class="font-mono text-xs"
						maxlength="128"
						placeholder="sha256="
						autocomplete="off"
						dir="ltr"
					/>
				</div>
				<div class="grid gap-1.5">
					<Label for="webhook-hmac-secret">{{ t("Test secret") }}</Label>
					<Input
						id="webhook-hmac-secret"
						v-model="secret"
						type="password"
						maxlength="1024"
						autocomplete="off"
						spellcheck="false"
						dir="auto"
						required
						@input="clear"
					/>
				</div>
				<div>
					<Button type="submit" size="sm" :disabled="pending || !header.trim() || !secret">
						{{ t(pending ? "Checking…" : "Check signature") }}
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
							? "Signature matches."
							: result === "missing"
								? "Signature header is missing."
								: "Signature does not match.",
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
