<script setup>
import { t } from "../stores/locale";

defineProps({ unavailable: { type: Boolean, default: false } });
</script>

<template>
	<p v-if="unavailable" class="small text-muted mt-2 mb-0" role="status">
		{{ t("Some application tags could not be added. Check the headers in the original email.") }}
	</p>
</template>
