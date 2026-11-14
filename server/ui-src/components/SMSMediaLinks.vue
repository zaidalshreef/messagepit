<script setup>
import { t } from "../stores/locale";

defineProps({
	urls: { type: Array, default: () => [] },
	declaredTypes: { type: Array, default: () => [] },
});
</script>

<template>
	<section v-if="urls.length" class="devlab-sms-media mt-3">
		<h4 class="h6 mb-1">
			{{ t("Media links") }} <span class="text-muted">({{ urls.length }})</span>
		</h4>
		<p class="small text-muted mb-2">{{ t("Links are captured for inspection; files are not downloaded.") }}</p>
		<ul class="mb-0 ps-3">
			<li v-for="(url, index) in urls" :key="index" class="small text-break mb-1">
				<bdi dir="ltr">{{ url }}</bdi>
				<div v-if="declaredTypes[index]" class="text-muted">
					{{ t("Declared content type (not verified)") }}: <bdi dir="ltr">{{ declaredTypes[index] }}</bdi>
				</div>
			</li>
		</ul>
	</section>
</template>
