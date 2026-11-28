<script setup>
import { ref, computed, watch, onMounted } from "vue";
import { VcDonut } from "vue-css-donut-chart";
import axios from "axios";
import { Tooltip } from "bootstrap";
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

function isPseudoClassOrAtRule(t) {
	return t.match(/^(:|@)/);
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
		return "text-success";
	} else if (summary.value.Total.Unsupported < 10 && summary.value.Total.Partial < 15) {
		return "text-warning";
	}
	return "text-danger";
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
			color: "#198754",
		},
		{
			label: t("{percent}% partially supported", { percent: round2dm(summary.value.Total.Partial) }),
			value: p,
			color: "#ffc107",
		},
		{
			label: t("{percent}% not supported", { percent: round2dm(summary.value.Total.Unsupported) }),
			value: u,
			color: "#dc3545",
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

			window.setTimeout(() => {
				const tooltipTriggerList = document.querySelectorAll('[data-bs-toggle="tooltip"]');
				[...tooltipTriggerList].map((tooltipTriggerEl) => new Tooltip(tooltipTriggerEl));
			}, 500);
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
	<template v-if="error">
		<p>{{ t("HTML check failed to load:") }}</p>
		<div class="alert alert-warning" data-settings-locale="en-pending" lang="en" dir="ltr">
			{{ error }}
		</div>
	</template>

	<template v-if="summary">
		<div class="mt-5 mb-3" data-settings-locale="body-localized">
			<div class="row w-100">
				<div class="col-md-8">
					<vc-donut
						:sections="graphSections"
						background="var(--bs-body-bg)"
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
						<h2 class="m-0" :class="scoreColor" @click="scrollToWarnings">
							{{ round2dm(summary.Total.Supported) }}%
						</h2>
						<div class="text-body">{{ t("support") }}</div>
						<template #legend>
							<p class="my-3 small mb-1 text-center" @click="scrollToWarnings">
								<span class="text-nowrap">
									<i class="bi bi-circle-fill text-success"></i>
									{{
										t("{percent}% supported", {
											percent: round2dm(summary.Total.Supported),
										})
									}}
								</span>
								&nbsp;
								<span class="text-nowrap">
									<i class="bi bi-circle-fill text-warning"></i>
									{{
										t("{percent}% partially supported", {
											percent: round2dm(summary.Total.Partial),
										})
									}}
								</span>
								&nbsp;
								<span class="text-nowrap">
									<i class="bi bi-circle-fill text-danger"></i>
									{{
										t("{percent}% not supported", {
											percent: round2dm(summary.Total.Unsupported),
										})
									}}
								</span>
							</p>
							<p class="small text-muted">
								{{ t("calculated from {count} tests", { count: formatNumber(check.Total.Tests) }) }}
							</p>
						</template>
					</vc-donut>

					<div class="input-group justify-content-center mb-3">
						<button
							class="btn btn-outline-secondary"
							data-bs-toggle="modal"
							data-bs-target="#AboutHTMLCheckResults"
						>
							<i class="bi bi-info-circle-fill"></i>
							{{ t("Help") }}
						</button>
					</div>
				</div>
				<div class="col-md">
					<h2 class="h5 mb-3">{{ t("Tested platforms:") }}</h2>
					<div v-for="(p, k) in allPlatforms" :key="'check_' + k" class="form-check form-switch">
						<input
							:id="'Check_' + k"
							v-model="platforms"
							class="form-check-input"
							type="checkbox"
							role="switch"
							:value="k"
							:aria-label="p"
						/>
						<label
							class="form-check-label"
							:for="'Check_' + k"
							:class="platforms.indexOf(k) !== -1 ? '' : 'text-muted'"
							:title="families(k).join(', ')"
							data-bs-toggle="tooltip"
							:data-bs-title="families(k).join(', ')"
						>
							{{ p }}
						</label>
					</div>
				</div>
			</div>
		</div>

		<template v-if="summary.Warnings.length">
			<h4 ref="warningsRef" class="h5 mt-4" data-settings-locale="body-localized">
				{{
					t("{count} Warnings from {nodes} HTML nodes:", {
						count: summary.Warnings.length,
						nodes: formatNumber(summary.Total.Nodes),
					})
				}}
			</h4>
			<div id="warnings" class="accordion" data-settings-locale="body-localized">
				<div v-for="(warning, i) in summary.Warnings" :key="'warning_' + i" class="accordion-item">
					<h2 class="accordion-header">
						<button
							class="accordion-button collapsed"
							type="button"
							data-bs-toggle="collapse"
							:data-bs-target="'#' + warning.Slug"
							aria-expanded="false"
							:aria-controls="warning.Slug"
						>
							<div class="row w-100 w-lg-75">
								<div class="col-sm">
									<span
										v-if="isOwnedFinding(warning)"
										data-settings-locale="body-localized"
										data-html-finding="owned-title"
									>
										{{ findingTitle(warning) }}
									</span>
									<bdi
										v-else
										lang="en"
										dir="ltr"
										data-settings-locale="en-pending"
										data-html-finding="dataset-title"
									>
										{{ warning.Title }}
									</bdi>
									<span
										class="ms-2 small badge text-bg-secondary"
										:title="t('Test category')"
										data-settings-locale="body-localized"
										data-html-finding="category"
									>
										{{ categoryLabel(warning.Category) }}
									</span>
									<span
										class="ms-2 small badge text-bg-light"
										:title="t('The number of times this was detected')"
									>
										x {{ warning.Score.Found }}
									</span>
								</div>
								<div class="col-sm mt-2 mt-sm-0">
									<div class="progress-stacked">
										<div
											class="progress"
											role="progressbar"
											:aria-label="t('Supported')"
											:aria-valuenow="warning.Score.Supported"
											aria-valuemin="0"
											aria-valuemax="100"
											:style="{ width: warning.Score.Supported + '%' }"
											:title="t('Supported')"
										>
											<div class="progress-bar bg-success">
												{{ round(warning.Score.Supported) + "%" }}
											</div>
										</div>
										<div
											class="progress"
											role="progressbar"
											:aria-label="t('Partial support')"
											:aria-valuenow="warning.Score.Partial"
											aria-valuemin="0"
											aria-valuemax="100"
											:style="{ width: warning.Score.Partial + '%' }"
											:title="t('Partial support')"
										>
											<div class="progress-bar progress-bar-striped bg-warning text-dark">
												{{ round(warning.Score.Partial) + "%" }}
											</div>
										</div>
										<div
											class="progress"
											role="progressbar"
											:aria-label="t('Not supported')"
											:aria-valuenow="warning.Score.Unsupported"
											aria-valuemin="0"
											aria-valuemax="100"
											:style="{ width: warning.Score.Unsupported + '%' }"
											:title="t('Not supported')"
										>
											<div class="progress-bar bg-danger">
												{{ round(warning.Score.Unsupported) + "%" }}
											</div>
										</div>
									</div>
								</div>
							</div>
						</button>
					</h2>
					<div :id="warning.Slug" class="accordion-collapse collapse" data-bs-parent="#warnings">
						<div class="accordion-body" data-settings-locale="body-localized">
							<p v-if="findingDescription(warning) !== '' || warning.PseudoClassOrAtRule">
								<span v-if="warning.PseudoClassOrAtRule" class="d-block alert alert-warning mb-2">
									<i class="bi bi-info-circle me-2"></i>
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
								<h3 class="h6">{{ t("Clients with partial or no support:") }}</h3>
								<p>
									<small
										v-for="(warningRes, wi) in warning.Results"
										:key="'warning_results_' + wi"
										class="text-nowrap d-inline-block me-4"
									>
										<i
											class="bi bi-circle-fill"
											:class="warningRes.Support === 'no' ? 'text-danger' : 'text-warning'"
											:title="
												warningRes.Support === 'no'
													? t('Not supported')
													: t('Partially supported')
											"
										></i>
										<bdi lang="en" dir="ltr" data-settings-locale="en-pending">{{
											warningRes.Name
										}}</bdi>
										<span
											v-if="warningRes.NoteNumber !== ''"
											class="badge text-bg-secondary"
											:title="t('See notes')"
										>
											{{ warningRes.NoteNumber }}
										</span>
									</small>
								</p>
							</template>

							<div v-if="Object.keys(warning.NotesByNumber).length" class="mt-3">
								<h3 class="h6">{{ t("Notes") }}:</h3>
								<div
									v-for="(n, ni) in warning.NotesByNumber"
									:key="'warning_notes' + ni"
									class="small row my-2"
								>
									<div class="col-auto pe-0">
										<span class="badge text-bg-secondary">
											{{ ni }}
										</span>
									</div>
									<!-- eslint-disable vue/no-v-html -->
									<div
										class="col"
										lang="en"
										dir="ltr"
										data-settings-locale="en-pending"
										data-html-finding="dataset-note"
										v-html="sanitizeHTML(n)"
									></div>
									<!-- -eslint-disable vue/no-v-html -->
								</div>
							</div>

							<p v-if="warning.URL" class="small mt-3 mb-0">
								<a :href="warning.URL" target="_blank">{{ t("Online reference") }}</a>
							</p>
						</div>
					</div>
				</div>
			</div>

			<p class="text-center text-muted small mt-4" data-settings-locale="body-localized">
				{{
					t(
						"Scores based on {tests} tests of HTML and CSS properties using compatibility data from caniemail.com.",
						{ tests: check.Total.Tests },
					)
				}}
			</p>
		</template>

		<div
			id="AboutHTMLCheckResults"
			class="modal fade"
			tabindex="-1"
			aria-labelledby="AboutHTMLCheckResultsLabel"
			aria-hidden="true"
		>
			<div class="modal-dialog modal-lg modal-dialog-scrollable">
				<div class="modal-content">
					<div class="modal-header" data-settings-locale="body-localized">
						<h1 id="AboutHTMLCheckResultsLabel" class="modal-title fs-5">{{ t("About HTML check") }}</h1>
						<button
							type="button"
							class="btn-close"
							data-bs-dismiss="modal"
							:aria-label="t('Close')"
						></button>
					</div>
					<div class="modal-body">
						<div id="HTMLCheckAboutAccordion" class="accordion">
							<div class="accordion-item">
								<h2 class="accordion-header">
									<button
										class="accordion-button collapsed"
										type="button"
										data-bs-toggle="collapse"
										data-bs-target="#col1"
										aria-expanded="false"
										aria-controls="col1"
									>
										{{ t("What is HTML check?") }}
									</button>
								</h2>
								<div
									id="col1"
									class="accordion-collapse collapse"
									data-bs-parent="#HTMLCheckAboutAccordion"
								>
									<div class="accordion-body">
										{{
											t(
												"The support for HTML/CSS messages varies greatly across email clients. HTML check attempts to calculate the overall support for your email for all selected platforms to give you some idea of the general compatibility of your HTML email.",
											)
										}}
									</div>
								</div>
							</div>
							<div class="accordion-item">
								<h2 class="accordion-header">
									<button
										class="accordion-button collapsed"
										type="button"
										data-bs-toggle="collapse"
										data-bs-target="#col2"
										aria-expanded="false"
										aria-controls="col2"
									>
										{{ t("How does it work?") }}
									</button>
								</h2>
								<div
									id="col2"
									class="accordion-collapse collapse"
									data-bs-parent="#HTMLCheckAboutAccordion"
								>
									<div class="accordion-body" data-settings-locale="body-localized">
										<p>
											{{
												t(
													"Internally the original HTML message is run against {tests} different HTML and CSS tests. All tests (except for script tags) correspond to a test on caniemail.com, and the final score is calculated using the available compatibility data.",
													{ tests: check.Total.Tests },
												)
											}}
										</p>
										<p>
											<a href="https://www.caniemail.com/" target="_blank" rel="noopener"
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
								</div>
							</div>
							<div class="accordion-item">
								<h2 class="accordion-header">
									<button
										class="accordion-button collapsed"
										type="button"
										data-bs-toggle="collapse"
										data-bs-target="#col3"
										aria-expanded="false"
										aria-controls="col3"
									>
										{{ t("Is the final score accurate?") }}
									</button>
								</h2>
								<div
									id="col3"
									class="accordion-collapse collapse"
									data-bs-parent="#HTMLCheckAboutAccordion"
								>
									<div class="accordion-body" data-settings-locale="body-localized">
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
										<ul>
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
										<p>
											{{ t("MIM DevLab sorts warnings by their weighted unsupported scores.") }}
										</p>
									</div>
								</div>
							</div>

							<div class="accordion-item">
								<h2 class="accordion-header">
									<button
										class="accordion-button collapsed"
										type="button"
										data-bs-toggle="collapse"
										data-bs-target="#col4"
										aria-expanded="false"
										aria-controls="col4"
									>
										{{ t("What about invalid HTML?") }}
									</button>
								</h2>
								<div
									id="col4"
									class="accordion-collapse collapse"
									data-bs-parent="#HTMLCheckAboutAccordion"
								>
									<div class="accordion-body">
										{{
											t(
												"HTML check does not detect if the original HTML is valid. In order to detect applied styles to every node, the HTML email is run through a parser which is very good at turning invalid input into valid output. It is what it is...",
											)
										}}
									</div>
								</div>
							</div>
						</div>
					</div>
					<div class="modal-footer" data-settings-locale="body-localized">
						<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">
							{{ t("Close") }}
						</button>
					</div>
				</div>
			</div>
		</div>
	</template>
</template>
