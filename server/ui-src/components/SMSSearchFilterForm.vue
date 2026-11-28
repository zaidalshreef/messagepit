<script setup>
import { computed, useId } from "vue";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import CaptureSearchDateFields from "./CaptureSearchDateFields.vue";
import { t } from "../stores/locale";

const props = defineProps({
	facets: { type: Object, default: null },
	timezone: { type: String, default: "" },
});
const emit = defineEmits(["apply", "clear"]);

// Mutated in place: the parent owns the draft filters object.
const draft = defineModel("draft", { type: Object, required: true });

const uid = useId();
const id = (name) => `${uid}-${name}`;
const sectionClass = "space-y-3 border-t border-border pt-4 first:border-t-0 first:pt-0";
const headingClass = "text-xs font-semibold uppercase tracking-wide text-muted-foreground";
const checkClass = "size-4 rounded border-input accent-[var(--primary)]";

const senders = computed(() => props.facets?.senders || []);
const recipients = computed(() => props.facets?.recipients || []);

function count(n) {
	return typeof n === "number" ? ` (${n})` : "";
}

const read = computed(() => {
	const f = props.facets;
	return f ? Math.max(0, f.total - f.unread) : null;
});

const status = computed({
	get: () => draft.value.status || "any",
	set: (value) => (draft.value.status = value === "unread" || value === "read" ? value : ""),
});

const direction = computed({
	get: () => draft.value.direction || "any",
	set: (value) => (draft.value.direction = value === "inbound" || value === "outbound" ? value : ""),
});

const lengthFields = [
	{ key: "longer", label: "Longer than" },
	{ key: "shorter", label: "Shorter than" },
];
</script>

<template>
	<form class="flex min-h-0 flex-1 flex-col" @submit.prevent="emit('apply')">
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<section :class="sectionClass" :aria-labelledby="id('people')">
				<h3 :id="id('people')" :class="headingClass">{{ t("People") }}</h3>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div class="space-y-1">
						<Label :for="id('from')" class="text-xs">{{ t("From") }}</Label>
						<Input
							:id="id('from')"
							v-model="draft.from"
							:list="id('senders')"
							autocomplete="off"
							dir="ltr"
							inputmode="tel"
							placeholder="+9665…"
						/>
						<datalist :id="id('senders')">
							<option v-for="s in senders" :key="s.address" :value="s.address">
								{{ count(s.count) }}
							</option>
						</datalist>
					</div>
					<div class="space-y-1">
						<Label :for="id('to')" class="text-xs">{{ t("To") }}</Label>
						<Input
							:id="id('to')"
							v-model="draft.to"
							:list="id('recipients')"
							autocomplete="off"
							dir="ltr"
							inputmode="tel"
							placeholder="+9665…"
						/>
						<datalist :id="id('recipients')">
							<option v-for="r in recipients" :key="r.address" :value="r.address">
								{{ count(r.count) }}
							</option>
						</datalist>
					</div>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('content')">
				<h3 :id="id('content')" :class="headingClass">{{ t("Content") }}</h3>
				<div class="space-y-1">
					<Label :for="id('body')" class="text-xs">{{ t("Message text") }}</Label>
					<Input :id="id('body')" v-model="draft.body" autocomplete="off" dir="auto" />
				</div>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div class="space-y-1">
						<Label :for="id('contains')" class="text-xs">{{ t("Contains words") }}</Label>
						<Input :id="id('contains')" v-model="draft.contains" autocomplete="off" dir="auto" />
					</div>
					<div class="space-y-1">
						<Label :for="id('exclude')" class="text-xs">{{ t("Exclude words") }}</Label>
						<Input :id="id('exclude')" v-model="draft.exclude" autocomplete="off" dir="auto" />
					</div>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('date')">
				<h3 :id="id('date')" :class="headingClass">{{ t("Date & time") }}</h3>
				<CaptureSearchDateFields v-model:draft="draft" :timezone="timezone" />
			</section>

			<section :class="sectionClass" :aria-labelledby="id('status')">
				<h3 :id="id('status')" :class="headingClass">{{ t("Status") }}</h3>
				<ToggleGroup v-model="direction" type="single" required :aria-label="t('Direction')">
					<ToggleGroupItem value="any">{{ t("Any") }}{{ count(facets?.total) }}</ToggleGroupItem>
					<ToggleGroupItem value="outbound">{{ t("Outgoing") }}{{ count(facets?.outbound) }}</ToggleGroupItem>
					<ToggleGroupItem value="inbound">{{ t("Incoming") }}{{ count(facets?.inbound) }}</ToggleGroupItem>
				</ToggleGroup>
				<ToggleGroup v-model="status" type="single" required :aria-label="t('Read status')">
					<ToggleGroupItem value="any">{{ t("Any") }}{{ count(facets?.total) }}</ToggleGroupItem>
					<ToggleGroupItem value="unread">{{ t("Unread") }}{{ count(facets?.unread) }}</ToggleGroupItem>
					<ToggleGroupItem value="read">{{ t("Read") }}{{ count(read) }}</ToggleGroupItem>
				</ToggleGroup>
				<div class="flex flex-wrap gap-x-5 gap-y-2">
					<label class="flex items-center gap-2 text-sm" :for="id('media')">
						<input :id="id('media')" v-model="draft.hasMedia" type="checkbox" :class="checkClass" />
						{{ t("Has media") }}{{ count(facets?.media) }}
					</label>
					<label class="flex items-center gap-2 text-sm" :for="id('scheduled')">
						<input :id="id('scheduled')" v-model="draft.scheduled" type="checkbox" :class="checkClass" />
						{{ t("Scheduled") }}
					</label>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('length')">
				<h3 :id="id('length')" :class="headingClass">{{ t("Length") }}</h3>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div v-for="field in lengthFields" :key="field.key" class="space-y-1">
						<Label :for="id(field.key)" class="text-xs">{{ t(field.label) }}</Label>
						<div class="flex items-center gap-2">
							<Input
								:id="id(field.key)"
								v-model="draft[field.key]"
								type="number"
								min="0"
								step="1"
								inputmode="numeric"
							/>
							<span class="shrink-0 text-xs text-muted-foreground">{{ t("characters") }}</span>
						</div>
					</div>
				</div>
			</section>
		</div>

		<div class="flex items-center justify-end gap-2 border-t border-border p-3">
			<Button type="button" variant="ghost" size="sm" @click="emit('clear')">{{ t("Clear all") }}</Button>
			<Button type="submit" size="sm">{{ t("Apply filters") }}</Button>
		</div>
	</form>
</template>
