import type { Key } from './queries';

export function fullCopy(projects: string[], position = 'run.1.store') {
	const projectRows = projects.map((name) => ({
		name,
		revision: 'revision',
		dirty: false,
		scanned_at: '2026-12-12T00:00:00Z'
	}));
	const nodes = projects.map((name) => ({
		type: 'document',
		key: [name, 'doc'] as Key,
		fields: { title: name, path: 'docs/doc.md' }
	}));
	return {
		position,
		source: 'ddx',
		reset: true,
		projects: projectRows,
		nodes,
		content: nodes.map(({ key }) => ({
			key,
			frontmatter: '',
			body: '# Design\n\nReference for ' + key[0]
		})),
		failed_projects: [] as { name: string; reason: string }[],
		issues: [] as { project: string; path: string; kind: string; message: string }[],
		assets: [] as { project: string; path: string; data: string; documents: string[] }[],
		links: [] as {
			type: string;
			key: string[];
			source: (typeof nodes)[number];
			target: (typeof nodes)[number];
			fields: { origin: string; kind: string };
		}[]
	};
}
