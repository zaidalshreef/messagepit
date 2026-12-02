<script setup>
import { computed, ref } from "vue";
import { ArrowLeft, Eye, Trash2 } from "lucide-vue-next";
import NavSelected from "../components/NavSelected.vue";
import AjaxLoader from "./AjaxLoader.vue";
import ConfirmDialog from "./ConfirmDialog.vue";
import { Badge } from "@/components/ui/badge";
import { useRouter } from "vue-router";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { mailboxHome, useCommon } from "../composables/useCommon";

const emit = defineEmits(["loadMessages"]);

const router = useRouter();
const { loading, del, put, resolve, formatNumber, getSearch, hideNav } = useCommon();

const markAllReadOpen = ref(false);
const deleteAllOpen = ref(false);

const markAllReadDescription = computed(() => {
	const n = mailbox.messages_unread || 0;
	const plural = n > 1 ? "s" : "";
	return `This will mark ${formatNumber(n)} message${plural} matching ${getSearch()} as read.`;
});

const deleteAllDescription = computed(() => {
	const n = mailbox.count || 0;
	const plural = n > 1 ? "s" : "";
	return `This will permanently delete ${formatNumber(n)} message${plural} matching ${getSearch()}.`;
});

const navItemClass =
	"mp-press flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground no-underline transition-[color,background-color,transform] duration-150 ease-out hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

function loadMessages() {
	hideNav();
	emit("loadMessages");
}

function deleteAllMessages() {
	const s = getSearch();
	if (!s) {
		return;
	}

	let uri = resolve(`/api/v1/search`) + "?query=" + encodeURIComponent(s);
	if (mailbox.timeZone !== "" && (s.indexOf("after:") !== -1 || s.indexOf("before:") !== -1)) {
		uri += "&tz=" + encodeURIComponent(mailbox.timeZone);
	}

	del(uri, false, () => {
		router.push(mailboxHome);
	});
}

function markAllRead() {
	const s = getSearch();
	if (!s) {
		return;
	}

	let uri = resolve(`/api/v1/messages`);
	if (mailbox.timeZone !== "" && (s.indexOf("after:") !== -1 || s.indexOf("before:") !== -1)) {
		uri += "?tz=" + encodeURIComponent(mailbox.timeZone);
	}

	put(uri, { read: true, search: s }, () => {
		window.scrollInPlace = true;
		loadMessages();
	});
}

function requestMarkAllRead() {
	if (mailbox.skipConfirmations) {
		markAllRead();
		return;
	}
	markAllReadOpen.value = true;
}

function requestDeleteAll() {
	if (mailbox.skipConfirmations) {
		deleteAllMessages();
		return;
	}
	deleteAllOpen.value = true;
}
</script>

<template>
	<div
		v-if="mailbox.uiConfig.Label"
		class="my-2 w-full truncate rounded-md bg-[var(--primary)] px-3 py-2 text-center text-xs font-normal leading-4 text-[var(--primary-foreground)]"
	>
		{{ mailbox.uiConfig.Label }}
	</div>

	<nav class="my-2 grid gap-0.5" :class="mailbox.uiConfig.Label ? 'mt-0' : ''" aria-label="Search mailbox">
		<RouterLink :to="mailboxHome" :class="navItemClass" @click="pagination.start = 0">
			<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
			<span class="min-w-0 flex-1 truncate">Inbox</span>
			<Badge v-if="mailbox.unread" variant="secondary" class="ms-auto font-normal" title="Unread messages">
				{{ formatNumber(mailbox.unread) }}
			</Badge>
		</RouterLink>

		<template v-if="!mailbox.selected.length">
			<button
				type="button"
				:class="navItemClass"
				:disabled="!mailbox.messages_unread"
				@click="requestMarkAllRead"
			>
				<Eye class="size-4 shrink-0" aria-hidden="true" />
				Mark all read
			</button>
			<!-- checking if MessageRelay is defined prevents UI flicker while loading -->
			<template v-if="mailbox.uiConfig.MessageRelay && !mailbox.uiConfig.HideDeleteAllButton">
				<button type="button" :class="navItemClass" :disabled="!mailbox.count" @click="requestDeleteAll">
					<Trash2 class="size-4 shrink-0 text-destructive" aria-hidden="true" />
					Delete all
				</button>
			</template>
		</template>

		<NavSelected @load-messages="loadMessages" />
	</nav>

	<ConfirmDialog
		v-model:open="markAllReadOpen"
		title="Mark all search results as read?"
		:description="markAllReadDescription"
		confirm-label="Confirm"
		confirm-variant="default"
		@confirm="markAllRead"
	/>
	<ConfirmDialog
		v-model:open="deleteAllOpen"
		title="Delete all messages matching search?"
		:description="deleteAllDescription"
		confirm-label="Delete"
		confirm-variant="danger"
		@confirm="deleteAllMessages"
	/>

	<AjaxLoader :loading="loading" />
</template>
