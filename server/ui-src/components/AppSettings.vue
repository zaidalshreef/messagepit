<script setup>
import { computed, ref, watch, onMounted, nextTick } from "vue";
import Tags from "bootstrap5-tags";
import timezones from "timezones-list";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { setThemePreference, themePreference } from "../stores/theme";
import { t as translate } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

const { get, put, resolve } = useCommon();

const theme = computed({ get: () => themePreference.value, set: setThemePreference });
const chaosConfig = ref(false);
const chaosUpdated = ref(false);
const defaultReleaseAddressesOptions = ref(mailbox.defaultReleaseAddresses.slice());
const settingsTab = ref("ui");

const settingsOpen = computed({
	get: () => mailbox.settingsDialogOpen,
	set: (v) => {
		mailbox.settingsDialogOpen = v;
	},
});

const relayEnabled = computed(() => !!(mailbox.uiConfig.MessageRelay && mailbox.uiConfig.MessageRelay.Enabled));

watch(
	chaosConfig,
	() => {
		chaosUpdated.value = true;
	},
	{ deep: true },
);

watch(
	() => mailbox.skipConfirmations,
	(v) => {
		if (v) {
			localStorage.setItem("skip-confirmations", "true");
		} else {
			localStorage.removeItem("skip-confirmations");
		}
	},
);

watch(settingsOpen, (open) => {
	if (!open) return;
	nextTick(() => {
		window.setTimeout(() => {
			Tags.init("select.tz");
			Tags.init("select.default-release-addresses");
		}, 100);
	});
});

watch(settingsTab, (tab) => {
	if (tab === "chaos") {
		loadChaos();
	}
	if (tab === "relay") {
		nextTick(() => {
			window.setTimeout(() => Tags.init("select.default-release-addresses"), 50);
		});
	}
});

function loadChaos() {
	get(resolve("/api/v1/chaos"), null, (response) => {
		chaosConfig.value = response.data;
		nextTick(() => {
			chaosUpdated.value = false;
		});
	});
}

function saveChaos() {
	put(resolve("/api/v1/chaos"), chaosConfig.value, (response) => {
		chaosConfig.value = response.data;
		nextTick(() => {
			chaosUpdated.value = false;
		});
	});
}

onMounted(() => {
	mailbox.skipConfirmations = !!localStorage.getItem("skip-confirmations");
});
</script>

<template>
	<Dialog v-model:open="settingsOpen">
		<DialogContent
			id="SettingsModal"
			class="flex max-h-[min(90vh,44rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
			:class="{ show: settingsOpen }"
			:close-label="translate('Close')"
			data-settings-locale="body-localized"
		>
			<DialogHeader class="border-b border-border px-6 py-4" data-settings-locale="body-localized">
				<DialogTitle
					id="SettingsModalLabel"
					class="text-base font-semibold tracking-tight"
					data-settings-locale="body-localized"
				>
					{{ translate("MIM DevLab settings") }}
				</DialogTitle>
			</DialogHeader>

			<div class="min-h-0 flex-1 overflow-y-auto px-6 py-4">
				<Tabs v-model="settingsTab" class="gap-4">
					<TabsList
						id="myTab"
						class="h-auto w-full flex-wrap justify-start gap-1 bg-transparent p-0"
						role="tablist"
					>
						<TabsTrigger
							id="ui-tab"
							value="ui"
							class="rounded-md border border-transparent data-[state=active]:border-border data-[state=active]:bg-muted"
							data-settings-locale="body-localized"
						>
							{{ translate("Web UI") }}
						</TabsTrigger>
						<TabsTrigger
							v-if="relayEnabled"
							id="relay-tab"
							value="relay"
							class="rounded-md border border-transparent data-[state=active]:border-border data-[state=active]:bg-muted"
							data-settings-locale="body-localized"
						>
							{{ translate("Message release") }}
						</TabsTrigger>
						<TabsTrigger
							v-if="mailbox.uiConfig.ChaosEnabled"
							id="chaos-tab"
							value="chaos"
							class="rounded-md border border-transparent data-[state=active]:border-border data-[state=active]:bg-muted"
							data-settings-locale="body-localized"
						>
							{{ translate("Chaos") }}
						</TabsTrigger>
					</TabsList>

					<TabsContent
						id="ui-tab-pane"
						value="ui"
						class="mt-0 outline-none"
						data-settings-locale="body-localized"
					>
						<div class="grid gap-4">
							<div class="grid gap-1.5">
								<Label for="theme">{{ translate("MIM DevLab theme") }}</Label>
								<select id="theme" v-model="theme" :class="selectClass">
									<option value="auto">{{ translate("Auto (detect from browser)") }}</option>
									<option value="light">{{ translate("Light theme") }}</option>
									<option value="dark">{{ translate("Dark theme") }}</option>
								</select>
							</div>
							<div class="grid gap-1.5">
								<Label for="timezone">{{ translate("Timezone (for date searches)") }}</Label>
								<select
									id="timezone"
									v-model="mailbox.timeZone"
									:class="selectClass"
									class="tz"
									data-allow-same="true"
									data-timezone-list="en-pending"
								>
									<option disabled hidden value="">
										{{ translate("Select a timezone...") }}
									</option>
									<option
										v-for="tz in timezones"
										:key="tz"
										:value="tz.tzCode"
										lang="en"
										dir="ltr"
										data-settings-locale="en-pending"
										data-timezone-option="en-pending"
									>
										{{ tz.label }}
									</option>
								</select>
							</div>
							<div class="grid gap-3 rounded-lg border border-border bg-muted/30 p-4">
								<div class="flex items-center gap-3">
									<Switch id="tagColors" v-model="mailbox.showTagColors" />
									<Label for="tagColors" class="font-normal">{{
										translate("Use auto-generated tag colors")
									}}</Label>
								</div>
								<div class="flex items-center gap-3">
									<Switch id="htmlCheck" v-model="mailbox.showHTMLCheck" />
									<Label for="htmlCheck" class="font-normal">{{
										translate("Show HTML check message tab")
									}}</Label>
								</div>
								<div class="flex items-center gap-3">
									<Switch id="linkCheck" v-model="mailbox.showLinkCheck" />
									<Label for="linkCheck" class="font-normal">{{
										translate("Show link check message tab")
									}}</Label>
								</div>
								<div v-if="mailbox.uiConfig.SpamAssassin" class="flex items-center gap-3">
									<Switch id="spamCheck" v-model="mailbox.showSpamCheck" />
									<Label for="spamCheck" class="font-normal">{{
										translate("Show spam check message tab")
									}}</Label>
								</div>
								<div class="flex items-center gap-3">
									<Switch id="skip-confirmations" v-model="mailbox.skipConfirmations" />
									<Label for="skip-confirmations" class="font-normal">
										<template v-if="!mailbox.uiConfig.HideDeleteAllButton">
											{{ translate("Skip Delete all & Mark all read confirmation dialogs") }}
										</template>
										<template v-else>
											{{ translate("Skip Mark all read confirmation dialogs") }}
										</template>
									</Label>
								</div>
							</div>
						</div>
					</TabsContent>

					<TabsContent
						v-if="relayEnabled"
						id="relay-tab-pane"
						value="relay"
						class="mt-0 outline-none"
						data-settings-locale="body-localized"
					>
						<div class="grid gap-1.5">
							<Label>{{ translate("Default release address(es)") }}</Label>
							<p class="text-xs text-muted-foreground">
								{{
									translate(
										'You can designate the default "send to" addresses here, which will automatically populate the field in the message release dialog. This setting applies only to your browser. If this field is left empty, it will revert to the original recipients of the message.',
									)
								}}
							</p>
							<select
								v-model="mailbox.defaultReleaseAddresses"
								class="tag-selector default-release-addresses hidden"
								multiple
								data-allow-new="true"
								data-clear-end="true"
								data-allow-clear="true"
								:data-placeholder="translate('Enter email addresses...')"
								data-add-on-blur="true"
								data-badge-style="primary"
								data-regex='^(([^<>()[\]\\.,;:\s@"]+(\.[^<>()[\]\\.,;:\s@"]+)*)|.(".+"))@((\[[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\])|(([a-zA-Z\-0-9]+\.)+[a-zA-Z]{2,}))$'
								data-separator="|,|"
							>
								<option value="">{{ translate("Enter email addresses...") }}</option>
								<option v-for="t in defaultReleaseAddressesOptions" :key="'address+' + t" :value="t">
									{{ t }}
								</option>
							</select>
							<div class="invalid-feedback">{{ translate("Invalid email address") }}</div>
						</div>
					</TabsContent>

					<TabsContent
						v-if="mailbox.uiConfig.ChaosEnabled"
						id="chaos-tab-pane"
						value="chaos"
						class="mt-0 outline-none"
						data-settings-locale="body-localized"
					>
						<p class="mb-3 text-sm text-muted-foreground">
							{{
								translate(
									"Simulate random SMTP failures and response codes to test application recovery.",
								)
							}}
						</p>

						<ul class="mb-0 grid list-disc gap-1 ps-5 text-sm text-muted-foreground">
							<li>
								<code class="text-foreground">{{ translate("Response code") }}</code>
								{{
									translate(
										"is the SMTP error code returned by the server if this error is triggered. Error codes must range between 400 and 599.",
									)
								}}
							</li>
							<li>
								<code class="text-foreground">{{ translate("Error probability") }}</code>
								{{
									translate(
										"is the % chance that the error will occur per message delivery, where 0(%) is disabled and 100(%) will always trigger. A probability of 50 will trigger on approximately 50% of messages received.",
									)
								}}
							</li>
						</ul>

						<template v-if="chaosConfig">
							<div
								class="my-4 grid gap-4 rounded-lg border border-border bg-muted/30 p-4"
								:class="chaosUpdated ? '[&_input:invalid]:border-destructive' : ''"
							>
								<div class="grid gap-2">
									<div class="grid gap-1">
										<p class="text-sm font-medium">
											{{ translate("Trigger:") }} <code>Sender</code>
										</p>
										<p class="text-xs text-muted-foreground">
											{{
												translate(
													"Trigger an error response based on the sender (From / Sender).",
												)
											}}
										</p>
									</div>
									<div class="grid gap-4 sm:grid-cols-2">
										<div class="grid gap-1.5">
											<Label for="chaos-sender-code">{{ translate("Response code") }}</Label>
											<Input
												id="chaos-sender-code"
												v-model.number="chaosConfig.Sender.ErrorCode"
												type="number"
												min="400"
												max="599"
												required
											/>
										</div>
										<div class="grid gap-1.5">
											<Label for="chaos-sender-probability">
												{{
													translate("Error probability ({pct}%)", {
														pct: chaosConfig.Sender.Probability,
													})
												}}
											</Label>
											<input
												id="chaos-sender-probability"
												v-model.number="chaosConfig.Sender.Probability"
												type="range"
												class="h-8 w-full accent-[var(--primary)]"
												min="0"
												max="100"
											/>
										</div>
									</div>
								</div>
								<div class="grid gap-2">
									<div class="grid gap-1">
										<p class="text-sm font-medium">
											{{ translate("Trigger:") }} <code>Recipient</code>
										</p>
										<p class="text-xs text-muted-foreground">
											{{
												translate(
													"Trigger an error response based on the recipients (To, Cc, Bcc).",
												)
											}}
										</p>
									</div>
									<div class="grid gap-4 sm:grid-cols-2">
										<div class="grid gap-1.5">
											<Label for="chaos-recipient-code">{{ translate("Response code") }}</Label>
											<Input
												id="chaos-recipient-code"
												v-model.number="chaosConfig.Recipient.ErrorCode"
												type="number"
												min="400"
												max="599"
												required
											/>
										</div>
										<div class="grid gap-1.5">
											<Label for="chaos-recipient-probability">
												{{
													translate("Error probability ({pct}%)", {
														pct: chaosConfig.Recipient.Probability,
													})
												}}
											</Label>
											<input
												id="chaos-recipient-probability"
												v-model.number="chaosConfig.Recipient.Probability"
												type="range"
												class="h-8 w-full accent-[var(--primary)]"
												min="0"
												max="100"
											/>
										</div>
									</div>
								</div>
								<div class="grid gap-2">
									<div class="grid gap-1">
										<p class="text-sm font-medium">
											{{ translate("Trigger:") }} <code>Authentication</code>
										</p>
										<p class="text-xs text-muted-foreground">
											{{
												translate(
													"Trigger an authentication error response. Note that SMTP authentication must be configured too.",
												)
											}}
										</p>
									</div>
									<div class="grid gap-4 sm:grid-cols-2">
										<div class="grid gap-1.5">
											<Label for="chaos-authentication-code">{{
												translate("Response code")
											}}</Label>
											<Input
												id="chaos-authentication-code"
												v-model.number="chaosConfig.Authentication.ErrorCode"
												type="number"
												min="400"
												max="599"
												required
											/>
										</div>
										<div class="grid gap-1.5">
											<Label for="chaos-authentication-probability">
												{{
													translate("Error probability ({pct}%)", {
														pct: chaosConfig.Authentication.Probability,
													})
												}}
											</Label>
											<input
												id="chaos-authentication-probability"
												v-model.number="chaosConfig.Authentication.Probability"
												type="range"
												class="h-8 w-full accent-[var(--primary)]"
												min="0"
												max="100"
											/>
										</div>
									</div>
								</div>
							</div>

							<div v-if="chaosUpdated" class="mb-1 flex justify-center">
								<Button type="button" size="sm" @click="saveChaos">
									{{ translate("Update Chaos") }}
								</Button>
							</div>
						</template>
					</TabsContent>
				</Tabs>
			</div>

			<DialogFooter class="border-t border-border px-6 py-3" data-settings-locale="body-localized">
				<Button type="button" variant="outline" size="sm" @click="settingsOpen = false">
					{{ translate("Close") }}
				</Button>
			</DialogFooter>
		</DialogContent>
	</Dialog>
</template>
