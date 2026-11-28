<script setup>
import { computed } from "vue";
import { locale, t } from "../stores/locale";

const props = defineProps({
	queue: { type: Object, default: null },
	detailed: { type: Boolean, default: false },
});

const labels = new Map([
	["pending", "Waiting for scheduled release"],
	["queued", "In simulated SMS queue"],
	["handed_off", "Released from simulated SMS queue"],
	["expired", "Expired in simulated SMS queue"],
	["canceled", "Simulated SMS queue canceled"],
	["stopped", "Simulated SMS queue stopped"],
]);
const label = computed(() => (props.queue ? labels.get(props.queue.state) || "SMS queue status unavailable" : ""));

const times = computed(() => {
	if (!props.queue) return [];
	const fields = [
		...(props.detailed ? [["Queue entered:", props.queue.entered_at]] : []),
		...(["queued", "expired"].includes(props.queue.state) ? [["Queue expiry:", props.queue.deadline]] : []),
		...(props.detailed ? [["Queue resolved:", props.queue.resolved_at]] : []),
	];
	return fields.flatMap(([name, value]) => {
		if (typeof value !== "string" || !value) return [];
		const date = new Date(value);
		if (Number.isNaN(date.getTime())) return [];
		return [
			{
				name,
				value,
				formatted: new Intl.DateTimeFormat(locale.value === "ar" ? "ar-SA-u-ca-gregory" : undefined, {
					dateStyle: "medium",
					timeStyle: "short",
				}).format(date),
			},
		];
	});
});

const validity = computed(() => {
	const value = props.queue?.validity_seconds;
	return Number.isInteger(value) && value >= 1 && value <= 36000 ? value : null;
});
</script>

<template>
	<span v-if="label" class="block text-xs text-muted-foreground">
		<strong class="font-medium text-foreground">{{ t(label) }}</strong>
		<span v-if="detailed && validity !== null">
			· {{ t("Queue validity: {seconds} seconds", { seconds: validity }) }}</span
		>
		<span v-for="time in times" :key="time.name">
			· {{ t(time.name) }} <time :datetime="time.value">{{ time.formatted }}</time></span
		>
		<span v-if="detailed && queue.error_code === 30036"> · {{ t("Error code: {code}", { code: 30036 }) }}</span>
	</span>
</template>
