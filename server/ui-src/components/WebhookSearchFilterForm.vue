<script setup>
import { computed, useId } from "vue";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import CaptureSearchDateFields from "./CaptureSearchDateFields.vue";
import { HTTP_METHODS, normalizeMethods } from "../composables/searchQuery";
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

const methodCounts = computed(() => new Map((props.facets?.methods || []).map((m) => [m.value, m.count])));
// Common methods, plus any other method this environment has received or the query names.
const methods = computed(() =>
	normalizeMethods([...HTTP_METHODS.slice(0, 5), ...methodCounts.value.keys(), ...draft.value.method]),
);
const selectedMethods = computed({
	get: () => draft.value.method,
	set: (list) => (draft.value.method = normalizeMethods(list)),
});
const paths = computed(() => props.facets?.paths || []);
const contentTypes = computed(() => props.facets?.content_types || []);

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
			<section :class="sectionClass" :aria-labelledby="id('request')">
				<h3 :id="id('request')" :class="headingClass">{{ t("Request") }}</h3>
				<div class="space-y-1">
					<span :id="id('methods')" class="text-xs font-medium">{{ t("Method") }}</span>
					<ToggleGroup
						v-model="selectedMethods"
						type="multiple"
						:aria-labelledby="id('methods')"
						class="flex-wrap justify-start"
						dir="ltr"
					>
						<ToggleGroupItem
							v-for="method in methods"
							:key="method"
							:value="method"
							class="font-mono text-xs"
						>
							{{ method }}{{ count(methodCounts.get(method)) }}
						</ToggleGroupItem>
					</ToggleGroup>
				</div>
				<div class="space-y-1">
					<Label :for="id('path')" class="text-xs">{{ t("Path") }}</Label>
					<Input
						:id="id('path')"
						v-model="draft.path"
						:list="id('paths')"
						autocomplete="off"
						dir="ltr"
						placeholder="/api/…"
					/>
					<datalist :id="id('paths')">
						<option v-for="p in paths" :key="p.value" :value="p.value">{{ count(p.count) }}</option>
					</datalist>
				</div>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
					<div class="space-y-1">
						<Label :for="id('query')" class="text-xs">{{ t("Query string") }}</Label>
						<Input
							:id="id('query')"
							v-model="draft.urlQuery"
							autocomplete="off"
							dir="ltr"
							placeholder="key=value"
						/>
					</div>
					<div class="space-y-1">
						<Label :for="id('host')" class="text-xs">{{ t("Host") }}</Label>
						<Input :id="id('host')" v-model="draft.host" autocomplete="off" dir="ltr" />
					</div>
					<div class="space-y-1">
						<Label :for="id('ip')" class="text-xs">{{ t("Source IP") }}</Label>
						<Input :id="id('ip')" v-model="draft.ip" autocomplete="off" dir="ltr" inputmode="decimal" />
					</div>
				</div>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('content')">
				<h3 :id="id('content')" :class="headingClass">{{ t("Content") }}</h3>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<div class="space-y-1">
						<Label :for="id('type')" class="text-xs">{{ t("Content type") }}</Label>
						<Input
							:id="id('type')"
							v-model="draft.type"
							:list="id('types')"
							autocomplete="off"
							dir="ltr"
							placeholder="application/json"
						/>
						<datalist :id="id('types')">
							<option v-for="c in contentTypes" :key="c.value" :value="c.value">
								{{ count(c.count) }}
							</option>
						</datalist>
					</div>
					<div class="space-y-1">
						<Label :for="id('header')" class="text-xs">{{ t("Header name or value") }}</Label>
						<Input :id="id('header')" v-model="draft.header" autocomplete="off" dir="ltr" />
					</div>
				</div>
				<div class="space-y-1">
					<Label :for="id('body')" class="text-xs">{{ t("Body contains") }}</Label>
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
				<ToggleGroup v-model="status" type="single" required :aria-label="t('Read status')">
					<ToggleGroupItem value="any">{{ t("Any") }}{{ count(facets?.total) }}</ToggleGroupItem>
					<ToggleGroupItem value="unread">{{ t("Unread") }}{{ count(facets?.unread) }}</ToggleGroupItem>
					<ToggleGroupItem value="read">{{ t("Read") }}{{ count(read) }}</ToggleGroupItem>
				</ToggleGroup>
			</section>

			<section :class="sectionClass" :aria-labelledby="id('size')">
				<h3 :id="id('size')" :class="headingClass">{{ t("Body size") }}</h3>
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
