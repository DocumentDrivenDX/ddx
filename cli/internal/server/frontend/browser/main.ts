import { renderDocument } from '../src/browse/sanitize';

const status = document.querySelector<HTMLParagraphElement>('#status')!;
const sample = document.querySelector<HTMLElement>('#document')!;
const signInHint = 'Open a new link from the terminal to sign in.';
let sessionToken: string | undefined;
let exchange = 0;

async function signIn() {
	const fragment = location.hash;
	if (!fragment.startsWith('#t=')) return;

	const currentExchange = ++exchange;
	history.replaceState(history.state, '', location.pathname + location.search);
	try {
		const response = await fetch('/session', {
			method: 'POST',
			headers: { Authorization: 'Bearer ' + fragment.slice(3) },
			credentials: 'omit'
		});
		if (response.ok) {
			const { token } = await response.json();
			if (currentExchange === exchange && typeof token === 'string' && token) {
				sessionToken = token;
			}
		}
	} catch {
		// The sample remains available if the listener has stopped.
	}
	if (currentExchange === exchange) {
		status.textContent = sessionToken ? 'Signed in.' : signInHint;
	}
}

void renderDocument(window, '## Sample document\n\nRead **Markdown** in the browser.', {
	document: () => null,
	image: () => null
}).then((fragment) => sample.replaceChildren(fragment));
status.textContent = signInHint;
window.addEventListener('hashchange', () => void signIn());
void signIn();
