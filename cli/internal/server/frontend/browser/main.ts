import { renderDocument } from '../src/browse/sanitize';

const status = document.querySelector<HTMLParagraphElement>('#status')!;
const sample = document.querySelector<HTMLElement>('#document')!;
let sessionToken: string | undefined;

async function signIn() {
	const fragment = location.hash;
	if (fragment.startsWith('#t=')) {
		history.replaceState(history.state, '', location.pathname + location.search);
		try {
			const response = await fetch('/session', {
				method: 'POST',
				headers: { Authorization: 'Bearer ' + fragment.slice(3) },
				credentials: 'omit'
			});
			if (response.ok) {
				const { token } = await response.json();
				if (typeof token === 'string' && token) sessionToken = token;
			}
		} catch {
			// The sample remains available if the listener has stopped.
		}
	}
	status.textContent = sessionToken
		? 'Signed in.'
		: 'Open a new link from the terminal to sign in.';
}

sample.replaceChildren(
	renderDocument(window, '## Sample document\n\nRead **Markdown** in the browser.', {
		document: () => null,
		image: () => null
	})
);
void signIn();
