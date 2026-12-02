<script setup>
import { ref, computed, watch, onMounted, onUnmounted, inject, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ArrowLeft, ArrowRight, ChevronLeft, ChevronRight, Paperclip, Smartphone, Trash2 } from "lucide-vue-next";
import About from "../components/AppAbout.vue";
import AjaxLoader from "../components/AjaxLoader.vue";
import DevLabBrand from "../components/DevLabBrand.vue";
import SMSMediaLinks from "../components/SMSMediaLinks.vue";
import SMSFeedback from "../components/SMSFeedback.vue";
import SMSScheduleStatus from "../components/SMSScheduleStatus.vue";
import SMSQueueStatus from "../components/SMSQueueStatus.vue";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SimpleTooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { createCoalescedRefresh } from "../composables/coalescedRefresh";
import { useCommon } from "../composables/useCommon";
import { smsStore } from "../stores/sms";
import { t } from "../stores/locale";
import axios from "axios";
import dayjs from "dayjs";

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");

const { loading, get, del, put, resolve, formatNumber, handleError } = useCommon();

const message = ref(false);
const messagesList = ref([]);
const errorMessage = ref(false);
const bodyNotice = ref("");
const bodyNoticeRegion = ref(null);
const bodyPending = ref(false);
const mediaRefreshFailed = ref(false);
const readerTab = ref("message");
const tick = ref(0);
const pendingMediaIDs = new Set();
const failedMediaIDs = new Set();
const sidebarMedia = Symbol("sidebar media counts");
let messageLoadVersion = 0;
let openingMessage = false;
let refreshAfterMessageLoad = false;
let sidebarLoadVersion = 0;
let sidebarLoadPending = false;
let refreshAfterSidebarLoad = false;
let activeMediaID = null;

const mediaRefresh = createCoalescedRefresh(async (signal) => {
	while (pendingMediaIDs.size && !signal.aborted) {
		const id = pendingMediaIDs.values().next().value;
		pendingMediaIDs.delete(id);
		activeMediaID = id;
		try {
			if (id === sidebarMedia) {
				const version = sidebarLoadVersion;
				const response = await axios.get(resolve("/api/v1/sms/messages"), {
					params: { limit: 50 },
					signal,
					timeout: 10000,
				});
				if (signal.aborted || version !== sidebarLoadVersion) continue;
				if (!Array.isArray(response.data.messages)) throw new Error("Invalid SMS list");
				const counts = new Map(response.data.messages.map((item) => [item.ID, item.MediaCount]));
				const update = (item) => (counts.has(item.ID) ? { ...item, MediaCount: counts.get(item.ID) } : item);
				messagesList.value = messagesList.value.map(update);
				smsStore.messages = smsStore.messages.map(update);
			} else {
				const response = await axios.get(resolve(`/api/v1/sms/message/${encodeURIComponent(id)}`), {
					signal,
					timeout: 10000,
				});
				if (signal.aborted) return;
				if (response.data.ID !== id || (response.data.MediaURLs && !Array.isArray(response.data.MediaURLs))) {
					throw new Error("Invalid SMS detail");
				}
				const urls = response.data.MediaURLs || [];
				const types = response.data.DeclaredMediaContentTypes || [];
				if (!Array.isArray(types)) throw new Error("Invalid SMS media types");
				if (message.value?.ID === id && route.params.id === id) {
					message.value = { ...message.value, MediaURLs: urls, DeclaredMediaContentTypes: types };
				}
				handleWSUpdate({ ID: id, MediaCount: urls.length });
				smsStore.messages = smsStore.messages.map((item) =>
					item.ID === id ? { ...item, MediaCount: urls.length } : item,
				);
			}
			failedMediaIDs.delete(id);
		} catch {
			if (
				!signal.aborted &&
				(id === sidebarMedia || message.value?.ID === id || messagesList.value.some((item) => item.ID === id))
			) {
				failedMediaIDs.add(id);
			}
		} finally {
			activeMediaID = null;
		}
		mediaRefreshFailed.value = failedMediaIDs.size > 0;
	}
});

function retryMediaRefresh() {
	for (const id of failedMediaIDs) pendingMediaIDs.add(id);
	mediaRefresh.request();
}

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
	const version = ++messageLoadVersion;
	message.value = false;
	bodyNotice.value = "";
	readerTab.value = "message";
	const id = route.params.id;
	openingMessage = true;
	get(
		resolve(`/api/v1/sms/message/${id}`),
		false,
		(response) => {
			if (version !== messageLoadVersion || route.params.id !== id) return;
			openingMessage = false;
			errorMessage.value = false;
			message.value = response.data;
			if (!message.value.Read) {
				put(resolve(`/api/v1/sms/message/${id}/read`), {}, () => {
					if (version !== messageLoadVersion || message.value?.ID !== id) return;
					message.value.Read = true;
					handleWSUpdate({ ID: id, Read: true });
					if (smsStore.unread > 0) smsStore.unread--;
				});
			}
			nextTick(() => scrollSidebarToCurrent());
			if (refreshAfterMessageLoad) {
				refreshAfterMessageLoad = false;
				pendingMediaIDs.add(id);
				mediaRefresh.request();
			}
		},
		() => {
			if (version !== messageLoadVersion || route.params.id !== id) return;
			openingMessage = false;
			refreshAfterMessageLoad = false;
			errorMessage.value = "Message not found";
		},
	);
}

function loadMessagesList() {
	const version = ++sidebarLoadVersion;
	sidebarLoadPending = true;
	get(
		resolve("/api/v1/sms/messages"),
		{ limit: 50 },
		(response) => {
			if (version !== sidebarLoadVersion) return;
			sidebarLoadPending = false;
			smsStore.total = response.data.total;
			smsStore.unread = response.data.unread;
			smsStore.messages = response.data.messages;
			messagesList.value = [...smsStore.messages];
			if (refreshAfterSidebarLoad) {
				refreshAfterSidebarLoad = false;
				pendingMediaIDs.add(sidebarMedia);
				mediaRefresh.request();
			}
		},
		(error) => {
			if (version !== sidebarLoadVersion) return;
			sidebarLoadPending = false;
			refreshAfterSidebarLoad = false;
			handleError(error);
		},
	);
}

function getRelativeCreated(msg) {
	return dayjs(new Date(msg.Created)).fromNow();
}

function getAbsoluteCreated(msg) {
	return dayjs(new Date(msg.Created)).format("ddd, D MMM YYYY, h:mm a");
}

const isOutbound = computed(() => message.value?.Direction !== "inbound");
const smsBodyLength = computed(() => (message.value?.Body ? [...message.value.Body].length : 0));

function isActive(id) {
	return message.value && message.value.ID === id;
}

function scrollSidebarToCurrent() {
	const cont = document.getElementById("SMSList");
	if (!cont) return;
	const c = cont.querySelector(".active");
	if (c) {
		const outer = cont.getBoundingClientRect();
		const li = c.getBoundingClientRect();
		if (outer.top > li.top || outer.bottom < li.bottom) {
			c.scrollIntoView({ behavior: "smooth", block: "center", inline: "nearest" });
		}
	}
}

function deleteMessage() {
	const id = message.value.ID;
	const goToID = nextID.value ? nextID.value : previousID.value;
	del(resolve(`/api/v1/sms/message/${id}`), {}, () => {
		if (goToID) return router.push(`/sms/view/${goToID}`);
		return router.push("/sms");
	});
}

async function clearSMSBody() {
	if (!message.value?.Body || bodyPending.value) return;
	if (!window.confirm(t("Clear this message body? The record will remain. Previously saved copies are not changed.")))
		return;
	const id = message.value.ID;
	bodyPending.value = true;
	bodyNotice.value = "";
	try {
		await axios.delete(resolve(`/api/v1/sms/message/${encodeURIComponent(id)}/body`));
		if (route.params.id !== id || message.value?.ID !== id) return;
		message.value.Body = "";
		handleSMSUpdate({ ID: id, Body: "" });
		smsStore.messages = smsStore.messages.map((item) => (item.ID === id ? { ...item, Body: "" } : item));
		bodyNotice.value = "Message body cleared.";
	} catch {
		if (route.params.id === id)
			bodyNotice.value = "The update could not be confirmed. Refresh before trying again.";
	} finally {
		bodyPending.value = false;
		await nextTick();
		if (route.params.id === id) bodyNoticeRegion.value?.focus({ preventScroll: true });
	}
}

function linkify(text) {
	const escaped = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
	return escaped.replace(/(https?:\/\/[^\s]+)/g, '<a href="$1" target="_blank" rel="noopener noreferrer">$1</a>');
}

const handleWSNew = (data) => {
	messagesList.value.unshift(data);
	smsStore.messages.unshift(data);
};

const handleWSDelete = (id) => {
	pendingMediaIDs.delete(id);
	failedMediaIDs.delete(id);
	mediaRefreshFailed.value = failedMediaIDs.size > 0;
	messagesList.value = messagesList.value.filter((m) => m.ID !== id);
	smsStore.messages = smsStore.messages.filter((m) => m.ID !== id);
	if (message.value && message.value.ID === id) {
		router.push("/sms");
	}
};

const handleWSTruncate = () => {
	messagesList.value = [];
	router.push("/sms");
};

function handleWSUpdate(data) {
	for (let i = 0; i < messagesList.value.length; i++) {
		if (messagesList.value[i].ID === data.ID) {
			messagesList.value[i] = { ...messagesList.value[i], ...data };
			break;
		}
	}
}

function handleSMSUpdate(data) {
	handleWSUpdate(data);
	if (message.value && message.value.ID === data.ID) message.value = { ...message.value, ...data };
	if (data?.MediaChanged && sidebarLoadPending) refreshAfterSidebarLoad = true;
	if (data?.MediaChanged && openingMessage && route.params.id === data.ID) refreshAfterMessageLoad = true;
	if (
		data?.MediaChanged &&
		(message.value?.ID === data.ID || messagesList.value.some((item) => item.ID === data.ID))
	) {
		pendingMediaIDs.add(data.ID);
		mediaRefresh.request();
	}
}

watch(route, () => {
	// The sidebar survives navigation and may contain records from any page.
	const refreshSidebar = new Set([...pendingMediaIDs, ...failedMediaIDs]);
	if (activeMediaID !== null) refreshSidebar.add(activeMediaID);
	mediaRefresh.cancel();
	pendingMediaIDs.clear();
	failedMediaIDs.clear();
	mediaRefreshFailed.value = false;
	refreshAfterMessageLoad = false;
	loadMessage();
	for (const id of refreshSidebar) {
		if (id === sidebarMedia || messagesList.value.some((item) => item.ID === id)) pendingMediaIDs.add(id);
	}
	if (pendingMediaIDs.size) mediaRefresh.request();
});

let tickIntervalId;

onMounted(() => {
	messagesList.value = [...smsStore.messages];
	if (!messagesList.value.length) {
		loadMessagesList();
	}
	loadMessage();
	tickIntervalId = setInterval(() => {
		tick.value++;
	}, 30000);
	eventBus.on("sms", handleWSNew);
	eventBus.on("sms_delete", handleWSDelete);
	eventBus.on("sms_update", handleSMSUpdate);
	eventBus.on("sms_truncate", handleWSTruncate);
});

onUnmounted(() => {
	messageLoadVersion++;
	sidebarLoadVersion++;
	mediaRefresh.dispose();
	pendingMediaIDs.clear();
	failedMediaIDs.clear();
	clearInterval(tickIntervalId);
	eventBus.off("sms", handleWSNew);
	eventBus.off("sms_delete", handleWSDelete);
	eventBus.off("sms_update", handleSMSUpdate);
	eventBus.off("sms_truncate", handleWSTruncate);
});
</script>

<template>
	<!-- tick drives relative time updates -->
	<header
		class="devlab-detail-navbar mp-glass flex shrink-0 flex-wrap items-center gap-2 border-b border-border px-3 py-2 print:hidden xl:px-5"
		data-legacy-body="body-localized"
		data-legacy-detail="body-localized"
		:data-tick="tick"
	>
		<div class="devlab-detail-brand min-w-0 shrink-0 xl:w-72">
			<DevLabBrand to="/sms" />
		</div>

		<div
			v-if="!errorMessage"
			class="devlab-reader-toolbar mp-glass flex min-w-0 flex-1 flex-wrap items-center gap-0.5"
			role="toolbar"
			:aria-label="t('SMS actions')"
		>
			<SimpleTooltip :content="t('Return to SMS')">
				<RouterLink
					to="/sms"
					:class="cn(buttonVariants({ variant: 'ghost', size: 'icon-sm' }), 'xl:hidden')"
					:aria-label="t('Return to SMS')"
				>
					<ArrowLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
				</RouterLink>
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

			<SimpleTooltip :content="t('View previous message')">
				<RouterLink
					:to="previousID ? '/sms/view/' + previousID : '/sms'"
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
					:to="nextID ? '/sms/view/' + nextID : '/sms'"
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
			:aria-label="t('SMS list')"
		>
			<div class="border-b border-border p-2 pt-3">
				<RouterLink
					to="/sms"
					:class="cn(buttonVariants({ variant: 'ghost' }), 'h-auto w-full justify-start gap-2 px-2 py-2')"
				>
					<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate text-start">{{ t("Return to SMS") }}</span>
					<Badge
						v-if="smsStore.unread && !errorMessage"
						variant="secondary"
						class="shrink-0 rounded-full px-1.5 py-0 text-[0.65rem]"
						:title="t('Unread messages')"
					>
						{{ formatNumber(smsStore.unread) }}
					</Badge>
				</RouterLink>
			</div>

			<div id="SMSList" class="min-h-0 flex-1 overflow-y-auto px-1 py-1">
				<nav v-if="messagesList.length" class="flex flex-col gap-0.5" :aria-label="t('SMS')">
					<RouterLink
						v-for="msg in messagesList"
						:key="'sms_' + msg.ID"
						:to="'/sms/view/' + msg.ID"
						class="message relative grid gap-0.5 rounded-md px-2.5 py-2 text-sm transition-[background-color,color,opacity] duration-150 ease-out hover:bg-accent/60"
						:class="[msg.Read ? 'read opacity-70' : 'font-medium',
							isActive(msg.ID)
								? 'active bg-accent text-accent-foreground opacity-100 ring-1 ring-border'
								: '',
						]"
					>
						<span
							v-if="!msg.Read"
							class="absolute start-1 top-3 size-1.5 rounded-full bg-primary"
							aria-hidden="true"
						></span>
						<div class="flex items-center gap-2 overflow-hidden ps-2">
							<div class="privacy min-w-0 flex-1 truncate text-xs">
								<strong>{{
									msg.From ||
									t(msg.MessagingServiceSID ? "Sender not selected" : "Sender not supplied")
								}}</strong>
							</div>
							<div class="flex shrink-0 items-center gap-1 text-[0.7rem] text-muted-foreground">
								<Paperclip v-if="msg.MediaCount" class="size-3.5" aria-hidden="true" />
								{{ getRelativeCreated(msg) }}
							</div>
						</div>
						<div class="privacy truncate ps-2 text-xs text-muted-foreground">
							{{ t("To") }}: {{ msg.To }}
						</div>
						<div class="truncate ps-2 text-xs">
							{{ msg.Body || (msg.MediaCount ? t("Media links") : t("[ no message ]")) }}
						</div>
					</RouterLink>
				</nav>
			</div>
		</aside>

		<div class="flex min-h-0 min-w-0 flex-1 flex-col ps-0 md:ps-2">
			<div class="min-h-0 flex-1 overflow-y-auto">
				<template v-if="errorMessage">
					<p class="px-4 py-8 text-center text-sm text-muted-foreground" role="alert">
						{{ typeof errorMessage === "string" ? t(errorMessage) : errorMessage }}
					</p>
				</template>
				<template v-else-if="message">
					<div class="devlab-reader p-3 md:p-5" data-reader-kind="sms">
						<header class="devlab-reader-header px-0 pt-0">
							<div class="flex items-start gap-3">
								<Avatar class="mt-0.5 size-9">
									<AvatarFallback>
										<Smartphone class="size-4" aria-hidden="true" />
									</AvatarFallback>
								</Avatar>
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
										<h3 class="devlab-reader-subject devlab-sms-parties privacy">
											<bdi v-if="message.From" dir="ltr">{{ message.From }}</bdi>
											<span v-else>{{
												t(
													message.MessagingServiceSID
														? "Sender not selected"
														: "Sender not supplied",
												)
											}}</span>
											<ArrowRight
												class="mx-1.5 inline size-3.5 text-muted-foreground rtl:-scale-x-100"
												aria-hidden="true"
											/>
											<span class="sr-only">{{ t("To") }}</span>
											<bdi dir="ltr">{{ message.To }}</bdi>
										</h3>
										<time
											class="shrink-0 text-xs tabular-nums text-muted-foreground"
											:datetime="message.Created"
											:title="getAbsoluteCreated(message)"
										>
											{{ getAbsoluteCreated(message) }}
										</time>
									</div>
									<p
										class="mb-0 mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
									>
										<Badge variant="outline" class="font-normal">{{
											t(message.Direction === "inbound" ? "Simulated incoming SMS" : "SMS")
										}}</Badge>
									</p>
								</div>
							</div>
						</header>

						<Tabs v-model="readerTab" class="devlab-reader-tabs mt-4 gap-0">
							<TabsList
								variant="line"
								class="devlab-reader-tablist min-w-0 overflow-x-auto"
								:aria-label="t('Record sections')"
							>
								<TabsTrigger value="message">{{ t("Message") }}</TabsTrigger>
								<TabsTrigger value="delivery">{{ t("Delivery") }}</TabsTrigger>
								<TabsTrigger value="details">{{ t("Details") }}</TabsTrigger>
							</TabsList>

							<TabsContent value="message" class="devlab-reader-panel">
								<div class="devlab-sms-thread">
									<p
										v-if="message.Body"
										class="devlab-sms-bubble devlab-sms-body privacy"
										:class="{ 'is-outbound': isOutbound }"
										dir="auto"
										v-html="linkify(message.Body)"
									></p>
									<p
										v-else
										class="devlab-sms-bubble devlab-sms-body"
										:class="{ 'is-outbound': isOutbound }"
										dir="auto"
									>
										{{ t("(No body)") }}
									</p>
									<span
										class="devlab-sms-meta tabular-nums"
										:class="{ 'is-outbound': isOutbound }"
									>
										{{ t("{count} characters", { count: smsBodyLength }) }}
										<template v-if="message.ForcedMMS"> · {{ t("Requested as MMS") }}</template>
									</span>
								</div>
								<SMSFeedback :feedback="message.Feedback || ''" />
								<p v-if="mediaRefreshFailed" class="devlab-reader-muted" role="status">
									{{ t("Media links could not be refreshed.") }}
									<Button
										type="button"
										variant="link"
										size="sm"
										class="h-auto px-1"
										@click="retryMediaRefresh"
									>
										{{ t("Try again") }}
									</Button>
								</p>
								<SMSMediaLinks
									:urls="message.MediaURLs || []"
									:declared-types="message.DeclaredMediaContentTypes || []"
								/>
							</TabsContent>

							<TabsContent value="delivery" class="devlab-reader-panel">
								<section class="devlab-reader-section">
									<h4 class="devlab-reader-section-title">{{ t("Delivery status") }}</h4>
									<SMSScheduleStatus :schedule="message.Schedule || null" />
									<SMSQueueStatus :queue="message.Queue || null" detailed />
									<p
										v-if="!message.Schedule && !message.Queue"
										class="devlab-reader-muted"
									>
										{{ t("No queue or schedule is attached to this message.") }}
									</p>
								</section>
							</TabsContent>

							<TabsContent value="details" class="devlab-reader-panel">
								<section class="devlab-reader-section">
									<h4 class="devlab-reader-section-title">{{ t("Message details") }}</h4>
									<dl class="devlab-reader-dl">
										<div>
											<dt>{{ t("Message ID") }}</dt>
											<dd>
												<code dir="ltr" translate="no" class="break-all">{{
													message.ID
												}}</code>
											</dd>
										</div>
										<div v-if="message.MessagingServiceSID">
											<dt>{{ t("Sender service ID") }}</dt>
											<dd>
												<code dir="ltr" translate="no">{{
													message.MessagingServiceSID
												}}</code>
											</dd>
										</div>
										<div v-if="message.AccountSID">
											<dt>{{ t("Account ID") }}</dt>
											<dd>
												<code dir="ltr" translate="no">{{ message.AccountSID }}</code>
											</dd>
										</div>
										<div v-if="message.ForcedMMS">
											<dt>{{ t("Requested as MMS") }}</dt>
											<dd>{{ t("Yes") }}</dd>
										</div>
									</dl>
								</section>
								<section
									v-if="message.Body"
									class="devlab-reader-section devlab-reader-danger"
								>
									<div class="flex flex-wrap items-center justify-between gap-2">
										<div>
											<h4 class="devlab-reader-section-title">
												{{ t("Clear message body") }}
											</h4>
											<p class="devlab-reader-muted">
												{{
													t(
														"Clear this message body? The record will remain. Previously saved copies are not changed.",
													)
												}}
											</p>
										</div>
										<Button
											type="button"
											variant="outline"
											size="sm"
											class="border-destructive/40 text-destructive hover:bg-destructive/10"
											:disabled="bodyPending"
											@click="clearSMSBody"
										>
											{{ t("Clear message body") }}
										</Button>
									</div>
								</section>
								<p
									v-if="bodyNotice"
									ref="bodyNoticeRegion"
									class="devlab-reader-muted"
									role="status"
									tabindex="-1"
								>
									{{ t(bodyNotice) }}
								</p>
							</TabsContent>
						</Tabs>
					</div>
				</template>
			</div>
		</div>
	</div>

	<About modals />
	<AjaxLoader :loading="loading" />
</template>
