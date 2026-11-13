<script setup>
import { computed } from "vue";
import { t } from "../stores/locale";

const props = defineProps({ metadata: { type: Object, default: null } });
const entries = computed(() => Object.entries(props.metadata || {}).sort(([a], [b]) => a.localeCompare(b)));
</script>

<template>
	<section v-if="entries.length" class="devlab-capture-metadata mb-3" :aria-label="t('Application metadata')">
		<h4 class="h6">{{ t("Application metadata") }}</h4>
		<dl class="devlab-email-metadata mb-0">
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
