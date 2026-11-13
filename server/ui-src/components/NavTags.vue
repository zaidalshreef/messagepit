<script setup>
import { useRouter } from "vue-router";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { mailboxHome, useCommon } from "../composables/useCommon";
import { exactTagTerm, tagSearchRoute } from "../composables/emailTagSearch";

const router = useRouter();
const { colorHash, hideNav } = useCommon();

function escapeRegex(value) {
	return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function tagPatterns(tag, includeNegation = false) {
	const exact = escapeRegex(exactTagTerm(tag));
	const legacy = escapeRegex(tag);
	const negation = includeNegation ? "[!-]?" : "";
	return [
		new RegExp(`(^|\\s)${negation}${exact}(?=$|\\s)`),
		new RegExp(`(^|\\s)${negation}tag:("${legacy}"|${legacy})(?=$|\\s)`, "i"),
	];
}

function inSearch(tag) {
	const urlParams = new URLSearchParams(window.location.search);
	const query = urlParams.get("q");
	if (!query) {
		return false;
	}

	return tagPatterns(tag).some((pattern) => pattern.test(query));
}

function toggleTag(e, tag) {
	e.preventDefault();

	const urlParams = new URLSearchParams(window.location.search);
	let query = urlParams.get("q") ? urlParams.get("q") : "";

	const found = tagPatterns(tag, true).find((pattern) => pattern.test(query));
	if (found) {
		query = query.replace(found, "$1");
	} else {
		query = query + " " + exactTagTerm(tag);
	}

	query = query.trim();

	if (query === "") {
		router.push(mailboxHome);
	} else {
		const params = new URLSearchParams({
			q: query,
			start: pagination.start.toString(),
			limit: pagination.limit.toString(),
		});
		router.push("/search?" + params.toString());
	}
}
</script>

<template>
	<template v-if="mailbox.tags && mailbox.tags.length">
		<div class="mt-4 text-muted">
			<button class="btn btn-sm dropdown-toggle" data-bs-toggle="dropdown" aria-expanded="false">Tags</button>
			<ul class="dropdown-menu dropdown-menu-end">
				<li>
					<button class="dropdown-item" data-bs-toggle="modal" data-bs-target="#EditTagsModal">
						Edit tags
					</button>
				</li>
				<li>
					<button class="dropdown-item" @click="mailbox.showTagColors = !mailbox.showTagColors">
						<template v-if="mailbox.showTagColors">Hide</template>
						<template v-else>Show</template>
						tag colors
					</button>
				</li>
			</ul>
		</div>
		<div class="list-group mt-1 mb-2">
			<RouterLink
				v-for="tag in mailbox.tags"
				:key="tag"
				:to="tagSearchRoute(tag, pagination.limit, pagination.defaultLimit)"
				:style="mailbox.showTagColors ? { borderLeftColor: colorHash(tag), borderLeftWidth: '4px' } : ''"
				class="list-group-item list-group-item-action small px-2 devlab-sidebar-tag"
				:title="tag"
				:class="inSearch(tag) ? 'active' : ''"
				@click.exact="hideNav"
				@click="pagination.start = 0"
				@click.meta="toggleTag($event, tag)"
				@click.ctrl="toggleTag($event, tag)"
			>
				<i v-if="inSearch(tag)" class="bi bi-tag-fill"></i>
				<i v-else class="bi bi-tag"></i>
				<span dir="auto">{{ tag }}</span>
			</RouterLink>
		</div>
	</template>
</template>
