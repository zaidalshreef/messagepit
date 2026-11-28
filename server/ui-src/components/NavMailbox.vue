<script setup>
import { computed, ref } from "vue";
import NavSelected from "../components/NavSelected.vue";
import AjaxLoader from "./AjaxLoader.vue";
import ConfirmDialog from "./ConfirmDialog.vue";
import { Badge } from "@/components/ui/badge";
import { useRouter } from "vue-router";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { mailboxHome, useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const emit = defineEmits(["loadMessages"]);

const router = useRouter();
const { loading, del, put, resolve, formatNumber, getPaginationParams, hideNav } = useCommon();

const markAllReadOpen = ref(false);
const deleteAllOpen = ref(false);

const markAllReadDescription = computed(() =>
	t("This will mark {count} messages as read.", { count: formatNumber(mailbox.unread) }),
);

const deleteAllDescription = computed(() =>
	t("This will permanently delete {count} messages.", {
		count: formatNumber(mailbox.total),
	}),
);

const navItemClass =
	"flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground no-underline transition-colors duration-150 hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

function reloadInbox() {
	const paginationParams = getPaginationParams();
	const reload = !paginationParams?.start;

	router.push(mailboxHome);
	if (reload) {
		loadMessages();
	}
}

function loadMessages() {
	hideNav();
	emit("loadMessages");
}

function markAllRead() {
	put(resolve(`/api/v1/messages`), { read: true }, () => {
		window.scrollInPlace = true;
		loadMessages();
	});
}

function deleteAllMessages() {
	del(resolve(`/api/v1/messages`), false, () => {
		pagination.start = 0;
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

	<nav
		class="my-2 grid gap-0.5"
		:class="mailbox.uiConfig.Label ? 'mt-0' : ''"
		data-legacy-body="body-localized"
		:aria-label="t('Inbox')"
	>
		<button type="button" :class="[navItemClass, 'bg-accent/70 font-medium']" @click="reloadInbox">
			<i v-if="mailbox.connected" class="bi bi-envelope-fill shrink-0" aria-hidden="true"></i>
			<i v-else class="bi bi-arrow-clockwise shrink-0" aria-hidden="true"></i>
			<span class="min-w-0 flex-1 truncate">{{ t("Inbox") }}</span>
			<Badge v-if="mailbox.unread" variant="secondary" class="ms-auto font-normal" :title="t('Unread messages')">
				{{ formatNumber(mailbox.unread) }}
			</Badge>
		</button>

		<template v-if="!mailbox.selected.length">
			<button type="button" :class="navItemClass" :disabled="!mailbox.unread" @click="requestMarkAllRead">
				<i class="bi bi-eye-fill shrink-0" aria-hidden="true"></i>
				{{ t("Mark all read") }}
			</button>
			<!-- checking if MessageRelay is defined prevents UI flicker while loading -->
			<template v-if="mailbox.uiConfig.MessageRelay && !mailbox.uiConfig.HideDeleteAllButton">
				<button type="button" :class="navItemClass" :disabled="!mailbox.total" @click="requestDeleteAll">
					<i class="bi bi-trash-fill shrink-0 text-destructive" aria-hidden="true"></i>
					{{ t("Delete all") }}
				</button>
			</template>
		</template>

		<NavSelected @load-messages="loadMessages" />
	</nav>

	<ConfirmDialog
		v-model:open="markAllReadOpen"
		:title="t('Mark all messages as read?')"
		:description="markAllReadDescription"
		:confirm-label="t('Confirm')"
		confirm-variant="default"
		@confirm="markAllRead"
	/>
	<ConfirmDialog
		v-model:open="deleteAllOpen"
		:title="t('Delete all messages?')"
		:description="deleteAllDescription"
		:confirm-label="t('Delete')"
		confirm-variant="danger"
		@confirm="deleteAllMessages"
	/>

	<AjaxLoader :loading="loading" />
</template>
