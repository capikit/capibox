import type { HandleClientError } from '@sveltejs/kit/hooks';
import { lockTouchScroll } from '#lib/touch-lock.js';

// When the server was updated or restarted while this page was open, the
// code for the next screen may no longer exist. Reload once to pick up the
// current build instead of showing an error.
const chunkFailure = /dynamically imported module|Importing a module script failed|error loading dynamically imported/i;

export const handleError: HandleClientError = ({ error }) => {
	const message = error instanceof Error ? error.message : String(error);
	if (chunkFailure.test(message) && !sessionStorage.getItem('capibox.reloaded')) {
		sessionStorage.setItem('capibox.reloaded', '1');
		location.reload();
		return { message: 'reloading' };
	}
	return { message };
};

if (typeof document !== 'undefined') {
	// Safari ignores maximum-scale for pinch gestures: cancel page zoom by hand.
	const stop = (e: Event) => e.preventDefault();
	document.addEventListener('gesturestart', stop, { passive: false });
	document.addEventListener('gesturechange', stop, { passive: false });
	document.addEventListener(
		'touchmove',
		(e) => {
			if (e.touches.length > 1) e.preventDefault();
		},
		{ passive: false }
	);
	// A finger dragged over an open dialog scrolls the dialog, never the page
	// behind it (Safari on an iPhone lets it through otherwise).
	lockTouchScroll();
}
