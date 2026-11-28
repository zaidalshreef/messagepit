<script setup>
import { computed, useId } from "vue";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { NativeSelect } from "@/components/ui/native-select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import {
	DAY_NAMES,
	DAY_PRESETS,
	QUICK_RANGES,
	applyQuickRange,
	dayLabelKey,
	quickRangeFor,
} from "../composables/searchQuery";
import { t } from "../stores/locale";

defineProps({
	timezone: { type: String, default: "" },
});

// Mutated in place: the parent owns the draft filters object.
const draft = defineModel("draft", { type: Object, required: true });

const uid = useId();
const id = (name) => `${uid}-${name}`;

const hours = Array.from({ length: 24 }, (_, h) => ({ value: h, label: String(h).padStart(2, "0") }));

const quickRange = computed({
	get: () => quickRangeFor(draft.value),
	set: (value) => Object.assign(draft.value, applyQuickRange(draft.value, value || "")),
});

const onDate = computed({
	get: () => (/^\d{4}-\d{2}-\d{2}$/.test(draft.value.on) ? draft.value.on : ""),
	set: (value) => {
		draft.value.on = value;
		if (value) draft.value.newerThan = "";
	},
});

// datetime-local needs "YYYY-MM-DDTHH:MM"; date-only or seconds values are adapted.
function toLocalInput(value) {
	const v = String(value || "").replace(" ", "T");
	if (/^\d{4}-\d{2}-\d{2}$/.test(v)) return `${v}T00:00`;
	return /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(v) ? v.slice(0, 16) : "";
}

const after = computed({
	get: () => toLocalInput(draft.value.after),
	set: (value) => (draft.value.after = value),
});
const before = computed({
	get: () => toLocalInput(draft.value.before),
	set: (value) => (draft.value.before = value),
});

const selectedDays = computed({
	get: () => DAY_NAMES.filter((d) => draft.value.days.includes(d)),
	set: (list) => (draft.value.days = DAY_NAMES.filter((d) => list.includes(d))),
});

function presetActive(preset) {
	const days = selectedDays.value;
	return days.length === preset.days.length && preset.days.every((d) => days.includes(d));
}

function togglePreset(preset) {
	selectedDays.value = presetActive(preset) ? [] : preset.days;
}

// The backend rejects a range that starts and ends on the same hour.
function hourTaken(other, value) {
	return other !== "" && other !== null && other !== undefined && Number(other) === value;
}

const dayChip =
	"inline-flex h-7 items-center rounded-sm border border-border px-2.5 text-xs font-medium transition-[color,background-color] duration-150 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/60 aria-pressed:border-transparent aria-pressed:bg-primary aria-pressed:text-primary-foreground";
</script>

<template>
	<div class="space-y-3">
		<ToggleGroup
			v-model="quickRange"
			type="single"
			:aria-label="t('Quick date ranges')"
			class="flex w-full flex-wrap justify-start"
		>
			<ToggleGroupItem v-for="range in QUICK_RANGES" :key="range.id" :value="range.id">
				{{ t(range.label) }}
			</ToggleGroupItem>
		</ToggleGroup>

		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<div class="space-y-1">
				<Label :for="id('on')" class="text-xs">{{ t("On date") }}</Label>
				<Input :id="id('on')" v-model="onDate" type="date" />
			</div>
			<div class="hidden sm:block" aria-hidden="true"></div>
			<div class="space-y-1">
				<Label :for="id('after')" class="text-xs">{{ t("From date and time") }}</Label>
				<Input :id="id('after')" v-model="after" type="datetime-local" />
			</div>
			<div class="space-y-1">
				<Label :for="id('before')" class="text-xs">{{ t("To date and time") }}</Label>
				<Input :id="id('before')" v-model="before" type="datetime-local" />
			</div>
		</div>
		<p v-if="timezone" class="text-xs text-muted-foreground">{{ t("Times use {timezone}.", { timezone }) }}</p>

		<div class="grid grid-cols-2 gap-3">
			<div class="space-y-1">
				<Label :for="id('hour-from')" class="text-xs">{{ t("Time of day from") }}</Label>
				<NativeSelect :id="id('hour-from')" v-model="draft.hourFrom">
					<option value="">{{ t("Any hour") }}</option>
					<option
						v-for="h in hours"
						:key="h.value"
						:value="h.value"
						:disabled="hourTaken(draft.hourTo, h.value)"
					>
						{{ h.label }}:00
					</option>
				</NativeSelect>
			</div>
			<div class="space-y-1">
				<Label :for="id('hour-to')" class="text-xs">{{ t("Time of day until") }}</Label>
				<NativeSelect :id="id('hour-to')" v-model="draft.hourTo">
					<option value="">{{ t("Any hour") }}</option>
					<option
						v-for="h in hours"
						:key="h.value"
						:value="h.value"
						:disabled="hourTaken(draft.hourFrom === '' ? 0 : draft.hourFrom, h.value)"
					>
						{{ h.label }}:00
					</option>
				</NativeSelect>
			</div>
		</div>

		<div class="space-y-1">
			<span :id="id('days')" class="text-xs font-medium">{{ t("Days of week") }}</span>
			<div class="flex flex-wrap items-center gap-2">
				<ToggleGroup
					v-model="selectedDays"
					type="multiple"
					:aria-labelledby="id('days')"
					class="flex-wrap justify-start"
				>
					<ToggleGroupItem v-for="day in DAY_NAMES" :key="day" :value="day">
						{{ t(dayLabelKey(day)) }}
					</ToggleGroupItem>
				</ToggleGroup>
				<button
					v-for="preset in DAY_PRESETS"
					:key="preset.id"
					type="button"
					:class="dayChip"
					:aria-pressed="presetActive(preset)"
					@click="togglePreset(preset)"
				>
					{{ t(preset.label) }}
				</button>
			</div>
		</div>
	</div>
</template>
