import { expect, it } from 'vitest';
import { applySync } from './apply';
import { readDocument, searchDocuments } from './queries';
import { openDocumentDatabase, schema } from './schema';
import { encode, fullCopy } from './testdata';

it('finds case-insensitive literal substrings and links in both directions across projects', async () => {
	const db = await openDocumentDatabase();
	try {
		await db.exec(schema);
		const copy = fullCopy(['a', 'b']);
		copy.content[0].body = '# First\n\n## Input details\n\nSome LIKE symbols %_ in this paragraph.';
		copy.links.push({
			type: 'depends_on',
			key: ['a', 'link'],
			source: copy.nodes[0],
			target: copy.nodes[1],
			fields: { origin: 'links', kind: 'informed_by' }
		});
		await applySync(db, encode(copy));
		for (const query of ['LiKe', '%_']) {
			const actual = await searchDocuments(db, query);
			const independent = copy.content.filter((item) =>
				item.body.toLowerCase().includes(query.toLowerCase())
			);
			expect(actual.map((row) => row.key)).toEqual(independent.map((item) => item.key));
			expect(actual[0].heading).toBe('Input details');
			expect(actual[0].snippet).toContain('%_');
		}
		expect((await searchDocuments(db, 'input'))[0].heading).toBe('Input details');
		expect((await readDocument(db, ['a', 'doc']))?.relations).toMatchObject([
			{ key: ['b', 'doc'], direction: 'out', origin: 'links', kind: 'informed_by' }
		]);
		expect((await readDocument(db, ['b', 'doc']))?.relations).toMatchObject([
			{ key: ['a', 'doc'], direction: 'in' }
		]);
	} finally {
		await db.close();
	}
});
