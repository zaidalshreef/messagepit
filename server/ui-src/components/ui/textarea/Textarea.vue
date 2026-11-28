<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
	modelValue: { type: [String, Number], default: undefined },
});

const emit = defineEmits(["update:modelValue"]);
</script>

<template>
	<textarea
		:value="modelValue"
		data-slot="textarea"
		:class="
			cn(
				'flex min-h-16 w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm shadow-xs transition-[color,box-shadow,border-color] duration-150 ease-out outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50',
				props.class,
			)
		"
		@input="emit('update:modelValue', $event.target.value)"
	/>
</template>
