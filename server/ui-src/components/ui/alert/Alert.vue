<script setup>
import { cn } from "@/lib/utils";
import { alertVariants } from ".";

const props = defineProps({
	variant: { type: String, default: "default" },
	class: { type: [String, Object, Array], default: "" },
});
</script>

<template>
	<div data-slot="alert" role="alert" :class="cn(alertVariants({ variant }), props.class)">
		<slot />
	</div>
</template>
