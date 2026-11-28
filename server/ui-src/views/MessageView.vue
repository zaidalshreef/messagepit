<script setup>
import { ref, computed, watch, onMounted, onUnmounted, inject, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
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
import { tagSearchRoute } from "../composables/emailTagSearch";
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

const { loading, get, del, put, resolve, getFileSize, formatNumber, colorHash, attachmentIcon } = useCommon();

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

function getPrimaryEmailTo(msg) {
	if (msg.To && msg.To.length > 0) return msg.To[0].Address;
	return t("[ Undisclosed recipients ]");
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
			window.setTimeout(() => {
				ReleaseRef.value?.initTags?.();
			}, 250);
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
			class="devlab-reader-toolbar flex min-w-0 flex-1 flex-wrap items-center gap-1"
			role="toolbar"
			:aria-label="t('Message actions')"
		>
			<Button
				type="button"
				variant="ghost"
				size="sm"
				class="gap-1.5 xl:hidden"
				:aria-label="t('Return to messages')"
				@click="goBack()"
			>
				<i class="bi bi-arrow-return-left rtl:-scale-x-100" aria-hidden="true"></i>
				<span class="hidden lg:inline">{{ t("Back") }}</span>
			</Button>

			<SimpleTooltip :content="isRead ? t('Mark unread') : t('Mark read')">
				<Button
					type="button"
					variant="ghost"
					size="sm"
					class="gap-1.5"
					:aria-label="isRead ? t('Mark unread') : t('Mark read')"
					@click="toggleRead()"
				>
					<i class="bi" :class="isRead ? 'bi-eye-slash' : 'bi-eye'" aria-hidden="true"></i>
					<span class="hidden md:inline">{{ isRead ? t("Mark unread") : t("Mark read") }}</span>
				</Button>
			</SimpleTooltip>

			<SimpleTooltip
				v-if="mailbox.uiConfig.MessageRelay && mailbox.uiConfig.MessageRelay.Enabled"
				:content="t('Release message')"
			>
				<Button
					type="button"
					variant="ghost"
					size="sm"
					class="gap-1.5"
					:aria-label="t('Release message')"
					@click="initReleaseModal()"
				>
					<i class="bi bi-send" aria-hidden="true"></i>
					<span class="hidden md:inline">{{ t("Release") }}</span>
				</Button>
			</SimpleTooltip>

			<SimpleTooltip :content="t('Delete message')">
				<Button
					type="button"
					variant="ghost"
					size="sm"
					class="gap-1.5 text-destructive hover:text-destructive"
					:aria-label="t('Delete message')"
					@click="deleteMessage()"
				>
					<i class="bi bi-trash-fill" aria-hidden="true"></i>
					<span class="hidden md:inline">{{ t("Delete") }}</span>
				</Button>
			</SimpleTooltip>

			<span class="ms-auto"></span>

			<DropdownMenu v-if="message">
				<DropdownMenuTrigger as-child>
					<Button
						id="DownloadBtn"
						type="button"
						variant="ghost"
						size="sm"
						class="gap-1.5"
						:aria-label="t('Download message')"
					>
						<i class="bi bi-file-arrow-down-fill" aria-hidden="true"></i>
						<span class="hidden md:inline">{{ t("Download") }}</span>
						<i class="bi bi-chevron-down text-[0.65rem] opacity-70" aria-hidden="true"></i>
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
								<i class="bi shrink-0" :class="attachmentIcon(part)" aria-hidden="true"></i>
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
								<i class="bi shrink-0" :class="attachmentIcon(part)" aria-hidden="true"></i>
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
					<i class="bi bi-caret-left-fill rtl:-scale-x-100" aria-hidden="true"></i>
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
					<i class="bi bi-caret-right-fill rtl:-scale-x-100" aria-hidden="true"></i>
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
					<i class="bi bi-arrow-return-left shrink-0 rtl:-scale-x-100" aria-hidden="true"></i>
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
					class="mb-1 w-full rounded-md border border-amber-500/40 bg-amber-500/10 px-2 py-1.5 text-start text-xs text-amber-700 dark:text-amber-300"
					@click="reloadWindow()"
				>
					{{ t("Reload to see newer messages") }}
				</button>
				<template v-if="messagesList && messagesList.length">
					<nav class="flex flex-col gap-0.5" :aria-label="t('Messages')">
						<RouterLink
							v-for="(summary, idx) in messagesList"
							:id="summary.ID"
							:key="'summary_' + summary.ID"
							:to="'/view/' + summary.ID"
							class="message group relative grid gap-0.5 rounded-md px-2.5 py-2 text-sm transition-[background-color,color,opacity] duration-150 ease-out hover:bg-accent/60"
							:class="[
								summary.Read ? 'read opacity-70' : 'font-medium',
								isActive(summary.ID)
									? 'active bg-accent text-accent-foreground opacity-100 ring-1 ring-border'
									: '',
							]"
							:style="{ '--mp-i': Math.min(idx, 12) }"
						>
							<span
								v-if="!summary.Read"
								class="absolute start-1 top-3 size-1.5 rounded-full bg-primary"
								aria-hidden="true"
							></span>
							<div class="flex items-center gap-2 overflow-hidden ps-2">
								<div class="privacy min-w-0 flex-1 truncate text-xs">
									<strong v-if="summary.From" :title="t('From') + ': ' + summary.From.Address">
										{{ summary.From.Name ? summary.From.Name : summary.From.Address }}
									</strong>
								</div>
								<div class="flex shrink-0 items-center gap-1 text-[0.7rem] text-muted-foreground">
									<i v-if="summary.Attachments" class="bi bi-paperclip" aria-hidden="true"></i>
									{{ getRelativeCreated(summary) }}
								</div>
							</div>
							<div class="privacy truncate ps-2 text-xs text-muted-foreground">
								{{ t("To") }}: {{ getPrimaryEmailTo(summary) }}
								<span v-if="summary.To && summary.To.length > 1"> [+{{ summary.To.length - 1 }}] </span>
							</div>
							<div class="truncate ps-2 text-xs">
								{{ summary.Subject !== "" ? summary.Subject : t("[ no subject ]") }}
							</div>
							<div v-if="summary.Tags.length" class="flex flex-wrap gap-1 ps-2 pt-0.5">
								<RouterLink
									v-for="tag in summary.Tags"
									:key="tag"
									class="devlab-legacy-tag inline-flex max-w-full truncate rounded px-1.5 py-0 text-[0.65rem] text-white"
									:to="tagSearchRoute(tag, pagination.limit, pagination.defaultLimit)"
									:style="{
										backgroundColor: mailbox.showTagColors
											? colorHash(tag)
											: 'var(--muted-foreground)',
									}"
									:title="t('Filter messages tagged with {tag}', { tag })"
									@click="pagination.start = 0"
								>
									{{ tag }}
								</RouterLink>
							</div>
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
