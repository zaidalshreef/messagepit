<script setup>
import { t } from "../stores/locale";

defineProps({ feedback: { type: String, default: "" } });
</script>

<template>
	<div v-if="feedback === 'unconfirmed' || feedback === 'confirmed'" class="small mt-2" role="status">
		<strong>{{ t("Recipient action feedback") }}:</strong>
		{{ t(feedback === "confirmed" ? "Reported confirmed" : "Awaiting confirmation") }}
		<p class="text-muted mb-0">
			{{ t("Reported by the test application; no delivery or user action is verified.") }}
		</p>
	</div>
</template>
