<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
	type: { type: String, default: "text" },
	modelValue: { type: [String, Number], default: undefined },
	modelModifiers: { type: Object, default: () => ({}) },
});

const emit = defineEmits(["update:modelValue"]);

function toModel(value) {
	if (!props.modelModifiers.number) return value;
	const parsed = Number.parseFloat(value);
	return Number.isNaN(parsed) ? value : parsed;
}

// Trim on commit, not per keystroke, so spaces between words survive typing.
function commit(event) {
	if (props.modelModifiers.trim) emit("update:modelValue", toModel(event.target.value.trim()));
}
</script>

<template>
	<input
		:type="type"
		:value="modelValue"
		data-slot="input"
		:class="
			cn(
				'flex h-8 w-full min-w-0 rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs transition-[color,box-shadow,border-color] duration-150 ease-out outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50',
				props.class,
			)
		"
		@input="emit('update:modelValue', toModel($event.target.value))"
		@change="commit"
	/>
</template>
