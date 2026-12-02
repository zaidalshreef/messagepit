<script setup>
import { computed, ref } from "vue";
import DOMPurify from "dompurify";
import EmailImageAlternatives from "./EmailImageAlternatives.vue";
import { locale, t } from "../stores/locale";

import { ChevronDown } from "lucide-vue-next";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
const props = defineProps({
	type: { type: String, required: true },
	result: { type: Object, required: true },
});

const filter = ref("");
const expanded = ref(new Set());
const includeSupported = ref(new Set());
const rawOpen = ref(false);
const headers = computed(() => {
	const query = filter.value.trim().toLowerCase();
	return Object.entries(props.result).filter(
		([name, values]) =>
			name.toLowerCase().includes(query) ||
			(Array.isArray(values) && values.some((value) => String(value).toLowerCase().includes(query))),
	);
});
const findings = computed(() => (Array.isArray(props.result.Warnings) ? props.result.Warnings : null));
const addresses = computed(() => {
	if (!Array.isArray(props.result.links)) return null;
	const query = filter.value.trim().toLowerCase();
	return props.result.links.filter((address) => typeof address === "string" && address.toLowerCase().includes(query));
});

function toggleFinding(index, open) {
	const next = new Set(expanded.value);
	if (open) next.add(index);
	else next.delete(index);
	expanded.value = next;
}

function toggleSupported(index) {
	const next = new Set(includeSupported.value);
	if (next.has(index)) next.delete(index);
	else next.add(index);
	includeSupported.value = next;
}

function visibleClients(finding, index) {
	return finding.Results.filter((client) => includeSupported.value.has(index) || client.Support !== "yes");
}

function supportedCount(finding) {
	return finding.Results.filter((client) => client.Support === "yes").length;
}

function plainText(markup) {
	return DOMPurify.sanitize(String(markup || ""), {
		ALLOWED_TAGS: [],
		ALLOWED_ATTR: [],
		RETURN_DOM_FRAGMENT: true,
	}).textContent;
}

function percent(value) {
	if (typeof value !== "number" || !Number.isFinite(value)) return t("Unavailable");
	return new Intl.NumberFormat(locale.value === "ar" ? "ar-SA" : "en", {
		style: "percent",
		maximumFractionDigits: 1,
	}).format(value / 100);
}

function support(value) {
	return t({ yes: "Supported", partial: "Partially supported", no: "Not supported" }[value] || "Unknown support");
}
</script>

<template>
	<section
		v-if="type === 'headers'"
		class="devlab-inspection mt-3 grid gap-3"
		data-inbox-headers
		role="region"
		:aria-label="t('Email headers')"
	>
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Email headers") }}</h4>
		<div class="grid gap-1.5">
			<Label class="sr-only" for="email-header-filter">{{ t("Filter headers") }}</Label>
			<Input id="email-header-filter" v-model="filter" type="search" :placeholder="t('Filter headers')" />
		</div>
		<dl v-if="headers.length" class="devlab-inspection-list m-0 text-sm">
			<div v-for="[name, values] in headers" :key="name">
				<dt class="font-mono text-xs">
					<bdi dir="ltr">{{ name }}</bdi>
				</dt>
				<dd>
					<ul class="m-0 list-none p-0">
						<li v-for="(value, index) in values" :key="index">
							<bdi dir="auto">{{ value }}</bdi>
						</li>
					</ul>
				</dd>
			</div>
		</dl>
		<p v-else class="text-xs text-muted-foreground">{{ t("No matching headers.") }}</p>
	</section>
	<section
		v-else-if="type === 'links'"
		class="devlab-inspection mt-3 grid gap-3"
		role="region"
		:aria-label="t('Web addresses')"
	>
		<h4 class="text-sm font-semibold tracking-tight">{{ t("Web addresses") }}</h4>
		<p class="text-xs text-muted-foreground">
			{{
				t("HTTP and HTTPS addresses from text, links, images and stylesheets. Destinations are not contacted.")
			}}
		</p>
		<p v-if="result.truncated" class="rounded-md border border-border bg-muted/50 px-3 py-2 text-sm" role="status">
			{{
				t(
					"Some sources were skipped or the address limit was reached. Download the raw email for the complete content.",
				)
			}}
		</p>
		<template v-if="addresses">
			<div class="grid gap-1.5">
				<Label class="sr-only" for="email-address-filter">{{ t("Filter addresses") }}</Label>
				<Input id="email-address-filter" v-model="filter" type="search" :placeholder="t('Filter addresses')" />
			</div>
			<ul v-if="addresses.length" class="devlab-email-addresses m-0 list-none p-0 text-sm">
				<li v-for="address in addresses" :key="address">
					<code class="font-mono text-xs" dir="ltr" translate="no">{{ address }}</code>
				</li>
			</ul>
			<p v-else class="text-xs text-muted-foreground">
				{{ t(filter.trim() ? "No matching addresses." : "No web addresses found in the scanned content.") }}
			</p>
		</template>
		<p v-else class="text-xs text-muted-foreground">{{ t("Unable to display web addresses.") }}</p>
	</section>
	<EmailImageAlternatives v-else-if="type === 'image-alternatives'" :result="result" />
	<section v-else class="devlab-inspection mt-3 grid gap-3" role="region" :aria-label="t('HTML compatibility')">
		<h4 class="text-sm font-semibold tracking-tight">{{ t("HTML compatibility") }}</h4>
		<p class="text-xs text-muted-foreground">
			{{ t("Estimated from bundled compatibility data; email clients may render differently.") }}
		</p>
		<dl v-if="result.Total" class="devlab-inspection-metrics m-0">
			<div>
				<dt>{{ t("Checks") }}</dt>
				<dd>{{ result.Total.Tests }}</dd>
			</div>
			<div>
				<dt>{{ t("HTML elements") }}</dt>
				<dd>{{ result.Total.Nodes }}</dd>
			</div>
			<template v-if="result.Total.Tests > 0">
				<div>
					<dt>{{ t("Supported") }}</dt>
					<dd>
						<bdi>{{ percent(result.Total.Supported) }}</bdi>
					</dd>
				</div>
				<div>
					<dt>{{ t("Partially supported") }}</dt>
					<dd>
						<bdi>{{ percent(result.Total.Partial) }}</bdi>
					</dd>
				</div>
				<div>
					<dt>{{ t("Not supported") }}</dt>
					<dd>
						<bdi>{{ percent(result.Total.Unsupported) }}</bdi>
					</dd>
				</div>
			</template>
		</dl>
		<template v-if="findings">
			<h5 class="text-sm font-semibold tracking-tight">
				{{ t("Findings: {count}", { count: findings.length }) }}
			</h5>
			<p v-if="!findings.length" class="text-xs text-muted-foreground">
				{{ t("No compatibility findings were returned.") }}
			</p>
			<details
				v-for="(finding, index) in findings"
				:key="index"
				class="devlab-inspection-finding text-sm"
				@toggle="toggleFinding(index, $event.target.open)"
			>
				<summary>
					<bdi lang="en" dir="auto">{{ finding.Title }}</bdi>
					<span class="text-xs text-muted-foreground"
						>(<bdi lang="en" dir="ltr">{{ finding.Category }}</bdi
						>)</span
					>
				</summary>
				<div v-if="expanded.has(index)" class="mt-2 grid gap-2 text-sm">
					<p v-if="finding.Description" lang="en" dir="auto">{{ plainText(finding.Description) }}</p>
					<p v-if="finding.Score">{{ t("Occurrences: {count}", { count: finding.Score.Found }) }}</p>
					<template v-if="Array.isArray(finding.Results) && finding.Results.length">
						<h6 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
							{{ t("Client results") }}
						</h6>
						<p class="text-xs text-muted-foreground">
							{{
								t(
									includeSupported.has(index)
										? "Showing all returned clients."
										: "Showing clients with partial, no, or unknown support.",
								)
							}}
						</p>
						<ul
							v-if="visibleClients(finding, index).length"
							class="devlab-client-results m-0 list-none p-0"
						>
							<li v-for="(client, clientIndex) in visibleClients(finding, index)" :key="clientIndex">
								<bdi lang="en" dir="auto">{{ client.Name }}</bdi>
								<span
									>{{ support(client.Support)
									}}<template v-if="client.NoteNumber">
										— {{ t("Note {number}", { number: client.NoteNumber }) }}</template
									></span
								>
							</li>
						</ul>
						<p v-else class="text-xs text-muted-foreground">
							{{ t("No clients with partial, no, or unknown support were returned.") }}
						</p>
						<div v-if="supportedCount(finding)">
							<Button
								type="button"
								variant="outline"
								size="sm"
								:aria-pressed="includeSupported.has(index)"
								@click="toggleSupported(index)"
							>
								{{
									t(
										includeSupported.has(index)
											? "Hide supported clients ({count})"
											: "Show supported clients ({count})",
										{ count: supportedCount(finding) },
									)
								}}
							</Button>
						</div>
					</template>
					<template v-if="finding.NotesByNumber && Object.keys(finding.NotesByNumber).length">
						<h6 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
							{{ t("Notes") }}
						</h6>
						<ul class="m-0 list-none p-0">
							<li v-for="(note, number) in finding.NotesByNumber" :key="number">
								{{ t("Note {number}", { number }) }}:
								<span lang="en" dir="auto">{{ plainText(note) }}</span>
							</li>
						</ul>
					</template>
				</div>
			</details>
		</template>
		<p v-else class="text-xs text-muted-foreground">
			{{ t("Compatibility findings are unavailable. View the raw response for details.") }}
		</p>
		<details class="group rounded-lg border border-border bg-card" @toggle="rawOpen = $event.target.open">
			<summary
				class="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden"
			>
				{{ t("View raw response") }}
				<ChevronDown
					class="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-open:rotate-180 motion-reduce:transition-none"
					aria-hidden="true"
				/>
			</summary>
			<div class="grid gap-3 border-t border-border px-4 py-3">
				<pre
					v-if="rawOpen"
					class="m-0 rounded-lg border border-border bg-muted/40 p-3 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap"
					dir="ltr"
					>{{ JSON.stringify(result, null, 2) }}</pre
				>
			</div>
		</details>
	</section>
</template>
