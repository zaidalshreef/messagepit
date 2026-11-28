<script setup>
import {
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogOverlay,
	AlertDialogPortal,
	AlertDialogRoot,
	AlertDialogTitle,
} from "reka-ui";
import { buttonVariants } from "@/components/ui/button";
import { t } from "../stores/locale";

const open = defineModel("open", { type: Boolean, default: false });

defineProps({
	title: { type: String, required: true },
	description: { type: String, required: true },
	confirmLabel: { type: String, default: "" },
	cancelLabel: { type: String, default: "" },
	confirmVariant: { type: String, default: "danger" },
});

const emit = defineEmits(["confirm"]);

function onConfirm() {
	emit("confirm");
}
</script>

<template>
	<AlertDialogRoot v-model:open="open">
		<AlertDialogPortal>
			<AlertDialogOverlay class="devlab-confirm-overlay" data-confirm-overlay="true" />
			<AlertDialogContent
				class="devlab-confirm-dialog rounded-lg border border-border bg-card p-4 text-card-foreground shadow-lg"
				data-confirm-dialog="true"
			>
				<AlertDialogTitle class="devlab-confirm-title text-base font-semibold tracking-tight">{{
					title
				}}</AlertDialogTitle>
				<AlertDialogDescription class="devlab-confirm-description text-muted-foreground mt-2 text-sm">{{
					description
				}}</AlertDialogDescription>
				<div class="devlab-confirm-actions mt-4 flex flex-wrap justify-end gap-2">
					<AlertDialogCancel
						:class="buttonVariants({ variant: 'outline', size: 'sm' })"
						data-confirm-cancel="true"
					>
						{{ cancelLabel || t("Cancel") }}
					</AlertDialogCancel>
					<AlertDialogAction
						:class="
							buttonVariants({
								variant: confirmVariant === 'danger' ? 'destructive' : 'default',
								size: 'sm',
							})
						"
						data-confirm-action="true"
						@click="onConfirm"
					>
						{{ confirmLabel || t("Delete record") }}
					</AlertDialogAction>
				</div>
			</AlertDialogContent>
		</AlertDialogPortal>
	</AlertDialogRoot>
</template>
