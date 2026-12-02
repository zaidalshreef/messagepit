<script setup>
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { ChevronRight, ExternalLink } from "lucide-vue-next";
import { t } from "../../stores/locale";

const props = defineProps({
	to: { type: [String, Object], default: null },
	href: { type: String, default: "" },
	icon: { type: [Object, Function], required: true },
	title: { type: String, required: true },
	description: { type: String, default: "" },
	titleTag: { type: String, default: "strong" },
	titleId: { type: String, default: undefined },
});

const external = computed(() => !props.to && !!props.href);
const tag = computed(() => {
	if (props.to) return RouterLink;
	return props.href ? "a" : "button";
});
const tagAttrs = computed(() => {
	if (props.to) return { to: props.to };
	if (props.href) return { href: props.href, target: "_blank", rel: "noopener noreferrer" };
	return { type: "button" };
});
</script>

<template>
	<component
		:is="tag"
		v-bind="tagAttrs"
		class="mp-press group/row flex w-full min-h-[var(--density-row)] items-center gap-[var(--density-gap)] px-4 py-2.5 text-start text-foreground no-underline transition-colors duration-150 ease-out hover:bg-accent/60 hover:text-foreground focus-visible:outline-offset-[-3px]! active:bg-accent"
	>
		<span
			class="grid size-8 shrink-0 place-items-center rounded-md border border-border bg-background text-primary transition-colors duration-150 group-hover/row:border-primary/30"
			aria-hidden="true"
		>
			<component :is="icon" class="size-4" />
		</span>
		<span class="grid min-w-0 flex-1 gap-0.5">
			<component :is="titleTag" :id="titleId" class="m-0 text-sm leading-5 font-medium text-foreground">
				{{ title }}
			</component>
			<small v-if="description" class="text-xs leading-5 text-muted-foreground">{{ description }}</small>
		</span>
		<span v-if="external" class="sr-only">{{ t("Open in new tab") }}</span>
		<ExternalLink
			v-if="external"
			class="size-4 shrink-0 text-muted-foreground transition-transform duration-150 ease-out"
			aria-hidden="true"
		/>
		<ChevronRight
			v-else
			class="size-4 shrink-0 text-muted-foreground transition-transform duration-150 ease-out rtl:-scale-x-100 group-hover/row:translate-x-0.5 rtl:group-hover/row:-translate-x-0.5"
			aria-hidden="true"
		/>
	</component>
</template>
