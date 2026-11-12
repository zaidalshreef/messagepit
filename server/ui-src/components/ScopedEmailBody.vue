<script setup>
import { computed, ref } from "vue";
import createDOMPurify from "dompurify";
import { t } from "../stores/locale";

const props = defineProps({
	html: { type: String, default: "" },
	text: { type: String, default: "" },
	textGenerated: { type: Boolean, default: false },
});

const view = ref(props.html ? "preview" : "text");
// Keep the scoped preview independent of hooks installed by the legacy mailbox.
const purifier = createDOMPurify(window);
const maxPreviewCharacters = 1_000_000;
const preview = computed(() => {
	if (view.value !== "preview" || !props.html) return { document: "", error: "" };
	if (props.html.length > maxPreviewCharacters) {
		return { document: "", error: "This HTML is too large to preview. View the source or download the raw email." };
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
		return { document: "<!doctype html>\n" + html.outerHTML, error: "" };
	} catch {
		return {
			document: "",
			error: "Unable to prepare the HTML preview. View the source or download the raw email.",
		};
	}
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
				{{ t("External and CID-linked images, links and forms are disabled in this preview.") }}
			</p>
			<p v-if="preview.error" class="alert alert-warning" role="status">{{ t(preview.error) }}</p>
			<iframe
				v-else-if="preview.document"
				class="devlab-email-preview"
				:title="t('Email preview')"
				:srcdoc="preview.document"
				sandbox=""
				referrerpolicy="no-referrer"
			></iframe>
		</template>
		<template v-else>
			<p v-if="view === 'text' && textGenerated" class="small text-muted">
				{{ t("This text was generated from HTML because no non-empty text version was available.") }}
			</p>
			<pre class="text-wrap text-break" dir="auto">{{ (view === "source" ? html : text) || t("(No body)") }}</pre>
		</template>
	</div>
</template>
