<script setup>
import AjaxLoader from "../AjaxLoader.vue";
import Tags from "bootstrap5-tags";
import { computed, nextTick, ref, onMounted, watch } from "vue";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { mailbox } from "../../stores/mailbox";
import { useCommon } from "../../composables/useCommon";
import { t as translate } from "../../stores/locale";

const props = defineProps({
	message: {
		type: Object,
		default: () => ({}),
	},
});

const emit = defineEmits(["delete"]);

const { loading, post, resolve } = useCommon();

const open = ref(false);
const addresses = ref([]);
const deleteAfterRelease = ref(false);
const allAddresses = ref([]);
const releaseSelect = ref(null);
const releaseUnavailable = computed(
	() => !!props.message.DeliverySecurity || props.message.DeliverySecurityUnavailable === true,
);

const fromAddress = computed(() => {
	if (mailbox.uiConfig.MessageRelay?.OverrideFrom) {
		return mailbox.uiConfig.MessageRelay.OverrideFrom;
	}
	return props.message.From ? props.message.From.Address : "";
});

function releaseMessage() {
	if (releaseUnavailable.value) return;
	window.setTimeout(() => {
		if (!addresses.value.length || releaseUnavailable.value) {
			return false;
		}

		const data = {
			To: addresses.value,
		};

		post(resolve("/api/v1/message/" + props.message.ID + "/release"), data, () => {
			open.value = false;
			if (deleteAfterRelease.value) {
				emit("delete");
			}
		});
	}, 100);
}

function initTags() {
	if (releaseSelect.value) {
		Tags.init(releaseSelect.value);
	} else {
		Tags.init("#ReleaseModal select[multiple]");
	}
}

function show() {
	open.value = true;
	nextTick(() => {
		window.setTimeout(() => initTags(), 50);
	});
}

function openSettings(e) {
	e.preventDefault();
	mailbox.settingsDialogOpen = true;
}

defineExpose({ initTags, show });

watch(open, (v) => {
	if (v) {
		nextTick(() => {
			window.setTimeout(() => initTags(), 50);
		});
	}
});

onMounted(async () => {
	const a = [];
	for (const i in props.message.To) {
		a.push(props.message.To[i].Address);
	}
	for (const i in props.message.Cc) {
		a.push(props.message.Cc[i].Address);
	}
	for (const i in props.message.Bcc) {
		a.push(props.message.Bcc[i].Address);
	}

	allAddresses.value = JSON.parse(JSON.stringify([...new Map(a.map((ad) => [ad.toLowerCase(), ad])).values()]));

	const defaultAddr = mailbox.defaultReleaseAddresses;
	for (const i in defaultAddr) {
		if (!allAddresses.value.includes(defaultAddr[i])) {
			allAddresses.value.push(defaultAddr[i]);
		}
	}

	if (defaultAddr.length === 0) {
		addresses.value = allAddresses.value;
	} else {
		addresses.value = defaultAddr;
	}

	await nextTick();
	initTags();
});
</script>

<template>
	<Dialog v-model:open="open">
		<DialogContent id="ReleaseModal" class="sm:max-w-2xl" :class="{ show: open }" :close-label="translate('Close')">
			<template v-if="message">
				<DialogHeader>
					<DialogTitle id="ReleaseModalLabel">Release email</DialogTitle>
					<DialogDescription> Send this message to one or more addresses specified below. </DialogDescription>
				</DialogHeader>

				<div class="grid max-h-[min(70vh,36rem)] gap-4 overflow-y-auto pe-1">
					<Alert
						v-if="releaseUnavailable"
						class="border-amber-500/40 bg-amber-500/10 text-foreground"
						role="alert"
					>
						<AlertDescription>
							{{
								translate(
									"Release is unavailable because the configured relay cannot guarantee this message's requested delivery settings.",
								)
							}}
						</AlertDescription>
					</Alert>

					<div class="grid gap-1.5 sm:grid-cols-[6rem_1fr] sm:items-center">
						<Label class="text-muted-foreground">From</Label>
						<Input type="text" aria-label="From address" readonly :model-value="fromAddress" />
					</div>

					<div class="grid gap-1.5 sm:grid-cols-[6rem_1fr] sm:items-center">
						<Label class="text-muted-foreground">Subject</Label>
						<Input type="text" aria-label="Subject" readonly :model-value="message.Subject" />
					</div>

					<div class="grid gap-1.5 sm:grid-cols-[6rem_1fr] sm:items-start">
						<Label class="pt-2 text-muted-foreground">Send to</Label>
						<div class="min-w-0">
							<select
								ref="releaseSelect"
								v-model="addresses"
								class="form-select tag-selector w-full"
								multiple
								data-allow-new="true"
								data-clear-end="true"
								data-allow-clear="true"
								data-placeholder="Enter email addresses..."
								data-add-on-blur="true"
								data-badge-style="primary"
								data-regex='^(([^<>()[\]\\.,;:\s@"]+(\.[^<>()[\]\\.,;:\s@"]+)*)|.(".+"))@((\[[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\])|(([a-zA-Z\-0-9]+\.)+[a-zA-Z]{2,}))$'
								data-separator="|,|"
							>
								<option value="">Enter email addresses...</option>
								<option v-for="t in allAddresses" :key="'address+' + t" :value="t">{{ t }}</option>
							</select>
							<div class="invalid-feedback">Invalid email address</div>
							<p class="mt-1.5 text-xs text-muted-foreground">
								Default release addresses can be configured in
								<a
									href="#"
									class="inline-flex items-center gap-1 text-foreground underline-offset-2 hover:underline"
									@click="openSettings"
								>
									<i class="bi bi-gear-fill" aria-hidden="true"></i>
									Settings
								</a>
								.
							</p>
						</div>
					</div>

					<div class="flex items-center gap-3 sm:ps-[6.5rem]">
						<Switch id="DeleteAfterRelease" v-model="deleteAfterRelease" />
						<Label for="DeleteAfterRelease" class="font-normal">Delete the message after release</Label>
					</div>

					<div class="space-y-2 border-t border-border pt-3">
						<h6 class="text-sm font-semibold tracking-tight">Notes</h6>
						<ul class="list-disc space-y-1.5 ps-5 text-xs text-muted-foreground">
							<li v-if="mailbox.uiConfig.MessageRelay.AllowedRecipients !== ''">
								A recipient <b class="text-foreground">allowlist</b> has been configured. Any mail
								address not matching the following will be rejected:
								<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground">{{
									mailbox.uiConfig.MessageRelay.AllowedRecipients
								}}</code>
							</li>
							<li v-if="mailbox.uiConfig.MessageRelay.BlockedRecipients !== ''">
								A recipient <b class="text-foreground">blocklist</b> has been configured. Any mail
								address matching the following will be rejected:
								<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground">{{
									mailbox.uiConfig.MessageRelay.BlockedRecipients
								}}</code>
							</li>
							<li v-if="!mailbox.uiConfig.MessageRelay.PreserveMessageIDs">
								For testing purposes, a new unique
								<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground"
									>Message-ID</code
								>
								will be generated on send.
							</li>
							<li v-if="mailbox.uiConfig.MessageRelay.OverrideFrom !== ''">
								The
								<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground"
									>From</code
								>
								email address has been overridden by the relay configuration to
								<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground">{{
									mailbox.uiConfig.MessageRelay.OverrideFrom
								}}</code
								>.
							</li>
							<li>
								SMTP delivery failures will bounce back to
								<code
									v-if="mailbox.uiConfig.MessageRelay.ReturnPath !== ''"
									class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground"
								>
									{{ mailbox.uiConfig.MessageRelay.ReturnPath }}
								</code>
								<code
									v-else-if="mailbox.uiConfig.MessageRelay.OverrideFrom !== ''"
									class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground"
								>
									{{ mailbox.uiConfig.MessageRelay.OverrideFrom }}
								</code>
								<code
									v-else
									class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground"
									>{{ message.ReturnPath }}</code
								>.
							</li>
						</ul>
					</div>
				</div>

				<DialogFooter>
					<Button type="button" variant="outline" @click="open = false">Cancel</Button>
					<Button type="button" :disabled="!addresses.length || releaseUnavailable" @click="releaseMessage">
						Release
					</Button>
				</DialogFooter>
			</template>
		</DialogContent>
	</Dialog>

	<AjaxLoader :loading="loading" />
</template>
