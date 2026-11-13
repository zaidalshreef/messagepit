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
		class="devlab-capture-metadata mb-3"
		:aria-label="t('Application metadata')"
	>
		<h4 class="h6">{{ t("Application metadata") }}</h4>
		<p v-if="unavailable" class="small text-muted">
			{{ t("Some application metadata cannot be shown here. Check the X-SMTPAPI header in the original email.") }}
		</p>
		<dl v-if="entries.length" class="devlab-email-metadata mb-0">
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
