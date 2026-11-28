<script setup>
import { ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { pagination } from "../stores/pagination";
import { mailboxHome } from "../composables/useCommon";
import { t } from "../stores/locale";

const emit = defineEmits(["loadMessages"]);

const route = useRoute();
const router = useRouter();

const search = ref("");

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
		<div class="flex gap-2">
			<div class="relative min-w-0 flex-1">
				<label class="visually-hidden" for="legacy-message-search">{{ t("Search") }}</label>
				<Input
					id="legacy-message-search"
					v-model.trim="search"
					type="search"
					class="pe-9"
					:placeholder="t('Search messages…')"
					dir="auto"
					name="q"
					autocomplete="off"
					spellcheck="false"
				/>
				<Button
					v-if="search != ''"
					type="button"
					variant="ghost"
					size="icon-sm"
					class="absolute end-1 top-1/2 -translate-y-1/2 text-muted-foreground"
					:aria-label="t('Clear search')"
					@click="resetSearch"
				>
					<i class="bi bi-x-circle" aria-hidden="true"></i>
				</Button>
			</div>
			<Button type="submit" variant="outline" size="icon" :aria-label="t('Search messages')">
				<i class="bi bi-search" aria-hidden="true"></i>
			</Button>
		</div>
	</form>
</template>
