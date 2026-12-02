<script setup>
import { ref } from "vue";
import { CalendarDays, Clipboard, Eye, EyeOff, SquareCheck } from "lucide-vue-next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { mailbox } from "../../stores/mailbox";
import { useCommon } from "../../composables/useCommon";
import ICAL from "ical.js";
import dayjs from "dayjs";

const props = defineProps({
	message: {
		type: Object,
		required: true,
	},
	attachments: {
		type: Object,
		required: true,
	},
});

const {
	get,
	resolve,
	getFileSize,
	isImage,
	attachmentIcon,
	copyToClipboardSupported,
	copiedText,
	copyToClipboard,
} = useCommon();

const ical = ref(false);
const icalOpen = ref(false);

function partHref(part) {
	return resolve("/api/v1/message/" + props.message.ID + "/part/" + part.PartID);
}

function partLabel(part) {
	return part.FileName !== "" ? part.FileName : "[ unknown ]" + part.ContentType;
}

function openAttachment(part, e) {
	const filename = part.FileName;
	const contentType = part.ContentType;
	const href = partHref(part);
	if (filename.match(/\.ics$/i) || contentType === "text/calendar") {
		e.preventDefault();

		get(href, null, (response) => {
			const comp = new ICAL.Component(ICAL.parse(response.data));
			const vevent = comp.getFirstSubcomponent("vevent");
			if (!vevent) {
				alert("Error parsing ICS file");
				return;
			}
			const event = new ICAL.Event(vevent);

			const summary = {};
			summary.link = href;
			summary.status = vevent.getFirstPropertyValue("status");
			summary.url = vevent.getFirstPropertyValue("url");
			summary.summary = event.summary;
			summary.description = event.description;
			summary.location = event.location;
			summary.start = dayjs(event.startDate).format("ddd, D MMM YYYY, h:mm a");
			summary.end = dayjs(event.endDate).format("ddd, D MMM YYYY, h:mm a");
			summary.isRecurring = event.isRecurring();
			summary.organizer = event.organizer ? event.organizer.replace(/^mailto:/, "") : false;
			summary.attendees = [];
			event.attendees.forEach((a) => {
				if (a.jCal[1].cn) {
					summary.attendees.push(a.jCal[1].cn);
				}
			});

			comp.getAllSubcomponents("vtimezone").forEach((vtimezone) => {
				summary.timezone = vtimezone.getFirstPropertyValue("tzid");
			});

			ical.value = summary;
			icalOpen.value = true;
		});
	}
}
</script>

<template>
	<section class="space-y-3 border-t border-border pt-4">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<h3 class="text-sm font-semibold tracking-tight text-foreground">Attachments</h3>
			<Button
				type="button"
				variant="outline"
				size="sm"
				@click="mailbox.showAttachmentDetails = !mailbox.showAttachmentDetails"
			>
				<EyeOff v-if="mailbox.showAttachmentDetails" class="size-4" aria-hidden="true" />
				<Eye v-else class="size-4" aria-hidden="true" />
				{{ mailbox.showAttachmentDetails ? "Hide" : "Show" }} attachment details
			</Button>
		</div>

		<ul
			class="grid gap-3"
			:class="mailbox.showAttachmentDetails ? 'grid-cols-1' : 'grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))]'"
		>
			<li
				v-for="part in attachments"
				:key="part.PartID"
				class="mp-card overflow-hidden text-card-foreground"
				:class="mailbox.showAttachmentDetails ? 'flex gap-4 p-3' : ''"
			>
				<a
					:href="partHref(part)"
					class="group relative block shrink-0 overflow-hidden bg-muted/40 outline-none focus-visible:ring-2 focus-visible:ring-ring"
					:class="mailbox.showAttachmentDetails ? 'size-24 rounded-md' : 'aspect-[5/4] w-full'"
					target="_blank"
					rel="noopener noreferrer"
					@click="openAttachment(part, $event)"
				>
					<img
						v-if="isImage(part)"
						:src="resolve('/api/v1/message/' + message.ID + '/part/' + part.PartID + '/thumb')"
						class="size-full object-cover transition-opacity duration-150 group-hover:opacity-90"
						alt=""
					/>
					<template v-else>
						<span class="flex size-full items-center justify-center text-muted-foreground">
							<component :is="attachmentIcon(part)" class="size-5" aria-hidden="true" />
						</span>
					</template>
					<span
						v-if="!mailbox.showAttachmentDetails"
						class="absolute inset-x-0 bottom-0 truncate bg-background/90 px-2 py-1.5 text-[0.7rem] leading-tight backdrop-blur-sm"
					>
						{{ partLabel(part) }}
					</span>
					<Badge
						v-if="!mailbox.showAttachmentDetails"
						variant="secondary"
						class="absolute start-1.5 top-1.5 px-1.5 py-0 font-normal"
					>
						{{ getFileSize(part.Size) }}
					</Badge>
				</a>

				<div v-if="mailbox.showAttachmentDetails" class="min-w-0 flex-1 space-y-1.5 text-sm">
					<div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
						<a
							:href="partHref(part)"
							class="font-medium text-foreground underline-offset-2 hover:underline"
							@click="openAttachment(part, $event)"
						>
							{{ partLabel(part) }}
						</a>
						<span class="text-xs text-muted-foreground">({{ getFileSize(part.Size) }})</span>
					</div>
					<p class="m-0 text-xs text-muted-foreground">
						<span class="font-medium text-foreground">Disposition</span>: {{ part.ContentDisposition }}
					</p>
					<p class="m-0 text-xs text-muted-foreground">
						<span class="font-medium text-foreground">Content type</span>:
						<code class="rounded bg-muted px-1 py-0.5 font-mono text-[0.7rem] text-foreground">{{
							part.ContentType
						}}</code>
					</p>
					<p
						v-for="algo in ['MD5', 'SHA1', 'SHA256']"
						:key="algo + part.PartID"
						class="m-0 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
					>
						<span class="font-medium text-foreground">{{ algo }}</span
						>:
						<button
							v-if="copyToClipboardSupported"
							type="button"
							class="inline-flex max-w-full items-center gap-1 truncate rounded-sm font-mono text-[0.7rem] text-foreground underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
							title="Click to copy to clipboard"
							@click="copyToClipboard(part.Checksums[algo], $event)"
						>
							{{ part.Checksums[algo] }}
							<Clipboard
								v-if="!copiedText[part.Checksums[algo]]"
								class="size-3.5 shrink-0"
								aria-hidden="true"
							/>
							<SquareCheck v-else class="size-3.5 shrink-0 text-primary" aria-hidden="true" />
						</button>
						<code v-else class="font-mono text-[0.7rem] text-foreground">{{ part.Checksums[algo] }}</code>
					</p>
				</div>
			</li>
		</ul>
	</section>

	<Dialog v-model:open="icalOpen">
		<DialogContent class="sm:max-w-lg" close-label="Close">
			<DialogHeader>
				<DialogTitle class="flex items-center gap-2">
					<CalendarDays class="size-4" aria-hidden="true" />
					iCalendar summary
				</DialogTitle>
			</DialogHeader>
			<div v-if="ical" class="max-h-[min(70vh,28rem)] overflow-y-auto pe-1">
				<Table>
					<TableHeader class="sr-only">
						<TableRow>
							<TableHead>Field</TableHead>
							<TableHead>Value</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						<TableRow v-if="ical.summary">
							<TableCell class="w-28 font-medium">Summary</TableCell>
							<TableCell>{{ ical.summary }}</TableCell>
						</TableRow>
						<TableRow v-if="ical.description">
							<TableCell class="w-28 font-medium">Description</TableCell>
							<TableCell class="whitespace-pre-wrap">{{ ical.description }}</TableCell>
						</TableRow>
						<TableRow>
							<TableCell class="w-28 font-medium">When</TableCell>
							<TableCell>
								{{ ical.start }} &mdash; {{ ical.end }}
								<span v-if="ical.isRecurring" class="text-muted-foreground"> (recurring)</span>
							</TableCell>
						</TableRow>
						<TableRow v-if="ical.status">
							<TableCell class="w-28 font-medium">Status</TableCell>
							<TableCell>{{ ical.status }}</TableCell>
						</TableRow>
						<TableRow v-if="ical.location">
							<TableCell class="w-28 font-medium">Location</TableCell>
							<TableCell>{{ ical.location }}</TableCell>
						</TableRow>
						<TableRow v-if="ical.url">
							<TableCell class="w-28 font-medium">URL</TableCell>
							<TableCell>
								<a
									:href="ical.url"
									target="_blank"
									rel="noopener noreferrer"
									class="break-all underline-offset-2 hover:underline"
									>{{ ical.url }}</a
								>
							</TableCell>
						</TableRow>
						<TableRow v-if="ical.organizer">
							<TableCell class="w-28 font-medium">Organizer</TableCell>
							<TableCell>{{ ical.organizer }}</TableCell>
						</TableRow>
						<TableRow v-if="ical.attendees.length">
							<TableCell class="w-28 font-medium">Attendees</TableCell>
							<TableCell>
								<span v-for="(a, i) in ical.attendees" :key="'attendee_' + i">
									<template v-if="i > 0">,</template>
									{{ a }}
								</span>
							</TableCell>
						</TableRow>
					</TableBody>
				</Table>
			</div>
			<DialogFooter>
				<Button type="button" variant="secondary" @click="icalOpen = false">Close</Button>
				<Button v-if="ical" as-child>
					<a :href="ical.link" target="_blank" rel="noopener noreferrer">Download attachment</a>
				</Button>
			</DialogFooter>
		</DialogContent>
	</Dialog>
</template>
