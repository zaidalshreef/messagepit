<script setup>
import { computed } from "vue";
import { t } from "../stores/locale";

const props = defineProps({
	tracking: { type: Object, default: null },
	unavailable: { type: Boolean, default: false },
});
const links = computed(() => {
	const names = {
		none: "None",
		"html-and-text": "HTML and text",
		"html-only": "HTML only",
		"text-only": "Text only",
	};
	return names[props.tracking?.links] || "Not specified";
});
const global = computed(() => {
	const names = { enabled: "Requested", disabled: "Not requested", "html-only": "HTML only" };
	return names[props.tracking?.global] || "Not specified";
});
</script>

<template>
	<section v-if="tracking || unavailable" class="grid gap-2" :aria-label="t('Requested engagement settings')">
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Requested engagement settings") }}</h4>
		<p v-if="unavailable" class="text-xs text-muted-foreground">
			{{ t("Some requested tracking settings could not be interpreted. Check the original email headers.") }}
		</p>
		<p v-if="tracking" class="text-xs text-muted-foreground">
			{{ t("The application requested these settings. DevLab does not add tracking pixels or rewrite links.") }}
		</p>
		<dl v-if="tracking" class="m-0 grid gap-x-4 gap-y-1.5 text-sm sm:grid-cols-[8rem_minmax(0,1fr)]">
			<div v-if="tracking.global" class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Overall tracking") }}:</dt>
				<dd class="m-0 min-w-0 break-words">{{ t(global) }}</dd>
			</div>
			<div v-if="typeof tracking.opens === 'boolean'" class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Open tracking") }}:</dt>
				<dd class="m-0 min-w-0 break-words">{{ t(tracking.opens ? "Requested" : "Not requested") }}</dd>
			</div>
			<div v-if="tracking.links" class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Link tracking") }}:</dt>
				<dd class="m-0 min-w-0 break-words">{{ t(links) }}</dd>
			</div>
			<div v-if="typeof tracking.clicks === 'boolean'" class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Click tracking") }}:</dt>
				<dd class="m-0 min-w-0 break-words">{{ t(tracking.clicks ? "Requested" : "Not requested") }}</dd>
			</div>
			<div v-if="typeof tracking.text_clicks === 'boolean'" class="contents">
				<dt class="text-xs font-medium text-muted-foreground">{{ t("Plain-text click tracking") }}:</dt>
				<dd class="m-0 min-w-0 break-words">
					{{ t(tracking.text_clicks ? "Requested" : "Not requested") }}
				</dd>
			</div>
		</dl>
	</section>
</template>
