<script setup>
import { onBeforeUnmount, ref } from "vue";
import axios from "axios";
import EmailTagWarning from "./EmailTagWarning.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

import { X } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
const props = defineProps({
	environmentId: { type: String, required: true },
	messageId: { type: String, required: true },
	tags: { type: Array, default: () => [] },
	unavailable: { type: Boolean, default: false },
	canWrite: { type: Boolean, default: false },
});
const emit = defineEmits(["updated", "filter"]);
const { resolve } = useCommon();
const name = ref("");
const pending = ref(false);
const error = ref("");
let controller;

async function change(tag, add) {
	if (pending.value) return;
	error.value = "";
	const characters = Array.from(tag);
	if (
		!tag.trim() ||
		characters.length > 1000 ||
		new TextEncoder().encode(tag).length > 4000 ||
		characters.some((character) => {
			const code = character.codePointAt(0);
			return code <= 31 || (code >= 127 && code <= 159);
		})
	) {
		error.value = "Enter a tag of up to 1,000 characters without control characters.";
		return;
	}
	pending.value = true;
	controller = new AbortController();
	const url = resolve(
		`/api/v1/environments/${encodeURIComponent(props.environmentId)}/messages/${encodeURIComponent(props.messageId)}/tags`,
	);
	try {
		const response = await axios({
			method: add ? "post" : "delete",
			url,
			data: { tag },
			signal: controller.signal,
		});
		emit("updated", response.data.tags);
		if (add) name.value = "";
	} catch (requestError) {
		if (!axios.isCancel(requestError)) {
			error.value =
				requestError.response?.status === 409
					? "This email has reached its tag limit. Remove a tag and try again."
					: "Unable to update tags. Refresh and try again.";
		}
	} finally {
		pending.value = false;
	}
}

onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<section class="devlab-email-tags grid gap-2" :aria-label="t('Email tags')">
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Tags") }}</h4>
		<EmailTagWarning :unavailable="unavailable" />
		<p v-if="!tags.length" class="text-xs text-muted-foreground">{{ t("No tags on this email.") }}</p>
		<ul v-else class="devlab-tag-list m-0 list-none p-0">
			<li v-for="tag in tags" :key="tag" class="devlab-tag">
				<button
					type="button"
					class="devlab-tag-filter"
					:title="t('Show emails with tag {tag}', { tag })"
					:aria-label="t('Show emails with tag {tag}', { tag })"
					:disabled="pending"
					@click="emit('filter', tag)"
				>
					<bdi dir="auto">{{ tag }}</bdi>
				</button>
				<button
					v-if="canWrite"
					type="button"
					class="devlab-tag-remove"
					:aria-label="t('Remove tag {tag}', { tag })"
					:disabled="pending"
					@click="change(tag, false)"
				>
					<X class="size-3.5" aria-hidden="true" />
				</button>
			</li>
		</ul>
		<form v-if="canWrite" class="devlab-tag-form items-center" @submit.prevent="change(name, true)">
			<Label class="sr-only" for="email-tag-name">{{ t("New email tag") }}</Label>
			<Input
				id="email-tag-name"
				v-model="name"
				:placeholder="t('New email tag')"
				dir="auto"
				:disabled="pending"
			/>
			<Button type="submit" variant="outline" size="sm" :disabled="pending || !name.trim()">
				{{ t("Add tag") }}
			</Button>
		</form>
		<p
			v-if="error"
			class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
			role="alert"
		>
			{{ t(error) }}
		</p>
	</section>
</template>
