<script setup>
import { t } from "../stores/locale";

defineProps({ feedback: { type: String, default: "" } });
</script>

<template>
	<div
		v-if="feedback === 'unconfirmed' || feedback === 'confirmed'"
		class="mt-2 grid gap-1 rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
		role="status"
	>
		<div>
			<strong class="font-semibold">{{ t("Recipient action feedback") }}:</strong>
			{{ t(feedback === "confirmed" ? "Reported confirmed" : "Awaiting confirmation") }}
		</div>
		<p class="text-xs text-muted-foreground">
			{{ t("Reported by the test application; no delivery or user action is verified.") }}
		</p>
	</div>
</template>
