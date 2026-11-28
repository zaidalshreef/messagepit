import { clsx } from "clsx";
import { twMerge } from "tailwind-merge";

/** shadcn-style class merger (ready for Tailwind + Mira components). */
export function cn(...inputs) {
	return twMerge(clsx(inputs));
}
