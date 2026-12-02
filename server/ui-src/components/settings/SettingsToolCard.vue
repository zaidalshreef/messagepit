<script setup>
import { ChevronRight } from "lucide-vue-next";

defineProps({
	to: { type: [String, Object], required: true },
	icon: { type: [Object, Function], required: true },
	title: { type: String, required: true },
	description: { type: String, required: true },
});
</script>

<template>
	<RouterLink
		:to="to"
		class="mp-card-interactive mp-elevate mp-press group/tool flex h-full items-start gap-3 rounded-lg border border-border bg-card p-3.5 text-foreground no-underline hover:bg-accent/40 hover:text-foreground"
	>
		<span class="grid size-8 shrink-0 place-items-center rounded-md bg-primary/10 text-primary" aria-hidden="true">
			<component :is="icon" class="size-4" />
		</span>
		<span class="grid min-w-0 flex-1 gap-0.5">
			<strong class="text-sm leading-5 font-medium">{{ title }}</strong>
			<small class="text-xs leading-5 text-muted-foreground">{{ description }}</small>
		</span>
		<ChevronRight
			class="mt-0.5 size-4 shrink-0 text-muted-foreground transition-transform duration-200 ease-out group-hover/tool:translate-x-0.5 rtl:-scale-x-100 rtl:group-hover/tool:-translate-x-0.5"
			aria-hidden="true"
		/>
	</RouterLink>
</template>
