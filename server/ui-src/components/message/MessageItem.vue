<script setup>
import { ref, computed, watch, onMounted, nextTick } from "vue";
import Attachments from "./MessageAttachments.vue";
import EmailCaptureMetadata from "../EmailCaptureMetadata.vue";
import EmailTagWarning from "../EmailTagWarning.vue";
import EmailTrackingSettings from "../EmailTrackingSettings.vue";
import EmailDeliverySecurity from "../EmailDeliverySecurity.vue";
import Headers from "./MessageHeaders.vue";
import HTMLCheck from "./HTMLCheck.vue";
import ImageAlternativesCheck from "./ImageAlternativesCheck.vue";
import LinkCheck from "./LinkCheck.vue";
import SpamAssassin from "./SpamAssassin.vue";
import Tags from "bootstrap5-tags";
import { Tooltip } from "bootstrap";
import { mailbox } from "../../stores/mailbox";
import { t as translate } from "../../stores/locale";
import { useCommon } from "../../composables/useCommon";
import DOMPurify from "dompurify";
import hljs from "highlight.js/lib/core";
import xml from "highlight.js/lib/languages/xml";

hljs.registerLanguage("html", xml);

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
const showMobileButtons = ref(false);
const showUnsubscribe = ref(false);
const scaleHTMLPreview = ref("display");
const navhtml = ref(null);

const responsiveSizes = {
	phone: "width: 322px; height: 570px",
	tablet: "width: 768px; height: 1024px",
	display: "width: 100%; height: 100%",
};

const hasAnyChecksEnabled = computed(() => {
	return (
		(mailbox.showHTMLCheck && props.message.HTML) ||
		mailbox.showLinkCheck ||
		(mailbox.showSpamCheck && mailbox.uiConfig.SpamAssassin)
	);
});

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

function isHTMLTabSelected() {
	showMobileButtons.value = navhtml.value && navhtml.value.classList.contains("active");
}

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
	if (h) {
		if (typeof h.contentWindow.document.body.scrollHeight === "number") {
			h.style.height = h.contentWindow.document.body.scrollHeight + 50 + "px";
		}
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
	document.querySelector("#nav-tab button:not([disabled])").click();
	document.activeElement.blur();
	document.getElementById("message-view").scrollTop = 0;

	isHTMLTabSelected();

	document.querySelectorAll('button[data-bs-toggle="tab"]').forEach((listObj) => {
		listObj.addEventListener("shown.bs.tab", () => {
			isHTMLTabSelected();
		});
	});

	const tooltipTriggerList = document.querySelectorAll('[data-bs-toggle="tooltip"]');
	[...tooltipTriggerList].map((tooltipTriggerEl) => new Tooltip(tooltipTriggerEl));

	window.setTimeout(() => {
		const p = document.getElementById("preview-html");
		if (p && typeof p.contentWindow.document.body === "object") {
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
				// ignore errors when accessing the iframe content
			}
			resizeIFrames();
		}
	}, 500);

	hljs.highlightAll();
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

onMounted(() => {
	canSaveTags.value = false;
	messageTags.value = props.message.Tags;
	renderUI();

	window.addEventListener("resize", resizeIFrames);

	const headersTab = document.getElementById("nav-headers-tab");
	headersTab.addEventListener("shown.bs.tab", () => {
		loadHeaders.value = true;
	});

	const rawTab = document.getElementById("nav-raw-tab");
	rawTab.addEventListener("shown.bs.tab", () => {
		srcURI.value = resolve("/api/v1/message/" + props.message.ID + "/raw");
		resizeIFrames();
	});

	get(resolve(`/api/v1/tags`), false, (response) => {
		availableTags.value = response.data;
		nextTick(() => {
			Tags.init("select[multiple]");
			window.setTimeout(() => {
				canSaveTags.value = true;
			}, 200);
		});
	});
});
</script>

<template>
	<div
		v-if="message"
		id="message-view"
		class="px-2 px-md-0 mh-100"
		data-legacy-body="body-localized"
		data-legacy-detail="body-localized"
	>
		<div class="row w-100">
			<div class="col-md">
				<table class="messageHeaders">
					<tbody>
						<tr>
							<th class="small">{{ translate("From") }}</th>
							<td class="privacy">
								<span v-if="message.From">
									<span v-if="message.From.Name" class="text-spaces">
										{{ message.From.Name + " " }}
									</span>
									<span v-if="message.From.Address" class="small">
										&lt;<a :href="searchURI(message.From.Address)" class="text-body">
											{{ message.From.Address }} </a
										>&gt;
									</span>
								</span>
								<span v-else> {{ translate("[ Unknown ]") }} </span>

								<span
									v-if="message.ListUnsubscribe.Header != ''"
									class="small ms-3 link"
									:title="
										showUnsubscribe
											? translate('Hide unsubscribe information')
											: translate('Show unsubscribe information')
									"
									@click="showUnsubscribe = !showUnsubscribe"
								>
									{{ translate("Unsubscribe") }}
									<i
										class="bi bi bi-info-circle"
										:class="{ 'text-danger': message.ListUnsubscribe.Errors != '' }"
									></i>
								</span>
							</td>
						</tr>
						<tr class="small">
							<th>{{ translate("To") }}</th>
							<td class="privacy">
								<template v-if="message.To && message.To.length">
									<span v-for="(addr, i) in message.To" :key="'to_' + i">
										<template v-if="i > 0">, </template>
										<span>
											<span class="text-spaces">{{ addr.Name }}</span>
											&lt;<a :href="searchURI(addr.Address)" class="text-body">
												{{ addr.Address }} </a
											>&gt;
										</span>
									</span>
								</template>
								<span v-else class="text-body-secondary">{{
									translate("[ Undisclosed recipients ]")
								}}</span>
							</td>
						</tr>
						<tr v-if="message.Cc && message.Cc.length" class="small">
							<th>{{ translate("Cc") }}</th>
							<td class="privacy">
								<span v-for="(addr, i) in message.Cc" :key="'cc_' + i">
									<template v-if="i > 0">,</template>
									<span class="text-spaces">{{ addr.Name }}</span>
									&lt;<a :href="searchURI(addr.Address)" class="text-body"> {{ addr.Address }} </a
									>&gt;
								</span>
							</td>
						</tr>
						<tr v-if="message.Bcc && message.Bcc.length" class="small">
							<th>{{ translate("Bcc") }}</th>
							<td class="privacy">
								<span v-for="(addr, i) in message.Bcc" :key="'bcc_' + i">
									<template v-if="i > 0">,</template>
									<span class="text-spaces">{{ addr.Name }}</span>
									&lt;<a :href="searchURI(addr.Address)" class="text-body"> {{ addr.Address }} </a
									>&gt;
								</span>
							</td>
						</tr>
						<tr v-if="message.ReplyTo && message.ReplyTo.length" class="small">
							<th class="text-nowrap">{{ translate("Reply-To") }}</th>
							<td class="privacy text-body-secondary text-break">
								<span v-for="(addr, i) in message.ReplyTo" :key="'reply_' + i">
									<template v-if="i > 0">,</template>
									<span class="text-spaces">{{ addr.Name }}</span>
									&lt;<a :href="searchURI(addr.Address)" class="text-body-secondary">
										{{ addr.Address }} </a
									>&gt;
								</span>
							</td>
						</tr>
						<tr
							v-if="message.ReturnPath && message.From && message.ReturnPath != message.From.Address"
							class="small"
						>
							<th class="text-nowrap">{{ translate("Return-Path") }}</th>
							<td class="privacy text-body-secondary text-break">
								&lt;<a :href="searchURI(message.ReturnPath)" class="text-body-secondary">
									{{ message.ReturnPath }} </a
								>&gt;
							</td>
						</tr>
						<tr>
							<th class="small">{{ translate("Subject") }}</th>
							<td>
								<strong v-if="message.Subject != ''" class="text-spaces">{{ message.Subject }}</strong>
								<small v-else class="text-body-secondary">{{ translate("[ no subject ]") }}</small>
							</td>
						</tr>
						<tr class="small">
							<th class="small">{{ translate("Date") }}</th>
							<td>
								{{ messageDate(message.Date) }}
								<small class="ms-2">({{ getFileSize(message.Size) }})</small>
							</td>
						</tr>
						<tr v-if="message.Username" class="small">
							<th class="small">
								{{ translate("Username") }}
								<i
									class="bi bi-exclamation-circle ms-1"
									data-bs-toggle="tooltip"
									data-bs-placement="top"
									data-bs-custom-class="custom-tooltip"
									:data-bs-title="
										translate('The SMTP or send API username the client authenticated with')
									"
								>
								</i>
							</th>
							<td class="small">
								{{ message.Username }}
							</td>
						</tr>
						<tr class="small">
							<th>{{ translate("Tags") }}</th>
							<td>
								<select
									v-model="messageTags"
									class="form-select small tag-selector"
									multiple
									data-full-width="false"
									data-suggestions-threshold="1"
									data-allow-new="true"
									data-clear-end="true"
									data-allow-clear="true"
									:data-placeholder="translate('Add tags...')"
									data-badge-style="secondary"
									data-regex="^([a-zA-Z0-9\-\ \_\.@]){1,100}$"
									data-separator="|,|"
								>
									<option value="">{{ translate("Type a tag...") }}</option>
									<!-- you need at least one option with the placeholder -->
									<option v-for="tagName in availableTags" :key="tagName" :value="tagName">
										{{ tagName }}
									</option>
								</select>
								<div class="invalid-feedback">{{ translate("Invalid tag name") }}</div>
								<EmailTagWarning :unavailable="message.CaptureTagsUnavailable" />
							</td>
						</tr>

						<tr
							v-if="message.ListUnsubscribe.Header != ''"
							class="small"
							:class="showUnsubscribe ? '' : 'd-none'"
						>
							<th>{{ translate("Unsubscribe") }}</th>
							<td>
								<span v-if="message.ListUnsubscribe.Links.length" class="text-muted small me-2">
									<template v-for="(u, i) in message.ListUnsubscribe.Links">
										<template v-if="i > 0">, </template>
										&lt;{{ u }}&gt;
									</template>
								</span>
								<i
									v-if="message.ListUnsubscribe.HeaderPost != ''"
									class="bi bi-info-circle text-success me-2 link"
									data-bs-toggle="tooltip"
									data-bs-placement="top"
									data-bs-custom-class="custom-tooltip"
									:data-bs-title="'List-Unsubscribe-Post: ' + message.ListUnsubscribe.HeaderPost"
								>
								</i>
								<i
									v-if="message.ListUnsubscribe.Errors != ''"
									class="bi bi-exclamation-circle text-danger link"
									data-bs-toggle="tooltip"
									data-bs-placement="top"
									data-bs-custom-class="custom-tooltip"
									:data-bs-title="message.ListUnsubscribe.Errors"
								>
								</i>
							</td>
						</tr>
					</tbody>
				</table>
				<EmailCaptureMetadata
					:metadata="message.CaptureMetadata"
					:unavailable="message.CaptureMetadataUnavailable"
				/>
				<EmailTrackingSettings :tracking="message.Tracking" :unavailable="message.TrackingUnavailable" />
				<EmailDeliverySecurity
					:settings="message.DeliverySecurity"
					:unavailable="message.DeliverySecurityUnavailable"
				/>
			</div>
			<div
				v-if="(message.Attachments && message.Attachments.length) || (message.Inline && message.Inline.length)"
				class="col-md-auto d-none d-md-block text-end mt-md-3"
			>
				<div class="mt-2 mt-md-0">
					<template v-if="message.Attachments.length">
						<span
							class="badge rounded-pill text-bg-secondary p-2 mb-2"
							:title="translate('Attachments in this message')"
						>
							{{
								message.Attachments.length > 1
									? translate("Attachments ({count})", { count: message.Attachments.length })
									: translate("Attachment ({count})", { count: message.Attachments.length })
							}}
						</span>
						<br />
					</template>
					<span
						v-if="message.Inline.length"
						class="badge rounded-pill text-bg-secondary p-2"
						:title="translate('Inline images in this message')"
					>
						{{
							message.Inline.length > 1
								? translate("Inline images ({count})", { count: message.Inline.length })
								: translate("Inline image ({count})", { count: message.Inline.length })
						}}
					</span>
				</div>
			</div>
		</div>

		<nav id="nav-tab" class="nav nav-tabs my-3 d-print-none" role="tablist">
			<template v-if="message.HTML">
				<div class="btn-group">
					<button
						id="nav-html-tab"
						ref="navhtml"
						class="nav-link"
						data-bs-toggle="tab"
						data-bs-target="#nav-html"
						type="button"
						role="tab"
						aria-controls="nav-html"
						aria-selected="true"
						@click="resizeIFrames()"
					>
						{{ translate("HTML") }}
					</button>
					<button
						type="button"
						class="nav-link dropdown-toggle dropdown-toggle-split d-sm-none"
						data-bs-toggle="dropdown"
						aria-expanded="false"
						data-bs-reference="parent"
					>
						<span class="visually-hidden">{{ translate("Toggle Dropdown") }}</span>
					</button>
					<div class="dropdown-menu">
						<button
							class="dropdown-item"
							data-bs-toggle="tab"
							data-bs-target="#nav-html-source"
							type="button"
							role="tab"
							aria-controls="nav-html-source"
							aria-selected="false"
						>
							{{ translate("HTML Source") }}
						</button>
					</div>
				</div>
				<button
					id="nav-html-source-tab"
					class="nav-link d-none d-sm-inline"
					data-bs-toggle="tab"
					data-bs-target="#nav-html-source"
					type="button"
					role="tab"
					aria-controls="nav-html-source"
					aria-selected="false"
				>
					{{ translate("HTML Source") }}
				</button>
			</template>

			<button
				v-if="message.AMPSource != null || message.AMPSourceUnavailable"
				id="nav-amp-source-tab"
				class="nav-link"
				data-bs-toggle="tab"
				data-bs-target="#nav-amp-source"
				type="button"
				role="tab"
				aria-controls="nav-amp-source"
				aria-selected="false"
			>
				{{ translate("AMP source") }}
			</button>

			<button
				v-if="message.HTML"
				id="nav-image-alternatives-tab"
				class="nav-link"
				data-bs-toggle="tab"
				data-bs-target="#nav-image-alternatives"
				type="button"
				role="tab"
				aria-controls="nav-image-alternatives"
				aria-selected="false"
				@click="loadImageAlternatives = true"
			>
				{{ translate("Image text alternatives") }}
			</button>
			<button
				id="nav-plain-text-tab"
				class="nav-link"
				data-bs-toggle="tab"
				data-bs-target="#nav-plain-text"
				type="button"
				role="tab"
				aria-controls="nav-plain-text"
				aria-selected="false"
				:class="message.HTML == '' ? 'show' : ''"
			>
				{{ translate("Text") }}
			</button>
			<button
				id="nav-headers-tab"
				class="nav-link"
				data-bs-toggle="tab"
				data-bs-target="#nav-headers"
				type="button"
				role="tab"
				aria-controls="nav-headers"
				aria-selected="false"
			>
				{{ translate("Headers") }}
			</button>
			<button
				id="nav-raw-tab"
				class="nav-link"
				data-bs-toggle="tab"
				data-bs-target="#nav-raw"
				type="button"
				role="tab"
				aria-controls="nav-raw"
				aria-selected="false"
			>
				{{ translate("Raw") }}
			</button>
			<div v-show="hasAnyChecksEnabled" class="dropdown d-xl-none">
				<button class="nav-link dropdown-toggle" type="button" data-bs-toggle="dropdown" aria-expanded="false">
					{{ translate("Checks") }}
				</button>
				<ul class="dropdown-menu checks">
					<li v-if="mailbox.showHTMLCheck && message.HTML != ''">
						<button
							id="nav-html-check-tab"
							class="dropdown-item"
							data-bs-toggle="tab"
							data-bs-target="#nav-html-check"
							type="button"
							role="tab"
							aria-controls="nav-html"
							aria-selected="false"
						>
							{{ translate("HTML Check") }}
							<span
								v-if="htmlScore !== false"
								class="badge rounded-pill p-1 float-end"
								:class="htmlScoreColor"
							>
								<small>{{ Math.floor(htmlScore) }}%</small>
							</span>
						</button>
					</li>
					<li v-if="mailbox.showLinkCheck">
						<button
							id="nav-link-check-tab"
							class="dropdown-item"
							data-bs-toggle="tab"
							data-bs-target="#nav-link-check"
							type="button"
							role="tab"
							aria-controls="nav-link-check"
							aria-selected="false"
						>
							{{ translate("Link Check") }}
							<span v-if="linkCheckErrors === 0" class="badge rounded-pill bg-success float-end">
								<small>0</small>
							</span>
							<span v-else-if="linkCheckErrors > 0" class="badge rounded-pill bg-danger float-end">
								<small>{{ formatNumber(linkCheckErrors) }}</small>
							</span>
						</button>
					</li>
					<li v-if="mailbox.showSpamCheck && mailbox.uiConfig.SpamAssassin">
						<button
							id="nav-spam-check-mobile-tab"
							class="dropdown-item"
							data-bs-toggle="tab"
							data-bs-target="#nav-spam-check"
							type="button"
							role="tab"
							aria-controls="nav-spam-check"
							aria-selected="false"
						>
							{{ translate("Spam Analysis") }}
							<span
								v-if="spamScore !== false"
								class="badge rounded-pill float-end"
								:class="spamScoreColor"
							>
								<small>{{ spamScore }}</small>
							</span>
						</button>
					</li>
				</ul>
			</div>
			<button
				v-if="mailbox.showHTMLCheck && message.HTML != ''"
				id="nav-html-check-tab"
				class="d-none d-xl-inline-block nav-link position-relative"
				data-bs-toggle="tab"
				data-bs-target="#nav-html-check"
				type="button"
				role="tab"
				aria-controls="nav-html"
				aria-selected="false"
			>
				{{ translate("HTML Check") }}
				<span v-if="htmlScore !== false" class="badge rounded-pill p-1" :class="htmlScoreColor">
					<small>{{ Math.floor(htmlScore) }}%</small>
				</span>
			</button>
			<button
				v-if="mailbox.showLinkCheck"
				id="nav-link-check-tab"
				class="d-none d-xl-inline-block nav-link"
				data-bs-toggle="tab"
				data-bs-target="#nav-link-check"
				type="button"
				role="tab"
				aria-controls="nav-link-check"
				aria-selected="false"
			>
				{{ translate("Link Check") }}
				<i v-if="linkCheckErrors === 0" class="bi bi-check-all text-success"></i>
				<span v-else-if="linkCheckErrors > 0" class="badge rounded-pill bg-danger">
					<small>{{ formatNumber(linkCheckErrors) }}</small>
				</span>
			</button>
			<button
				v-if="mailbox.showSpamCheck && mailbox.uiConfig.SpamAssassin"
				id="nav-spam-check-tab"
				class="d-none d-xl-inline-block nav-link position-relative"
				data-bs-toggle="tab"
				data-bs-target="#nav-spam-check"
				type="button"
				role="tab"
				aria-controls="nav-spam-check"
				aria-selected="false"
			>
				{{ translate("Spam Analysis") }}
				<span v-if="spamScore !== false" class="badge rounded-pill" :class="spamScoreColor">
					<small>{{ spamScore }}</small>
				</span>
			</button>

			<div v-if="showMobileButtons" class="d-none d-lg-block ms-auto me-3">
				<template v-for="(_, key) in responsiveSizes" :key="'responsive_' + key">
					<button
						class="btn"
						:disabled="scaleHTMLPreview == key"
						:title="translate('Switch to {view} view', { view: key })"
						@click="scaleHTMLPreview = key"
					>
						<i class="bi" :class="'bi-' + key"></i>
					</button>
				</template>
			</div>
		</nav>

		<div id="nav-tabContent" class="tab-content mb-5">
			<div
				v-if="message.HTML != ''"
				id="nav-html"
				class="tab-pane fade show"
				role="tabpanel"
				aria-labelledby="nav-html-tab"
				tabindex="0"
			>
				<div id="responsive-view" :class="scaleHTMLPreview" :style="responsiveSizes[scaleHTMLPreview]">
					<iframe
						id="preview-html"
						target-blank=""
						class="tab-pane d-block"
						:srcdoc="sanitizedHTML"
						frameborder="0"
						style="width: 100%; height: 100%; background: #fff"
						sandbox="allow-same-origin allow-popups allow-popups-to-escape-sandbox"
						@load="resizeIframe"
					>
					</iframe>
				</div>
				<Attachments
					v-if="allAttachments(message).length"
					:message="message"
					:attachments="allAttachments(message)"
				>
				</Attachments>
			</div>
			<div
				v-if="message.HTML"
				id="nav-html-source"
				class="tab-pane fade"
				role="tabpanel"
				aria-labelledby="nav-html-source-tab"
				tabindex="0"
			>
				<pre class="language-html"><code class="language-html">{{ message.HTML }}</code></pre>
			</div>
			<div
				v-if="message.AMPSource != null || message.AMPSourceUnavailable"
				id="nav-amp-source"
				class="tab-pane fade"
				role="tabpanel"
				aria-labelledby="nav-amp-source-tab"
				tabindex="0"
			>
				<p class="small text-muted">
					{{ translate("AMP is shown as decoded source. It is not rendered or validated.") }}
				</p>
				<p v-if="message.AMPSourceUnavailable" class="alert alert-warning" role="status">
					{{ translate("AMP source is unavailable. Download the raw email to inspect it.") }}
				</p>
				<pre v-else class="text-wrap text-break" dir="auto">{{
					message.AMPSource || translate("(No body)")
				}}</pre>
			</div>
			<div
				id="nav-plain-text"
				class="tab-pane fade"
				role="tabpanel"
				aria-labelledby="nav-plain-text-tab"
				tabindex="0"
				:class="message.HTML == '' ? 'show' : ''"
			>
				<!-- eslint-disable vue/no-v-html -->
				<div class="text-view" v-html="textToHTML(message.Text)"></div>
				<!-- -eslint-disable vue/no-v-html -->
				<Attachments
					v-if="allAttachments(message).length"
					:message="message"
					:attachments="allAttachments(message)"
				>
				</Attachments>
			</div>
			<div id="nav-headers" class="tab-pane fade" role="tabpanel" aria-labelledby="nav-headers-tab" tabindex="0">
				<Headers v-if="loadHeaders" :message="message"></Headers>
			</div>
			<div
				v-if="message.HTML"
				id="nav-image-alternatives"
				class="tab-pane fade"
				role="tabpanel"
				aria-labelledby="nav-image-alternatives-tab"
				tabindex="0"
			>
				<ImageAlternativesCheck v-if="loadImageAlternatives" :message-id="message.ID" />
			</div>
			<div id="nav-raw" class="tab-pane fade" role="tabpanel" aria-labelledby="nav-raw-tab" tabindex="0">
				<iframe
					v-if="srcURI"
					:src="srcURI"
					frameborder="0"
					style="width: 100%; height: 300px"
					@load="initRawIframe"
				></iframe>
			</div>
			<div
				id="nav-html-check"
				class="tab-pane fade"
				role="tabpanel"
				aria-labelledby="nav-html-check-tab"
				tabindex="0"
			>
				<HTMLCheck
					v-if="mailbox.showHTMLCheck && message.HTML != ''"
					:message="message"
					@set-html-score="(n) => (htmlScore = n)"
					@set-badge-style="(v) => (htmlScoreColor = v)"
				/>
			</div>
			<div
				v-if="mailbox.showSpamCheck && mailbox.uiConfig.SpamAssassin"
				id="nav-spam-check"
				class="tab-pane fade"
				role="tabpanel"
				:aria-label="translate('Spam Analysis')"
				tabindex="0"
			>
				<SpamAssassin
					:message="message"
					@set-spam-score="(n) => (spamScore = n)"
					@set-badge-style="(v) => (spamScoreColor = v)"
				/>
			</div>
			<div
				v-if="mailbox.showLinkCheck"
				id="nav-link-check"
				class="tab-pane fade"
				role="tabpanel"
				aria-labelledby="nav-html-check-tab"
				tabindex="0"
			>
				<LinkCheck :message="message" @set-link-errors="(n) => (linkCheckErrors = n)" />
			</div>
		</div>
	</div>
</template>
