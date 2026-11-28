<script setup>
import { ref, computed, watch } from "vue";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { useCommon } from "../composables/useCommon";
import { tagSearchRoute } from "../composables/emailTagSearch";
import { locale, t } from "../stores/locale";
import SMSScheduleStatus from "./SMSScheduleStatus.vue";
import SMSQueueStatus from "./SMSQueueStatus.vue";
import { Empty, EmptyDescription, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import "dayjs/locale/ar";

dayjs.extend(relativeTime);

const props = defineProps({
	loadingMessages: {
		type: Number,
		default: 0,
	},
	messages: {
		type: Array,
		default: null,
	},
	routeBase: {
		type: String,
		default: "/view/",
	},
	emptyText: {
		type: String,
		default: "No messages in your mailbox",
	},
});

const { colorHash, getFileSize, getSearch } = useCommon();

const tick = ref(0);

setInterval(() => {
	tick.value++;
}, 30000);

watch(
	locale,
	(value) => {
		dayjs.locale(value === "ar" ? "ar" : "en");
		tick.value++;
	},
	{ immediate: true },
);

const msgList = computed(() => {
	return props.messages !== null ? props.messages : mailbox.messages;
});

function getRelativeCreated(message) {
	const d = new Date(message.Created);
	return dayjs(d).fromNow();
}

function getPrimaryEmailTo(message) {
	if (message.To && message.To.length > 0) {
		return message.To[0].Address;
	}

	return t("[ Undisclosed recipients ]");
}

function isSelected(id) {
	return mailbox.selected.indexOf(id) !== -1;
}

function toggleSelected(e, id) {
	e.preventDefault();

	if (isSelected(id)) {
		mailbox.selected = mailbox.selected.filter((ele) => {
			return ele !== id;
		});
	} else {
		mailbox.selected.push(id);
	}
}

function selectRange(e, id) {
	e.preventDefault();

	let selecting = false;
	const lastSelected = mailbox.selected.length > 0 && mailbox.selected[mailbox.selected.length - 1];
	if (lastSelected === id) {
		mailbox.selected = mailbox.selected.filter((ele) => {
			return ele !== id;
		});
		return;
	}

	if (lastSelected === false) {
		mailbox.selected.push(id);
		return;
	}

	for (const d of mailbox.messages) {
		if (selecting) {
			if (!isSelected(d.ID)) {
				mailbox.selected.push(d.ID);
			}
			if (d.ID === lastSelected || d.ID === id) {
				break;
			}
		} else if (d.ID === id || d.ID === lastSelected) {
			if (!isSelected(d.ID)) {
				mailbox.selected.push(d.ID);
			}
			selecting = true;
		}
	}
}
</script>

<template>
	<!-- tick drives relative time updates -->
	<div :data-tick="tick" class="hidden" aria-hidden="true"></div>
	<template v-if="msgList && msgList.length">
		<nav class="my-2 flex flex-col gap-0.5" data-legacy-body="body-localized" :aria-label="t('Messages')">
			<RouterLink
				v-for="(message, idx) in msgList"
				:id="message.ID"
				:key="'message_' + message.ID"
				:to="routeBase + message.ID"
				class="message group relative grid gap-0.5 rounded-md px-3 py-2.5 text-sm transition-[background-color,color,opacity,box-shadow] duration-150 ease-out hover:bg-accent/60"
				:class="[
					message.Read ? 'read opacity-80' : 'font-medium',
					isSelected(message.ID) ? 'selected bg-accent/80 ring-1 ring-border' : '',
				]"
				:style="{ '--mp-i': Math.min(idx, 12) }"
				@click.meta="toggleSelected($event, message.ID)"
				@click.ctrl="toggleSelected($event, message.ID)"
				@click.shift="selectRange($event, message.ID)"
			>
				<span v-if="!message.Read" class="sr-only">{{ t("Unread") }}.</span>
				<span
					v-if="!message.Read"
					class="absolute start-1.5 top-3.5 size-1.5 rounded-full bg-primary"
					aria-hidden="true"
				></span>
				<div
					class="grid gap-1 ps-2.5 lg:grid-cols-[minmax(0,11rem)_minmax(0,1fr)_4.5rem_5.5rem] lg:items-start"
				>
					<div class="min-w-0">
						<div
							class="mb-0.5 flex items-center justify-between gap-2 text-[0.7rem] text-muted-foreground lg:hidden"
						>
							<span class="min-w-0 truncate">{{ getRelativeCreated(message) }}</span>
							<i v-if="message.Attachments" class="bi bi-paperclip shrink-0" aria-hidden="true"></i>
						</div>
						<div v-if="message.From" class="privacy min-w-0 truncate text-xs">
							<strong
								:class="message.Read ? 'font-medium' : 'font-semibold'"
								:title="t('From') + ': ' + message.From.Address"
							>
								{{ message.From.Name ? message.From.Name : message.From.Address }}
							</strong>
						</div>
						<div class="privacy truncate text-[0.7rem] text-muted-foreground">
							{{ t("To") }}: <bdi dir="ltr">{{ getPrimaryEmailTo(message) }}</bdi>
							<span v-if="message.To && message.To.length > 1"> [+{{ message.To.length - 1 }}] </span>
						</div>
					</div>
					<div class="min-w-0">
						<div class="truncate text-xs" :class="message.Read ? '' : 'font-semibold'">
							{{ message.Subject !== "" ? message.Subject : t("[ no subject ]") }}
							<span v-if="message.Snippet !== ''" class="font-normal text-muted-foreground">
								— {{ message.Snippet }}
							</span>
						</div>
						<SMSScheduleStatus :schedule="message.Schedule || null" />
						<SMSQueueStatus :queue="message.Queue || null" />
						<div v-if="message.Tags.length" class="mt-1 flex flex-wrap gap-1">
							<RouterLink
								v-for="tag in message.Tags"
								:key="tag"
								class="devlab-legacy-tag inline-flex max-w-full truncate rounded px-1.5 py-0 text-[0.65rem] text-white"
								:to="tagSearchRoute(tag, pagination.limit, pagination.defaultLimit)"
								:style="{
									backgroundColor: mailbox.showTagColors ? colorHash(tag) : 'var(--muted-foreground)',
								}"
								:title="t('Filter messages tagged with {tag}', { tag })"
								@click="pagination.start = 0"
							>
								{{ tag }}
							</RouterLink>
						</div>
					</div>
					<div class="hidden items-center justify-end gap-1 text-[0.7rem] text-muted-foreground lg:flex">
						<i v-if="message.Attachments" class="bi bi-paperclip" aria-hidden="true"></i>
						{{ getFileSize(message.Size) }}
					</div>
					<div class="hidden text-end text-[0.7rem] text-muted-foreground lg:block">
						{{ getRelativeCreated(message) }}
					</div>
				</div>
			</RouterLink>
		</nav>
	</template>
	<template v-else>
		<Empty class="devlab-channel-empty border-0 bg-transparent" role="status" data-legacy-body="body-localized">
			<EmptyMedia>
				<i class="bi bi-inbox" aria-hidden="true"></i>
			</EmptyMedia>
			<template v-if="loadingMessages > 0">
				<EmptyTitle>{{ t("Loading messages...") }}</EmptyTitle>
			</template>
			<template v-else-if="getSearch()">
				<EmptyTitle>
					{{ t("No results for") }} <code dir="ltr">{{ getSearch() }}</code>
				</EmptyTitle>
			</template>
			<template v-else>
				<EmptyTitle>{{ t(emptyText) }}</EmptyTitle>
				<EmptyDescription>{{ t("Captured messages will appear here.") }}</EmptyDescription>
			</template>
		</Empty>
	</template>
</template>
