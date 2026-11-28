// Restrained 3D tilt + brand glare for interactive cards.
// Fine pointers only; prefers-reduced-motion and touch keep the card flat.
const DEFAULT_MAX_DEGREES = 3;

export const vTilt = {
	mounted(el, binding) {
		const finePointer = window.matchMedia("(pointer: fine)");
		const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
		const max = typeof binding.value === "number" ? binding.value : DEFAULT_MAX_DEGREES;
		let rect = null;
		let frame = 0;

		const enabled = () => finePointer.matches && !reducedMotion.matches;

		function enter() {
			if (enabled()) rect = el.getBoundingClientRect();
		}

		function move(event) {
			if (!rect || !enabled()) return;
			const x = (event.clientX - rect.left) / rect.width;
			const y = (event.clientY - rect.top) / rect.height;
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(() => {
				el.style.setProperty("--tilt-x", `${((0.5 - y) * max * 2).toFixed(2)}deg`);
				el.style.setProperty("--tilt-y", `${((x - 0.5) * max * 2).toFixed(2)}deg`);
				el.style.setProperty("--glare-x", `${(x * 100).toFixed(1)}%`);
				el.style.setProperty("--glare-y", `${(y * 100).toFixed(1)}%`);
				el.style.setProperty("--glare-opacity", "1");
			});
		}

		function leave() {
			cancelAnimationFrame(frame);
			rect = null;
			el.style.setProperty("--tilt-x", "0deg");
			el.style.setProperty("--tilt-y", "0deg");
			el.style.setProperty("--glare-opacity", "0");
		}

		el.classList.add("mp-tilt");
		el.addEventListener("pointerenter", enter);
		el.addEventListener("pointermove", move);
		el.addEventListener("pointerleave", leave);
		el._mpTilt = { enter, move, leave };
	},
	unmounted(el) {
		const handlers = el._mpTilt;
		if (!handlers) return;
		el.removeEventListener("pointerenter", handlers.enter);
		el.removeEventListener("pointermove", handlers.move);
		el.removeEventListener("pointerleave", handlers.leave);
		delete el._mpTilt;
	},
};
