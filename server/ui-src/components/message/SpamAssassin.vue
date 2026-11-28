<script setup>
import { ref, computed, watch, onBeforeUnmount } from "vue";
import { VcDonut } from "vue-css-donut-chart";
import axios from "axios";
import { useCommon } from "../../composables/useCommon";
import { mailbox } from "../../stores/mailbox";
import { t } from "../../stores/locale";

const props = defineProps({
	message: {
		type: Object,
		default: () => ({}),
	},
});

const emit = defineEmits(["setSpamScore", "setBadgeStyle"]);

const { resolve } = useCommon();

const error = ref(false);
const check = ref(false);
const pending = ref(false);
const destination = computed(() => mailbox.uiConfig.SpamAnalysisDestination || {});
const destinationDisclosed = computed(
	() =>
		(destination.value.Kind === "network" && !!destination.value.Address) ||
		(destination.value.Kind === "external" && !!destination.value.Endpoint),
);
let controller = null;
let requestVersion = 0;

const graphSections = computed(() => {
	const score = check.value.Score;
	let p = Math.round((score / 5) * 100);
	if (p > 100) {
		p = 100;
	} else if (p < 0) {
		p = 0;
	}

	let c = "#ffc107";
	if (check.value.IsSpam) {
		c = "#dc3545";
	}

	return [
		{
			label: score + " / 5",
			value: p,
			color: c,
		},
	];
});

const scoreColor = computed(() => graphSections.value[0].color);

function badgeStyle(ignorePadding = false) {
	let style = "bg-success";
	if (check.value.Error) {
		style = "bg-warning text-primary";
	} else if (check.value.IsSpam) {
		style = "bg-danger";
	} else if (check.value.Score >= 4) {
		style = "bg-warning text-primary";
	}

	if (!ignorePadding && String(check.value.Score).includes(".")) {
		style += " p-1";
	}

	return style;
}

function setIcons() {
	let score = check.value.Score;
	if (check.value.Error && check.value.Error !== "") {
		score = "!";
	}
	emit("setBadgeStyle", badgeStyle());
	emit("setSpamScore", score);
}

function clearCheck() {
	requestVersion++;
	controller?.abort();
	controller = null;
	check.value = false;
	error.value = false;
	pending.value = false;
	emit("setSpamScore", false);
}

function doCheck() {
	if (pending.value || !props.message.ID) return;
	clearCheck();
	const version = requestVersion;
	controller = new AbortController();
	pending.value = true;
	axios
		.get(resolve("/api/v1/message/" + encodeURIComponent(props.message.ID) + "/sa-check"), {
			signal: controller.signal,
		})
		.then((result) => {
			if (version !== requestVersion) return;
			check.value = result.data;
			error.value = false;
			setIcons();
		})
		.catch(() => {
			if (version !== requestVersion) return;
			error.value = true;
		})
		.finally(() => {
			if (version !== requestVersion) return;
			pending.value = false;
			controller = null;
		});
}

watch(() => props.message.ID, clearCheck, { flush: "sync" });
onBeforeUnmount(clearCheck);

/** DevLab-owned spam rule presentation (not the full analysis-service catalog). */
function isOwnedSpamRule(rule) {
	return rule?.Name === "DEVLAB_RULE_ROW";
}

function spamRuleName(rule) {
	if (isOwnedSpamRule(rule)) {
		return t("DevLab rule row");
	}
	return rule.Name;
}

function spamRuleDescription(rule) {
	if (isOwnedSpamRule(rule)) {
		return t("DevLab verifies this spam rule row is localized.");
	}
	return rule.Description;
}
</script>

<template>
	<div class="row mb-3 w-100 align-items-center">
		<div class="col">
			<h4 class="mb-0">{{ t("Spam Analysis") }}</h4>
		</div>
		<div class="col-auto">
			<button class="btn btn-outline-secondary" data-bs-toggle="modal" data-bs-target="#AboutSpamAnalysis">
				<i class="bi bi-info-circle-fill" aria-hidden="true"></i>
				{{ t("Help") }}
			</button>
		</div>
	</div>

	<p>
		{{
			t(
				"The complete email, including attachments, will be sent to the configured analysis service, which may be external.",
			)
		}}
	</p>
	<dl class="mb-3">
		<dt>{{ t("Analysis destination") }}</dt>
		<dd v-if="destination.Kind === 'network' && destination.Address" class="mb-0 text-break">
			<bdi dir="ltr">{{ destination.Address }}</bdi>
			<div class="small">{{ t("The connection to this address is not encrypted by DevLab.") }}</div>
		</dd>
		<dd v-else-if="destination.Kind === 'socket'" class="mb-0">{{ t("Local socket; its path is hidden.") }}</dd>
		<dd v-else-if="destination.Kind === 'external' && destination.Endpoint" class="mb-0 text-break">
			<bdi dir="ltr">{{ destination.Endpoint }}</bdi>
			<div class="small">
				{{ t("The complete email, including attachments, will be sent over HTTPS to this endpoint.") }}
			</div>
		</dd>
		<dd v-else-if="destination.Kind === 'external'" class="mb-0">
			{{ t("The configured external endpoint is unavailable.") }}
		</dd>
		<dd v-else class="mb-0">{{ t("Destination unavailable.") }}</dd>
	</dl>
	<p v-if="!destinationDisclosed">
		{{ t("Ask your administrator where analysis runs before continuing.") }}
	</p>
	<button type="button" class="btn btn-primary mb-3" :disabled="pending" @click="doCheck">
		{{ pending ? t("Analyzing…") : check || error ? t("Analyze again") : t("Analyze email") }}
	</button>
	<p v-if="pending" role="status">{{ t("Analyzing…") }}</p>

	<template v-if="error || (check && check.Error)">
		<div class="alert alert-warning" role="alert">
			{{ t("Analysis could not be completed. Try again or ask your administrator to check the service.") }}
		</div>
	</template>

	<template v-else-if="check">
		<div class="row w-100 mt-5">
			<div class="col-xl-5 mb-2">
				<vc-donut
					:sections="graphSections"
					background="var(--bs-body-bg)"
					:size="230"
					unit="px"
					:thickness="20"
					:total="100"
					:start-angle="270"
					:auto-adjust-text-size="true"
					foreground="#198754"
				>
					<h2 class="m-0" :class="scoreColor">
						<bdi dir="ltr">{{ check.Score }} / 5</bdi>
					</h2>
					<div class="text-body mt-2">
						<span v-if="check.IsSpam" class="text-white badge rounded-pill bg-danger p-2">{{
							t("Spam")
						}}</span>
						<span v-else class="badge rounded-pill p-2" :class="badgeStyle()">{{ t("Not spam") }}</span>
					</div>
				</vc-donut>
			</div>
			<div class="col-xl-7" data-spam-rules data-settings-locale="body-localized">
				<div class="row w-100 py-2 border-bottom" data-settings-locale="body-localized">
					<div class="col-3 col-lg-1">
						<strong>{{ t("Score") }}</strong>
					</div>
					<div class="col-9 col-lg-5">
						<strong
							><span class="d-lg-none">{{ t("Rule") }}</span
							><span class="d-none d-lg-inline">{{ t("Rule name") }}</span></strong
						>
					</div>
					<div class="col-auto d-none d-lg-block">
						<strong>{{ t("Description") }}</strong>
					</div>
				</div>

				<div
					v-for="r in check.Rules"
					:key="'rule_' + r.Name"
					class="row w-100 py-2 border-bottom small"
					data-spam-rule-row
				>
					<div class="col-3 col-lg-1">
						<bdi dir="ltr" lang="en">{{ r.Score }}</bdi>
					</div>
					<div class="col-9 col-lg-5">
						<span
							v-if="isOwnedSpamRule(r)"
							data-settings-locale="body-localized"
							data-spam-rule="owned-name"
						>
							{{ spamRuleName(r) }}
						</span>
						<bdi v-else lang="en" dir="ltr" data-settings-locale="en-pending" data-spam-rule="service-name">
							{{ r.Name }}
						</bdi>
					</div>
					<div class="col-auto col-lg-6 mt-2 mt-lg-0 offset-3 offset-lg-0">
						<span
							v-if="isOwnedSpamRule(r)"
							data-settings-locale="body-localized"
							data-spam-rule="owned-description"
						>
							{{ spamRuleDescription(r) }}
						</span>
						<span
							v-else
							lang="en"
							dir="ltr"
							data-settings-locale="en-pending"
							data-spam-rule="service-description"
						>
							{{ r.Description }}
						</span>
					</div>
				</div>
			</div>
		</div>
	</template>

	<div
		id="AboutSpamAnalysis"
		class="modal fade"
		tabindex="-1"
		aria-labelledby="AboutSpamAnalysisLabel"
		aria-hidden="true"
	>
		<div class="modal-dialog modal-lg modal-dialog-scrollable">
			<div class="modal-content">
				<div class="modal-header">
					<h1 id="AboutSpamAnalysisLabel" class="modal-title fs-5">{{ t("About Spam Analysis") }}</h1>
					<button type="button" class="btn-close" data-bs-dismiss="modal" :aria-label="t('Close')"></button>
				</div>
				<div class="modal-body">
					<div id="SpamAnalysisAboutAccordion" class="accordion">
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
									{{ t("What is Spam Analysis?") }}
								</button>
							</h2>
							<div
								id="col1"
								class="accordion-collapse collapse"
								data-bs-parent="#SpamAnalysisAboutAccordion"
							>
								<div class="accordion-body">
									<p>
										{{
											t(
												"Spam analysis sends the complete email, including attachments, to the configured analysis service. The service may be local or external.",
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
									data-bs-target="#col2"
									aria-expanded="false"
									aria-controls="col2"
								>
									{{ t("How does the point system work?") }}
								</button>
							</h2>
							<div
								id="col2"
								class="accordion-collapse collapse"
								data-bs-parent="#SpamAnalysisAboutAccordion"
							>
								<div class="accordion-body">
									<p>
										{{
											t(
												"The default threshold is 5. Scores below 5 are not spam; scores of 5 or more are spam.",
											)
										}}
									</p>
									<p>
										{{
											t(
												"The service reports matching rules. Rules and scores depend on its configuration.",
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
									{{ t("What if I disagree with the results?") }}
								</button>
							</h2>
							<div
								id="col3"
								class="accordion-collapse collapse"
								data-bs-parent="#SpamAnalysisAboutAccordion"
							>
								<div class="accordion-body">
									<p>
										{{
											t(
												"Results depend on the analysis service and its configuration. Ask your administrator if a result looks wrong.",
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
									data-bs-target="#col4"
									aria-expanded="false"
									aria-controls="col4"
								>
									{{ t("Where can I learn about the matched rules?") }}
								</button>
							</h2>
							<div
								id="col4"
								class="accordion-collapse collapse"
								data-bs-parent="#SpamAnalysisAboutAccordion"
							>
								<div class="accordion-body">
									<p>
										{{ t("Ask your administrator for information about the configured rules.") }}
									</p>
								</div>
							</div>
						</div>
					</div>
				</div>
				<div class="modal-footer">
					<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">{{ t("Close") }}</button>
				</div>
			</div>
		</div>
	</div>
</template>
