<script setup>
import { cn } from "@/lib/utils";

/* id/name/aria-* and other attrs fall through to the <select> root */
const props = defineProps({
	class: { type: [String, Object, Array], default: "" },
});

const model = defineModel({ type: [String, Number, Boolean, Object], default: undefined });
</script>

<template>
	<select
		v-model="model"
		data-slot="native-select"
		:class="
			cn(
				'flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50',
				props.class,
			)
		"
	>
		<slot />
	</select>
</template>
