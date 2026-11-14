<script setup>
import { computed } from "vue";
import { t } from "../stores/locale";

const props = defineProps({ message: { type: Object, required: true } });
const limit = 2048;
const info = computed(() => props.message.ListUnsubscribe);
const header = computed(() => (typeof info.value?.Header === "string" ? info.value.Header : ""));
const post = computed(() => (typeof info.value?.HeaderPost === "string" ? info.value.HeaderPost : ""));
const links = computed(() =>
	Array.isArray(info.value?.Links) ? info.value.Links.slice(0, 2).filter((link) => typeof link === "string") : [],
);
const incomplete = computed(
	() =>
		typeof info.value?.Errors !== "string" ||
		!!info.value.Errors ||
		!Array.isArray(info.value?.Links) ||
		info.value.Links.slice(0, 2).some((link) => typeof link !== "string"),
);
const shortened = computed(
	() =>
		header.value.length > limit ||
		post.value.length > limit ||
		(info.value?.Links?.length || 0) > 2 ||
		links.value.some((link) => link.length > limit),
);
function clipped(value) {
	return value.length > limit ? `${value.slice(0, limit)}…` : value;
}
</script>

<template>
	<details v-if="header" :key="message.ID" class="mt-3 mb-3 border-top pt-3">
		<summary class="fw-semibold">{{ t("Unsubscribe information") }}</summary>
		<p class="small text-muted mt-2 mb-2">
			{{
				t("Only the first unsubscribe header is summarized. Addresses are text; DevLab does not contact them.")
			}}
		</p>
		<p v-if="incomplete" class="small text-muted mb-2" role="status">
			{{ t("The header could not be fully interpreted. Results are incomplete; check the original headers.") }}
		</p>
		<dl class="devlab-email-metadata mb-0">
			<div>
				<dt class="text-break">List-Unsubscribe</dt>
				<dd>
					<bdi dir="ltr">{{ clipped(header) }}</bdi>
				</dd>
			</div>
			<div v-if="links.length">
				<dt class="text-break">{{ t("Recognized addresses") }}</dt>
				<dd>
					<ul class="list-unstyled mb-0">
						<li v-for="(link, index) in links" :key="index">
							<bdi dir="ltr">{{ clipped(link) }}</bdi>
						</li>
					</ul>
				</dd>
			</div>
			<div v-if="post">
				<dt class="text-break">List-Unsubscribe-Post</dt>
				<dd>
					<bdi dir="ltr">{{ clipped(post) }}</bdi>
				</dd>
			</div>
		</dl>
		<p v-if="shortened" class="small text-muted mt-2 mb-0" role="status">
			{{ t("Some values are shortened. View the email headers for the full content.") }}
		</p>
	</details>
</template>
