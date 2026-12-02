<script setup>
import { useRouter } from "vue-router";
import { ChevronDown, Tag } from "lucide-vue-next";
import { Button } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { mailboxHome, useCommon } from "../composables/useCommon";
import { exactTagTerm, tagSearchRoute } from "../composables/emailTagSearch";

const router = useRouter();
const { colorHash, hideNav } = useCommon();

const tagItemClass =
	"devlab-sidebar-tag mp-press flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-xs text-foreground no-underline transition-[color,background-color,transform] duration-150 ease-out hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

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
		<div class="mt-4 flex items-center justify-between gap-2">
			<p class="m-0 text-xs font-medium tracking-tight text-muted-foreground">Tags</p>
			<DropdownMenu>
				<DropdownMenuTrigger as-child>
					<Button type="button" variant="ghost" size="sm" class="h-7 px-2 text-xs">
						Options
						<ChevronDown class="size-3.5" aria-hidden="true" />
					</Button>
				</DropdownMenuTrigger>
				<DropdownMenuContent align="end" class="w-44">
					<DropdownMenuItem @select="mailbox.editTagsDialogOpen = true">Edit tags</DropdownMenuItem>
					<DropdownMenuItem @select="mailbox.showTagColors = !mailbox.showTagColors">
						{{ mailbox.showTagColors ? "Hide" : "Show" }} tag colors
					</DropdownMenuItem>
				</DropdownMenuContent>
			</DropdownMenu>
		</div>
		<nav class="mt-1 mb-2 grid gap-0.5" aria-label="Tags">
			<RouterLink
				v-for="tag in mailbox.tags"
				:key="tag"
				:to="tagSearchRoute(tag, pagination.limit, pagination.defaultLimit)"
				:style="mailbox.showTagColors ? { borderLeftColor: colorHash(tag), borderLeftWidth: '4px' } : undefined"
				:class="[tagItemClass, inSearch(tag) ? 'bg-accent font-medium' : '']"
				:title="tag"
				@click.exact="hideNav"
				@click="pagination.start = 0"
				@click.meta="toggleTag($event, tag)"
				@click.ctrl="toggleTag($event, tag)"
			>
				<Tag
					class="size-4 shrink-0"
					:fill="inSearch(tag) ? 'currentColor' : 'none'"
					aria-hidden="true"
				/>
				<span class="min-w-0 truncate" dir="auto">{{ tag }}</span>
			</RouterLink>
		</nav>
	</template>
</template>
