<script setup>
defineProps({
	to: { type: [String, Object], required: true },
	icon: { type: String, required: true },
	title: { type: String, required: true },
	description: { type: String, required: true },
});
</script>

<template>
	<RouterLink
		:to="to"
		class="group/tool flex h-full items-start gap-3 rounded-lg border border-border bg-card p-3.5 text-foreground no-underline shadow-xs transition-[border-color,background-color,box-shadow,translate] duration-200 ease-out hover:-translate-y-px hover:border-primary/40 hover:bg-accent/40 hover:text-foreground hover:shadow-sm motion-reduce:hover:translate-y-0"
	>
		<span
			class="grid size-8 shrink-0 place-items-center rounded-md bg-primary/10 text-[0.95rem] text-[var(--primary)]"
			aria-hidden="true"
		>
			<i class="bi" :class="icon"></i>
		</span>
		<span class="grid min-w-0 flex-1 gap-0.5">
			<strong class="text-sm leading-5 font-medium">{{ title }}</strong>
			<small class="text-[0.8125rem] leading-5 text-muted-foreground">{{ description }}</small>
		</span>
		<i
			class="bi bi-chevron-right mt-0.5 shrink-0 text-xs text-muted-foreground transition-transform duration-200 ease-out group-hover/tool:translate-x-0.5 rtl:-scale-x-100 rtl:group-hover/tool:-translate-x-0.5"
			aria-hidden="true"
		></i>
	</RouterLink>
</template>
