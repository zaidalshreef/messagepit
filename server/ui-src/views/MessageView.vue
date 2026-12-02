<script setup>
import { ref, computed, watch, onMounted, onUnmounted, inject, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
	ArrowLeft,
	ChevronDown,
	ChevronLeft,
	ChevronRight,
	Download,
	Eye,
	EyeOff,
	Send,
	Trash2,
} from "lucide-vue-next";
import About from "../components/AppAbout.vue";
import AjaxLoader from "../components/AjaxLoader.vue";
import DevLabBrand from "../components/DevLabBrand.vue";
import Message from "../components/message/MessageItem.vue";
import Release from "../components/message/MessageRelease.vue";
import Screenshot from "../components/message/MessageScreenshot.vue";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { SimpleTooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { mailboxHome, useCommon } from "../composables/useCommon";
import { mailbox } from "../stores/mailbox";
import { pagination } from "../stores/pagination";
import { locale, t } from "../stores/locale";
import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import "dayjs/locale/ar";

dayjs.extend(relativeTime);

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");

const { loading, get, del, put, resolve, getFileSize, formatNumber, attachmentIcon } = useCommon();

const message = ref(false);
const loadReleaseModal = ref(false);
const errorMessage = ref(false);
const apiSideNavURI = ref(false);
const apiSideNavParams = ref(new URLSearchParams());
const messagesList = ref([]);
const liveLoaded = ref(0);
const scrollLoading = ref(false);
const canLoadMore = ref(true);
const tick = ref(0);

const MessageList = ref(null);
const ScreenshotRef = ref(null);
const ReleaseRef = ref(null);

watch(
	locale,
	(value) => {
		dayjs.locale(value === "ar" ? "ar" : "en");
		tick.value++;
	},
	{ immediate: true },
);

const isRead = computed(() => {
	const l = messagesList.value.length;
	if (!message.value || !l) return true;
	for (let x = 0; x < l; x++) {
		if (messagesList.value[x].ID === message.value.ID) {
			return messagesList.value[x].Read;
		}
	}
	return true;
});

const previousID = computed(() => {
	const l = messagesList.value.length;
	if (!message.value || !l) return false;
	let id = false;
	for (let x = 0; x < l; x++) {
		if (messagesList.value[x].ID === message.value.ID) return id;
		id = messagesList.value[x].ID;
	}
	return false;
});

const nextID = computed(() => {
	const l = messagesList.value.length;
	if (!message.value || !l) return false;
	let id = false;
	for (let x = l - 1; x > 0; x--) {
		if (messagesList.value[x].ID === message.value.ID) return id;
		id = messagesList.value[x].ID;
	}
	return id;
});

function loadMessage() {
	message.value = false;
	const uri = resolve("/api/v1/message/" + route.params.id);
	get(
		uri,
		false,
		(response) => {
			errorMessage.value = false;
			const d = response.data;

			handleWSUpdate({ ID: d.ID, Read: true });

			if (d.HTML && d.Inline) {
				for (const i in d.Inline) {
					const a = d.Inline[i];
					if (a.ContentID !== "") {
						const escapedCID = a.ContentID.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
						d.HTML = d.HTML.replace(
							new RegExp("(=[\"']?)(cid:" + escapedCID + ")([\"'|\\s|\\/|>|;])", "g"),
							"$1" + resolve("/api/v1/message/" + d.ID + "/part/" + a.PartID) + "$3",
						);
					}
					if (a.FileName.match(/^[a-zA-Z0-9_\-.]+$/)) {
						d.HTML = d.HTML.replace(
							new RegExp("(=[\"']?)(" + a.FileName + ")([\"|'|\\s|\\/|>|;])", "g"),
							"$1" + resolve("/api/v1/message/" + d.ID + "/part/" + a.PartID) + "$3",
						);
					}
				}
			}

			if (d.HTML && d.Attachments) {
				for (const i in d.Attachments) {
					const a = d.Attachments[i];
					if (a.ContentID !== "") {
						const escapedCID = a.ContentID.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
						d.HTML = d.HTML.replace(
							new RegExp("(=[\"']?)(cid:" + escapedCID + ")([\"'|\\s|\\/|>|;])", "g"),
							"$1" + resolve("/api/v1/message/" + d.ID + "/part/" + a.PartID) + "$3",
						);
					}
					if (a.FileName.match(/^[a-zA-Z0-9_\-.]+$/)) {
						d.HTML = d.HTML.replace(
							new RegExp("(=[\"']?)(" + a.FileName + ")([\"|'|\\s|\\/|>|;])", "g"),
							"$1" + resolve("/api/v1/message/" + d.ID + "/part/" + a.PartID) + "$3",
						);
					}
				}
			}

			message.value = d;

			nextTick(() => {
				scrollSidebarToCurrent();
			});
		},
		(error) => {
			errorMessage.value = true;
			if (error.response && error.response.data) {
				if (error.response.data.Error) {
					errorMessage.value = error.response.data.Error;
				} else {
					errorMessage.value = error.response.data;
				}
			} else if (error.request) {
				errorMessage.value = "Error sending data to the server. Please refresh the page.";
			} else {
				errorMessage.value = error.message;
			}
		},
	);
}

const handleWSNew = (data) => {
	if (mailbox.searching || liveLoaded.value >= 100) return;
	liveLoaded.value++;
	messagesList.value.unshift(data);
};

const handleWSUpdate = (data) => {
	for (let x = 0; x < messagesList.value.length; x++) {
		if (messagesList.value[x].ID === data.ID) {
			messagesList.value[x] = { ...messagesList.value[x], ...data };
			return;
		}
	}
};

const handleWSDelete = (data) => {
	for (let x = 0; x < messagesList.value.length; x++) {
		if (messagesList.value[x].ID === data.ID) {
			messagesList.value.splice(x, 1);
			return;
		}
	}
};

const handleWSTruncate = () => {
	router.push(mailboxHome);
};

function sidebarVisible() {
	return MessageList.value && MessageList.value.offsetParent !== null;
}

function scrollSidebarToCurrent() {
	const cont = document.getElementById("MessageList");
	if (!cont) return;
	const c = cont.querySelector(".router-link-active");
	if (c) {
		const outer = cont.getBoundingClientRect();
		const li = c.getBoundingClientRect();
		if (outer.top > li.top || outer.bottom < li.bottom) {
			c.scrollIntoView({ behavior: "smooth", block: "center", inline: "nearest" });
		}
	}
}

function scrollHandler(e) {
	if (!canLoadMore.value || scrollLoading.value) return;
	const { scrollTop, offsetHeight, scrollHeight } = e.target;
	if (scrollTop + offsetHeight + 150 >= scrollHeight) {
		loadMore();
	}
}

function loadMore() {
	if (messagesList.value.length) {
		const oldest = messagesList.value[messagesList.value.length - 1].Created;
		apiSideNavParams.value.set("before", oldest);
	}

	scrollLoading.value = true;

	get(
		apiSideNavURI.value,
		apiSideNavParams.value,
		(response) => {
			if (response.data.messages.length) {
				messagesList.value.push(...response.data.messages);
			} else {
				canLoadMore.value = false;
			}
			nextTick(() => {
				scrollLoading.value = false;
			});
		},
		null,
		true,
	);
}

function initLoadMoreAPIParams() {
	let apiURI = resolve(`/api/v1/messages`);
	const p = {};

	if (mailbox.searching) {
		apiURI = resolve(`/api/v1/search`);
		p.query = mailbox.searching;
	}

	if (pagination.limit !== pagination.defaultLimit) {
		p.limit = pagination.limit.toString();
	}

	apiSideNavURI.value = apiURI;
	apiSideNavParams.value = new URLSearchParams(p);
}

function getRelativeCreated(message) {
	const d = new Date(message.Created);
	return dayjs(d).fromNow();
}

function emailRecipients(msg) {
	if (!Array.isArray(msg.To) || !msg.To.length) {
		return t("[ Undisclosed recipients ]");
	}
	const list = msg.To.map((address) => address?.Address || address?.Name || "")
		.filter(Boolean)
		.join(", ");
	return list || t("[ Undisclosed recipients ]");
}

function senderLabel(msg) {
	if (!msg.From) return "";
	return msg.From.Name ? msg.From.Name : msg.From.Address;
}

function isActive(id) {
	return !!message.value && message.value.ID === id;
}

function downloadMessageBody(str, ext) {
	const dl = document.createElement("a");
	dl.href = "data:text/plain," + encodeURIComponent(str);
	dl.target = "_blank";
	dl.download = message.value.ID + "." + ext;
	dl.click();
}

function screenshotMessageHTML() {
	ScreenshotRef.value.initScreenshot();
}

function toggleRead() {
	if (!message.value) return false;
	const read = !isRead.value;
	const ids = [message.value.ID];
	const uri = resolve("/api/v1/messages");
	put(uri, { Read: read, IDs: ids }, () => {
		if (!sidebarVisible()) return goBack();
		handleWSUpdate({ ID: message.value.ID, Read: read });
	});
}

function deleteMessage() {
	const ids = [message.value.ID];
	const uri = resolve("/api/v1/messages");
	// capture goToID before deletion to prevent WS race
	const goToID = nextID.value ? nextID.value : previousID.value;

	del(uri, { IDs: ids }, () => {
		if (!sidebarVisible()) return goBack();
		if (goToID) return router.push("/view/" + goToID);
		return goBack();
	});
}

function goBack() {
	mailbox.lastMessage = route.params.id;

	if (mailbox.searching) {
		const p = { q: mailbox.searching };
		if (pagination.start > 0) p.start = pagination.start.toString();
		if (pagination.limit !== pagination.defaultLimit) p.limit = pagination.limit.toString();
		router.push("/search?" + new URLSearchParams(p).toString());
	} else {
		const p = {};
		if (pagination.start > 0) p.start = pagination.start.toString();
		if (pagination.limit !== pagination.defaultLimit) p.limit = pagination.limit.toString();
		if (p.start || p.limit) {
			router.push(mailboxHome + "?" + new URLSearchParams(p).toString());
		} else {
			router.push(mailboxHome);
		}
	}
}

function reloadWindow() {
	location.reload();
}

function initReleaseModal() {
	loadReleaseModal.value = false;
	nextTick(() => {
		loadReleaseModal.value = true;
		nextTick(() => {
			ReleaseRef.value?.show?.();
		});
	});
}

watch(route, () => {
	loadMessage();
});

let tickIntervalId;

onMounted(() => {
	initLoadMoreAPIParams();
	loadMessage();

	messagesList.value = JSON.parse(JSON.stringify(mailbox.messages));
	if (!messagesList.value.length) {
		loadMore();
	}

	tickIntervalId = setInterval(() => {
		tick.value++;
	}, 30000);

	eventBus.on("new", handleWSNew);
	eventBus.on("update", handleWSUpdate);
	eventBus.on("delete", handleWSDelete);
	eventBus.on("truncate", handleWSTruncate);
});

onUnmounted(() => {
	clearInterval(tickIntervalId);
	eventBus.off("new", handleWSNew);
	eventBus.off("update", handleWSUpdate);
	eventBus.off("delete", handleWSDelete);
	eventBus.off("truncate", handleWSTruncate);
});
</script>

<template>
	<!-- tick drives relative time updates without $forceUpdate -->
	<header
		class="devlab-detail-navbar mp-glass flex shrink-0 flex-wrap items-center gap-2 border-b border-border px-3 py-2 print:hidden xl:px-5"
		data-legacy-body="body-localized"
		data-legacy-detail="body-localized"
		:data-tick="tick"
	>
		<div class="devlab-detail-brand min-w-0 shrink-0 xl:w-72">
			<DevLabBrand to="/" @click="pagination.start = 0" />
		</div>

		<div
			v-if="!errorMessage"
			class="devlab-reader-toolbar mp-glass flex min-w-0 flex-1 flex-wrap items-center gap-0.5"
			role="toolbar"
			:aria-label="t('Message actions')"
		>
			<SimpleTooltip :content="t('Return to messages')">
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					class="xl:hidden"
					:aria-label="t('Return to messages')"
					@click="goBack()"
				>
					<ArrowLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
				</Button>
			</SimpleTooltip>

			<SimpleTooltip :content="isRead ? t('Mark unread') : t('Mark read')">
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					:aria-label="isRead ? t('Mark unread') : t('Mark read')"
					@click="toggleRead()"
				>
					<EyeOff v-if="isRead" class="size-4" aria-hidden="true" />
					<Eye v-else class="size-4" aria-hidden="true" />
				</Button>
			</SimpleTooltip>

			<SimpleTooltip
				v-if="mailbox.uiConfig.MessageRelay && mailbox.uiConfig.MessageRelay.Enabled"
				:content="t('Release message')"
			>
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					:aria-label="t('Release message')"
					@click="initReleaseModal()"
				>
					<Send class="size-4" aria-hidden="true" />
				</Button>
			</SimpleTooltip>

			<SimpleTooltip :content="t('Delete message')">
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					class="text-destructive hover:text-destructive"
					:aria-label="t('Delete message')"
					@click="deleteMessage()"
				>
					<Trash2 class="size-4" aria-hidden="true" />
				</Button>
			</SimpleTooltip>

			<span class="ms-auto"></span>

			<DropdownMenu v-if="message">
				<DropdownMenuTrigger as-child>
					<Button
						id="DownloadBtn"
						type="button"
						variant="ghost"
						size="icon-sm"
						:aria-label="t('Download message')"
					>
						<Download class="size-4" aria-hidden="true" />
						<ChevronDown class="size-3 opacity-70" aria-hidden="true" />
					</Button>
				</DropdownMenuTrigger>
				<DropdownMenuContent align="end" class="max-h-[min(24rem,70vh)] w-80 overflow-y-auto">
					<DropdownMenuItem as-child>
						<a
							:href="resolve('/api/v1/message/' + message.ID + '/raw?dl=1')"
							:title="t('Message source including headers, body and attachments')"
						>
							{{ t("Raw message") }}
						</a>
					</DropdownMenuItem>
					<DropdownMenuItem v-if="message.HTML" @select="downloadMessageBody(message.HTML, 'html')">
						{{ t("HTML body") }}
					</DropdownMenuItem>
					<DropdownMenuItem v-if="message.HTML" @select="screenshotMessageHTML()">
						{{ t("HTML screenshot") }}
					</DropdownMenuItem>
					<DropdownMenuItem v-if="message.Text" @select="downloadMessageBody(message.Text, 'txt')">
						{{ t("Text body") }}
					</DropdownMenuItem>

					<template v-if="message.Attachments && message.Attachments.length">
						<DropdownMenuSeparator />
						<DropdownMenuLabel>{{ t("Attachments") }}</DropdownMenuLabel>
						<DropdownMenuItem v-for="part in message.Attachments" :key="'att_' + part.PartID" as-child>
							<a
								:href="resolve('/api/v1/message/' + message.ID + '/part/' + part.PartID)"
								target="_blank"
								rel="noopener"
								class="gap-2"
								:title="part.FileName !== '' ? part.FileName : t('[unknown]')"
							>
								<component
									:is="attachmentIcon(part)"
									class="size-4 shrink-0"
									aria-hidden="true"
								/>
								<span class="min-w-0 flex-1 truncate">{{
									part.FileName !== "" ? part.FileName : t("[unknown]")
								}}</span>
								<span class="shrink-0 text-xs text-muted-foreground">{{ getFileSize(part.Size) }}</span>
							</a>
						</DropdownMenuItem>
					</template>

					<template v-if="message.Inline && message.Inline.length">
						<DropdownMenuSeparator />
						<DropdownMenuLabel>
							{{ message.Inline.length > 1 ? t("Inline images") : t("Inline image") }}
						</DropdownMenuLabel>
						<DropdownMenuItem v-for="part in message.Inline" :key="'inline_' + part.PartID" as-child>
							<a
								:href="resolve('/api/v1/message/' + message.ID + '/part/' + part.PartID)"
								target="_blank"
								rel="noopener"
								class="gap-2"
								:title="part.FileName !== '' ? part.FileName : t('[unknown]')"
							>
								<component
									:is="attachmentIcon(part)"
									class="size-4 shrink-0"
									aria-hidden="true"
								/>
								<span class="min-w-0 flex-1 truncate">{{
									part.FileName !== "" ? part.FileName : t("[unknown]")
								}}</span>
								<span class="shrink-0 text-xs text-muted-foreground">{{ getFileSize(part.Size) }}</span>
							</a>
						</DropdownMenuItem>
					</template>
				</DropdownMenuContent>
			</DropdownMenu>

			<SimpleTooltip :content="t('View previous message')">
				<RouterLink
					:to="previousID ? '/view/' + previousID : ''"
					:class="
							cn(
								buttonVariants({ variant: 'ghost', size: 'icon-sm' }),
								!previousID && 'pointer-events-none opacity-40',
						)
					"
					:aria-label="t('View previous message')"
					:aria-disabled="!previousID ? 'true' : undefined"
					:tabindex="previousID ? undefined : -1"
				>
					<ChevronLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
				</RouterLink>
			</SimpleTooltip>
			<SimpleTooltip :content="t('View next message')">
				<RouterLink
					:to="nextID ? '/view/' + nextID : ''"
					:class="
							cn(
								buttonVariants({ variant: 'ghost', size: 'icon-sm' }),
								!nextID && 'pointer-events-none opacity-40',
						)
					"
					:aria-label="t('View next message')"
					:aria-disabled="!nextID ? 'true' : undefined"
					:tabindex="nextID ? undefined : -1"
				>
					<ChevronRight class="size-4 rtl:-scale-x-100" aria-hidden="true" />
				</RouterLink>
			</SimpleTooltip>

			<About navbar />
		</div>
		<div v-else class="ms-auto flex items-center gap-1">
			<About navbar />
		</div>
	</header>

	<div class="flex min-h-0 flex-1" data-legacy-body="body-localized" data-legacy-detail="body-localized">
		<aside
			class="hidden h-full w-72 shrink-0 flex-col border-e border-border xl:flex 2xl:w-80"
			:aria-label="t('Message list')"
		>
			<div v-if="mailbox.uiConfig.Label" class="px-3 pt-3">
				<Badge variant="secondary" class="w-full justify-center truncate py-1.5 font-normal">
					{{ mailbox.uiConfig.Label }}
				</Badge>
			</div>

			<div class="border-b border-border p-2" :class="mailbox.uiConfig.Label ? 'pt-2' : 'pt-3'">
				<Button
					type="button"
					variant="ghost"
					class="h-auto w-full justify-start gap-2 px-2 py-2"
					@click="goBack()"
				>
					<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate text-start">
						{{ mailbox.searching ? t("Return to search") : t("Return to inbox") }}
					</span>
					<Badge
						v-if="mailbox.unread && !errorMessage"
						variant="secondary"
						class="shrink-0 rounded-full px-1.5 py-0 text-[0.65rem]"
						:title="t('Unread messages')"
					>
						{{ formatNumber(mailbox.unread) }}
					</Badge>
				</Button>
			</div>

			<div
				id="MessageList"
				ref="MessageList"
				class="min-h-0 flex-1 overflow-y-auto px-1 py-1"
				@scroll="scrollHandler"
			>
				<button
					v-if="liveLoaded >= 100"
					type="button"
					class="mb-1 w-full rounded-md border border-primary/40 bg-primary/10 px-2 py-1.5 text-start text-xs text-foreground"
					@click="reloadWindow()"
				>
					{{ t("Reload to see newer messages") }}
				</button>
				<template v-if="messagesList && messagesList.length">
					<nav class="mp-stagger devlab-capture-list divide-y divide-border" :aria-label="t('Messages')">
						<RouterLink
							v-for="(summary, idx) in messagesList"
							:id="summary.ID"
							:key="'summary_' + summary.ID"
							:to="'/view/' + summary.ID"
							class="message devlab-capture-card group"
							:class="[summary.Read ? 'read' : '',
								isActive(summary.ID) ? 'active' : '',
							]"
							:style="{ '--mp-i': Math.min(idx, 12) }"
						>
							<span class="devlab-capture-card-body">
								<span class="devlab-capture-card-main">
									<span v-if="!summary.Read" class="sr-only">{{ t("Unread") }}.</span>
									<strong
										class="devlab-capture-title break-words"
										:class="{'is-unread': !summary.Read }"
										dir="auto"
									>
										{{ summary.Subject !== "" ? summary.Subject : t("[ no subject ]") }}
									</strong>
									<span
										v-if="senderLabel(summary) || emailRecipients(summary)"
										class="devlab-capture-sender"
									>
										<template v-if="senderLabel(summary)">
											<span class="sr-only">{{ t("From") }}: </span>
											<bdi dir="auto">{{ senderLabel(summary) }}</bdi>
										</template>
										<template v-if="emailRecipients(summary)">
											<span
												v-if="senderLabel(summary)"
												class="devlab-capture-arrow"
												aria-hidden="true"
												>→</span
											>
											<span class="sr-only">{{ t("To") }}: </span>
											<bdi>{{ emailRecipients(summary) }}</bdi>
										</template>
									</span>
									<span
										v-if="summary.Snippet"
										class="devlab-capture-snippet break-words"
										dir="auto"
									>
										{{ summary.Snippet }}
									</span>
								</span>
								<time class="devlab-capture-card-time" :datetime="summary.Created">
									{{ getRelativeCreated(summary) }}
								</time>
							</span>
						</RouterLink>
					</nav>
				</template>
			</div>
		</aside>

		<div class="flex min-h-0 min-w-0 flex-1 flex-col ps-0 md:ps-2">
			<div id="message-page" class="min-h-0 flex-1 overflow-y-auto">
				<template v-if="errorMessage">
					<p class="px-4 py-8 text-center text-sm text-muted-foreground" role="alert">
						{{ typeof errorMessage === "string" ? t(errorMessage) : errorMessage }}
					</p>
				</template>
				<Message v-else-if="message" :key="message.ID" :message="message" />
			</div>
		</div>
	</div>

	<About modals />
	<AjaxLoader :loading="loading" />
	<Release
		v-if="mailbox.uiConfig.MessageRelay && loadReleaseModal"
		ref="ReleaseRef"
		:message="message"
		@delete="deleteMessage"
	/>
	<Screenshot v-if="message" ref="ScreenshotRef" :message="message" />
</template>
