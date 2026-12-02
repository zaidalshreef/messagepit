<script setup>
defineProps({
	headingId: { type: String, required: true },
	title: { type: String, required: true },
	description: { type: String, default: "" },
	eyebrow: { type: String, default: "" },
});
</script>

<template>
	<section :aria-labelledby="headingId" class="mp-card scroll-mt-6 text-card-foreground">
		<header class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2 px-4 py-[var(--density-card)]">
			<div class="grid min-w-0 gap-1">
				<p v-if="eyebrow" class="m-0 text-xs font-medium tracking-tight text-muted-foreground">{{ eyebrow }}</p>
				<h2 :id="headingId" class="m-0 text-sm font-semibold tracking-tight text-foreground">
					{{ title }}
				</h2>
				<p v-if="description" class="m-0 max-w-2xl text-sm text-pretty text-muted-foreground">
					{{ description }}
				</p>
			</div>
			<slot name="actions" />
		</header>
		<div class="divide-y divide-border overflow-hidden rounded-b-[inherit] border-t border-border">
			<slot />
		</div>
	</section>
</template>
