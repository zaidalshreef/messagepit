<script setup>
import { ref, computed, watch, onMounted } from "vue";
import { Info, Settings, SquareCheck } from "lucide-vue-next";
import axios from "axios";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { useCommon } from "../../composables/useCommon";
import { t } from "../../stores/locale";

const props = defineProps({
	message: {
		type: Object,
		required: true,
	},
});

const emit = defineEmits(["setLinkErrors"]);

const { resolve, formatNumber } = useCommon();

const error = ref(false);
const autoScan = ref(false);
const followRedirects = ref(false);
const check = ref(false);
const loaded = ref(false);
const loading = ref(false);
const helpOpen = ref(false);
const optionsOpen = ref(false);

const groupedStatuses = computed(() => {
	const results = {};

	if (!check.value) {
		return results;
	}

	check.value.Links.forEach((r) => {
		if (!results[r.StatusCode]) {
			let tone = "default";
			if (r.StatusCode >= 400 || r.StatusCode === 0) {
				tone = "destructive";
			} else if (r.StatusCode >= 300) {
				tone = "info";
			}

			if (r.StatusCode === 0) {
				r.Status = "Cannot connect to server";
			}
			results[r.StatusCode] = {
				StatusCode: r.StatusCode,
				Status: r.Status,
				Tone: tone,
				URLS: [],
			};
		}
		results[r.StatusCode].URLS.push(r.URL);
	});

	const newArr = [];

	for (const i in results) {
		newArr.push(results[i]);
	}

	return newArr.sort((a, b) => {
		if (a.StatusCode === 0) {
			return false;
		}
		return a.StatusCode < b.StatusCode;
	});
});

function doCheck() {
	check.value = false;
	loading.value = true;
	let uri = resolve("/api/v1/message/" + props.message.ID + "/link-check");
	if (followRedirects.value) {
		uri += "?follow=true";
	}

	axios
		.get(uri, null)
		.then((result) => {
			check.value = result.data;
			error.value = false;

			emit("setLinkErrors", result.data.Errors);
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
		})
		.then(() => {
			loading.value = false;
		});
}

watch(autoScan, (v) => {
	if (!loaded.value) {
		return;
	}
	if (v) {
		localStorage.setItem("LinkCheckAutoScan", true);
		if (!check.value) {
			doCheck();
		}
	} else {
		localStorage.removeItem("LinkCheckAutoScan");
	}
});

watch(followRedirects, (v) => {
	if (!loaded.value) {
		return;
	}
	if (v) {
		localStorage.setItem("LinkCheckFollowRedirects", true);
	} else {
		localStorage.removeItem("LinkCheckFollowRedirects");
	}
	if (check.value) {
		doCheck();
	}
});

autoScan.value = !!localStorage.getItem("LinkCheckAutoScan");
followRedirects.value = !!localStorage.getItem("LinkCheckFollowRedirects");

onMounted(() => {
	loaded.value = true;
	if (autoScan.value) {
		doCheck();
	}
});
</script>

<template>
	<div class="space-y-4 pe-1">
		<header class="flex flex-wrap items-center justify-between gap-3">
			<h4 class="text-sm font-semibold tracking-tight text-foreground">
				<template v-if="!check">{{ t("Link check") }}</template>
				<template v-else>
					<template v-if="check.Links.length">
						{{ t("Scanned {count} links", { count: formatNumber(check.Links.length) }) }}
					</template>
					<template v-else>{{ t("No links detected") }}</template>
				</template>
			</h4>
			<div class="flex flex-wrap gap-2">
				<Button type="button" variant="outline" size="sm" @click="helpOpen = true">
					<Info class="size-4" aria-hidden="true" />
					{{ t("Help") }}
				</Button>
				<Button type="button" variant="outline" size="sm" @click="optionsOpen = true">
					<Settings class="size-4" aria-hidden="true" />
					{{ t("Settings") }}
				</Button>
			</div>
		</header>

		<div v-if="!check" class="space-y-6">
			<p class="text-sm text-muted-foreground">
				{{
					t(
						"Link check scans your email text & HTML for unique links, testing the response status codes. This includes links to images and remote CSS stylesheets.",
					)
				}}
			</p>
			<div class="flex justify-center py-6">
				<Button type="button" size="lg" :disabled="loading" @click="doCheck()">
					<template v-if="loading">
						{{ t("Checking links") }}
						<span
							class="ms-1 size-3.5 animate-spin rounded-full border-2 border-primary-foreground/30 border-t-primary-foreground"
							role="status"
							aria-hidden="true"
						></span>
					</template>
					<template v-else>
						<SquareCheck class="size-4" aria-hidden="true" />
						{{ t("Check message links") }}
					</template>
				</Button>
			</div>
		</div>

		<div v-for="(s, k) in groupedStatuses" v-else :key="k" class="mp-card overflow-hidden">
			<div
				class="flex flex-wrap items-baseline gap-2 border-b border-border px-4 py-3 text-sm font-semibold"
				:class="{'text-destructive': s.Tone === 'destructive',
					'text-primary': s.Tone === 'info',
					'text-foreground': s.Tone === 'default',
				}"
			>
				<span>{{ t("Status") }} {{ s.StatusCode }}</span>
				<span v-if="s.Status != ''" class="text-xs font-normal text-muted-foreground">({{ s.Status }})</span>
				<Badge variant="secondary" class="ms-auto font-normal">{{ formatNumber(s.URLS.length) }}</Badge>
			</div>
			<ul class="divide-y divide-border">
				<li v-for="(u, i) in s.URLS" :key="'status' + i" class="px-4 py-2.5 text-sm">
					<a
						:href="u"
						target="_blank"
						rel="noopener noreferrer"
						class="break-all text-foreground underline-offset-2 hover:underline"
						>{{ u }}</a
					>
				</li>
			</ul>
		</div>

		<Alert v-if="error" variant="destructive">
			<AlertTitle>{{ t("Link check failed to load:") }}</AlertTitle>
			<AlertDescription>{{ error }}</AlertDescription>
		</Alert>
	</div>

	<Dialog v-model:open="optionsOpen">
		<DialogContent class="sm:max-w-lg" :close-label="t('Close')">
			<DialogHeader>
				<DialogTitle>{{ t("Link check options") }}</DialogTitle>
				<DialogDescription>
					{{ t("Choose how Link check follows redirects and whether it runs automatically.") }}
				</DialogDescription>
			</DialogHeader>
			<div class="grid gap-5 py-2">
				<div class="grid gap-2">
					<h6 class="text-sm font-medium">{{ t("Follow HTTP redirects (status 301 & 302)") }}</h6>
					<div class="flex items-center gap-3">
						<Switch id="LinkCheckFollowRedirectsSwitch" v-model="followRedirects" />
						<Label for="LinkCheckFollowRedirectsSwitch" class="font-normal">
							{{ followRedirects ? t("Following HTTP redirects") : t("Not following HTTP redirects") }}
						</Label>
					</div>
				</div>
				<div class="grid gap-2">
					<h6 class="text-sm font-medium">{{ t("Automatic link checking") }}</h6>
					<div class="flex items-center gap-3">
						<Switch id="LinkCheckAutoCheckSwitch" v-model="autoScan" />
						<Label for="LinkCheckAutoCheckSwitch" class="font-normal">
							{{
								autoScan
									? t("Automatic link checking is enabled")
									: t("Automatic link checking is disabled")
							}}
						</Label>
					</div>
					<p class="text-xs text-muted-foreground">
						{{
							t(
								"Note: Enabling auto checking will scan every link & image every time a message is opened. Only enable this if you understand the potential risks & consequences.",
							)
						}}
					</p>
				</div>
			</div>
			<DialogFooter>
				<Button type="button" variant="secondary" @click="optionsOpen = false">{{ t("Close") }}</Button>
			</DialogFooter>
		</DialogContent>
	</Dialog>

	<Dialog v-model:open="helpOpen">
		<DialogContent class="sm:max-w-lg" :close-label="t('Close')">
			<DialogHeader>
				<DialogTitle>{{ t("About Link check") }}</DialogTitle>
			</DialogHeader>
			<div class="grid max-h-[min(70vh,32rem)] gap-2 overflow-y-auto pe-1">
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">{{ t("What is Link check?") }}</summary>
					<p class="mt-2 text-sm text-muted-foreground">
						{{
							t(
								"Link check scans your message HTML and text for all unique links, images and linked stylesheets. It then does a HTTP HEAD request to each link, 5 at a time, to test whether the link/image/stylesheet exists.",
							)
						}}
					</p>
				</details>
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">
						{{ t('What are "301" and "302" links?') }}
					</summary>
					<div class="mt-2 space-y-2 text-sm text-muted-foreground">
						<p>
							{{
								t(
									"These are links that redirect you to another URL, for example newsletters often use redirect links to track user clicks.",
								)
							}}
						</p>
						<p>
							{{
								t(
									'By default Link check will not follow these links, however you can turn this on via the settings and Link check will "follow" those redirects.',
								)
							}}
						</p>
					</div>
				</details>
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">
						{{ t("Why are some links returning an error but work in my browser?") }}
					</summary>
					<div class="mt-2 space-y-2 text-sm text-muted-foreground">
						<p>{{ t("This may be due to various reasons, for instance:") }}</p>
						<ul class="list-disc ps-5">
							<li>{{ t("The MIM DevLab server cannot resolve (DNS) the hostname of the URL.") }}</li>
							<li>{{ t("MIM DevLab is not allowed to access the URL.") }}</li>
							<li>
								{{
									t(
										"The webserver is blocking requests that don't come from authenticated web browsers.",
									)
								}}
							</li>
							<li>{{ t("The webserver or doesn't allow HTTP HEAD requests.") }}</li>
						</ul>
					</div>
				</details>
				<details class="rounded-md border border-border px-3 py-2">
					<summary class="cursor-pointer text-sm font-medium">
						{{ t("What are the risks of running Link check automatically?") }}
					</summary>
					<div class="mt-2 space-y-2 text-sm text-muted-foreground">
						<p>
							{{
								t(
									"Depending on the type of messages you are testing, opening all links on all messages may have undesired consequences:",
								)
							}}
						</p>
						<ul class="list-disc ps-5">
							<li>{{ t("If the message contains tracking links this may reveal your identity.") }}</li>
							<li>
								{{
									t(
										"If the message contains unsubscribe links, Link check could unintentionally unsubscribe you.",
									)
								}}
							</li>
							<li>
								{{
									t(
										"To speed up the checking process, Link check will attempt 5 URLs at a time. This could lead to temporary heady load on the remote server.",
									)
								}}
							</li>
						</ul>
						<p>
							{{
								t(
									"Unless you know what messages you receive, it is advised to only run the Link check manually.",
								)
							}}
						</p>
					</div>
				</details>
			</div>
			<DialogFooter>
				<Button type="button" variant="secondary" @click="helpOpen = false">{{ t("Close") }}</Button>
			</DialogFooter>
		</DialogContent>
	</Dialog>
</template>
