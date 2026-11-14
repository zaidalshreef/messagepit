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
	<section v-if="tracking || unavailable" class="mt-3 mb-3" :aria-label="t('Requested engagement settings')">
		<h4 class="h6">{{ t("Requested engagement settings") }}</h4>
		<p v-if="unavailable" class="small text-muted mb-2">
			{{ t("Some requested tracking settings could not be interpreted. Check the original email headers.") }}
		</p>
		<p v-if="tracking" class="small text-muted mb-2">
			{{ t("The application requested these settings. DevLab does not add tracking pixels or rewrite links.") }}
		</p>
		<dl v-if="tracking" class="small mb-0">
			<div v-if="tracking.global">
				<dt class="d-inline">{{ t("Overall tracking") }}:</dt>
				<dd class="d-inline ms-1">{{ t(global) }}</dd>
			</div>
			<div v-if="typeof tracking.opens === 'boolean'">
				<dt class="d-inline">{{ t("Open tracking") }}:</dt>
				<dd class="d-inline ms-1">{{ t(tracking.opens ? "Requested" : "Not requested") }}</dd>
			</div>
			<div v-if="tracking.links">
				<dt class="d-inline">{{ t("Link tracking") }}:</dt>
				<dd class="d-inline ms-1">{{ t(links) }}</dd>
			</div>
			<div v-if="typeof tracking.clicks === 'boolean'">
				<dt class="d-inline">{{ t("Click tracking") }}:</dt>
				<dd class="d-inline ms-1">{{ t(tracking.clicks ? "Requested" : "Not requested") }}</dd>
			</div>
			<div v-if="typeof tracking.text_clicks === 'boolean'">
				<dt class="d-inline">{{ t("Plain-text click tracking") }}:</dt>
				<dd class="d-inline ms-1">{{ t(tracking.text_clicks ? "Requested" : "Not requested") }}</dd>
			</div>
		</dl>
	</section>
</template>
