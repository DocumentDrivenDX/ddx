import type { Transaction } from '@electric-sql/pglite';
import type { Key } from './queries';

const nodeType = ['ddx-doc-browser', 'docs', 'Document'];
type Cell = { kind: 'string'; text: string };
type Address = { type: string[]; key: Cell[] };
export type Node = Address & { version: string; values: { payload?: Cell } };
export type Link = Node & { source: Address; target: Address };
export type Item = { node: Node } | { link: Link };
export type Run = (tx: Transaction, operation: string, input?: unknown) => Promise<unknown>;

export type WeftModule = {
	default(): Promise<unknown>;
	compile_truss_copy_json(request: string): string;
	check_truss_copy_json(program: string, result: string): string;
};

export async function loadWeft(): Promise<Run> {
	// Installed only by an opt-in frontend build. Use an origin-relative
	// URL so the module and its WASM stay behind the existing static server.
	const url = new URL('/weft/weft_wasm.js', self.location.origin).href;
	const weft: WeftModule = await import(/* @vite-ignore */ url);
	await weft.default();
	return weftRunner(weft);
}

export function weftRunner(weft: WeftModule): Run {
	return async (tx, operation, input = {}) => {
		const request = { protocol: 'weft-copy/0.1', operation: 'copy.' + operation, input };
		const { program } = JSON.parse(weft.compile_truss_copy_json(JSON.stringify(request)));
		if (!program || program.format !== '2') throw new Error('Weft copy format 2 is required');
		const statements = [];
		for (const statement of program.statements) {
			const { rows, fields } = await tx.query(
				statement.sql,
				statement.params.map((param: { value: string }) => param.value),
				{ rowMode: 'array' }
			);
			if (fields.length !== statement.columns) throw new Error('Invalid Weft column count');
			statements.push({ rows });
		}
		const result = JSON.parse(
			weft.check_truss_copy_json(JSON.stringify(program), JSON.stringify({ statements }))
		);
		if (result.outcome !== 'ok')
			throw new Error('Weft ' + operation + ': ' + JSON.stringify(result));
		return result.value;
	};
}

export function address(key: Key): Address {
	return { type: nodeType, key: key.map((text) => ({ kind: 'string', text })) };
}

export function keyOf(ref: Address): Key {
	const [project, id] = ref.key;
	if (ref.key.length !== 2 || project.kind !== 'string' || id.kind !== 'string')
		throw new Error('Invalid document key');
	return [project.text, id.text];
}

export function metadata(node: Node) {
	const { title, path } = JSON.parse(node.values.payload?.text ?? '{}');
	if (typeof title !== 'string' || typeof path !== 'string')
		throw new Error('Invalid document metadata');
	return { key: keyOf(node), title, path };
}

export async function listNodes(tx: Transaction, run: Run): Promise<Node[]> {
	const nodes: Node[] = [];
	let after: Cell[] | undefined;
	for (;;) {
		const page = (await run(tx, 'list', { type: nodeType, limit: 128, after })) as Node[];
		if (!page.length) return nodes;
		nodes.push(...page);
		after = page.at(-1)?.key;
	}
}
