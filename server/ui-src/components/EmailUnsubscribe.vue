<script setup>
import { computed } from "vue";
import { ChevronDown } from "lucide-vue-next";
import { t } from "../stores/locale";

const props = defineProps({ embedded: { type: Boolean, default: false }, message: { type: Object, required: true } });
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
	<component
		:is="embedded ? 'section' : 'details'"
		v-if="header"
		:key="message.ID"
		:class="embedded ? 'grid gap-3' : 'group rounded-lg border border-border bg-card'"
	>
		<summary
			v-if="!embedded"
			class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
		>
			{{ t("Unsubscribe information") }}
			<ChevronDown
				class="size-4 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
				aria-hidden="true"
			/>
		</summary>
		<div :class="embedded ? 'contents' : 'grid gap-3 border-t border-border px-4 py-3'">
			<component :is="embedded ? 'header' : 'div'" class="grid gap-1">
				<h4 v-if="embedded" class="text-sm font-semibold tracking-tight">{{ t("Unsubscribe information") }}</h4>
				<p class="text-xs text-muted-foreground">
					{{
						t(
							"Only the first unsubscribe header is summarized. Addresses are text; DevLab does not contact them.",
						)
					}}
				</p>
			</component>
			<p v-if="incomplete" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{
					t("The header could not be fully interpreted. Results are incomplete; check the original headers.")
				}}
			</p>
			<dl class="devlab-email-metadata m-0">
				<div>
					<dt class="break-words">List-Unsubscribe</dt>
					<dd>
						<bdi dir="ltr">{{ clipped(header) }}</bdi>
					</dd>
				</div>
				<div v-if="links.length">
					<dt class="break-words">{{ t("Recognized addresses") }}</dt>
					<dd>
						<ul class="m-0 list-none p-0">
							<li v-for="(link, index) in links" :key="index">
								<bdi dir="ltr">{{ clipped(link) }}</bdi>
							</li>
						</ul>
					</dd>
				</div>
				<div v-if="post">
					<dt class="break-words">List-Unsubscribe-Post</dt>
					<dd>
						<bdi dir="ltr">{{ clipped(post) }}</bdi>
					</dd>
				</div>
			</dl>
			<p v-if="shortened" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t("Some values are shortened. View the email headers for the full content.") }}
			</p>
		</div>
	</component>
</template>
