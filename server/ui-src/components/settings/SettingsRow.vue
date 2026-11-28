<script setup>
import { computed } from "vue";
import { RouterLink } from "vue-router";
import { t } from "../../stores/locale";

const props = defineProps({
	to: { type: [String, Object], default: null },
	href: { type: String, default: "" },
	icon: { type: String, required: true },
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
		class="group/row flex w-full items-center gap-3.5 px-5 py-3.5 text-start text-foreground no-underline transition-colors duration-150 ease-out hover:bg-accent/60 hover:text-foreground focus-visible:outline-offset-[-3px]! active:bg-accent"
	>
		<span
			class="grid size-9 shrink-0 place-items-center rounded-lg border border-border bg-background text-base text-[var(--primary)] transition-colors duration-150 group-hover/row:border-primary/30"
			aria-hidden="true"
		>
			<i class="bi" :class="icon"></i>
		</span>
		<span class="grid min-w-0 flex-1 gap-0.5">
			<component :is="titleTag" :id="titleId" class="m-0 text-sm leading-5 font-medium text-foreground">
				{{ title }}
			</component>
			<small v-if="description" class="text-[0.8125rem] leading-5 text-muted-foreground">{{ description }}</small>
		</span>
		<span v-if="external" class="sr-only">{{ t("Open in new tab") }}</span>
		<i
			class="bi shrink-0 text-muted-foreground transition-transform duration-150 ease-out rtl:-scale-x-100"
			:class="
				external
					? 'bi-box-arrow-up-right'
					: 'bi-chevron-right group-hover/row:translate-x-0.5 rtl:group-hover/row:-translate-x-0.5'
			"
			aria-hidden="true"
		></i>
	</component>
</template>
