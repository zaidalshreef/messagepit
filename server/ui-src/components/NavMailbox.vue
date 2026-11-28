<script setup>
import NavSelected from "../components/NavSelected.vue";
import AjaxLoader from "./AjaxLoader.vue";
import { useRouter } from "vue-router";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { mailboxHome, useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const emit = defineEmits(["loadMessages"]);

const router = useRouter();
const { loading, del, put, resolve, formatNumber, getPaginationParams, hideNav } = useCommon();

defineProps({
	modals: {
		type: Boolean,
		default: false,
	},
});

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
</script>

<template>
	<template v-if="!modals">
		<div v-if="mailbox.uiConfig.Label" class="text-center badge text-bg-primary py-2 my-2 w-100">
			<div class="text-truncate fw-normal" style="line-height: 1rem">
				{{ mailbox.uiConfig.Label }}
			</div>
		</div>

		<div class="list-group my-2" :class="mailbox.uiConfig.Label ? 'mt-0' : ''" data-legacy-body="body-localized">
			<button class="list-group-item list-group-item-action active" @click="reloadInbox">
				<i v-if="mailbox.connected" class="bi bi-envelope-fill me-1"></i>
				<i v-else class="bi bi-arrow-clockwise me-1"></i>
				<span class="ms-1">{{ t("Inbox") }}</span>
				<span
					v-if="mailbox.unread"
					class="badge rounded-pill ms-1 float-end text-bg-secondary"
					:title="t('Unread messages')"
				>
					{{ formatNumber(mailbox.unread) }}
				</span>
			</button>

			<template v-if="!mailbox.selected.length">
				<button
					v-if="mailbox.skipConfirmations"
					class="list-group-item list-group-item-action"
					:disabled="!mailbox.unread"
					@click="markAllRead"
				>
					<i class="bi bi-eye-fill me-1"></i>
					{{ t("Mark all read") }}
				</button>
				<button
					v-else
					class="list-group-item list-group-item-action"
					data-bs-toggle="modal"
					data-bs-target="#MarkAllReadModal"
					:disabled="!mailbox.unread"
				>
					<i class="bi bi-eye-fill me-1"></i>
					{{ t("Mark all read") }}
				</button>
				<!-- checking if MessageRelay is defined prevents UI flicker while loading -->
				<template v-if="mailbox.uiConfig.MessageRelay && !mailbox.uiConfig.HideDeleteAllButton">
					<button
						v-if="mailbox.skipConfirmations"
						class="list-group-item list-group-item-action"
						:disabled="!mailbox.total"
						@click="deleteAllMessages"
					>
						<i class="bi bi-trash-fill me-1 text-danger"></i>
						{{ t("Delete all") }}
					</button>
					<button
						v-else
						class="list-group-item list-group-item-action"
						data-bs-toggle="modal"
						data-bs-target="#DeleteAllModal"
						:disabled="!mailbox.total"
					>
						<i class="bi bi-trash-fill me-1 text-danger"></i>
						{{ t("Delete all") }}
					</button>
				</template>
			</template>

			<NavSelected @load-messages="loadMessages" />
		</div>
	</template>

	<template v-else>
		<!-- Modals -->
		<div
			id="MarkAllReadModal"
			class="modal fade"
			tabindex="-1"
			aria-labelledby="MarkAllReadModalLabel"
			aria-hidden="true"
			data-legacy-body="body-localized"
		>
			<div class="modal-dialog">
				<div class="modal-content">
					<div class="modal-header">
						<h5 id="MarkAllReadModalLabel" class="modal-title">{{ t("Mark all messages as read?") }}</h5>
						<button
							type="button"
							class="btn-close"
							data-bs-dismiss="modal"
							:aria-label="t('Close')"
						></button>
					</div>
					<div class="modal-body">
						{{ t("This will mark {count} messages as read.", { count: formatNumber(mailbox.unread) }) }}
					</div>
					<div class="modal-footer">
						<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">
							{{ t("Cancel") }}
						</button>
						<button type="button" class="btn btn-success" data-bs-dismiss="modal" @click="markAllRead">
							{{ t("Confirm") }}
						</button>
					</div>
				</div>
			</div>
		</div>

		<div
			id="DeleteAllModal"
			class="modal fade"
			tabindex="-1"
			aria-labelledby="DeleteAllModalLabel"
			aria-hidden="true"
			data-legacy-body="body-localized"
		>
			<div class="modal-dialog">
				<div class="modal-content">
					<div class="modal-header">
						<h5 id="DeleteAllModalLabel" class="modal-title">{{ t("Delete all messages?") }}</h5>
						<button
							type="button"
							class="btn-close"
							data-bs-dismiss="modal"
							:aria-label="t('Close')"
						></button>
					</div>
					<div class="modal-body">
						{{
							t("This will permanently delete {count} messages.", {
								count: formatNumber(mailbox.total),
							})
						}}
					</div>
					<div class="modal-footer">
						<button type="button" class="btn btn-outline-secondary" data-bs-dismiss="modal">
							{{ t("Cancel") }}
						</button>
						<button type="button" class="btn btn-danger" data-bs-dismiss="modal" @click="deleteAllMessages">
							{{ t("Delete") }}
						</button>
					</div>
				</div>
			</div>
		</div>
	</template>

	<AjaxLoader :loading="loading" />
</template>
