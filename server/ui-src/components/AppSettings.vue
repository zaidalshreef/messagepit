<script setup>
import { computed, ref, watch, onMounted, nextTick } from "vue";
import Tags from "bootstrap5-tags";
import timezones from "timezones-list";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { setThemePreference, themePreference } from "../stores/theme";
import { t as translate } from "../stores/locale";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

const selectClass =
	"flex h-8 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] duration-150 ease-out focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50";

const { get, put, resolve } = useCommon();

const theme = computed({ get: () => themePreference.value, set: setThemePreference });
const chaosConfig = ref(false);
const chaosUpdated = ref(false);
const defaultReleaseAddressesOptions = ref(mailbox.defaultReleaseAddresses.slice());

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
	mailbox.skipConfirmations = localStorage.getItem("skip-confirmations");

	window.setTimeout(() => {
		Tags.init("select.tz");
		Tags.init("select.default-release-addresses");
	}, 500);
});
</script>

<template>
	<div
		id="SettingsModal"
		class="modal fade"
		tabindex="-1"
		aria-labelledby="SettingsModalLabel"
		aria-hidden="true"
		data-bs-keyboard="false"
	>
		<div class="modal-dialog modal-lg">
			<div class="modal-content" data-settings-locale="body-localized">
				<div class="modal-header" data-settings-locale="body-localized">
					<h5
						id="SettingsModalLabel"
						class="modal-title text-base font-semibold tracking-tight"
						data-settings-locale="body-localized"
					>
						{{ translate("MIM DevLab settings") }}
					</h5>
					<button
						type="button"
						class="btn-close"
						data-bs-dismiss="modal"
						:aria-label="translate('Close')"
					></button>
				</div>
				<div class="modal-body">
					<ul id="myTab" class="nav nav-tabs" role="tablist">
						<li class="nav-item" role="presentation">
							<button
								id="ui-tab"
								class="nav-link active"
								data-bs-toggle="tab"
								data-bs-target="#ui-tab-pane"
								type="button"
								role="tab"
								aria-controls="ui-tab-pane"
								aria-selected="true"
								data-settings-locale="body-localized"
							>
								{{ translate("Web UI") }}
							</button>
						</li>
						<li
							v-if="mailbox.uiConfig.MessageRelay && mailbox.uiConfig.MessageRelay.Enabled"
							class="nav-item"
							role="presentation"
						>
							<button
								id="relay-tab"
								class="nav-link"
								data-bs-toggle="tab"
								data-bs-target="#relay-tab-pane"
								type="button"
								role="tab"
								aria-controls="relay-tab-pane"
								aria-selected="false"
								data-settings-locale="body-localized"
							>
								{{ translate("Message release") }}
							</button>
						</li>
						<li v-if="mailbox.uiConfig.ChaosEnabled" class="nav-item" role="presentation">
							<button
								id="chaos-tab"
								class="nav-link"
								data-bs-toggle="tab"
								data-bs-target="#chaos-tab-pane"
								type="button"
								role="tab"
								aria-controls="chaos-tab-pane"
								aria-selected="false"
								data-settings-locale="body-localized"
								@click="loadChaos"
							>
								{{ translate("Chaos") }}
							</button>
						</li>
					</ul>

					<div class="tab-content">
						<div
							id="ui-tab-pane"
							class="tab-pane fade show active"
							role="tabpanel"
							aria-labelledby="ui-tab"
							tabindex="0"
							data-settings-locale="body-localized"
						>
							<div class="grid gap-4 py-4">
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
									<div class="flex items-center">
										<label class="flex items-center gap-2 text-sm" for="tagColors">
											<input
												id="tagColors"
												v-model="mailbox.showTagColors"
												class="size-4 rounded border-input accent-[var(--primary)]"
												type="checkbox"
												role="switch"
											/>
											{{ translate("Use auto-generated tag colors") }}
										</label>
									</div>
									<div class="flex items-center">
										<label class="flex items-center gap-2 text-sm" for="htmlCheck">
											<input
												id="htmlCheck"
												v-model="mailbox.showHTMLCheck"
												class="size-4 rounded border-input accent-[var(--primary)]"
												type="checkbox"
												role="switch"
											/>
											{{ translate("Show HTML check message tab") }}
										</label>
									</div>
									<div class="flex items-center">
										<label class="flex items-center gap-2 text-sm" for="linkCheck">
											<input
												id="linkCheck"
												v-model="mailbox.showLinkCheck"
												class="size-4 rounded border-input accent-[var(--primary)]"
												type="checkbox"
												role="switch"
											/>
											{{ translate("Show link check message tab") }}
										</label>
									</div>
									<div v-if="mailbox.uiConfig.SpamAssassin" class="flex items-center">
										<label class="flex items-center gap-2 text-sm" for="spamCheck">
											<input
												id="spamCheck"
												v-model="mailbox.showSpamCheck"
												class="size-4 rounded border-input accent-[var(--primary)]"
												type="checkbox"
												role="switch"
											/>
											{{ translate("Show spam check message tab") }}
										</label>
									</div>
									<div class="flex items-center">
										<label class="flex items-center gap-2 text-sm" for="skip-confirmations">
											<input
												id="skip-confirmations"
												v-model="mailbox.skipConfirmations"
												class="size-4 rounded border-input accent-[var(--primary)]"
												type="checkbox"
												role="switch"
											/>
											<template v-if="!mailbox.uiConfig.HideDeleteAllButton">
												{{ translate("Skip Delete all & Mark all read confirmation dialogs") }}
											</template>
											<template v-else>
												{{ translate("Skip Mark all read confirmation dialogs") }}
											</template>
										</label>
									</div>
								</div>
							</div>
						</div>

						<!-- Default relay addresses -->
						<div
							v-if="mailbox.uiConfig.MessageRelay && mailbox.uiConfig.MessageRelay.Enabled"
							id="relay-tab-pane"
							class="tab-pane fade"
							role="tabpanel"
							aria-labelledby="relay-tab"
							tabindex="0"
							data-settings-locale="body-localized"
						>
							<div class="grid gap-1.5 py-4">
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
									<!-- you need at least one option with the placeholder -->
									<option
										v-for="t in defaultReleaseAddressesOptions"
										:key="'address+' + t"
										:value="t"
									>
										{{ t }}
									</option>
								</select>
								<div class="invalid-feedback">{{ translate("Invalid email address") }}</div>
							</div>
						</div>

						<div
							v-if="mailbox.uiConfig.ChaosEnabled"
							id="chaos-tab-pane"
							class="tab-pane fade"
							role="tabpanel"
							aria-labelledby="chaos-tab"
							tabindex="0"
							data-settings-locale="body-localized"
						>
							<p class="my-3 text-sm">
								{{
									translate(
										"Simulate random SMTP failures and response codes to test application recovery.",
									)
								}}
							</p>

							<ul class="mb-0 grid list-disc gap-1 ps-5 text-sm">
								<li>
									<code>{{ translate("Response code") }}</code>
									{{
										translate(
											"is the SMTP error code returned by the server if this error is triggered. Error codes must range between 400 and 599.",
										)
									}}
								</li>
								<li>
									<code>{{ translate("Error probability") }}</code>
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
												<Label for="chaos-recipient-code">{{
													translate("Response code")
												}}</Label>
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

								<div v-if="chaosUpdated" class="mb-3 flex justify-center">
									<Button type="button" size="sm" @click="saveChaos">
										{{ translate("Update Chaos") }}
									</Button>
								</div>
							</template>
						</div>
					</div>
				</div>
				<div class="modal-footer" data-settings-locale="body-localized">
					<Button type="button" variant="outline" size="sm" data-bs-dismiss="modal">
						{{ translate("Close") }}
					</Button>
				</div>
			</div>
		</div>
	</div>
</template>
