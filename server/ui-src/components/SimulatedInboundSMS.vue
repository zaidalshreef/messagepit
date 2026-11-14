<script setup>
import { computed, onBeforeUnmount, ref } from "vue";
import axios from "axios";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const props = defineProps({ environment: { type: String, required: true } });
const emit = defineEmits(["queued"]);
const { resolve } = useCommon();
const from = ref("");
const to = ref("");
const body = ref("");
const media = ref([]);
let nextMediaId = 0;
const account = ref("AC00000000000000000000000000000000");
const destination = ref("");
const pending = ref(false);
const message = ref("");
const messageError = ref(false);
const bodyLength = computed(() => Array.from(body.value).length);
let controller = null;

function addMedia() {
	media.value.push({ id: nextMediaId++, url: "", contentType: "" });
}

async function submit() {
	if (pending.value || bodyLength.value > 1600 || (!body.value.trim() && media.value.length === 0)) return;
	controller = new AbortController();
	const current = controller;
	pending.value = true;
	message.value = "";
	messageError.value = false;
	try {
		const response = await axios.post(
			resolve(`/api/v1/environments/${encodeURIComponent(props.environment)}/sms/incoming`),
			{
				from: from.value,
				to: to.value,
				body: body.value,
				media: media.value.map((item) => ({ url: item.url, content_type: item.contentType })),
				account_id: account.value,
				callback_url: destination.value,
			},
			{ signal: current.signal },
		);
		if (current.signal.aborted) return;
		if (typeof response.data?.id !== "string" || !response.data.id) throw new Error("invalid response");
		body.value = "";
		media.value = [];
		message.value = "Simulation queued. Check callback activity for the receiver's response.";
		emit("queued", response.data.id);
	} catch (error) {
		if (current.signal.aborted) return;
		messageError.value = true;
		message.value =
			error.response?.status === 400
				? "Check the message details and try again."
				: error.response?.status === 403
					? "This receiver is not approved for incoming SMS in this environment."
					: error.response?.status === 503
						? "Incoming SMS simulation is unavailable. Check the receiver policy and try again."
						: "Could not confirm the simulation. Check the inbox before trying again.";
	} finally {
		if (!current.signal.aborted) pending.value = false;
	}
}

onBeforeUnmount(() => controller?.abort());
</script>

<template>
	<details class="border rounded p-3 mb-3">
		<summary class="fw-semibold">{{ t("Simulate incoming SMS") }}</summary>
		<p class="small text-muted mt-2 mb-3">
			{{ t("Send a simulated incoming message to an approved application receiver. No SMS is sent.") }}
		</p>
		<form class="row g-3" @submit.prevent="submit">
			<div class="col-md-6">
				<label class="form-label" for="incoming-sms-from">{{ t("Sender") }}</label>
				<input
					id="incoming-sms-from"
					v-model="from"
					class="form-control"
					dir="ltr"
					maxlength="256"
					required
					:disabled="pending"
				/>
			</div>
			<div class="col-md-6">
				<label class="form-label" for="incoming-sms-to">{{ t("Recipient") }}</label>
				<input
					id="incoming-sms-to"
					v-model="to"
					class="form-control"
					dir="ltr"
					maxlength="256"
					required
					:disabled="pending"
				/>
			</div>
			<div class="col-12">
				<label class="form-label" for="incoming-sms-body">{{ t("Message") }}</label>
				<textarea
					id="incoming-sms-body"
					v-model="body"
					class="form-control"
					dir="auto"
					rows="3"
					maxlength="3200"
					:required="media.length === 0"
					:disabled="pending"
					aria-describedby="incoming-sms-length"
				></textarea>
				<p
					id="incoming-sms-length"
					class="small mt-1 mb-0"
					:class="bodyLength > 1600 ? 'text-danger' : 'text-muted'"
				>
					{{ t("{count} of 1600 characters", { count: bodyLength }) }}
				</p>
			</div>
			<div class="col-12">
				<p class="small text-muted mb-2">
					{{ t("Media URLs are sent to the receiver. DevLab does not fetch or verify media.") }}
				</p>
				<fieldset v-for="(item, index) in media" :key="item.id" class="border rounded p-2 mb-2">
					<legend class="fs-6 float-none w-auto px-1">
						{{ t("Media {number}", { number: index + 1 }) }}
					</legend>
					<div class="row g-2 align-items-end">
						<div class="col-md-7">
							<label class="form-label" :for="`incoming-media-url-${item.id}`">{{
								t("Media URL")
							}}</label>
							<input
								:id="`incoming-media-url-${item.id}`"
								v-model="item.url"
								class="form-control"
								type="url"
								dir="ltr"
								maxlength="8192"
								required
								:disabled="pending"
								autocomplete="off"
							/>
						</div>
						<div class="col-md-3">
							<label class="form-label" :for="`incoming-media-type-${item.id}`">{{
								t("Content type")
							}}</label>
							<input
								:id="`incoming-media-type-${item.id}`"
								v-model="item.contentType"
								class="form-control"
								dir="ltr"
								maxlength="255"
								placeholder="image/jpeg"
								required
								:disabled="pending"
							/>
						</div>
						<div class="col-md-2">
							<button
								type="button"
								class="btn btn-outline-secondary btn-sm"
								:disabled="pending"
								:aria-label="t('Remove media {number}', { number: index + 1 })"
								@click="media.splice(index, 1)"
							>
								{{ t("Remove") }}
							</button>
						</div>
					</div>
				</fieldset>
				<button
					type="button"
					class="btn btn-outline-secondary btn-sm"
					:disabled="pending || media.length >= 10"
					@click="addMedia"
				>
					{{ t("Add media URL") }}
				</button>
			</div>
			<div class="col-md-6">
				<label class="form-label" for="incoming-sms-account">{{ t("Account ID") }}</label>
				<input
					id="incoming-sms-account"
					v-model="account"
					class="form-control"
					dir="ltr"
					maxlength="256"
					required
					:disabled="pending"
				/>
			</div>
			<div class="col-md-6">
				<label class="form-label" for="incoming-sms-url">{{ t("Approved receiver URL") }}</label>
				<input
					id="incoming-sms-url"
					v-model="destination"
					class="form-control"
					dir="ltr"
					type="url"
					maxlength="2048"
					required
					:disabled="pending"
					autocomplete="off"
				/>
			</div>
			<div class="col-12">
				<button
					class="btn btn-primary btn-sm"
					:disabled="pending || bodyLength > 1600 || (!body.trim() && media.length === 0)"
				>
					{{ t(pending ? "Queuing…" : "Queue simulation") }}
				</button>
				<p
					v-if="message"
					class="small mt-2 mb-0"
					:class="messageError ? 'text-danger' : 'text-muted'"
					role="status"
				>
					{{ t(message) }}
				</p>
			</div>
		</form>
	</details>
</template>
