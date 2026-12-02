<script setup>
import { ref, computed, watch, onMounted } from "vue";
import { Info } from "lucide-vue-next";
import { VcDonut } from "vue-css-donut-chart";
import axios from "axios";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { SimpleTooltip } from "@/components/ui/tooltip";
import { useCommon } from "../../composables/useCommon";
import { t } from "../../stores/locale";
import DOMPurify from "dompurify";

const props = defineProps({
	message: {
		type: Object,
		required: true,
	},
});

const emit = defineEmits(["setHtmlScore", "setBadgeStyle"]);

const { resolve, formatNumber } = useCommon();

const error = ref(false);
const check = ref(false);
const platforms = ref([]);
const helpOpen = ref(false);
const allPlatforms = {
	windows: "Windows",
	"windows-mail": "Windows Mail",
	"outlook-com": "Outlook.com",
	macos: "macOS",
	ios: "iOS",
	android: "Android",
	"desktop-webmail": "Desktop Webmail",
	"mobile-webmail": "Mobile Webmail",
};

function isPseudoClassOrAtRule(title) {
	return title.match(/^(:|@)/);
}

function round(v) {
	return Math.round(v);
}

function round2dm(v) {
	return Math.round(v * 100) / 100;
}

function sanitizeHTML(html) {
	return DOMPurify.sanitize(html);
}

/** DevLab-owned finding (not caniemail.com dataset text). */
function isOwnedFinding(warning) {
	return warning?.Slug === "html-script";
}

function categoryLabel(category) {
	if (category === "html") {
		return t("HTML");
	}
	if (category === "css") {
		return t("CSS");
	}
	return category;
}

function findingTitle(warning) {
	if (isOwnedFinding(warning)) {
		return t("<script> element");
	}
	return warning.Title;
}

function findingDescription(warning) {
	if (isOwnedFinding(warning)) {
		return t("JavaScript is not supported in any email client.");
	}
	return warning.Description;
}

function families(k) {
	if (check.value.Platforms[k]) {
		return check.value.Platforms[k];
	}
	return [];
}

function togglePlatform(key) {
	const idx = platforms.value.indexOf(key);
	if (idx === -1) {
		platforms.value = [...platforms.value, key];
	} else {
		platforms.value = platforms.value.filter((p) => p !== key);
	}
}

const summary = computed(() => {
	if (!check.value) {
		return false;
	}

	const result = {
		Warnings: [],
		Total: {
			Nodes: check.value.Total.Nodes,
		},
	};

	for (let i = 0; i < check.value.Warnings.length; i++) {
		const o = JSON.parse(JSON.stringify(check.value.Warnings[i]));

		if (o.Results.length === 0) {
			result.Warnings.push(o);
			continue;
		}

		const results = o.Results.filter((w) => {
			return platforms.value.indexOf(w.Platform) !== -1;
		});

		if (results.length === 0) {
			continue;
		}

		let y = 0;
		let p = 0;
		let n = 0;

		results.forEach((r) => {
			if (r.Support === "yes") {
				y++;
			} else if (r.Support === "partial") {
				p++;
			} else {
				n++;
			}
		});
		const total = y + p + n;
		o.Results = results;
		o.Score = {
			Found: o.Score.Found,
			Supported: (y / total) * 100,
			Partial: (p / total) * 100,
			Unsupported: (n / total) * 100,
		};

		result.Warnings.push(o);
	}

	let maxPartial = 0;
	let maxUnsupported = 0;
	result.Warnings.forEach((w) => {
		let scoreWeight = 1;
		if (w.Score.Found < result.Total.Nodes) {
			scoreWeight = w.Score.Found / result.Total.Nodes;
		}

		if (isPseudoClassOrAtRule(w.Title)) {
			scoreWeight = 0.05;
			w.PseudoClassOrAtRule = true;
		}

		const scorePartial = w.Score.Partial * scoreWeight;
		const scoreUnsupported = w.Score.Unsupported * scoreWeight;
		if (scorePartial > maxPartial) {
			maxPartial = scorePartial;
		}
		if (scoreUnsupported > maxUnsupported) {
			maxUnsupported = scoreUnsupported;
		}
	});

	result.Warnings.sort((a, b) => {
		let aWeight = a.Score.Found > result.Total.Nodes ? result.Total.Nodes : a.Score.Found / result.Total.Nodes;
		let bWeight = b.Score.Found > result.Total.Nodes ? result.Total.Nodes : b.Score.Found / result.Total.Nodes;

		if (isPseudoClassOrAtRule(a.Title)) {
			aWeight = 0.05;
		}

		if (isPseudoClassOrAtRule(b.Title)) {
			bWeight = 0.05;
		}

		return (a.Score.Unsupported + a.Score.Partial) * aWeight < (b.Score.Unsupported + b.Score.Partial) * bWeight;
	});

	result.Total.Supported = 100 - maxPartial - maxUnsupported;
	result.Total.Partial = maxPartial;
	result.Total.Unsupported = maxUnsupported;

	return result;
});

const scoreColor = computed(() => {
	if (!summary.value) return "";
	if (summary.value.Total.Unsupported < 5 && summary.value.Total.Partial < 10) {
		return "text-primary";
	} else if (summary.value.Total.Unsupported < 10 && summary.value.Total.Partial < 15) {
		return "text-[var(--brand)]";
	}
	return "text-destructive";
});

const graphSections = computed(() => {
	if (!summary.value) return [];
	const s = Math.round(summary.value.Total.Supported);
	const p = Math.round(summary.value.Total.Partial);
	const u = 100 - s - p;
	return [
		{
			label: t("{percent}% supported", { percent: round2dm(summary.value.Total.Supported) }),
			value: s,
			color: "var(--primary)",
		},
		{
			label: t("{percent}% partially supported", { percent: round2dm(summary.value.Total.Partial) }),
			value: p,
			color: "var(--muted-foreground)",
		},
		{
			label: t("{percent}% not supported", { percent: round2dm(summary.value.Total.Unsupported) }),
			value: u,
			color: "var(--destructive)",
		},
	];
});

watch(summary, (s) => {
	if (!s) {
		emit("setHtmlScore", false);
		return;
	}
	emit("setHtmlScore", s.Total.Supported);
	if (s.Total.Unsupported < 5 && s.Total.Partial < 10) {
		emit("setBadgeStyle", "bg-success");
	} else if (s.Total.Unsupported < 10 && s.Total.Partial < 15) {
		emit("setBadgeStyle", "bg-warning text-primary");
	} else {
		emit("setBadgeStyle", "bg-danger");
	}
});

watch(platforms, (v) => {
	localStorage.setItem("html-check-platforms", JSON.stringify(v));
});

const warningsRef = ref(null);

function scrollToWarnings() {
	if (!warningsRef.value) {
		return;
	}
	warningsRef.value.scrollIntoView({ behavior: "smooth" });
}

function doCheck() {
	check.value = false;

	if (props.message.HTML === "") {
		return;
	}

	axios
		.get(resolve("/api/v1/message/" + props.message.ID + "/html-check"), null)
		.then((result) => {
			check.value = result.data;
			error.value = false;
		})
		.catch((err) => {
			if (err.response && err.response.data) {
				if (err.response.data.Error) {
					error.value = err.response.data.Error;
				} else {
					error.value = err.response.data;
				}
			} else if (err.request) {
				error.value = "Error sending data to the server. Please try again.";
			} else {
				error.value = err.message;
			}
		});
}

function loadConfig() {
	const stored = localStorage.getItem("html-check-platforms");
	if (stored) {
		try {
			platforms.value = JSON.parse(stored);
		} catch {
			platforms.value = [];
		}
	}

	if (platforms.value.length === 0) {
		platforms.value = Object.keys(allPlatforms);
	}
}

watch(
	() => props.message,
	() => {
		emit("setHtmlScore", false);
		doCheck();
	},
	{ deep: true },
);

onMounted(() => {
	loadConfig();
	doCheck();
});
</script>

<template>
	<div class="space-y-4 pe-1">
		<template v-if="error">
			<Alert variant="destructive" data-settings-locale="en-pending" lang="en" dir="ltr">
				<AlertTitle>{{ t("HTML check failed to load:") }}</AlertTitle>
				<AlertDescription>{{ error }}</AlertDescription>
			</Alert>
		</template>

		<template v-if="summary">
			<div
				class="grid gap-6 md:grid-cols-[minmax(0,1fr)_minmax(12rem,16rem)]"
				data-settings-locale="body-localized"
			>
				<div class="flex flex-col items-center">
					<vc-donut
						:sections="graphSections"
						background="var(--background)"
						:size="180"
						unit="px"
						:thickness="20"
						has-legend
						legend-placement="bottom"
						:total="100"
						:start-angle="0"
						:auto-adjust-text-size="true"
						@section-click="scrollToWarnings"
					>
						<button
							type="button"
							class="m-0 cursor-pointer border-0 bg-transparent p-0 text-center"
							:class="scoreColor"
							@click="scrollToWarnings"
						>
							<span class="block text-2xl font-semibold tabular-nums"
								>{{ round2dm(summary.Total.Supported) }}%</span
							>
							<span class="block text-sm text-foreground">{{ t("support") }}</span>
						</button>
						<template #legend>
							<p class="my-3 mb-1 text-center text-xs" @click="scrollToWarnings">
								<span class="text-nowrap">
									<span
										class="me-1 inline-block size-2 rounded-full bg-[var(--primary)]"
										aria-hidden="true"
									></span>
									{{
										t("{percent}% supported", {
											percent: round2dm(summary.Total.Supported),
										})
									}}
								</span>
								&nbsp;
								<span class="text-nowrap">
									<span
										class="me-1 inline-block size-2 rounded-full bg-[var(--muted-foreground)]"
										aria-hidden="true"
									></span>
									{{
										t("{percent}% partially supported", {
											percent: round2dm(summary.Total.Partial),
										})
									}}
								</span>
								&nbsp;
								<span class="text-nowrap">
									<span
										class="me-1 inline-block size-2 rounded-full bg-destructive"
										aria-hidden="true"
									></span>
									{{
										t("{percent}% not supported", {
											percent: round2dm(summary.Total.Unsupported),
										})
									}}
								</span>
							</p>
							<p class="text-center text-xs text-muted-foreground">
								{{ t("calculated from {count} tests", { count: formatNumber(check.Total.Tests) }) }}
							</p>
						</template>
					</vc-donut>

					<Button type="button" variant="outline" size="sm" class="mt-2" @click="helpOpen = true">
						<Info class="size-4" aria-hidden="true" />
						{{ t("Help") }}
					</Button>
				</div>

				<div>
					<h2 class="mb-3 text-sm font-semibold tracking-tight">{{ t("Tested platforms:") }}</h2>
					<ul class="grid gap-2">
						<li v-for="(p, k) in allPlatforms" :key="'check_' + k" class="flex items-center gap-3">
							<input
								:id="'Check_' + k"
								type="checkbox"
								class="size-4 shrink-0 rounded border border-input accent-primary"
								:checked="platforms.indexOf(k) !== -1"
								:aria-label="p"
								@change="togglePlatform(k)"
							/>
							<SimpleTooltip :content="families(k).join(', ')">
								<label
									:for="'Check_' + k"
									class="cursor-pointer text-sm"
									:class="platforms.indexOf(k) !== -1 ? 'text-foreground' : 'text-muted-foreground'"
								>
									{{ p }}
								</label>
							</SimpleTooltip>
						</li>
					</ul>
				</div>
			</div>

			<template v-if="summary.Warnings.length">
				<h4
					ref="warningsRef"
					class="text-sm font-semibold tracking-tight text-foreground"
					data-settings-locale="body-localized"
				>
					{{
						t("{count} Warnings from {nodes} HTML nodes:", {
							count: summary.Warnings.length,
							nodes: formatNumber(summary.Total.Nodes),
						})
					}}
				</h4>

				<div id="warnings" class="grid gap-2" data-settings-locale="body-localized">
					<details
						v-for="(warning, i) in summary.Warnings"
						:id="warning.Slug"
						:key="'warning_' + i"
						class="mp-card group overflow-hidden"
					>
						<summary
							class="flex cursor-pointer list-none flex-col gap-3 px-4 py-3 marker:content-none [&::-webkit-details-marker]:hidden sm:flex-row sm:items-center"
						>
							<div class="min-w-0 flex-1">
								<span
									v-if="isOwnedFinding(warning)"
									data-settings-locale="body-localized"
									data-html-finding="owned-title"
									class="font-medium"
								>
									{{ findingTitle(warning) }}
								</span>
								<bdi
									v-else
									lang="en"
									dir="ltr"
									data-settings-locale="en-pending"
									data-html-finding="dataset-title"
									class="font-medium"
								>
									{{ warning.Title }}
								</bdi>
								<Badge
									variant="secondary"
									class="ms-2 font-normal"
									:title="t('Test category')"
									data-settings-locale="body-localized"
									data-html-finding="category"
								>
									{{ categoryLabel(warning.Category) }}
								</Badge>
								<Badge
									variant="outline"
									class="ms-1 font-normal"
									:title="t('The number of times this was detected')"
								>
									x {{ warning.Score.Found }}
								</Badge>
							</div>
							<div
								class="flex h-2 w-full overflow-hidden rounded-full bg-muted sm:max-w-xs sm:flex-1"
								role="group"
								:aria-label="t('Support breakdown')"
							>
								<div
									class="bg-[var(--primary)] text-[0] text-[var(--primary-foreground)]"
									role="progressbar"
									:aria-label="t('Supported')"
									:aria-valuenow="warning.Score.Supported"
									aria-valuemin="0"
									aria-valuemax="100"
									:style="{ width: warning.Score.Supported + '%' }"
									:title="t('Supported')"
								>
									{{ round(warning.Score.Supported) + "%" }}
								</div>
								<div
									class="bg-[var(--muted-foreground)] text-[0] text-[var(--foreground)]"
									role="progressbar"
									:aria-label="t('Partial support')"
									:aria-valuenow="warning.Score.Partial"
									aria-valuemin="0"
									aria-valuemax="100"
									:style="{ width: warning.Score.Partial + '%' }"
									:title="t('Partial support')"
								>
									{{ round(warning.Score.Partial) + "%" }}
								</div>
								<div
									class="bg-destructive text-[0] text-destructive-foreground"
									role="progressbar"
									:aria-label="t('Not supported')"
									:aria-valuenow="warning.Score.Unsupported"
									aria-valuemin="0"
									aria-valuemax="100"
									:style="{ width: warning.Score.Unsupported + '%' }"
									:title="t('Not supported')"
								>
									{{ round(warning.Score.Unsupported) + "%" }}
								</div>
							</div>
						</summary>

						<div
							class="space-y-3 border-t border-border px-4 py-3 text-sm"
							data-settings-locale="body-localized"
						>
							<p v-if="findingDescription(warning) !== '' || warning.PseudoClassOrAtRule">
								<span
									v-if="warning.PseudoClassOrAtRule"
									class="mb-2 flex items-start gap-2 rounded-md border border-brand/40 bg-brand/10 px-3 py-2 text-foreground"
								>
									<Info class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
									{{
										warning.Score.Found === 1
											? t(
													"Detected {count} {title} property in the CSS styles, but unable to test if used or not.",
													{ count: warning.Score.Found, title: warning.Title },
												)
											: t(
													"Detected {count} {title} properties in the CSS styles, but unable to test if used or not.",
													{ count: warning.Score.Found, title: warning.Title },
												)
									}}
								</span>
								<span
									v-if="isOwnedFinding(warning) && findingDescription(warning) !== ''"
									class="me-2"
									data-settings-locale="body-localized"
									data-html-finding="owned-description"
								>
									{{ findingDescription(warning) }}
								</span>
								<!-- eslint-disable vue/no-v-html -->
								<span
									v-else-if="warning.Description !== ''"
									class="me-2"
									lang="en"
									dir="ltr"
									data-settings-locale="en-pending"
									data-html-finding="dataset-description"
									v-html="sanitizeHTML(warning.Description)"
								></span>
								<!-- -eslint-disable vue/no-v-html -->
							</p>

							<template v-if="warning.Results.length">
								<h3 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
									{{ t("Clients with partial or no support:") }}
								</h3>
								<p class="flex flex-wrap gap-x-4 gap-y-1">
									<small
										v-for="(warningRes, wi) in warning.Results"
										:key="'warning_results_' + wi"
										class="inline-flex items-center gap-1.5 text-nowrap"
									>
										<span
											class="inline-block size-2 rounded-full"
											:class="warningRes.Support === 'no' ? 'bg-destructive' : 'bg-[var(--muted-foreground)]'"
											:title="
												warningRes.Support === 'no'
													? t('Not supported')
													: t('Partially supported')
											"
											aria-hidden="true"
										></span>
										<bdi lang="en" dir="ltr" data-settings-locale="en-pending">{{
											warningRes.Name
										}}</bdi>
										<Badge
											v-if="warningRes.NoteNumber !== ''"
											variant="secondary"
											class="px-1.5 py-0 font-normal"
											:title="t('See notes')"
										>
											{{ warningRes.NoteNumber }}
										</Badge>
									</small>
								</p>
							</template>

							<div v-if="Object.keys(warning.NotesByNumber).length" class="mt-1">
								<h3 class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
									{{ t("Notes") }}:
								</h3>
								<div
									v-for="(n, ni) in warning.NotesByNumber"
									:key="'warning_notes' + ni"
									class="my-2 flex gap-2 text-xs"
								>
									<Badge variant="secondary" class="h-fit shrink-0 px-1.5 py-0 font-normal">
										{{ ni }}
									</Badge>
									<!-- eslint-disable vue/no-v-html -->
									<div
										class="min-w-0 flex-1 text-muted-foreground"
										lang="en"
										dir="ltr"
										data-settings-locale="en-pending"
										data-html-finding="dataset-note"
										v-html="sanitizeHTML(n)"
									></div>
									<!-- -eslint-disable vue/no-v-html -->
								</div>
							</div>

							<p v-if="warning.URL" class="mt-2 mb-0 text-xs">
								<a
									:href="warning.URL"
									target="_blank"
									rel="noopener noreferrer"
									class="text-foreground underline-offset-2 hover:underline"
									>{{ t("Online reference") }}</a
								>
							</p>
						</div>
					</details>
				</div>

				<p class="mt-2 text-center text-xs text-muted-foreground" data-settings-locale="body-localized">
					{{
						t(
							"Scores based on {tests} tests of HTML and CSS properties using compatibility data from caniemail.com.",
							{ tests: check.Total.Tests },
						)
					}}
				</p>
			</template>

			<Dialog v-model:open="helpOpen">
				<DialogContent class="sm:max-w-lg" :close-label="t('Close')">
					<DialogHeader data-settings-locale="body-localized">
						<DialogTitle>{{ t("About HTML check") }}</DialogTitle>
					</DialogHeader>
					<div class="grid max-h-[min(70vh,32rem)] gap-2 overflow-y-auto pe-1">
						<details class="rounded-md border border-border px-3 py-2">
							<summary class="cursor-pointer text-sm font-medium">{{ t("What is HTML check?") }}</summary>
							<p class="mt-2 text-sm text-muted-foreground">
								{{
									t(
										"The support for HTML/CSS messages varies greatly across email clients. HTML check attempts to calculate the overall support for your email for all selected platforms to give you some idea of the general compatibility of your HTML email.",
									)
								}}
							</p>
						</details>
						<details class="rounded-md border border-border px-3 py-2">
							<summary class="cursor-pointer text-sm font-medium">{{ t("How does it work?") }}</summary>
							<div
								class="mt-2 space-y-2 text-sm text-muted-foreground"
								data-settings-locale="body-localized"
							>
								<p>
									{{
										t(
											"Internally the original HTML message is run against {tests} different HTML and CSS tests. All tests (except for script tags) correspond to a test on caniemail.com, and the final score is calculated using the available compatibility data.",
											{ tests: check.Total.Tests },
										)
									}}
								</p>
								<p>
									<a
										href="https://www.caniemail.com/"
										target="_blank"
										rel="noopener noreferrer"
										class="underline-offset-2 hover:underline"
										>caniemail.com</a
									>
								</p>
								<p>
									{{
										t(
											"CSS support is difficult to test programmatically, especially when a message contains style blocks or remote stylesheets. Unless remote CSS and fonts are blocked, remote stylesheets are downloaded and injected as style blocks, then inlined onto matching HTML elements. This gives MIM DevLab fairly accurate results.",
										)
									}}
								</p>
								<p>
									{{
										t(
											"CSS properties such as @font-face, :visited, and :hover cannot be inlined, so they are searched for within CSS blocks. That method is not accurate because MIM DevLab does not know how many nodes they apply to, if any, so they are weighted lightly (5%) so they do not dominate the score. An email that links the full Bootstrap CSS is an example, because it contains many unused attributes.",
										)
									}}
								</p>
								<p>
									{{
										t(
											"All warnings are displayed with their support and any specific notes. You decide what to do with that information and how much it may affect your message.",
										)
									}}
								</p>
							</div>
						</details>
						<details class="rounded-md border border-border px-3 py-2">
							<summary class="cursor-pointer text-sm font-medium">
								{{ t("Is the final score accurate?") }}
							</summary>
							<div
								class="mt-2 space-y-2 text-sm text-muted-foreground"
								data-settings-locale="body-localized"
							>
								<p>
									{{
										t(
											'There are many ways to define "accurate" and how to calculate an email compatibility score. There is also no way to programmatically determine how relevant a single test is to the entire email.',
										)
									}}
								</p>
								<p>
									{{
										t(
											"For each test, MIM DevLab calculates unsupported and partially supported percentages from the number of matches against the total number of HTML nodes. The maximum unsupported and partially supported weighted scores are then used for the final score (worst case).",
										)
									}}
								</p>
								<p>
									{{
										t(
											"In simple terms: assume a script node has 100% failure (not supported in any email client) and a paragraph node has 100% pass (supported).",
										)
									}}
								</p>
								<ul class="list-disc ps-5">
									<li>
										{{
											t(
												"An email with only a single script node: the final score is 0% supported.",
											)
										}}
									</li>
									<li>
										{{
											t(
												"An email with one script node and one paragraph node: the final score is 50% supported.",
											)
										}}
									</li>
									<li>
										{{
											t(
												"An email with one script node and two paragraph nodes: the final score is 66.67% supported.",
											)
										}}
									</li>
								</ul>
								<p>{{ t("MIM DevLab sorts warnings by their weighted unsupported scores.") }}</p>
							</div>
						</details>
						<details class="rounded-md border border-border px-3 py-2">
							<summary class="cursor-pointer text-sm font-medium">
								{{ t("What about invalid HTML?") }}
							</summary>
							<p class="mt-2 text-sm text-muted-foreground">
								{{
									t(
										"HTML check does not detect if the original HTML is valid. In order to detect applied styles to every node, the HTML email is run through a parser which is very good at turning invalid input into valid output. It is what it is...",
									)
								}}
							</p>
						</details>
					</div>
					<DialogFooter data-settings-locale="body-localized">
						<Button type="button" variant="secondary" @click="helpOpen = false">{{ t("Close") }}</Button>
					</DialogFooter>
				</DialogContent>
			</Dialog>
		</template>
	</div>
</template>
