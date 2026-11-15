// Coalesce live-update signals without allowing an obsolete request to outlive its view.
export function createCoalescedRefresh(refresh) {
	let active = null;
	let pending = false;
	let disposed = false;

	async function drain() {
		if (active || disposed) return;
		while (pending && !disposed) {
			pending = false;
			const controller = new AbortController();
			active = controller;
			try {
				await refresh(controller.signal);
			} finally {
				active = null;
			}
		}
	}

	return {
		request() {
			if (disposed) return;
			pending = true;
			void drain();
		},
		cancel() {
			pending = false;
			active?.abort();
		},
		dispose() {
			disposed = true;
			pending = false;
			active?.abort();
		},
	};
}
