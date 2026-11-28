<script setup>
import { computed, ref, watch } from "vue";
import { mailbox } from "../stores/mailbox";
import { useCommon } from "../composables/useCommon";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";

const { del, put, resolve } = useCommon();

const editableTags = ref([]);
const tagToDelete = ref(false);

const editTagsOpen = computed({
	get: () => mailbox.editTagsDialogOpen,
	set: (v) => {
		mailbox.editTagsDialogOpen = v;
	},
});

watch(
	() => mailbox.tags,
	(tags) => {
		editableTags.value = [];
		tags.forEach((t) => {
			editableTags.value.push({ before: t, after: t });
		});
	},
	{ deep: true },
);

function validTag(t) {
	if (!t.after.match(/^([a-zA-Z0-9\- ._@]){1,100}$/)) {
		return false;
	}

	const lower = t.after.toLowerCase();
	for (let x = 0; x < editableTags.value.length; x++) {
		if (editableTags.value[x].before !== t.before && lower === editableTags.value[x].before.toLowerCase()) {
			return false;
		}
	}

	return true;
}

function renameTag(t) {
	if (!validTag(t) || t.before === t.after) {
		return;
	}

	put(resolve(`/api/v1/tags/` + encodeURI(t.before)), { Name: t.after }, () => {
		// the API triggers a reload via websockets
	});
}

function deleteTag() {
	del(resolve(`/api/v1/tags/` + encodeURI(tagToDelete.value.before)), null, () => {
		// the API triggers a reload via websockets
		tagToDelete.value = false;
	});
}

function resetTagEdit(t) {
	for (let x = 0; x < editableTags.value.length; x++) {
		if (editableTags.value[x].before !== t.before && editableTags.value[x].before !== editableTags.value[x].after) {
			editableTags.value[x].after = editableTags.value[x].before;
		}
	}
}
</script>

<template>
	<Dialog v-model:open="editTagsOpen">
		<DialogContent id="EditTagsModal" class="sm:max-w-lg" :class="{ show: editTagsOpen }" close-label="Close">
			<DialogHeader>
				<DialogTitle id="EditTagsModalLabel">Edit tags</DialogTitle>
			</DialogHeader>
			<div class="grid max-h-[min(70vh,28rem)] gap-4 overflow-y-auto pe-1">
				<p class="m-0 text-sm text-muted-foreground">
					Renaming a tag will update the tag for all messages. Deleting a tag will only delete the tag itself,
					and not any messages which had the tag.
				</p>
				<div v-if="editableTags.length" class="grid gap-3 rounded-lg border border-border bg-muted/30 p-4">
					<div v-for="(t, i) in editableTags" :key="'tag_' + i" class="grid gap-1.5">
						<div class="flex items-center gap-2">
							<Input
								v-model.trim="t.after"
								type="text"
								class="min-w-0 flex-1"
								:class="!validTag(t) ? 'border-destructive focus-visible:ring-destructive/40' : ''"
								:aria-invalid="!validTag(t) ? 'true' : undefined"
								:aria-describedby="!validTag(t) ? `tag-invalid-${i}` : undefined"
								required
								@keydown.enter="renameTag(t)"
								@keydown.esc="t.after = t.before"
								@focus="resetTagEdit(t)"
							/>
							<Button v-if="t.before !== t.after" size="sm" @click="renameTag(t)">Save</Button>
							<Button
								v-else
								size="sm"
								:variant="tagToDelete.before === t.before ? 'destructive' : 'outline'"
								:class="
									tagToDelete.before === t.before ? '' : 'text-destructive hover:text-destructive'
								"
								@click="!tagToDelete ? (tagToDelete = t) : deleteTag()"
								@blur="tagToDelete = false"
							>
								<template v-if="tagToDelete === t">Confirm?</template>
								<template v-else>Delete</template>
							</Button>
						</div>
						<p v-if="!validTag(t)" :id="`tag-invalid-${i}`" class="text-xs text-destructive">
							Invalid tag name
						</p>
					</div>
				</div>
			</div>
			<DialogFooter>
				<Button type="button" variant="outline" size="sm" @click="editTagsOpen = false">Close</Button>
			</DialogFooter>
		</DialogContent>
	</Dialog>
</template>
