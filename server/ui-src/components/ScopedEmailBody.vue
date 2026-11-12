<script setup>
import { computed, ref, watch } from "vue";
import createDOMPurify from "dompurify";
import { contentIDForSource, loadCIDImages } from "../composables/cidImages";
import { t } from "../stores/locale";

const props = defineProps({
	html: { type: String, default: "" },
	text: { type: String, default: "" },
	textGenerated: { type: Boolean, default: false },
	parts: { type: Array, default: () => [] },
	partPrefix: { type: String, default: "" },
});

const view = ref(props.html ? "preview" : "text");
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
	<div class="devlab-email-body">
		<div v-if="html" class="nav nav-pills devlab-email-tabs gap-1 mb-3" role="group" :aria-label="t('Email view')">
			<button
				type="button"
				class="nav-link"
				:class="{ active: view === 'preview' }"
				:aria-pressed="view === 'preview'"
				@click="view = 'preview'"
			>
				{{ t("Preview") }}
			</button>
			<button
				v-if="text"
				type="button"
				class="nav-link"
				:class="{ active: view === 'text' }"
				:aria-pressed="view === 'text'"
				@click="view = 'text'"
			>
				{{ t("Plain text") }}
			</button>
			<button
				type="button"
				class="nav-link"
				:class="{ active: view === 'source' }"
				:aria-pressed="view === 'source'"
				@click="view = 'source'"
			>
				{{ t("HTML source") }}
			</button>
		</div>
		<template v-if="view === 'preview' && html">
			<p class="small text-muted">
				{{ t("External images, links and forms are disabled in this preview.") }}
			</p>
			<p v-if="imagesLoading" class="small text-muted" role="status">{{ t("Loading embedded images…") }}</p>
			<p v-else-if="imagesUnavailable" class="small text-muted" role="status">
				{{ t("Some embedded images could not be displayed.") }}
			</p>
			<p v-if="preview.error" class="alert alert-warning" role="status">{{ t(preview.error) }}</p>
			<template v-else-if="preview.document">
				<div class="devlab-preview-controls mb-2">
					<span class="small text-muted">{{ t("Preview width") }}</span>
					<div class="d-flex flex-wrap gap-1" role="group" :aria-label="t('Preview width')">
						<button
							v-for="option in [
								{ id: 'fit', label: 'Fit', width: '' },
								{ id: 'tablet', label: 'Tablet', width: '768 px' },
								{ id: 'phone', label: 'Phone', width: '375 px' },
							]"
							:key="option.id"
							type="button"
							class="btn btn-sm btn-outline-secondary"
							:class="{ active: previewWidth === option.id }"
							:aria-pressed="previewWidth === option.id"
							@click="previewWidth = option.id"
						>
							{{ t(option.label) }} <span v-if="option.width" dir="ltr">{{ option.width }}</span>
						</button>
					</div>
				</div>
				<p class="small text-muted">
					{{
						t(
							"Browser-width preview only; email clients may render differently. Scroll horizontally if needed.",
						)
					}}
				</p>
				<div class="devlab-preview-stage" role="region" tabindex="0" :aria-label="t('Email preview area')">
					<iframe
						:key="imagesLoading ? 'loading' : 'ready'"
						class="devlab-email-preview"
						:class="`devlab-email-preview--${previewWidth}`"
						:title="t('Email preview')"
						:srcdoc="preview.document"
						sandbox=""
						referrerpolicy="no-referrer"
					></iframe>
				</div>
			</template>
		</template>
		<template v-else>
			<p v-if="view === 'text' && textGenerated" class="small text-muted">
				{{ t("This text was generated from HTML because no non-empty text version was available.") }}
			</p>
			<pre class="text-wrap text-break" dir="auto">{{ (view === "source" ? html : text) || t("(No body)") }}</pre>
		</template>
	</div>
</template>
