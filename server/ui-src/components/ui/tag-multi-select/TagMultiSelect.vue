<script setup>
import { computed, nextTick, ref, watch } from "vue";
import { X } from "lucide-vue-next";
import { cn } from "@/lib/utils";
import { Badge } from "@/components/ui/badge";
import { Popover, PopoverAnchor, PopoverContent } from "@/components/ui/popover";

const props = defineProps({
	modelValue: { type: Array, default: () => [] },
	suggestions: { type: Array, default: () => [] },
	placeholder: { type: String, default: "Add…" },
	allowNew: { type: Boolean, default: true },
	/** RegExp source string, e.g. tag or email pattern */
	pattern: { type: String, default: "" },
	invalidMessage: { type: String, default: "Invalid value" },
	badgeVariant: { type: String, default: "secondary" },
	id: { type: String, default: undefined },
	disabled: { type: Boolean, default: false },
	class: { type: [String, Object, Array], default: "" },
});

const emit = defineEmits(["update:modelValue"]);

const draft = ref("");
const open = ref(false);
const invalid = ref(false);
const inputEl = ref(null);

const selected = computed(() => (Array.isArray(props.modelValue) ? props.modelValue : []));

const selectedLower = computed(() => new Set(selected.value.map((t) => String(t).toLowerCase())));

const filtered = computed(() => {
	const q = draft.value.trim().toLowerCase();
	return props.suggestions
		.filter((s) => !selectedLower.value.has(String(s).toLowerCase()))
		.filter((s) => !q || String(s).toLowerCase().includes(q))
		.slice(0, 12);
});

watch(draft, (v) => {
	invalid.value = false;
	if (v.trim() && filtered.value.length) {
		open.value = true;
	}
});

function isValid(value) {
	if (!props.pattern) return true;
	try {
		return new RegExp(props.pattern).test(value);
	} catch {
		return true;
	}
}

function commit(raw) {
	const value = String(raw ?? draft.value).trim();
	if (!value || props.disabled) return;
	if (selectedLower.value.has(value.toLowerCase())) {
		draft.value = "";
		return;
	}
	if (!isValid(value)) {
		invalid.value = true;
		return;
	}
	if (!props.allowNew && !props.suggestions.some((s) => String(s).toLowerCase() === value.toLowerCase())) {
		invalid.value = true;
		return;
	}
	emit("update:modelValue", [...selected.value, value]);
	draft.value = "";
	invalid.value = false;
	nextTick(() => inputEl.value?.focus?.());
}

function remove(tag) {
	if (props.disabled) return;
	emit(
		"update:modelValue",
		selected.value.filter((t) => t !== tag),
	);
}

function onKeydown(e) {
	if (e.key === "Enter" || e.key === ",") {
		e.preventDefault();
		commit();
		return;
	}
	if (e.key === "Backspace" && !draft.value && selected.value.length) {
		remove(selected.value[selected.value.length - 1]);
		return;
	}
	if (e.key === "ArrowDown" && filtered.value.length) {
		open.value = true;
	}
}

function onBlur() {
	if (draft.value.trim()) {
		commit();
	}
}
</script>

<template>
	<div class="grid gap-1.5">
		<Popover v-model:open="open">
			<PopoverAnchor as-child>
				<div
					:id="id"
					role="group"
					:class="cn('flex min-h-8 w-full flex-wrap items-center gap-1.5 rounded-md border border-input bg-transparent px-2 py-1 text-sm shadow-xs transition-[color,box-shadow,border-color] duration-150 ease-out',
							'focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/40',
							invalid && 'border-destructive focus-within:ring-destructive/40',
							disabled && 'cursor-not-allowed opacity-50',
							props.class,
						)
					"
					@click="inputEl?.focus?.()"
				>
					<Badge
						v-for="tag in selected"
						:key="tag"
						:variant="badgeVariant"
						class="max-w-full gap-1 py-0.5 pe-1 font-medium"
					>
						<span class="truncate">{{ tag }}</span>
						<button
							type="button"
							class="inline-flex size-4 shrink-0 items-center justify-center rounded-sm text-current/70 transition-colors duration-150 hover:bg-black/10 hover:text-current disabled:pointer-events-none dark:hover:bg-white/10"
							:aria-label="`Remove ${tag}`"
							:disabled="disabled"
							@click.stop="remove(tag)"
						>
							<X class="size-3" aria-hidden="true" />
						</button>
					</Badge>
					<input
						ref="inputEl"
						v-model="draft"
						type="text"
						autocomplete="off"
						:disabled="disabled"
						:placeholder="selected.length ? '' : placeholder"
						class="min-w-[7rem] flex-1 border-0 bg-transparent py-0.5 text-sm outline-none placeholder:text-muted-foreground"
						@keydown="onKeydown"
						@blur="onBlur"
						@focus="filtered.length && (open = true)"
					/>
				</div>
			</PopoverAnchor>
			<PopoverContent
				v-if="filtered.length"
				class="w-[var(--reka-popover-trigger-width)] min-w-[12rem] p-1"
				align="start"
				:side-offset="4"
				@open-auto-focus.prevent
			>
				<ul class="max-h-48 overflow-y-auto" role="listbox">
					<li v-for="(s, i) in filtered" :key="s" role="option">
						<button
							type="button"
							class="flex w-full items-center rounded-sm px-2 py-1.5 text-start text-sm transition-colors duration-150 hover:bg-accent hover:text-accent-foreground"
							:class="i === 0 && draft.trim() ? 'bg-accent/60' : ''"
							@mousedown.prevent="commit(s)"
						>
							{{ s }}
						</button>
					</li>
				</ul>
			</PopoverContent>
		</Popover>
		<p v-if="invalid" class="text-xs text-destructive">{{ invalidMessage }}</p>
	</div>
</template>
