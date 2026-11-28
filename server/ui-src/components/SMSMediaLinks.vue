<script setup>
import { t } from "../stores/locale";

defineProps({
	urls: { type: Array, default: () => [] },
	declaredTypes: { type: Array, default: () => [] },
});
</script>

<template>
	<section v-if="urls.length" class="devlab-sms-media mt-3 grid gap-2">
		<h4 class="text-sm font-semibold tracking-tight">
			{{ t("Media links") }} <span class="text-muted-foreground">({{ urls.length }})</span>
		</h4>
		<p class="text-xs text-muted-foreground">
			{{ t("Links are captured for inspection; files are not downloaded.") }}
		</p>
		<ul class="m-0 grid list-none gap-2 p-0">
			<li
				v-for="(url, index) in urls"
				:key="index"
				class="rounded-md border border-border bg-muted/40 px-3 py-2 text-xs break-words"
			>
				<bdi class="font-mono" dir="ltr" translate="no">{{ url }}</bdi>
				<div v-if="declaredTypes[index]" class="mt-1 text-muted-foreground">
					{{ t("Declared content type (not verified)") }}:
					<bdi class="font-mono" dir="ltr" translate="no">{{ declaredTypes[index] }}</bdi>
				</div>
			</li>
		</ul>
	</section>
</template>
