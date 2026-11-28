<script setup>
import { computed } from "vue";
import { t } from "../stores/locale";

const props = defineProps({
	metadata: { type: Object, default: null },
	unavailable: { type: Boolean, default: false },
});
const entries = computed(() => Object.entries(props.metadata || {}).sort(([a], [b]) => a.localeCompare(b)));
</script>

<template>
	<section
		v-if="entries.length || unavailable"
		class="devlab-capture-metadata grid gap-2"
		:aria-label="t('Application metadata')"
	>
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Application metadata") }}</h4>
		<p v-if="unavailable" class="text-xs text-muted-foreground">
			{{ t("Some application metadata cannot be shown here. Check the headers in the original email.") }}
		</p>
		<dl v-if="entries.length" class="devlab-email-metadata m-0">
			<div v-for="[name, value] in entries" :key="name">
				<dt>
					<bdi dir="auto">{{ name }}</bdi>
				</dt>
				<dd>
					<bdi dir="auto">{{ value }}</bdi>
				</dd>
			</div>
		</dl>
	</section>
</template>
