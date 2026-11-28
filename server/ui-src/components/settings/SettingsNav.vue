<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { t } from "../../stores/locale";

const props = defineProps({
	/* [{ id, label, icon }] where id is the id of the section element to observe and link to */
	items: { type: Array, required: true },
});

const active = ref(props.items[0]?.id ?? "");
const list = ref(null);
const intersecting = new Set();
let observer = null;
let scroller = null;
let lockedUntil = 0;

function findScroller(element) {
	for (let node = element?.parentElement; node && node !== document.body; node = node.parentElement) {
		if (/(auto|scroll)/.test(getComputedStyle(node).overflowY)) return node;
	}
	return null;
}

function scrolledToEnd() {
	const element = scroller || document.scrollingElement;
	return element.scrollTop > 0 && element.scrollTop + element.clientHeight >= element.scrollHeight - 2;
}

/* The active section is the last one whose top has crossed into the upper quarter of the scroller. */
function sync() {
	if (performance.now() < lockedUntil) return;
	const ids = props.items.map((item) => item.id);
	const next = scrolledToEnd() ? ids.at(-1) : ids.filter((id) => intersecting.has(id)).at(-1);
	if (next) active.value = next;
}

function observe() {
	observer?.disconnect();
	intersecting.clear();
	observer = new IntersectionObserver(
		(entries) => {
			for (const entry of entries) {
				if (entry.isIntersecting) intersecting.add(entry.target.id);
				else intersecting.delete(entry.target.id);
			}
			sync();
		},
		{ root: scroller, rootMargin: "0px 0px -75% 0px" },
	);
	for (const item of props.items) {
		const target = document.getElementById(item.id);
		if (target) observer.observe(target);
	}
}

/* Smooth anchor scrolling passes through other sections; keep the chosen one highlighted meanwhile. */
function select(id) {
	active.value = id;
	lockedUntil = performance.now() + 900;
}

function revealHashTarget() {
	const target = document.getElementById(window.location.hash.slice(1));
	const section = target && props.items.find((item) => document.getElementById(item.id)?.contains(target));
	if (!section) return;
	if (target instanceof HTMLDetailsElement) target.open = true;
	select(section.id);
	target.scrollIntoView({ block: "start" });
}

onMounted(async () => {
	await nextTick();
	scroller = findScroller(list.value);
	observe();
	(scroller || window).addEventListener("scroll", sync, { passive: true });
	window.addEventListener("hashchange", revealHashTarget);
	revealHashTarget();
});

onBeforeUnmount(() => {
	observer?.disconnect();
	(scroller || window).removeEventListener("scroll", sync);
	window.removeEventListener("hashchange", revealHashTarget);
});

watch(
	() => props.items.map((item) => item.id).join(),
	() => nextTick(observe),
);

/* On narrow screens the links form a horizontal strip; keep the active one in view without scrolling the page. */
watch(active, async (id) => {
	await nextTick();
	const strip = list.value;
	if (!strip || strip.scrollWidth <= strip.clientWidth) return;
	const link = strip.querySelector(`a[href="#${id}"]`);
	if (!link) return;
	const stripBox = strip.getBoundingClientRect();
	const linkBox = link.getBoundingClientRect();
	let offset = 0;
	if (linkBox.left < stripBox.left) offset = linkBox.left - stripBox.left - 12;
	else if (linkBox.right > stripBox.right) offset = linkBox.right - stripBox.right + 12;
	if (!offset) return;
	const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
	strip.scrollBy({ left: offset, behavior: reduceMotion ? "auto" : "smooth" });
});
</script>

<template>
	<nav aria-labelledby="settings-toc-title" data-settings-toc="hub">
		<p id="settings-toc-title" class="m-0 px-2.5 pb-2 text-xs font-medium text-muted-foreground max-lg:sr-only">
			{{ t("Jump to") }}
		</p>
		<ul
			ref="list"
			role="list"
			class="flex list-none max-lg:-mx-1.5 max-lg:mb-0 max-lg:gap-2 max-lg:overflow-x-auto max-lg:p-1.5 lg:m-0 lg:flex-col lg:gap-0.5 lg:p-0"
		>
			<li v-for="item in items" :key="item.id" class="shrink-0">
				<a
					:href="`#${item.id}`"
					class="devlab-settings-toc-link settings-nav-link"
					:aria-current="active === item.id ? 'true' : undefined"
					@click="select(item.id)"
				>
					<i class="bi" :class="item.icon" aria-hidden="true"></i>
					<span>{{ item.label }}</span>
				</a>
			</li>
		</ul>
	</nav>
</template>

<style scoped>
/* .devlab-settings-toc-link is a fixture hook with unlayered legacy styles, so overrides live here. */
.settings-nav-link {
	position: relative;
	gap: 0.625rem;
	min-height: 2rem;
	padding: 0.375rem 0.625rem;
	border-radius: calc(var(--radius) - 2px);
	color: var(--muted-foreground);
	font-size: 0.8125rem;
	line-height: 1.25rem;
}
.settings-nav-link i {
	flex-shrink: 0;
	font-size: 0.875rem;
}
.settings-nav-link:hover {
	background: var(--accent);
	color: var(--foreground);
}
.settings-nav-link[aria-current="true"] {
	background: var(--accent);
	color: var(--foreground);
	font-weight: 500;
}
.settings-nav-link[aria-current="true"] i {
	color: var(--primary);
}
.settings-nav-link::before {
	content: "";
	position: absolute;
	inset-block: 0.45rem;
	inset-inline-start: 0;
	width: 2px;
	border-radius: 999px;
	background: var(--primary);
	opacity: 0;
	transform: scaleY(0.4);
	transition:
		opacity 150ms ease-out,
		transform 200ms var(--devlab-ease-out);
}
.settings-nav-link[aria-current="true"]::before {
	opacity: 1;
	transform: none;
}
@media (width < 64rem) {
	.settings-nav-link {
		border: 1px solid var(--border);
		border-radius: 999px;
		padding: 0.3125rem 0.75rem;
		background: var(--card);
		white-space: nowrap;
	}
	.settings-nav-link::before {
		display: none;
	}
	.settings-nav-link[aria-current="true"] {
		border-color: var(--primary);
		background: var(--primary);
		color: var(--primary-foreground);
	}
	.settings-nav-link[aria-current="true"] i {
		color: inherit;
	}
}
</style>
