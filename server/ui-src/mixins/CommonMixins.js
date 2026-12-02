import axios from "axios";
import dayjs from "dayjs";
import ColorHash from "color-hash";
import {
	CalendarDays,
	FileArchive,
	FileAudio,
	FileCheck,
	FileDown,
	FileImage,
	FileSpreadsheet,
	FileText,
	FileType,
	FileVideo,
	Presentation,
} from "lucide-vue-next";
import { mailbox } from "../stores/mailbox";
import { limitOptions } from "../stores/pagination";

// Constrain to MIM Bright Blue hue family — DESIGN bans competing accents / arbitrary ColorHash hues.
const colorHash = new ColorHash({
	hue: { min: 165, max: 185 },
	lightness: [0.35, 0.45, 0.55],
	saturation: [0.22, 0.32, 0.42],
});

/* Common mixin functions used in apps */
export default {
	data() {
		return {
			loading: 0,
			tagColorCache: {},
			copiedText: {}, // used for clipboard copy feedback
		};
	},

	computed: {
		copyToClipboardSupported() {
			return !!navigator.clipboard;
		},
	},

	methods: {
		resolve(u) {
			return this.$router.resolve(u).href;
		},

		searchURI(s) {
			return this.resolve("/search") + "?q=" + encodeURIComponent(s);
		},

		getFileSize(bytes) {
			if (bytes === 0) {
				return "0B";
			}
			const i = Math.floor(Math.log(bytes) / Math.log(1024));
			return (bytes / Math.pow(1024, i)).toFixed(1) * 1 + " " + ["B", "kB", "MB", "GB", "TB"][i];
		},

		formatNumber(nr) {
			return new Intl.NumberFormat().format(nr);
		},

		messageDate(d) {
			return dayjs(d).format("ddd, D MMM YYYY, h:mm a");
		},

		secondsToRelative(d) {
			return dayjs().subtract(d, "seconds").fromNow();
		},

		tagEncodeURI(tag) {
			if (tag.match(/ /)) {
				tag = `"${tag}"`;
			}

			return encodeURIComponent(`tag:${tag}`);
		},

		getSearch() {
			if (!window.location.search) {
				return false;
			}

			const urlParams = new URLSearchParams(window.location.search);
			const q = urlParams.get("q")?.trim();
			if (!q) {
				return false;
			}

			return q;
		},

		getPaginationParams() {
			if (!window.location.search) {
				return null;
			}

			const urlParams = new URLSearchParams(window.location.search);
			const start = parseInt(urlParams.get("start")?.trim(), 10);
			const limit = parseInt(urlParams.get("limit")?.trim(), 10);
			return {
				start: Number.isInteger(start) && start >= 0 ? start : null,
				limit: limitOptions.includes(limit) ? limit : null,
			};
		},

		// close mobile navigation
		hideNav() {
			mailbox.mobileNavOpen = false;
		},

		/**
		 * Axios GET request
		 *
		 * @params string   url
		 * @params array    array parameters Object/array
		 * @params function callback function
		 * @params function error callback function
		 */
		get(url, values, callback, errorCallback, hideLoader) {
			if (!hideLoader) {
				this.loading++;
			}
			axios
				.get(url, { params: values })
				.then(callback)
				.catch((err) => {
					if (typeof errorCallback === "function") {
						return errorCallback(err);
					}

					this.handleError(err);
				})
				.then(() => {
					// always executed
					if (!hideLoader && this.loading > 0) {
						this.loading--;
					}
				});
		},

		/**
		 * Axios POST request
		 *
		 * @params string   url
		 * @params array    object/array values
		 * @params function callback function
		 */
		post(url, data, callback) {
			this.loading++;
			axios
				.post(url, data)
				.then(callback)
				.catch(this.handleError)
				.then(() => {
					// always executed
					if (this.loading > 0) {
						this.loading--;
					}
				});
		},

		/**
		 * Axios DELETE request (REST only)
		 *
		 * @params string   url
		 * @params array    object/array values
		 * @params function callback function
		 */
		delete(url, data, callback) {
			this.loading++;
			axios
				.delete(url, { data })
				.then(callback)
				.catch(this.handleError)
				.then(() => {
					// always executed
					if (this.loading > 0) {
						this.loading--;
					}
				});
		},

		/**
		 * Axios PUT request (REST only)
		 *
		 * @params string   url
		 * @params array    object/array values
		 * @params function callback function
		 */
		put(url, data, callback) {
			this.loading++;
			axios
				.put(url, data)
				.then(callback)
				.catch(this.handleError)
				.then(() => {
					// always executed
					if (this.loading > 0) {
						this.loading--;
					}
				});
		},

		// Ajax error message
		handleError(error) {
			// handle error
			if (error.response && error.response.data) {
				// The request was made and the server responded with a status code
				// that falls out of the range of 2xx
				if (error.response.data.Error) {
					alert(error.response.data.Error);
				} else {
					alert(error.response.data);
				}
			} else if (error.request) {
				// The request was made but no response was received
				alert("Error sending data to the server. Please try again.");
			} else {
				// Something happened in setting up the request that triggered an Error
				alert(error.message);
			}
		},

		allAttachments(message) {
			const a = [];
			for (const i in message.Attachments) {
				message.Attachments[i].ContentDisposition = "Attachment";
				a.push(message.Attachments[i]);
			}
			for (const i in message.OtherParts) {
				message.OtherParts[i].ContentDisposition = "Other";
				a.push(message.OtherParts[i]);
			}
			for (const i in message.Inline) {
				message.Inline[i].ContentDisposition = "Inline";
				a.push(message.Inline[i]);
			}

			return a.length ? a : false;
		},

		isImage(a) {
			return a.ContentType.match(/^image\//);
		},

		attachmentIcon(a) {
			const ext = a.FileName.split(".").pop().toLowerCase();

			if (a.ContentType.match(/^image\//)) {
				return FileImage;
			}
			if (a.ContentType.match(/\/pdf$/) || ext === "pdf") {
				return FileType;
			}
			if (["doc", "docx", "odt", "rtf"].includes(ext)) {
				return FileText;
			}
			if (["xls", "xlsx", "ods"].includes(ext)) {
				return FileSpreadsheet;
			}
			if (["ppt", "pptx", "key", "ppt", "odp"].includes(ext)) {
				return Presentation;
			}
			if (["zip", "tar", "rar", "bz2", "gz", "xz"].includes(ext)) {
				return FileArchive;
			}
			if (["ics"].includes(ext)) {
				return CalendarDays;
			}
			if (a.ContentType.match(/^audio\//)) {
				return FileAudio;
			}
			if (a.ContentType.match(/^video\//)) {
				return FileVideo;
			}
			if (a.ContentType.match(/\/calendar$/)) {
				return FileCheck;
			}
			if (a.ContentType.match(/^text\//) || ["txt", "sh", "log"].includes(ext)) {
				return FileText;
			}

			return FileDown;
		},

		// Returns a hex color based on a string.
		// Values are stored in an array for faster lookup / processing.
		colorHash(s) {
			if (this.tagColorCache[s] !== undefined) {
				return this.tagColorCache[s];
			}
			this.tagColorCache[s] = colorHash.hex(s);

			return this.tagColorCache[s];
		},

		// Copy to clipboard functionality
		copyToClipboard(text) {
			navigator.clipboard.writeText(text).then(
				() => {
					this.copiedText[text] = true;
					setTimeout(() => {
						delete this.copiedText[text];
					}, 2000);
				},
				() => {
					// failure
					alert("Failed to copy to clipboard");
				},
			);
		},
	},
};
