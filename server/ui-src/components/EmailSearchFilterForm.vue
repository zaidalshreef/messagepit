<script setup>
import { computed, useId } from "vue";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import CaptureSearchDateFields from "./CaptureSearchDateFields.vue";
import { t } from "../stores/locale";

const props = defineProps({
	facets: { type: Object, default: null },
	timezone: { type: String, default: "" },
});
const emit = defineEmits(["apply", "clear"]);

// Mutated in place: the parent owns the draft filters object (filters plus
// larger/smaller Amount and Unit fields for the size inputs).
const draft = defineModel("draft", { type: Object, required: true });

const uid = useId();
const id = (name) => `${uid}-${name}`;
const sectionClass = "space-y-3 border-t border-border pt-4 first:border-t-0 first:pt-0";
const headingClass = "text-xs font-semibold uppercase tracking-wide text-muted-foreground";
const checkClass = "size-4 rounded border-input accent-[var(--primary)]";

const senders = computed(() => props.facets?.senders || []);
const recipients = computed(() => props.facets?.recipients || []);
const tags = computed(() => {
	const list = props.facets?.tags || [];
	const current = draft.value.tag;
	return current && !list.some((tag) => tag.name === current) ? [...list, { name: current, count: null }] : list;
});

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

const sizeFields = [
	{ key: "larger", label: "Larger than" },
	{ key: "smaller", label: "Smaller than" },
];
const units = ["KB", "MB"];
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
							placeholder="name@example.com"
						/>
						<datalist :id="id('senders')">
							<option v-for="s in senders" :key="s.address" :value="s.address">{{ s.name }}</option>
						</datalist>
					</div>
					<div class="space-y-1">
						<Label :for="id('to')" class="text-xs">{{ t("To") }}</Label>
						<Input
							:id="id('to')"
							v-model="draft.to"
							:list="id('recipients')"
							autocomplete="off"
							placeholder="name@example.com"
						/>
						<datalist :id="id('recipients')">
							<option v-for="r in recipients" :key="r.address" :value="r.address" />
						</datalist>
					</div>
					<div class="space-y-1">
						<Label :for="id('cc')" class="text-xs">{{ t("Cc") }}</Label>
						<Input :id="id('cc')" v-model="draft.cc" autocomplete="off" placeholder="name@example.com" />
					</div>
					<div class="space-y-1">
						<Label :for="id('addressed')" class="text-xs">{{ t("Any address") }}</Label>
						<Input
							:id="id('addressed')"
							v-model="draft.addressed"
							autocomplete="off"
							placeholder="name@example.com"
						/>
					</div>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('content')">
				<h3 :id="id('content')" :class="headingClass">{{ t("Content") }}</h3>
				<div class="space-y-1">
					<Label :for="id('subject')" class="text-xs">{{ t("Subject") }}</Label>
					<Input :id="id('subject')" v-model="draft.subject" autocomplete="off" />
				</div>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div class="space-y-1">
						<Label :for="id('contains')" class="text-xs">{{ t("Contains words") }}</Label>
						<Input :id="id('contains')" v-model="draft.contains" autocomplete="off" />
					</div>
					<div class="space-y-1">
						<Label :for="id('exclude')" class="text-xs">{{ t("Exclude words") }}</Label>
						<Input :id="id('exclude')" v-model="draft.exclude" autocomplete="off" />
					</div>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('date')">
				<h3 :id="id('date')" :class="headingClass">{{ t("Date & time") }}</h3>
				<CaptureSearchDateFields v-model:draft="draft" :timezone="timezone" />
			</section>

			<section :class="sectionClass" :aria-labelledby="id('status')">
				<h3 :id="id('status')" :class="headingClass">{{ t("Status") }}</h3>
				<ToggleGroup v-model="status" type="single" required :aria-label="t('Read status')">
					<ToggleGroupItem value="any"> {{ t("Any") }}{{ count(facets?.total) }} </ToggleGroupItem>
					<ToggleGroupItem value="unread"> {{ t("Unread") }}{{ count(facets?.unread) }} </ToggleGroupItem>
					<ToggleGroupItem value="read"> {{ t("Read") }}{{ count(read) }} </ToggleGroupItem>
				</ToggleGroup>
				<div class="flex flex-wrap gap-x-5 gap-y-2">
					<label class="flex items-center gap-2 text-sm" :for="id('attachment')">
						<input
							:id="id('attachment')"
							v-model="draft.hasAttachment"
							type="checkbox"
							:class="checkClass"
						/>
						{{ t("Has attachment") }}{{ count(facets?.attachments) }}
					</label>
					<label class="flex items-center gap-2 text-sm" :for="id('tagged')">
						<input :id="id('tagged')" v-model="draft.tagged" type="checkbox" :class="checkClass" />
						{{ t("Tagged") }}{{ count(facets?.tagged) }}
					</label>
				</div>
				<div class="space-y-1">
					<Label :for="id('tag')" class="text-xs">{{ t("Tag") }}</Label>
					<NativeSelect :id="id('tag')" v-model="draft.tag">
						<option value="">{{ t("Any tag") }}</option>
						<option v-for="tag in tags" :key="tag.name" :value="tag.name">
							{{ tag.name }}{{ count(tag.count) }}
						</option>
					</NativeSelect>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('size')">
				<h3 :id="id('size')" :class="headingClass">{{ t("Size") }}</h3>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div v-for="field in sizeFields" :key="field.key" class="space-y-1">
						<Label :for="id(field.key)" class="text-xs">{{ t(field.label) }}</Label>
						<div class="flex gap-2">
							<Input
								:id="id(field.key)"
								v-model="draft[field.key + 'Amount']"
								type="number"
								min="0"
								step="any"
								inputmode="decimal"
							/>
							<NativeSelect
								v-model="draft[field.key + 'Unit']"
								class="w-20 shrink-0"
								:aria-label="t('{label} unit', { label: t(field.label) })"
							>
								<option v-for="unit in units" :key="unit" :value="unit">{{ unit }}</option>
							</NativeSelect>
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
