<script setup>
import { computed, ref, watch } from "vue";
import createDOMPurify from "dompurify";
import { Shield } from "lucide-vue-next";
import { contentIDForSource, loadCIDImages } from "../composables/cidImages";
import { t } from "../stores/locale";

const props = defineProps({
	view: { type: String, required: true },
	html: { type: String, default: "" },
	text: { type: String, default: "" },
	textGenerated: { type: Boolean, default: false },
	ampSource: { type: String, default: "" },
	ampUnavailable: { type: Boolean, default: false },
	parts: { type: Array, default: () => [] },
	partPrefix: { type: String, default: "" },
});

const view = computed(() => props.view);
const previewWidth = ref("fit");
// Keep the scoped preview independent of hooks installed by the legacy mailbox.
const purifier = createDOMPurify(window);
const maxPreviewCharacters = 1_000_000;
const embeddedImages = ref(new Map());
const imagesLoading = ref(false);
const imagesUnavailable = ref(0);
const sanitized = computed(() => {
	if (view.value !== "preview" || !props.html) return { document: null, error: "", references: [] };
	if (props.html.length > maxPreviewCharacters) {
		return {
			document: null,
			error: "This HTML is too large to preview. View the source or download the raw email.",
			references: [],
		};
	}
	try {
		const html = purifier.sanitize(props.html, {
			WHOLE_DOCUMENT: true,
			RETURN_DOM: true,
			USE_PROFILES: { html: true },
			FORBID_TAGS: [
				"base",
				"meta",
				"link",
				"form",
				"button",
				"input",
				"select",
				"textarea",
				"iframe",
				"frame",
				"object",
				"embed",
				"script",
			],
			FORBID_ATTR: ["href", "xlink:href", "srcset", "action", "formaction", "target", "ping"],
		});
		const head = html?.querySelector("head");
		if (!head) throw new Error("sanitized document has no head");
		const policy = html.ownerDocument.createElement("meta");
		policy.setAttribute("http-equiv", "Content-Security-Policy");
		policy.setAttribute(
			"content",
			"default-src 'none'; img-src data:; font-src data:; style-src 'unsafe-inline'; form-action 'none'; base-uri 'none'",
		);
		head.prepend(policy);
		const references = [];
		for (const image of html.querySelectorAll("img[src]")) {
			const id = contentIDForSource(image.getAttribute("src"));
			if (id !== null) references.push(id);
		}
		return { document: html, error: "", references };
	} catch {
		return {
			document: null,
			error: "Unable to prepare the HTML preview. View the source or download the raw email.",
			references: [],
		};
	}
});

watch(
	[sanitized, () => props.parts, () => props.partPrefix],
	async ([state, parts, prefix], _previous, onCleanup) => {
		const controller = new AbortController();
		embeddedImages.value = new Map();
		imagesLoading.value = false;
		imagesUnavailable.value = 0;
		if (!state.document || !state.references.length) return;
		let cancelled = false;
		imagesLoading.value = true;
		const timeout = setTimeout(() => {
			controller.abort();
			imagesUnavailable.value = new Set(state.references).size;
			imagesLoading.value = false;
		}, 10_000);
		onCleanup(() => {
			cancelled = true;
			clearTimeout(timeout);
			controller.abort();
		});
		try {
			const result = await loadCIDImages(state.references, parts, prefix, controller.signal);
			if (!controller.signal.aborted) {
				embeddedImages.value = result.images;
				imagesUnavailable.value = result.unavailable;
			}
		} catch {
			if (!cancelled) imagesUnavailable.value = new Set(state.references).size;
		} finally {
			clearTimeout(timeout);
			if (!cancelled) imagesLoading.value = false;
		}
	},
	{ immediate: true },
);

const preview = computed(() => {
	const state = sanitized.value;
	if (!state.document) return { document: "", error: state.error };
	const html = state.document.cloneNode(true);
	for (const image of html.querySelectorAll("img[src]")) {
		const id = contentIDForSource(image.getAttribute("src"));
		if (id === null) continue;
		const source = embeddedImages.value.get(id);
		if (source) image.setAttribute("src", source);
		else image.removeAttribute("src");
	}
	return { document: "<!doctype html>\n" + html.outerHTML, error: "" };
});
</script>

<template>
	<div class="devlab-email-body grid gap-3" data-inbox-email-body :data-email-view="view">
		<template v-if="view === 'preview' && html">
			<p data-inbox-preview-boundary class="flex items-center gap-1.5 text-xs text-muted-foreground">
				<Shield class="size-3.5 shrink-0" aria-hidden="true" />
				{{ t("External images, links and forms are disabled in this preview.") }}
			</p>
			<p v-if="imagesLoading" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t("Loading embedded images…") }}
			</p>
			<p
				v-else-if="imagesUnavailable"
				class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
				role="status"
			>
				{{ t("Some embedded images could not be displayed.") }}
			</p>
			<p v-if="preview.error" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
				{{ t(preview.error) }}
			</p>
			<template v-else-if="preview.document">
				<div class="devlab-preview-controls">
					<span class="text-xs font-medium text-muted-foreground">{{ t("Preview width") }}</span>
					<div
						class="inline-flex items-center gap-0.5 rounded-md bg-muted p-0.5"
						role="group"
						:aria-label="t('Preview width')"
					>
						<button
							v-for="option in [
								{ id: 'fit', label: 'Fit', width: '' },
								{ id: 'desktop', label: 'Desktop', width: '1200 px' },
								{ id: 'tablet', label: 'Tablet', width: '768 px' },
								{ id: 'phone', label: 'Phone', width: '375 px' },
							]"
							:key="option.id"
							type="button"
							class="h-7 rounded-sm px-2.5 text-xs font-medium text-muted-foreground transition-[color,background-color,box-shadow] duration-150 ease-out outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 motion-reduce:transition-none aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-xs"
							:aria-pressed="previewWidth === option.id"
							:data-inbox-preview-width="option.id"
							@click="previewWidth = option.id"
						>
							{{ t(option.label) }} <span v-if="option.width" dir="ltr">{{ option.width }}</span>
						</button>
					</div>
				</div>
				<div
					class="devlab-preview-stage rounded-xl border border-border bg-muted/40 p-3 sm:p-4"
					data-inbox-html-preview
					role="region"
					tabindex="0"
					:aria-label="t('Email preview area')"
				>
					<iframe
						:key="imagesLoading ? 'loading' : 'ready'"
						class="devlab-email-preview rounded-lg bg-[var(--email-paper)] shadow-[0_1px_2px_rgba(17,24,39,0.08),0_12px_32px_-12px_rgba(17,24,39,0.35)]"
						:class="`devlab-email-preview--${previewWidth}`"
						:title="t('Email preview')"
						:srcdoc="preview.document"
						sandbox=""
						referrerpolicy="no-referrer"
						data-inbox-preview-sandbox="opaque"
					></iframe>
				</div>
				<p class="text-xs text-muted-foreground">
					{{
						t(
							"Browser-width preview only; email clients may render differently. Scroll horizontally if needed. Open the .eml in Outlook or another client for real fidelity.",
						)
					}}
				</p>
			</template>
		</template>
		<template v-else-if="view === 'amp-source'">
			<p class="text-xs text-muted-foreground">
				{{ t("AMP is shown as decoded source. It is not rendered or validated.") }}
			</p>
			<p
				v-if="ampUnavailable"
				class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm"
				role="status"
			>
				{{ t("AMP source is unavailable. Download the raw email to inspect it.") }}
			</p>
			<pre
				v-else
				class="m-0 rounded-lg border border-border bg-muted/40 p-3 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap"
				dir="auto"
				>{{ ampSource || t("(No body)") }}</pre
			>
		</template>
		<template v-else-if="view === 'text' || view === 'source'">
			<p v-if="view === 'text' && textGenerated" class="text-xs text-muted-foreground">
				{{ t("This text was generated from HTML because no non-empty text version was available.") }}
			</p>
			<pre
				class="m-0 rounded-lg border border-border bg-muted/40 p-3 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap"
				dir="auto"
				>{{ (view === "source" ? html : text) || t("(No body)") }}</pre
			>
		</template>
	</div>
</template>
