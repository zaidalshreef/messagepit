<script setup>
import { ref, computed, watch, onMounted, nextTick } from "vue";
import { Info, Monitor, Smartphone, Tablet } from "lucide-vue-next";
import Attachments from "./MessageAttachments.vue";
import EmailCaptureMetadata from "../EmailCaptureMetadata.vue";
import EmailUnsubscribe from "../EmailUnsubscribe.vue";
import EmailTagWarning from "../EmailTagWarning.vue";
import EmailTrackingSettings from "../EmailTrackingSettings.vue";
import EmailDeliverySecurity from "../EmailDeliverySecurity.vue";
import Headers from "./MessageHeaders.vue";
import HTMLCheck from "./HTMLCheck.vue";
import ImageAlternativesCheck from "./ImageAlternativesCheck.vue";
import LinkCheck from "./LinkCheck.vue";
import SpamAssassin from "./SpamAssassin.vue";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { TagMultiSelect } from "@/components/ui/tag-multi-select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { SimpleTooltip } from "@/components/ui/tooltip";
import { mailbox } from "../../stores/mailbox";
import { t as translate } from "../../stores/locale";
import { useCommon } from "../../composables/useCommon";
import DOMPurify from "dompurify";
import hljs from "highlight.js/lib/core";
import xml from "highlight.js/lib/languages/xml";

hljs.registerLanguage("html", xml);

const previewScaleIcons = {
	phone: Smartphone,
	tablet: Tablet,
	display: Monitor,
};

const props = defineProps({
	message: {
		type: Object,
		required: true,
	},
});

const emit = defineEmits(["loadMessages"]);

const { get, put, resolve, formatNumber, getFileSize, searchURI, messageDate, allAttachments } = useCommon();

const srcURI = ref(false);
const canSaveTags = ref(false);
const availableTags = ref([]);
const messageTags = ref([]);
const loadHeaders = ref(false);
const loadImageAlternatives = ref(false);
const htmlScore = ref(false);
const htmlScoreColor = ref(false);
const linkCheckErrors = ref(false);
const spamScore = ref(false);
const spamScoreColor = ref(false);
const scaleHTMLPreview = ref("display");
const activeTab = ref(props.message?.HTML ? "html" : "text");
const activeCheck = ref("html-check");
const readerRoot = ref(null);

const responsiveSizes = {
	phone: "width: 322px; height: 570px",
	tablet: "width: 768px; height: 1024px",
	display: "width: 100%; height: 100%",
};

const checkTools = computed(() => {
	const tools = [];
	if (mailbox.showHTMLCheck && props.message?.HTML) {
		tools.push({ id: "html-check", label: "HTML Check" });
	}
	if (mailbox.showLinkCheck) {
		tools.push({ id: "link-check", label: "Link Check" });
	}
	if (mailbox.showSpamCheck && mailbox.uiConfig.SpamAssassin) {
		tools.push({ id: "spam-check", label: "Spam Analysis" });
	}
	return tools;
});

const hasAnyChecksEnabled = computed(() => checkTools.value.length > 0);

function defaultCheckTool() {
	return checkTools.value[0]?.id || "html-check";
}

const senderInitial = computed(() => {
	const from = props.message?.From;
	const seed = (from?.Name || from?.Address || "?").trim();
	return seed.slice(0, 1).toUpperCase() || "?";
});

const showPreviewScale = computed(() => activeTab.value === "html" && !!props.message?.HTML);

const sanitizedHTML = computed(() => {
	DOMPurify.addHook("afterSanitizeAttributes", (node) => {
		if (node.tagName !== "A" || (node.hasAttribute("href") && node.getAttribute("href").substring(0, 1) === "#")) {
			return;
		}
		if ("target" in node) {
			node.setAttribute("target", "_blank");
			node.setAttribute("rel", "noopener noreferrer");
		}
		if (!node.hasAttribute("target") && (node.hasAttribute("xlink:href") || node.hasAttribute("href"))) {
			node.setAttribute("xlink:show", "_blank");
		}
	});

	return DOMPurify.sanitize(props.message.HTML, {
		WHOLE_DOCUMENT: true,
		SANITIZE_DOM: false,
		ADD_TAGS: ["link", "meta", "o:p", "style"],
		ADD_ATTR: [
			"bordercolor",
			"charset",
			"content",
			"hspace",
			"http-equiv",
			"itemprop",
			"itemscope",
			"itemtype",
			"link",
			"vertical-align",
			"vlink",
			"vspace",
			"xml:lang",
		],
		FORBID_TAGS: ["script", "form"],
		ALLOW_UNKNOWN_PROTOCOLS: true,
	});
});

watch(messageTags, () => {
	if (canSaveTags.value) {
		saveTags();
	}
});

watch(scaleHTMLPreview, (v) => {
	if (v === "display") {
		window.setTimeout(() => {
			resizeIFrames();
		}, 500);
	}
});

watch(activeTab, (tab) => {
	if (tab === "headers") {
		loadHeaders.value = true;
	}
	if (tab === "image-alts") {
		loadImageAlternatives.value = true;
	}
	if (tab === "raw") {
		srcURI.value = resolve("/api/v1/message/" + props.message.ID + "/raw");
		nextTick(() => resizeIFrames());
	}
	if (tab === "html") {
		nextTick(() => {
			window.setTimeout(resizeIFrames, 200);
		});
	}
	if (tab === "html-source") {
		nextTick(() => hljs.highlightAll());
	}
	if (tab === "checks" && !checkTools.value.some((tool) => tool.id === activeCheck.value)) {
		activeCheck.value = defaultCheckTool();
	}
});

watch(
	() => props.message?.ID,
	() => {
		activeTab.value = props.message?.HTML ? "html" : "text";
		activeCheck.value = defaultCheckTool();
		loadHeaders.value = false;
		loadImageAlternatives.value = false;
		srcURI.value = false;
		htmlScore.value = false;
		htmlScoreColor.value = false;
		linkCheckErrors.value = false;
		spamScore.value = false;
		spamScoreColor.value = false;
		scaleHTMLPreview.value = "display";
		canSaveTags.value = false;
		messageTags.value = props.message?.Tags || [];
		nextTick(() => {
			renderUI();
			initTagSelector();
		});
	},
);

function resizeIframe(el) {
	const i = el.target;
	if (typeof i.contentWindow.document.body.scrollHeight === "number") {
		i.style.height = i.contentWindow.document.body.scrollHeight + 50 + "px";
	}
}

function resizeIFrames() {
	if (scaleHTMLPreview.value !== "display") {
		return;
	}
	const h = document.getElementById("preview-html");
	if (h && h.contentWindow?.document?.body && typeof h.contentWindow.document.body.scrollHeight === "number") {
		h.style.height = h.contentWindow.document.body.scrollHeight + 50 + "px";
	}
}

function initRawIframe(el) {
	const bodyStyles = window.getComputedStyle(document.body, null);
	const bg = bodyStyles.getPropertyValue("background-color");
	const txt = bodyStyles.getPropertyValue("color");

	const body = el.target.contentWindow.document.querySelector("body");
	if (body) {
		body.style.color = txt;
		body.style.backgroundColor = bg;
	}

	resizeIframe(el);
}

function renderUI() {
	document.activeElement?.blur?.();
	const root = readerRoot.value || document.getElementById("message-view");
	if (root) {
		root.scrollTop = 0;
	}

	window.setTimeout(() => {
		const p = document.getElementById("preview-html");
		if (p && typeof p.contentWindow?.document?.body === "object") {
			try {
				const anchorEls = p.contentWindow.document.body.querySelectorAll("a");
				for (let i = 0; i < anchorEls.length; i++) {
					const anchorEl = anchorEls[i];
					const href = anchorEl.getAttribute("href");
					if (href && href.match(/^https?:\/\//i)) {
						anchorEl.setAttribute("target", "_blank");
					}
				}
			} catch {
				/* ignore iframe access errors */
			}
			resizeIFrames();
		}
	}, 500);

	if (activeTab.value === "html-source") {
		hljs.highlightAll();
	}
}

function initTagSelector() {
	get(resolve(`/api/v1/tags`), false, (response) => {
		availableTags.value = response.data;
		nextTick(() => {
			canSaveTags.value = true;
		});
	});
}

function saveTags() {
	const data = {
		IDs: [props.message.ID],
		Tags: messageTags.value,
	};

	put(resolve("/api/v1/tags"), data, () => {
		window.scrollInPlace = true;
		emit("loadMessages");
	});
}

function textToHTML(s) {
	let html = s.replace(/(˱˱˱|ˠˠˠ|˲˲˲)/gu, "");

	const angleLinks = /<((https?|ftp):\/\/[-\w@:%_+'!.~#?,&//=; ][^>]+)>/gim;
	html = html.replace(angleLinks, "<˱˱˱a href=ˠˠˠ$1ˠˠˠ target=_blank rel=noopener˲˲˲$1˱˱˱/a˲˲˲>");

	const regularLinks = /([^ˠ˲]\b)(((https?|ftp):\/\/[-\w@:%_+'!.~#?,&//=;]+))/gim;
	html = html.replace(regularLinks, "$1˱˱˱a href=ˠˠˠ$2ˠˠˠ target=_blank rel=noopener˲˲˲$2˱˱˱/a˲˲˲");

	const shortLinks = /(^|[^/])(www\.[\S]+(\b|$))/gim;
	html = html.replace(shortLinks, "$1˱˱˱a href=ˠˠˠhttp://$2ˠˠˠ target=ˠˠˠ_blankˠˠˠ rel=ˠˠˠnoopenerˠˠˠ˲˲˲$2˱˱˱/a˲˲˲");

	html = html
		.replace(/&/g, "&amp;")
		.replace(/</g, "&lt;")
		.replace(/>/g, "&gt;")
		.replace(/"/g, "&quot;")
		.replace(/'/g, "&#039;")
		.replace(/˱˱˱/g, "<")
		.replace(/˲˲˲/g, ">")
		.replace(/ˠˠˠ/g, '"');

	return DOMPurify.sanitize(html, {
		ALLOWED_TAGS: ["a"],
		ALLOWED_ATTR: ["href", "target", "rel"],
	});
}

function scoreBadgeClass(color) {
	if (!color) return "";
	if (typeof color === "string" && color.includes("success"))
		return "bg-[var(--primary)] text-[var(--primary-foreground)]";
	if (typeof color === "string" && color.includes("danger"))
		return "bg-[var(--destructive)] text-[var(--destructive-foreground)]";
	if (typeof color === "string" && color.includes("warning"))
		return "bg-secondary text-secondary-foreground border border-border";
	return "bg-[var(--secondary)] text-[var(--secondary-foreground)]";
}

onMounted(() => {
	canSaveTags.value = false;
	messageTags.value = props.message.Tags;
	activeCheck.value = defaultCheckTool();
	renderUI();
	initTagSelector();
	window.addEventListener("resize", resizeIFrames);
});
</script>

<template>
	<div
		v-if="message"
		id="message-view"
		ref="readerRoot"
		class="devlab-reader mp-enter max-h-full overflow-auto px-3 pb-8 pt-2 sm:px-4"
		data-legacy-body="body-localized"
		data-legacy-detail="body-localized"
	>
		<div
			class="devlab-reader-toolbar mp-glass flex flex-wrap items-center gap-0.5"
			role="toolbar"
			:aria-label="translate('Message actions')"
		>
			<span class="flex-1"></span>
			<div
				v-if="showPreviewScale"
				class="hidden items-center gap-0.5 lg:flex"
				role="group"
				:aria-label="translate('Preview size')"
			>
				<template v-for="(_, key) in responsiveSizes" :key="'responsive_' + key">
					<SimpleTooltip :content="translate('Switch to {view} view', { view: key })">
						<Button
							type="button"
							variant="ghost"
							size="icon-sm"
							:disabled="scaleHTMLPreview == key"
							:aria-label="translate('Switch to {view} view', { view: key })"
							@click="scaleHTMLPreview = key"
						>
							<component :is="previewScaleIcons[key]" class="size-4" aria-hidden="true" />
						</Button>
					</SimpleTooltip>
				</template>
			</div>
		</div>

		<header class="devlab-reader-header messageHeaders space-y-3 border-b border-border pb-4">
			<div class="flex items-start gap-3">
				<Avatar class="mt-0.5 size-9 shrink-0">
					<AvatarFallback>{{ senderInitial }}</AvatarFallback>
				</Avatar>
				<div class="min-w-0 flex-1">
					<div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
						<h2
							class="devlab-reader-subject text-base font-semibold tracking-tight text-foreground"
							dir="auto"
						>
							{{ message.Subject || translate("[ no subject ]") }}
						</h2>
						<time class="shrink-0 text-xs tabular-nums text-muted-foreground">
							{{ messageDate(message.Date) }}
							<span class="ms-1.5 text-muted-foreground/80">({{ getFileSize(message.Size) }})</span>
						</time>
					</div>

					<dl class="mt-2 grid gap-1.5 text-sm">
						<div class="flex flex-wrap gap-x-2 gap-y-0.5">
							<dt class="w-16 shrink-0 text-xs font-medium text-muted-foreground">
								{{ translate("From") }}
							</dt>
							<dd class="privacy min-w-0 flex-1">
								<template v-if="message.From">
									<span v-if="message.From.Name" class="text-spaces font-medium">{{
										message.From.Name
									}}</span>
									<span v-if="message.From.Address" class="text-xs text-muted-foreground">
										&lt;<a
											:href="searchURI(message.From.Address)"
											class="text-foreground underline-offset-2 hover:underline"
											>{{ message.From.Address }}</a
										>&gt;
									</span>
								</template>
								<span v-else class="text-muted-foreground">{{ translate("[ Unknown ]") }}</span>
							</dd>
						</div>

						<div class="flex flex-wrap gap-x-2 gap-y-0.5">
							<dt class="w-16 shrink-0 text-xs font-medium text-muted-foreground">
								{{ translate("To") }}
							</dt>
							<dd class="privacy min-w-0 flex-1 text-xs">
								<template v-if="message.To && message.To.length">
									<span v-for="(addr, i) in message.To" :key="'to_' + i">
										<template v-if="i > 0">, </template>
										<span class="text-spaces">{{ addr.Name }}</span>
										&lt;<a
											:href="searchURI(addr.Address)"
											class="text-foreground underline-offset-2 hover:underline"
											>{{ addr.Address }}</a
										>&gt;
									</span>
								</template>
								<span v-else class="text-muted-foreground">{{
									translate("[ Undisclosed recipients ]")
								}}</span>
							</dd>
						</div>

						<div v-if="message.Cc && message.Cc.length" class="flex flex-wrap gap-x-2 gap-y-0.5">
							<dt class="w-16 shrink-0 text-xs font-medium text-muted-foreground">
								{{ translate("Cc") }}
							</dt>
							<dd class="privacy min-w-0 flex-1 text-xs">
								<span v-for="(addr, i) in message.Cc" :key="'cc_' + i">
									<template v-if="i > 0">, </template>
									<span class="text-spaces">{{ addr.Name }}</span>
									&lt;<a
										:href="searchURI(addr.Address)"
										class="text-foreground underline-offset-2 hover:underline"
										>{{ addr.Address }}</a
									>&gt;
								</span>
							</dd>
						</div>

						<div v-if="message.Bcc && message.Bcc.length" class="flex flex-wrap gap-x-2 gap-y-0.5">
							<dt class="w-16 shrink-0 text-xs font-medium text-muted-foreground">
								{{ translate("Bcc") }}
							</dt>
							<dd class="privacy min-w-0 flex-1 text-xs">
								<span v-for="(addr, i) in message.Bcc" :key="'bcc_' + i">
									<template v-if="i > 0">, </template>
									<span class="text-spaces">{{ addr.Name }}</span>
									&lt;<a
										:href="searchURI(addr.Address)"
										class="text-foreground underline-offset-2 hover:underline"
										>{{ addr.Address }}</a
									>&gt;
								</span>
							</dd>
						</div>

						<div v-if="message.ReplyTo && message.ReplyTo.length" class="flex flex-wrap gap-x-2 gap-y-0.5">
							<dt class="w-16 shrink-0 text-xs font-medium text-muted-foreground">
								{{ translate("Reply-To") }}
							</dt>
							<dd class="privacy min-w-0 flex-1 text-xs text-muted-foreground">
								<span v-for="(addr, i) in message.ReplyTo" :key="'reply_' + i">
									<template v-if="i > 0">, </template>
									<span class="text-spaces">{{ addr.Name }}</span>
									&lt;<a :href="searchURI(addr.Address)" class="underline-offset-2 hover:underline">{{
										addr.Address
									}}</a
									>&gt;
								</span>
							</dd>
						</div>

						<div
							v-if="message.ReturnPath && message.From && message.ReturnPath != message.From.Address"
							class="flex flex-wrap gap-x-2 gap-y-0.5"
						>
							<dt class="w-16 shrink-0 text-xs font-medium text-muted-foreground">
								{{ translate("Return-Path") }}
							</dt>
							<dd class="privacy min-w-0 flex-1 text-xs text-muted-foreground">
								&lt;<a
									:href="searchURI(message.ReturnPath)"
									class="underline-offset-2 hover:underline"
									>{{ message.ReturnPath }}</a
								>&gt;
							</dd>
						</div>

						<div v-if="message.Username" class="flex flex-wrap gap-x-2 gap-y-0.5">
							<dt class="flex w-16 shrink-0 items-center gap-1 text-xs font-medium text-muted-foreground">
								{{ translate("Username") }}
								<SimpleTooltip
									:content="translate('The SMTP or send API username the client authenticated with')"
								>
									<button
										type="button"
										class="text-muted-foreground"
										:aria-label="translate('Username')"
									>
										<Info class="size-4" aria-hidden="true" />
									</button>
								</SimpleTooltip>
							</dt>
							<dd class="min-w-0 flex-1 text-xs">{{ message.Username }}</dd>
						</div>
					</dl>
				</div>

				<div
					v-if="
						(message.Attachments && message.Attachments.length) || (message.Inline && message.Inline.length)
					"
					class="hidden shrink-0 flex-col items-end gap-1.5 md:flex"
				>
					<Badge v-if="message.Attachments.length" variant="secondary" class="font-normal">
						{{
							message.Attachments.length > 1
								? translate("Attachments ({count})", { count: message.Attachments.length })
								: translate("Attachment ({count})", { count: message.Attachments.length })
						}}
					</Badge>
					<Badge v-if="message.Inline.length" variant="secondary" class="font-normal">
						{{
							message.Inline.length > 1
								? translate("Inline images ({count})", { count: message.Inline.length })
								: translate("Inline image ({count})", { count: message.Inline.length })
						}}
					</Badge>
				</div>
			</div>

			<div class="grid gap-1.5">
				<label class="text-xs font-medium text-muted-foreground" for="legacy-message-tags">{{
					translate("Tags")
				}}</label>
				<TagMultiSelect
					id="legacy-message-tags"
					v-model="messageTags"
					:suggestions="availableTags"
					:placeholder="translate('Add tags...')"
					:invalid-message="translate('Invalid tag name')"
					pattern="^([a-zA-Z0-9\\- _\\.@]){1,100}$"
					badge-variant="secondary"
				/>
				<EmailTagWarning :unavailable="message.CaptureTagsUnavailable" />
			</div>
		</header>

		<Tabs id="nav-tab" v-model="activeTab" class="devlab-reader-tabs mt-4 gap-0">
			<TabsList
				id="nav-tab-list"
				variant="line"
				class="devlab-reader-tablist min-w-0 overflow-x-auto"
				aria-label="Message views"
			>
				<TabsTrigger v-if="message.HTML" id="nav-html-tab" value="html">{{
					translate("HTML")
				}}</TabsTrigger>
				<TabsTrigger
					v-if="message.HTML"
					id="nav-html-source-tab"
					value="html-source"
					class="hidden sm:inline-flex"
				>
					{{ translate("HTML Source") }}
				</TabsTrigger>
				<TabsTrigger
					v-if="message.AMPSource != null || message.AMPSourceUnavailable"
					id="nav-amp-source-tab"
					value="amp"
				>
					{{ translate("AMP source") }}
				</TabsTrigger>
				<TabsTrigger v-if="message.HTML" id="nav-image-alternatives-tab" value="image-alts">
					{{ translate("Image text alternatives") }}
				</TabsTrigger>
				<TabsTrigger id="nav-plain-text-tab" value="text">{{ translate("Text") }}</TabsTrigger>
				<TabsTrigger id="nav-headers-tab" value="headers">{{ translate("Headers") }}</TabsTrigger>
				<TabsTrigger id="nav-raw-tab" value="raw">{{ translate("Raw") }}</TabsTrigger>
				<TabsTrigger id="nav-details-tab" value="details">{{ translate("Details") }}</TabsTrigger>
				<TabsTrigger v-if="hasAnyChecksEnabled" id="nav-checks-tab" value="checks">
					{{ translate("Checks") }}
					<Badge
						v-if="activeCheck === 'html-check' && htmlScore !== false"
						variant="secondary"
						class="ms-1 px-1.5 py-0 text-[0.65rem]"
						:class="scoreBadgeClass(htmlScoreColor)"
					>
						{{ Math.floor(htmlScore) }}%
					</Badge>
					<Badge
						v-else-if="activeCheck === 'link-check' && linkCheckErrors > 0"
						variant="destructive"
						class="ms-1 px-1.5 py-0 text-[0.65rem]"
					>
						{{ formatNumber(linkCheckErrors) }}
					</Badge>
					<Badge
						v-else-if="activeCheck === 'spam-check' && spamScore !== false"
						variant="secondary"
						class="ms-1 px-1.5 py-0 text-[0.65rem]"
						:class="scoreBadgeClass(spamScoreColor)"
					>
						{{ spamScore }}
					</Badge>
				</TabsTrigger>
			</TabsList>

			<div id="nav-tabContent" class="devlab-reader-panel mt-3">
				<TabsContent v-if="message.HTML != ''" id="nav-html" value="html" class="mt-0 outline-none">
					<div
						class="devlab-preview-stage rounded-xl border border-border bg-muted/40 p-3 sm:p-4"
						role="region"
						tabindex="0"
						:aria-label="translate('Email preview area')"
					>
						<div
							id="responsive-view"
							class="devlab-mail-reading"
							:class="scaleHTMLPreview"
							:style="responsiveSizes[scaleHTMLPreview]"
						>
							<iframe
								id="preview-html"
								target-blank=""
								class="block w-full rounded-lg border border-border bg-[var(--email-paper)] shadow-[0_1px_2px_rgba(17,24,39,0.08),0_12px_32px_-12px_rgba(17,24,39,0.35)]"
								:srcdoc="sanitizedHTML"
								frameborder="0"
								style="height: 100%"
								sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
								@load="resizeIframe"
							>
							</iframe>
						</div>
					</div>
					<Attachments
						v-if="allAttachments(message).length"
						:message="message"
						:attachments="allAttachments(message)"
					/>
				</TabsContent>

				<TabsContent v-if="message.HTML" id="nav-html-source" value="html-source" class="mt-0 outline-none">
					<pre
						class="language-html overflow-x-auto rounded-md border border-border bg-muted/30 p-3 text-xs"
					><code class="language-html">{{
						message.HTML
					}}</code></pre>
				</TabsContent>

				<TabsContent
					v-if="message.AMPSource != null || message.AMPSourceUnavailable"
					id="nav-amp-source"
					value="amp"
					class="mt-0 outline-none"
				>
					<p class="text-xs text-muted-foreground">
						{{ translate("AMP is shown as decoded source. It is not rendered or validated.") }}
					</p>
					<p
						v-if="message.AMPSourceUnavailable"
						class="mt-2 rounded-md border border-border bg-muted/50 px-3 py-2 text-sm text-foreground"
						role="status"
					>
						{{ translate("AMP source is unavailable. Download the raw email to inspect it.") }}
					</p>
					<pre v-else class="mt-2 whitespace-pre-wrap break-words text-sm" dir="auto">{{
						message.AMPSource || translate("(No body)")
					}}</pre>
				</TabsContent>

				<TabsContent id="nav-plain-text" value="text" class="mt-0 outline-none">
					<!-- eslint-disable vue/no-v-html -->
					<div class="text-view text-sm leading-relaxed" v-html="textToHTML(message.Text)"></div>
					<!-- -eslint-disable vue/no-v-html -->
					<Attachments
						v-if="allAttachments(message).length"
						:message="message"
						:attachments="allAttachments(message)"
					/>
				</TabsContent>

				<TabsContent id="nav-headers" value="headers" class="mt-0 outline-none">
					<Headers v-if="loadHeaders" :message="message" />
				</TabsContent>

				<TabsContent id="nav-details" value="details" class="mt-0 outline-none">
					<div class="grid gap-4" data-inbox-message-details>
						<EmailCaptureMetadata
							:metadata="message.CaptureMetadata"
							:unavailable="message.CaptureMetadataUnavailable"
						/>
						<EmailUnsubscribe :message="message" />
						<EmailTrackingSettings
							:tracking="message.Tracking"
							:unavailable="message.TrackingUnavailable"
						/>
						<EmailDeliverySecurity
							:settings="message.DeliverySecurity"
							:unavailable="message.DeliverySecurityUnavailable"
						/>
					</div>
				</TabsContent>

				<TabsContent
					v-if="message.HTML"
					id="nav-image-alternatives"
					value="image-alts"
					class="mt-0 outline-none"
				>
					<ImageAlternativesCheck v-if="loadImageAlternatives" :message-id="message.ID" />
				</TabsContent>

				<TabsContent id="nav-raw" value="raw" class="mt-0 outline-none">
					<iframe
						v-if="srcURI"
						:src="srcURI"
						frameborder="0"
						class="w-full rounded-md border border-border"
						style="height: 300px"
						@load="initRawIframe"
					></iframe>
				</TabsContent>

				<TabsContent
					v-if="hasAnyChecksEnabled"
					id="nav-checks"
					value="checks"
					class="mt-0 outline-none"
					:aria-label="translate('Checks')"
				>
					<div class="grid gap-4">
						<div class="flex flex-wrap items-center gap-2">
							<span class="text-xs font-medium text-muted-foreground">{{
								translate("Inspect")
							}}</span>
							<div class="devlab-segmented" role="group" :aria-label="translate('Inspect')">
								<button
									v-for="tool in checkTools"
									:key="tool.id"
									type="button"
									:aria-pressed="activeCheck === tool.id"
									@click="activeCheck = tool.id"
								>
									{{ translate(tool.label) }}
									<span
										v-if="tool.id === 'html-check' && htmlScore !== false"
										class="ms-1 tabular-nums text-[0.65rem] opacity-80"
										>{{ Math.floor(htmlScore) }}%</span
									>
									<span
										v-else-if="tool.id === 'link-check' && linkCheckErrors > 0"
										class="ms-1 tabular-nums text-[0.65rem] text-destructive opacity-80"
										>{{ formatNumber(linkCheckErrors) }}</span
									>
									<span
										v-else-if="tool.id === 'spam-check' && spamScore !== false"
										class="ms-1 tabular-nums text-[0.65rem] opacity-80"
										>{{ spamScore }}</span
									>
								</button>
							</div>
						</div>

						<HTMLCheck
							v-if="activeCheck === 'html-check' && mailbox.showHTMLCheck && message.HTML != ''"
							:key="'html-check-' + message.ID"
							:message="message"
							@set-html-score="(n) => (htmlScore = n)"
							@set-badge-style="(v) => (htmlScoreColor = v)"
						/>
						<LinkCheck
							v-else-if="activeCheck === 'link-check' && mailbox.showLinkCheck"
							:key="'link-check-' + message.ID"
							:message="message"
							@set-link-errors="(n) => (linkCheckErrors = n)"
						/>
						<SpamAssassin
							v-else-if="
								activeCheck === 'spam-check' &&
								mailbox.showSpamCheck &&
								mailbox.uiConfig.SpamAssassin
							"
							:key="'spam-check-' + message.ID"
							:message="message"
							@set-spam-score="(n) => (spamScore = n)"
							@set-badge-style="(v) => (spamScoreColor = v)"
						/>
					</div>
				</TabsContent>
			</div>
		</Tabs>
	</div>
</template>
