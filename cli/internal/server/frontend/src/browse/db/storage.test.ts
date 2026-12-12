import { expect, it, vi } from 'vitest';
import { openDocumentDatabase } from './schema';
import { CopyStorageError, readSavedCopy, writeSavedCopy } from './storage';

it('can reopen a complete saved PGlite archive in a new instance', async () => {
	const db = await openDocumentDatabase();
	let archive: Blob;
	try {
		await db.exec("CREATE TABLE archive_probe AS SELECT 'original' AS body");
		archive = await db.dumpDataDir('gzip');
		await db.exec("UPDATE archive_probe SET body = 'later'");
	} finally {
		await db.close();
	}

	const restored = await openDocumentDatabase(archive);
	try {
		expect((await restored.query('SELECT body FROM archive_probe')).rows).toEqual([
			{ body: 'original' }
		]);
	} finally {
		await restored.close();
	}
});

it('reports refused profile storage without exposing browser internals', async () => {
	vi.stubGlobal('indexedDB', {
		open() {
			throw new DOMException('internal implementation details', 'SecurityError');
		}
	});
	try {
		await expect(readSavedCopy()).rejects.toBeInstanceOf(CopyStorageError);
		await expect(
			writeSavedCopy({ format: 1, archive: new Blob(), revision: 'r1' })
		).rejects.toThrow('Could not access this browser profile’s document storage.');
	} finally {
		vi.unstubAllGlobals();
	}
});
