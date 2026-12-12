import { marked } from 'marked';

self.addEventListener('message', (event: MessageEvent<string>) => {
	let html: string | null;
	try {
		html = marked.parse(event.data, { async: false });
	} catch {
		html = null;
	}
	self.postMessage(html);
});
