<script setup>
import { onBeforeUnmount, ref } from "vue";
import axios from "axios";
import EmailTagWarning from "./EmailTagWarning.vue";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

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
	<section class="devlab-email-tags mb-3" :aria-label="t('Email tags')">
		<h4 class="h6">{{ t("Tags") }}</h4>
		<EmailTagWarning :unavailable="unavailable" />
		<p v-if="!tags.length" class="small text-muted mb-2">{{ t("No tags on this email.") }}</p>
		<ul v-else class="devlab-tag-list list-unstyled">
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
					<i class="bi bi-x-lg" aria-hidden="true"></i>
				</button>
			</li>
		</ul>
		<form v-if="canWrite" class="devlab-tag-form" @submit.prevent="change(name, true)">
			<label class="visually-hidden" for="email-tag-name">{{ t("New email tag") }}</label>
			<input
				id="email-tag-name"
				v-model="name"
				class="form-control form-control-sm"
				:placeholder="t('New email tag')"
				dir="auto"
				:disabled="pending"
			/>
			<button class="btn btn-sm btn-outline-primary" :disabled="pending || !name.trim()">
				{{ t("Add tag") }}
			</button>
		</form>
		<p v-if="error" class="small text-danger mt-2 mb-0" role="alert">{{ t(error) }}</p>
	</section>
</template>
