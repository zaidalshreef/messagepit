<script setup>
import { computed } from "vue";
import { locale, t } from "../stores/locale";

const props = defineProps({
	schedule: { type: Object, default: null },
});

const label = computed(() => {
	if (!props.schedule) return "";
	return (
		{
			scheduled: "Scheduled SMS",
			canceled: "Canceled scheduled SMS",
			failed: "Scheduled SMS stopped",
			released: "Simulated SMS released",
		}[props.schedule.state] || "Schedule status unavailable"
	);
});

const due = computed(() => {
	const date = new Date(props.schedule?.due);
	if (!props.schedule?.due || Number.isNaN(date.getTime())) return "";
	return new Intl.DateTimeFormat(locale.value === "ar" ? "ar-SA-u-ca-gregory" : undefined, {
		dateStyle: "medium",
		timeStyle: "short",
	}).format(date);
});
</script>

<template>
	<span v-if="label" class="block text-xs text-muted-foreground">
		<strong class="font-medium text-foreground">{{ t(label) }}</strong>
		<template v-if="due">
			· {{ t("Scheduled time") }}: <time :datetime="schedule.due">{{ due }}</time></template
		>
	</span>
</template>
