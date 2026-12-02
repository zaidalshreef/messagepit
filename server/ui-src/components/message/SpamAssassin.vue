<script setup>
import { ref, computed, watch, onBeforeUnmount } from "vue";
import { Info } from "lucide-vue-next";
import { VcDonut } from "vue-css-donut-chart";
import axios from "axios";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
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
const helpOpen = ref(false);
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

	let c = "var(--brand)";
	if (check.value.IsSpam) {
		c = "var(--destructive)";
	}

	return [
		{
			label: score + " / 5",
			value: p,
			color: c,
		},
	];
});

const scoreColor = computed(() => {
	if (!check.value) return "text-foreground";
	if (check.value.IsSpam) return "text-destructive";
	if (check.value.Score >= 4) return "text-[var(--brand)]";
	return "text-primary";
});

const notSpamBadgeClass = computed(() => {
	if (!check.value) return "";
	if (check.value.Error || check.value.Score >= 4) {
		return "bg-[var(--brand)] text-[var(--brand-foreground)]";
	}
	return "bg-[var(--primary)] text-[var(--primary-foreground)]";
});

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
	<div class="space-y-4 pe-1">
		<header class="flex flex-wrap items-center justify-between gap-3">
			<h4 class="text-sm font-semibold tracking-tight text-foreground">{{ t("Spam Analysis") }}</h4>
			<Button type="button" variant="outline" size="sm" @click="helpOpen = true">
				<Info class="size-4" aria-hidden="true" />
				{{ t("Help") }}
			</Button>
		</header>

		<p class="text-sm text-muted-foreground">
			{{
				t(
					"The complete email, including attachments, will be sent to the configured analysis service, which may be external.",
				)
			}}
		</p>

		<dl class="grid gap-1 text-sm">
			<dt class="font-medium text-foreground">{{ t("Analysis destination") }}</dt>
			<dd v-if="destination.Kind === 'network' && destination.Address" class="break-words text-muted-foreground">
				<bdi dir="ltr">{{ destination.Address }}</bdi>
				<div class="mt-0.5 text-xs">{{ t("The connection to this address is not encrypted by DevLab.") }}</div>
			</dd>
			<dd v-else-if="destination.Kind === 'socket'" class="text-muted-foreground">
				{{ t("Local socket; its path is hidden.") }}
			</dd>
			<dd
				v-else-if="destination.Kind === 'external' && destination.Endpoint"
				class="break-words text-muted-foreground"
			>
				<bdi dir="ltr">{{ destination.Endpoint }}</bdi>
				<div class="mt-0.5 text-xs">
					{{ t("The complete email, including attachments, will be sent over HTTPS to this endpoint.") }}
				</div>
			</dd>
			<dd v-else-if="destination.Kind === 'external'" class="text-muted-foreground">
				{{ t("The configured external endpoint is unavailable.") }}
			</dd>
			<dd v-else class="text-muted-foreground">{{ t("Destination unavailable.") }}</dd>
		</dl>

		<p v-if="!destinationDisclosed" class="text-sm text-muted-foreground">
			{{ t("Ask your administrator where analysis runs before continuing.") }}
		</p>

		<div class="flex flex-wrap items-center gap-3">
			<Button type="button" :disabled="pending" @click="doCheck">
				<template v-if="pending">
					{{ t("Analyzing…") }}
					<span
						class="ms-1 size-3.5 animate-spin rounded-full border-2 border-primary-foreground/30 border-t-primary-foreground"
						role="status"
						aria-hidden="true"
					></span>
				</template>
				<template v-else>
					{{ check || error ? t("Analyze again") : t("Analyze email") }}
				</template>
			</Button>
			<p v-if="pending" class="text-sm text-muted-foreground" role="status">{{ t("Analyzing…") }}</p>
		</div>

		<Alert v-if="error || (check && check.Error)" class="border-brand/40 bg-brand/10 text-foreground">
			<AlertDescription>
				{{ t("Analysis could not be completed. Try again or ask your administrator to check the service.") }}
			</AlertDescription>
		</Alert>

		<template v-else-if="check">
			<div class="mt-2 grid gap-6 xl:grid-cols-[minmax(0,14rem)_1fr] xl:items-start">
				<div class="flex justify-center xl:justify-start">
					<vc-donut
						:sections="graphSections"
						background="var(--background)"
						:size="230"
						unit="px"
						:thickness="20"
						:total="100"
						:start-angle="270"
						:auto-adjust-text-size="true"
						foreground="var(--primary)"
					>
						<h2 class="m-0 text-2xl font-semibold tabular-nums" :class="scoreColor">
							<bdi dir="ltr">{{ check.Score }} / 5</bdi>
						</h2>
						<div class="mt-2">
							<Badge v-if="check.IsSpam" variant="destructive">{{ t("Spam") }}</Badge>
							<Badge v-else variant="secondary" :class="notSpamBadgeClass">{{ t("Not spam") }}</Badge>
						</div>
					</vc-donut>
				</div>

				<div class="mp-card overflow-hidden" data-spam-rules data-settings-locale="body-localized">
					<Table>
						<TableHeader>
							<TableRow data-settings-locale="body-localized">
								<TableHead class="w-16">{{ t("Score") }}</TableHead>
								<TableHead>
									<span class="lg:hidden">{{ t("Rule") }}</span>
									<span class="hidden lg:inline">{{ t("Rule name") }}</span>
								</TableHead>
								<TableHead class="hidden lg:table-cell">{{ t("Description") }}</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody>
							<TableRow v-for="r in check.Rules" :key="'rule_' + r.Name" data-spam-rule-row>
								<TableCell class="tabular-nums">
									<bdi dir="ltr" lang="en">{{ r.Score }}</bdi>
								</TableCell>
								<TableCell class="font-medium">
									<span
										v-if="isOwnedSpamRule(r)"
										data-settings-locale="body-localized"
										data-spam-rule="owned-name"
									>
										{{ spamRuleName(r) }}
									</span>
									<bdi
										v-else
										lang="en"
										dir="ltr"
										data-settings-locale="en-pending"
										data-spam-rule="service-name"
									>
										{{ r.Name }}
									</bdi>
								</TableCell>
								<TableCell class="text-muted-foreground lg:table-cell">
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
								</TableCell>
							</TableRow>
						</TableBody>
					</Table>
				</div>
			</div>
		</template>
	</div>

	<Dialog v-model:open="helpOpen">
		<DialogContent class="sm:max-w-lg" :close-label="t('Close')">
			<DialogHeader>
				<DialogTitle>{{ t("About Spam Analysis") }}</DialogTitle>
			</DialogHeader>
			<div class="grid max-h-[min(70vh,32rem)] gap-2 overflow-y-auto pe-1">
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">{{ t("What is Spam Analysis?") }}</summary>
					<p class="mt-2 text-sm text-muted-foreground">
						{{
							t(
								"Spam analysis sends the complete email, including attachments, to the configured analysis service. The service may be local or external.",
							)
						}}
					</p>
				</details>
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">
						{{ t("How does the point system work?") }}
					</summary>
					<div class="mt-2 space-y-2 text-sm text-muted-foreground">
						<p>
							{{
								t(
									"The default threshold is 5. Scores below 5 are not spam; scores of 5 or more are spam.",
								)
							}}
						</p>
						<p>
							{{ t("The service reports matching rules. Rules and scores depend on its configuration.") }}
						</p>
					</div>
				</details>
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">
						{{ t("What if I disagree with the results?") }}
					</summary>
					<p class="mt-2 text-sm text-muted-foreground">
						{{
							t(
								"Results depend on the analysis service and its configuration. Ask your administrator if a result looks wrong.",
							)
						}}
					</p>
				</details>
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">
						{{ t("Where can I learn about the matched rules?") }}
					</summary>
					<p class="mt-2 text-sm text-muted-foreground">
						{{ t("Ask your administrator for information about the configured rules.") }}
					</p>
				</details>
			</div>
			<DialogFooter>
				<Button type="button" variant="secondary" @click="helpOpen = false">{{ t("Close") }}</Button>
			</DialogFooter>
		</DialogContent>
	</Dialog>
</template>
