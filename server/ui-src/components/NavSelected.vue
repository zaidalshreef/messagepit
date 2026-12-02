<script setup>
import { CircleX, Eye, EyeOff, Trash2 } from "lucide-vue-next";
import AjaxLoader from "./AjaxLoader.vue";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { t } from "../stores/locale";

const emit = defineEmits(["loadMessages"]);

const { loading, del, put, resolve } = useCommon();

const navItemClass =
	"mp-press flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-foreground no-underline transition-[color,background-color,transform] duration-150 ease-out hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50";

function loadMessages() {
	emit("loadMessages");
}

function markSelectedRead() {
	if (!mailbox.selected.length) {
		return false;
	}
	put(resolve(`/api/v1/messages`), { Read: true, IDs: mailbox.selected }, () => {
		window.scrollInPlace = true;
		loadMessages();
	});
}

function isSelected(id) {
	return mailbox.selected.indexOf(id) !== -1;
}

function markSelectedUnread() {
	if (!mailbox.selected.length) {
		return false;
	}
	put(resolve(`/api/v1/messages`), { Read: false, IDs: mailbox.selected }, () => {
		window.scrollInPlace = true;
		loadMessages();
	});
}

function deleteMessages() {
	const ids = JSON.parse(JSON.stringify(mailbox.selected));
	if (!ids.length) {
		return false;
	}

	del(resolve(`/api/v1/messages`), { IDs: ids }, () => {
		window.scrollInPlace = true;
		loadMessages();
	});
}

function selectedHasUnread() {
	if (!mailbox.selected.length) {
		return false;
	}
	for (const i in mailbox.messages) {
		if (isSelected(mailbox.messages[i].ID) && !mailbox.messages[i].Read) {
			return true;
		}
	}
	return false;
}

function selectedHasRead() {
	if (!mailbox.selected.length) {
		return false;
	}
	for (const i in mailbox.messages) {
		if (isSelected(mailbox.messages[i].ID) && mailbox.messages[i].Read) {
			return true;
		}
	}
	return false;
}
</script>

<template>
	<template v-if="mailbox.selected.length">
		<button type="button" :class="navItemClass" :disabled="!selectedHasUnread()" @click="markSelectedRead">
			<Eye class="size-4 shrink-0" aria-hidden="true" />
			{{ t("Mark read") }}
		</button>
		<button type="button" :class="navItemClass" :disabled="!selectedHasRead()" @click="markSelectedUnread">
			<EyeOff class="size-4 shrink-0" aria-hidden="true" />
			{{ t("Mark unread") }}
		</button>
		<button type="button" :class="navItemClass" @click="deleteMessages()">
			<Trash2 class="size-4 shrink-0 text-destructive" aria-hidden="true" />
			{{ t("Delete selected") }}
		</button>
		<button type="button" :class="navItemClass" @click="mailbox.selected = []">
			<CircleX class="size-4 shrink-0" aria-hidden="true" />
			{{ t("Cancel selection") }}
		</button>
	</template>

	<AjaxLoader :loading="loading" />
</template>
