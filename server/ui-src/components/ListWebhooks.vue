<script setup>
import { ref, watch } from "vue";
import { badgeVariants } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { canDisplayWebhookText } from "../composables/webhookText";
import { locale, t } from "../stores/locale";
import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import "dayjs/locale/ar";

dayjs.extend(relativeTime);

defineProps({
	messages: {
		type: Array,
		default: () => [],
	},
	routeBase: {
		type: String,
		default: "/webhooks/view/",
	},
});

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

function getRelativeCreated(message) {
	return tick.value >= 0 ? dayjs(new Date(message.Created)).fromNow() : "";
}

function methodBadgeClass(method) {
	const map = {
		GET: "border-transparent bg-primary/15 text-primary",
		POST: "border-transparent bg-secondary text-secondary-foreground",
		PUT: "text-foreground",
		PATCH: "border-transparent bg-secondary text-secondary-foreground",
		DELETE: "border-transparent bg-muted text-muted-foreground",
		HEAD: "border-transparent bg-muted text-muted-foreground",
		OPTIONS: "border-transparent bg-muted text-muted-foreground",
	};
	return map[method] || "border-transparent bg-muted text-muted-foreground";
}

function hostLabel(message) {
	return message.Authority || message.Host || "";
}

function snippetText(message) {
	if (!canDisplayWebhookText(message.Snippet, message.SnippetIsUTF8)) {
		return t("Preview unavailable");
	}
	if (message.Snippet) return message.Snippet;
	if (message.ContentType) return message.ContentType;
	return "";
}
</script>

<template>
	<div :data-tick="tick" class="hidden" aria-hidden="true"></div>
	<nav
		v-if="messages && messages.length"
		class="mp-stagger devlab-capture-list my-2 divide-y divide-border"
		data-legacy-body="body-localized"
		:aria-label="t('Webhooks')"
	>
		<RouterLink
			v-for="(message, idx) in messages"
			:key="'webhook_' + message.ID"
			:to="routeBase + message.ID"
			class="message devlab-capture-card group"
			:class="message.Read ? 'read' : ''"
			:style="{ '--mp-i': Math.min(idx, 12) }"
		>
			<span class="devlab-capture-card-body">
				<span class="devlab-capture-card-main">
					<span v-if="!message.Read" class="sr-only">{{ t("Unread") }}.</span>
					<span
						class="devlab-capture-title list-webhooks-title break-words"
						:class="{ 'is-unread': !message.Read }"
						dir="ltr"
					>
						<span
							:class="
								cn(
									badgeVariants({ variant: 'outline' }),
									'px-1.5 py-0 font-mono text-[0.65rem] font-normal',
									methodBadgeClass(message.Method),
								)
							"
						>
							{{ message.Method }}
						</span>
						<span class="list-webhooks-path">{{ message.Path }}</span>
					</span>
					<span v-if="hostLabel(message)" class="devlab-capture-sender" dir="ltr">
						<span class="sr-only">{{ t("Host") }}: </span>
						<bdi dir="ltr">{{ hostLabel(message) }}</bdi>
					</span>
					<span
						v-if="snippetText(message)"
						class="devlab-capture-snippet break-words"
						dir="auto"
					>
						{{ snippetText(message) }}
					</span>
					<span v-else class="devlab-capture-snippet break-words">
						<em>{{ t("no body") }}</em>
					</span>
				</span>
				<time class="devlab-capture-card-time" :datetime="message.Created">
					{{ getRelativeCreated(message) }}
				</time>
			</span>
		</RouterLink>
	</nav>
</template>

<style scoped>
.list-webhooks-title {
	display: flex;
	align-items: baseline;
	gap: 0.375rem;
	overflow: hidden;
	-webkit-line-clamp: unset;
	-webkit-box-orient: unset;
}
.list-webhooks-path {
	min-width: 0;
	overflow: hidden;
	text-overflow: ellipsis;
	white-space: nowrap;
}
</style>
