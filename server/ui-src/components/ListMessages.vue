<script setup>
import { ref, computed, watch } from "vue";
import { Inbox } from "lucide-vue-next";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { locale, t } from "../stores/locale";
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

const { getSearch } = useCommon();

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

function emailRecipients(message) {
	if (!Array.isArray(message.To) || !message.To.length) {
		return t("[ Undisclosed recipients ]");
	}
	const list = message.To.map((address) => address?.Address || address?.Name || "")
		.filter(Boolean)
		.join(", ");
	return list || t("[ Undisclosed recipients ]");
}

function senderLabel(message) {
	if (!message.From) return "";
	return message.From.Name ? message.From.Name : message.From.Address;
}

</script>

<template>
	<!-- tick drives relative time updates -->
	<div :data-tick="tick" class="hidden" aria-hidden="true"></div>
	<template v-if="msgList && msgList.length">
		<nav
			class="mp-stagger devlab-capture-list my-2 divide-y divide-border"
			data-legacy-body="body-localized"
			:aria-label="t('Messages')"
		>
			<RouterLink
				v-for="(message, idx) in msgList"
				:key="'message_' + message.ID"
				:to="routeBase + message.ID"
				class="message devlab-capture-card group"
				:class="message.Read ? 'read' : ''"
				:style="{ '--mp-i': Math.min(idx, 12) }"
			>
				<span class="devlab-capture-card-body">
					<span class="devlab-capture-card-main">
						<span v-if="!message.Read" class="sr-only">{{ t("Unread") }}.</span>
						<strong
							class="devlab-capture-title break-words"
							:class="{'is-unread': !message.Read }"
							dir="auto"
						>
							{{ message.Subject !== "" ? message.Subject : t("[ no subject ]") }}
						</strong>
						<span
							v-if="senderLabel(message) || emailRecipients(message)"
							class="devlab-capture-sender"
						>
							<template v-if="senderLabel(message)">
								<span class="sr-only">{{ t("From") }}: </span>
								<bdi dir="auto">{{ senderLabel(message) }}</bdi>
							</template>
							<template v-if="emailRecipients(message)">
								<span
									v-if="senderLabel(message)"
									class="devlab-capture-arrow"
									aria-hidden="true"
									>→</span
								>
								<span class="sr-only">{{ t("To") }}: </span>
								<bdi>{{ emailRecipients(message) }}</bdi>
							</template>
						</span>
						<span v-if="message.Snippet" class="devlab-capture-snippet break-words" dir="auto">
							{{ message.Snippet }}
						</span>
					</span>
					<time class="devlab-capture-card-time" :datetime="message.Created">
						{{ getRelativeCreated(message) }}
					</time>
				</span>
			</RouterLink>
		</nav>
	</template>
	<template v-else>
		<Empty class="devlab-channel-empty border-0 bg-transparent" role="status" data-legacy-body="body-localized">
			<EmptyMedia>
				<Inbox class="size-5 text-muted-foreground" aria-hidden="true" />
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
