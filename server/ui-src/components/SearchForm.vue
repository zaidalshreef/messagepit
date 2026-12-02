<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Search, X } from "lucide-vue-next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Kbd } from "@/components/ui/kbd";
import { pagination } from "../stores/pagination";
import { mailboxHome } from "../composables/useCommon";
import { t } from "../stores/locale";

const emit = defineEmits(["loadMessages"]);

const route = useRoute();
const router = useRouter();

const search = ref("");

function focusLegacySearch(event) {
	if (event.key !== "/" || event.metaKey || event.ctrlKey || event.altKey) return;
	const target = event.target;
	if (target instanceof HTMLElement) {
		const tag = target.tagName;
		if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable) return;
	}
	event.preventDefault();
	document.getElementById("legacy-message-search")?.focus?.();
}

onMounted(() => window.addEventListener("keydown", focusLegacySearch));
onBeforeUnmount(() => window.removeEventListener("keydown", focusLegacySearch));

function searchFromURL() {
	const urlParams = new URLSearchParams(window.location.search);
	search.value = urlParams.get("q") ? urlParams.get("q") : "";
}

function doSearch(e) {
	pagination.start = 0;
	if (search.value === "") {
		router.push(mailboxHome);
	} else {
		const urlParams = new URLSearchParams(window.location.search);
		const curr = urlParams.get("q");
		if (curr && curr === search.value) {
			pagination.start = 0;
			emit("loadMessages");
		}
		const p = {
			q: search.value,
		};
		if (pagination.start > 0) {
			p.start = pagination.start.toString();
		}
		if (pagination.limit !== pagination.defaultLimit) {
			p.limit = pagination.limit.toString();
		}

		const params = new URLSearchParams(p);
		router.push("/search?" + params.toString());
	}

	e.preventDefault();
}

function resetSearch() {
	search.value = "";
	router.push(mailboxHome);
}

watch(route, () => {
	searchFromURL();
});

searchFromURL();
</script>

<template>
	<form class="min-w-0 flex-1" data-legacy-body="body-localized" @submit="doSearch">
		<div class="relative min-w-0">
			<label class="sr-only" for="legacy-message-search">{{ t("Search") }}</label>
			<Search
				class="pointer-events-none absolute start-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
				aria-hidden="true"
			/>
			<Input
				id="legacy-message-search"
				v-model.trim="search"
				type="search"
				class="ps-8 pe-16"
				:placeholder="t('Search messages…')"
				dir="auto"
				name="q"
				autocomplete="off"
				spellcheck="false"
			/>
			<div class="absolute end-1 top-1/2 flex -translate-y-1/2 items-center gap-0.5">
				<Button
					v-if="search != ''"
					type="button"
					variant="ghost"
					size="icon-sm"
					class="text-muted-foreground"
					:aria-label="t('Clear search')"
					@click="resetSearch"
				>
					<X class="size-3.5" aria-hidden="true" />
				</Button>
				<Kbd class="pointer-events-none hidden sm:inline-flex">/</Kbd>
			</div>
		</div>
	</form>
</template>
