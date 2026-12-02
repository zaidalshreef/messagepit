<script setup>
import { ref, computed, watch, onMounted, onUnmounted, inject, nextTick } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ArrowLeft, CheckCircle2, ChevronLeft, ChevronRight, Send, Trash2, XCircle } from "lucide-vue-next";
import About from "../components/AppAbout.vue";
import AjaxLoader from "../components/AjaxLoader.vue";
import DevLabBrand from "../components/DevLabBrand.vue";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SimpleTooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { useCommon } from "../composables/useCommon";
import { canDisplayWebhookText } from "../composables/webhookText";
import { webhooksStore } from "../stores/webhooks";
import { t } from "../stores/locale";
import dayjs from "dayjs";

const route = useRoute();
const router = useRouter();
const eventBus = inject("eventBus");

const { loading, get, del, resolve, formatNumber } = useCommon();

const message = ref(false);
const messagesList = ref([]);
const errorMessage = ref(false);
const readerTab = ref("body");
const replayURL = ref("");
const replayStatus = ref(null);
const replayPending = ref(false);
let replayController = null;
const tick = ref(0);
const replayBodyUnsupported = computed(
	() => message.value && ["GET", "HEAD"].includes(message.value.Method) && message.value.BodySize > 0,
);
const bodyDisplayable = computed(
	() => !message.value || canDisplayWebhookText(message.value.Body, message.value.BodyIsUTF8),
);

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

const fullURL = computed(() => {
	if (!message.value) return "";
	return message.value.Query ? message.value.Path + "?" + message.value.Query : message.value.Path;
});

const bodyLanguage = computed(() => {
	const ct = (message.value && message.value.ContentType) || "";
	if (ct.includes("json")) return "json";
	if (ct.includes("xml")) return "xml";
	if (ct.includes("html")) return "html";
	return "plaintext";
});

const prettyBody = computed(() => {
	if (!message.value || !message.value.Body) return "";
	if (bodyLanguage.value === "json") {
		try {
			return JSON.stringify(JSON.parse(message.value.Body), null, 2);
		} catch {
			return message.value.Body;
		}
	}
	return message.value.Body;
});

const sortedHeaders = computed(() => {
	if (!message.value || !message.value.Headers) return [];
	return Object.entries(message.value.Headers)
		.sort(([a], [b]) => a.localeCompare(b))
		.map(([name, values]) => ({ name, value: values.join(", ") }));
});

const queryParams = computed(() => {
	if (!message.value || !message.value.Query) return [];
	const params = new URLSearchParams(message.value.Query);
	const result = [];
	for (const [k, v] of params.entries()) {
		result.push({ name: k, value: v });
	}
	return result;
});

const readerTabs = computed(() => {
	if (!message.value) return [];
	return [
		{ id: "body", label: "Body" },
		{ id: "headers", label: "Headers", count: sortedHeaders.value.length || undefined },
		{ id: "query", label: "Query", count: queryParams.value.length || undefined },
		{ id: "replay", label: "Replay" },
		{ id: "checks", label: "Checks" },
	];
});

function loadMessage() {
	cancelReplay();
	message.value = false;
	replayStatus.value = null;
	readerTab.value = "body";
	const id = route.params.id;
	get(
		resolve(`/api/v1/webhook/${id}`),
		false,
		(response) => {
			errorMessage.value = false;
			message.value = response.data;
			if (webhooksStore.unread > 0) webhooksStore.unread--;
			nextTick(() => scrollSidebarToCurrent());
		},
		() => {
			errorMessage.value = "Webhook not found";
		},
	);
}

function loadMessagesList() {
	get(resolve("/api/v1/webhooks"), { limit: 50 }, (response) => {
		webhooksStore.total = response.data.total;
		webhooksStore.unread = response.data.unread;
		webhooksStore.messages = response.data.messages;
		messagesList.value = [...(webhooksStore.messages || [])];
	});
}

function getRelativeCreated(msg) {
	return dayjs(new Date(msg.Created)).fromNow();
}

function getAbsoluteCreated(msg) {
	return dayjs(new Date(msg.Created)).format("ddd, D MMM YYYY, h:mm:ss a");
}

function isActive(id) {
	return message.value && message.value.ID === id;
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

function scrollSidebarToCurrent() {
	const cont = document.getElementById("WebhookList");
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
	del(resolve(`/api/v1/webhook/${id}`), {}, () => {
		if (goToID) return router.push(`/webhooks/view/${goToID}`);
		return router.push("/webhooks");
	});
}

function cancelReplay() {
	if (replayController) replayController.abort();
	replayController = null;
	replayPending.value = false;
}

async function replayWebhook() {
	if (!replayURL.value || !message.value || replayPending.value || replayBodyUnsupported.value) return;
	const selected = message.value;
	const destination = replayURL.value;
	const controller = new AbortController();
	replayController = controller;
	replayPending.value = true;
	replayStatus.value = null;
	try {
		let body;
		if (!["GET", "HEAD"].includes(selected.Method)) {
			const original = await fetch(resolve(`/api/v1/webhook/${encodeURIComponent(selected.ID)}/body`), {
				cache: "no-store",
				signal: controller.signal,
			});
			if (!original.ok) throw new Error("Unable to load the original webhook body.");
			body = await original.arrayBuffer();
		}
		if (controller.signal.aborted) return;
		const response = await fetch(destination, {
			method: selected.Method,
			headers: { "Content-Type": selected.ContentType || "application/octet-stream" },
			body,
			signal: controller.signal,
		});
		if (replayController === controller)
			replayStatus.value = { ok: response.ok, code: response.status, text: response.statusText };
	} catch (error) {
		if (replayController === controller && !controller.signal.aborted)
			replayStatus.value = { ok: false, code: 0, text: error.message };
	} finally {
		if (replayController === controller) {
			replayController = null;
			replayPending.value = false;
		}
	}
}

const handleWSNew = (data) => {
	messagesList.value.unshift(data);
	webhooksStore.messages.unshift(data);
};

const handleWSDelete = (id) => {
	messagesList.value = messagesList.value.filter((m) => m.ID !== id);
	webhooksStore.messages = webhooksStore.messages.filter((m) => m.ID !== id);
	if (message.value && message.value.ID === id) {
		router.push("/webhooks");
	}
};

const handleWSTruncate = () => {
	messagesList.value = [];
	router.push("/webhooks");
};

watch(route, () => {
	loadMessage();
});

let tickIntervalId;

onMounted(() => {
	messagesList.value = [...(webhooksStore.messages || [])];
	if (!messagesList.value.length) {
		loadMessagesList();
	}
	loadMessage();
	tickIntervalId = setInterval(() => {
		tick.value++;
	}, 30000);
	eventBus.on("webhook", handleWSNew);
	eventBus.on("webhook_delete", handleWSDelete);
	eventBus.on("webhook_truncate", handleWSTruncate);
});

onUnmounted(() => {
	cancelReplay();
	clearInterval(tickIntervalId);
	eventBus.off("webhook", handleWSNew);
	eventBus.off("webhook_delete", handleWSDelete);
	eventBus.off("webhook_truncate", handleWSTruncate);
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
			<DevLabBrand to="/webhooks" />
		</div>

		<div
			v-if="!errorMessage"
			class="devlab-reader-toolbar mp-glass flex min-w-0 flex-1 flex-wrap items-center gap-0.5"
			role="toolbar"
			:aria-label="t('Webhook actions')"
		>
			<SimpleTooltip :content="t('Return to Webhooks')">
				<RouterLink
					to="/webhooks"
					:class="cn(buttonVariants({ variant: 'ghost', size: 'icon-sm' }), 'xl:hidden')"
					:aria-label="t('Return to Webhooks')"
				>
					<ArrowLeft class="size-4 rtl:-scale-x-100" aria-hidden="true" />
				</RouterLink>
			</SimpleTooltip>

			<SimpleTooltip :content="t('Delete')">
				<Button
					type="button"
					variant="ghost"
					size="icon-sm"
					class="text-destructive hover:text-destructive"
					:aria-label="t('Delete')"
					@click="deleteMessage()"
				>
					<Trash2 class="size-4" aria-hidden="true" />
				</Button>
			</SimpleTooltip>

			<span class="ms-auto"></span>

			<SimpleTooltip :content="t('View previous message')">
				<RouterLink
					:to="previousID ? '/webhooks/view/' + previousID : '/webhooks'"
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
					:to="nextID ? '/webhooks/view/' + nextID : '/webhooks'"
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
			:aria-label="t('Webhook list')"
		>
			<div class="border-b border-border p-2 pt-3">
				<RouterLink
					to="/webhooks"
					:class="cn(buttonVariants({ variant: 'ghost' }), 'h-auto w-full justify-start gap-2 px-2 py-2')"
				>
					<ArrowLeft class="size-4 shrink-0 rtl:-scale-x-100" aria-hidden="true" />
					<span class="min-w-0 flex-1 truncate text-start">{{ t("Return to Webhooks") }}</span>
					<Badge
						v-if="webhooksStore.unread && !errorMessage"
						variant="secondary"
						class="shrink-0 rounded-full px-1.5 py-0 text-[0.65rem]"
						:title="t('Unread requests')"
					>
						{{ formatNumber(webhooksStore.unread) }}
					</Badge>
				</RouterLink>
			</div>

			<div id="WebhookList" class="min-h-0 flex-1 overflow-y-auto px-1 py-1">
				<nav v-if="messagesList.length" class="flex flex-col gap-0.5" :aria-label="t('Webhooks')">
					<RouterLink
						v-for="msg in messagesList"
						:id="msg.ID"
						:key="'wh_' + msg.ID"
						:to="'/webhooks/view/' + msg.ID"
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
						<div class="flex items-center gap-1.5 overflow-hidden ps-2">
							<Badge
								variant="outline"
								class="shrink-0 px-1.5 py-0 font-mono text-[0.65rem]"
								:class="methodBadgeClass(msg.Method)"
							>
								{{ msg.Method }}
							</Badge>
							<span class="min-w-0 flex-1 truncate" :class="msg.Read ? '' : 'font-semibold'">{{
								msg.Path
							}}</span>
						</div>
						<div class="flex justify-between gap-2 ps-2 text-[0.7rem] text-muted-foreground">
							<span class="truncate">{{ msg.SourceIP }}</span>
							<span class="shrink-0">{{ getRelativeCreated(msg) }}</span>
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
					<div class="devlab-reader" data-reader-kind="webhooks">
						<section class="devlab-reader-surface mp-fade">
							<header class="devlab-reader-header">
								<div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
									<h1
										class="devlab-reader-subject flex min-w-0 items-baseline gap-2"
										dir="ltr"
									>
										<Badge
											variant="outline"
											class="shrink-0 px-1.5 py-0 font-mono text-[0.65rem]"
											:class="methodBadgeClass(message.Method)"
										>
											{{ message.Method }}
										</Badge>
										<bdi class="min-w-0 break-all font-mono text-sm font-medium">{{
											fullURL
										}}</bdi>
									</h1>
									<time
										class="shrink-0 text-xs tabular-nums text-muted-foreground"
										:datetime="message.Created"
										:title="getAbsoluteCreated(message)"
									>
										{{ getAbsoluteCreated(message) }}
									</time>
								</div>
							</header>

							<Tabs v-model="readerTab" class="devlab-reader-tabs gap-0">
								<TabsList
									variant="line"
									class="devlab-reader-tablist"
									:aria-label="t('Record sections')"
								>
									<TabsTrigger v-for="tab in readerTabs" :key="tab.id" :value="tab.id">
										{{ t(tab.label) }}
										<span v-if="tab.count" class="devlab-reader-count">{{ tab.count }}</span>
									</TabsTrigger>
								</TabsList>

								<TabsContent value="body" class="devlab-reader-panel devlab-reader-panel--body">
									<div class="flex flex-wrap items-baseline justify-between gap-2">
										<h2 class="devlab-reader-section-title">{{ t("Request body") }}</h2>
										<a
											:href="resolve(`/api/v1/webhook/${encodeURIComponent(message.ID)}/body`)"
											class="text-xs text-primary underline-offset-2 hover:underline"
											>{{ t("Download body") }}</a
										>
									</div>
									<p v-if="!bodyDisplayable" class="devlab-reader-muted text-xs text-muted-foreground">
										{{ t("This body contains bytes that cannot be displayed as text.") }}
									</p>
									<pre
										v-else-if="message.Body"
										class="mp-card max-h-[40rem] overflow-y-auto p-3 font-mono text-xs whitespace-pre-wrap break-all"
										role="region"
										:aria-label="t('Request body')"
										tabindex="0"
										dir="auto"
										>{{ prettyBody }}</pre
									>
									<p v-else class="devlab-reader-muted text-xs text-muted-foreground">
										{{ t("No request body.") }}
									</p>
								</TabsContent>

								<TabsContent value="headers" class="devlab-reader-panel">
									<div v-if="sortedHeaders.length" class="mp-card overflow-hidden">
										<dl class="divide-y divide-border text-sm">
											<div
												v-for="h in sortedHeaders"
												:key="h.name"
												class="grid gap-1 px-3 py-2 sm:grid-cols-[minmax(0,40%)_1fr]"
											>
												<dt class="font-mono text-xs break-all text-muted-foreground">
													{{ h.name }}
												</dt>
												<dd class="font-mono text-xs break-all">{{ h.value }}</dd>
											</div>
										</dl>
									</div>
									<p v-else class="devlab-reader-muted text-xs text-muted-foreground">
										{{ t("No request headers.") }}
									</p>
								</TabsContent>

								<TabsContent value="query" class="devlab-reader-panel">
									<dl
										v-if="queryParams.length"
										class="grid gap-2 text-sm sm:grid-cols-[minmax(0,40%)_1fr]"
									>
										<template v-for="p in queryParams" :key="p.name">
											<dt class="font-mono text-xs break-all text-muted-foreground">
												{{ p.name }}
											</dt>
											<dd class="font-mono text-xs break-all">{{ p.value }}</dd>
										</template>
									</dl>
									<p v-else class="devlab-reader-muted text-xs text-muted-foreground">
										{{ t("No query parameters.") }}
									</p>
								</TabsContent>

								<TabsContent value="replay" class="devlab-reader-panel">
									<section class="devlab-reader-section space-y-2">
										<div class="flex flex-col gap-2 sm:flex-row">
											<Input
												v-model="replayURL"
												type="url"
												class="font-mono text-xs"
												:placeholder="t('https://your-service/webhook')"
												dir="ltr"
											/>
											<Button
												type="button"
												variant="outline"
												size="sm"
												class="shrink-0 gap-1.5"
												:disabled="!replayURL || replayPending || replayBodyUnsupported"
												@click="replayWebhook"
											>
												<Send class="size-4" aria-hidden="true" />
												<span v-if="replayPending">{{ t("Sending…") }}</span>
												<span v-else>{{ t("Replay") }}</span>
											</Button>
										</div>
										<p v-if="replayBodyUnsupported" class="text-xs text-muted-foreground">
											{{ t("Browser replay cannot send a body with GET or HEAD.") }}
										</p>
										<div v-if="replayStatus" class="text-xs">
											<span
												class="inline-flex items-center gap-1"
												:class="replayStatus.ok ? 'text-primary' : 'text-destructive'"
											>
												<CheckCircle2
													v-if="replayStatus.ok"
													class="size-4"
													aria-hidden="true"
												/>
												<XCircle v-else class="size-4" aria-hidden="true" />
												<span v-if="replayStatus.code" lang="en" dir="ltr"
													>{{ replayStatus.code }}
												</span>
												<span
													:lang="replayStatus.code ? 'en' : undefined"
													:dir="replayStatus.code ? 'ltr' : undefined"
													:data-settings-locale="
														replayStatus.code ? 'en-pending' : undefined
													"
													>{{ t(replayStatus.text) }}</span
												>
											</span>
										</div>
									</section>
								</TabsContent>

								<TabsContent value="checks" class="devlab-reader-panel">
									<section class="devlab-reader-section">
										<h2 class="devlab-reader-section-title">{{ t("Request details") }}</h2>
										<dl class="devlab-reader-dl">
											<div>
												<dt>{{ t("Received") }}</dt>
												<dd>{{ getAbsoluteCreated(message) }}</dd>
											</div>
											<div>
												<dt>{{ t("Source IP") }}</dt>
												<dd>
													<code dir="ltr">{{ message.SourceIP }}</code>
												</dd>
											</div>
											<div v-if="message.Authority">
												<dt>{{ t("Request authority") }}</dt>
												<dd>
													<code dir="ltr">{{ message.Authority }}</code>
												</dd>
											</div>
											<div v-if="message.EscapedPath && message.EscapedPath !== message.Path">
												<dt>{{ t("Escaped path") }}</dt>
												<dd>
													<code dir="ltr">{{ message.EscapedPath }}</code>
												</dd>
											</div>
											<div>
												<dt>{{ t("Content type") }}</dt>
												<dd>
													<code v-if="message.ContentType" dir="ltr">{{
														message.ContentType
													}}</code>
													<span v-else>{{ t("Not provided") }}</span>
												</dd>
											</div>
											<div v-if="message.BodySize > 0">
												<dt>{{ t("Body size") }}</dt>
												<dd>{{ t("{count} bytes", { count: message.BodySize }) }}</dd>
											</div>
										</dl>
									</section>
									<p class="devlab-reader-muted text-xs text-muted-foreground">
										{{
											t(
												"JSON, schema, HMAC and header assertions are available in a project environment inbox.",
											)
										}}
									</p>
								</TabsContent>
							</Tabs>
						</section>
					</div>
				</template>
			</div>
		</div>
	</div>

	<About modals />
	<AjaxLoader :loading="loading" />
</template>
