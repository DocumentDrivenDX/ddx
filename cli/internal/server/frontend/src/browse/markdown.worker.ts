import { parseMarkdownForSanitizer } from './markdown';

self.addEventListener('message', (event: MessageEvent<string>) => {
	self.postMessage(parseMarkdownForSanitizer(event.data));
});
