import { Document, isMap, isScalar, isSeq, parseDocument, Scalar, stringify, visit, type ToStringOptions } from 'yaml';

const API = 'kontiner.io/v1alpha1';

/** Where a value is in the document of a workload. */
export type Path = (string | number)[];

/** One value of a form. */
export interface Value {
	/** As text, '' when it is not set. */
	text: string;
	/** What is there is not a single value, so only the YAML can change it. */
	locked: boolean;
}

export interface EnvVar {
	name: Value;
	value: Value;
}

export interface WorkloadForm {
	/** Which document of the manifest it is. */
	part: number;
	name: string;
	fields: Record<Field, Value>;
	env: EnvVar[];
	/** env is not a list of name and value. */
	envLocked: boolean;
	/** What is set beside the forms, which stays as it is. */
	others: string[];
	/** Why the forms may not change it, or ''. */
	locked: string;
}

export interface Model {
	/** undefined for a text without a Box yet. */
	box?: { part: number; name: string };
	workloads: WorkloadForm[];
	/** The other documents, such as "Service web". */
	others: string[];
	/** What a change has left behind, for the user to correct. */
	warnings: string[];
}

export type Parsed = { model: Model; error?: undefined } | { model?: undefined; error: string };

export const fields = {
	image: ['spec', 'image'],
	replicas: ['spec', 'replicas'],
	cpuRequest: ['spec', 'resources', 'requests', 'cpu'],
	memoryRequest: ['spec', 'resources', 'requests', 'memory'],
	cpuLimit: ['spec', 'resources', 'limits', 'cpu'],
	memoryLimit: ['spec', 'resources', 'limits', 'memory'],
	pids: ['spec', 'resources', 'limits', 'pids'],
	probePath: ['spec', 'readiness', 'path'],
	probePort: ['spec', 'readiness', 'port']
} satisfies Record<string, Path>;
export type Field = keyof typeof fields;
const numbers: Field[] = ['replicas', 'pids', 'probePort'];

/** The documents of a text, each with the "---" that begins it. */
const split = (text: string) => text.split(/^(?=---(?:\s|$))/m);

const read = (part: string) => parseDocument(part, { prettyErrors: false });

function valueAt(doc: Document, path: Path): Value {
	const node = doc.getIn(path, true);
	if (node === undefined) {
		// Nothing there: but it can only be set where the way to it is a map.
		for (let i = 1; i < path.length; i++) {
			const above = doc.getIn(path.slice(0, i), true);
			if (above === undefined || (isScalar(above) && above.value === null)) break;
			if (!isMap(above) && !isSeq(above)) return { text: '', locked: true };
		}
		return { text: '', locked: false };
	}
	if (!isScalar(node)) return { text: '', locked: true };
	return { text: node.value === null ? '' : (node.source ?? String(node.value)), locked: false };
}

/** The kinds that name a workload. */
const ofWorkload = new Set<unknown>(['Service', 'Autoscaler']);

/** Reads a manifest for the forms. It says only whether they can show it: the preview checks the rest. */
export function parse(text: string): Parsed {
	if (/^(%|\.\.\.(\s|$))/m.test(text)) return { error: 'The forms cannot show YAML with directives or "..." lines. Edit it as text.' };
	const model: Model = { workloads: [], others: [], warnings: [] };
	const uses: { user: string; workload: string }[] = [];
	const seen = new Set<string>();
	let line = 1;
	for (const [part, source] of split(text).entries()) {
		const doc = read(source);
		const bad = doc.errors[0];
		if (bad) {
			const at = line + source.slice(0, bad.pos[0]).split('\n').length - 1;
			return { error: `Line ${at}: ${bad.message}` };
		}
		const start = line;
		line += source.split('\n').length - 1;
		if (doc.contents === null || (isScalar(doc.contents) && doc.contents.value === null)) continue; // only comments
		const kind = isMap(doc.contents) ? doc.get('kind') : undefined;
		const name = isMap(doc.contents) ? doc.getIn(['metadata', 'name']) : undefined;
		if (typeof kind !== 'string' || typeof name !== 'string') return { error: `The document at line ${start} needs a kind and a metadata.name.` };
		if (seen.has(`${kind}/${name}`)) return { error: `${kind} ${name} is there twice.` };
		seen.add(`${kind}/${name}`);
		if (kind === 'Box') {
			if (model.box) return { error: 'A manifest is of one Box, and this one has two.' };
			model.box = { part, name };
		} else if (kind === 'Workload') {
			model.workloads.push(workload(doc, part, name));
		} else {
			model.others.push(`${kind} ${name}`);
			const target = ofWorkload.has(kind) ? doc.getIn(['spec', 'workload']) : undefined;
			if (typeof target === 'string') uses.push({ user: `${kind} ${name}`, workload: target });
		}
	}
	if (!model.box && seen.size) return { error: 'This manifest has no Box.' };
	for (const { user, workload } of uses) {
		if (!seen.has(`Workload/${workload}`)) model.warnings.push(`${user} is for workload ${workload}, which is not here.`);
	}
	return { model };
}

function workload(doc: Document, part: number, name: string): WorkloadForm {
	let locked = '';
	visit(doc, {
		Alias: () => {
			locked = 'It uses YAML anchors, so only the text can change it.';
			return visit.BREAK;
		}
	});
	const spec = doc.get('spec');
	if (spec !== undefined && spec !== null && !isMap(spec)) locked = 'Its spec is not a map, so only the text can change it.';
	const env = doc.getIn(['spec', 'env'], true);
	const empty = env === undefined || (isScalar(env) && env.value === null);
	const others: string[] = [];
	const known = new Set(Object.values(fields).map((p) => p.join('.')).concat('spec.env'));
	const look = (path: string[]) => {
		const node = path.length ? doc.getIn(path, true) : undefined;
		if (!isMap(node)) return;
		for (const pair of node.items) {
			const key = [...path, String(isScalar(pair.key) ? pair.key.value : pair.key)];
			const id = key.join('.');
			if (known.has(id)) continue;
			if ([...known].some((k) => k.startsWith(id + '.')) && isMap(pair.value)) look(key);
			else others.push(id.slice('spec.'.length));
		}
	};
	look(['spec']);
	return {
		part,
		name,
		fields: Object.fromEntries(Object.entries(fields).map(([f, path]) => [f, valueAt(doc, path)])) as Record<Field, Value>,
		env: isSeq(env) ? env.items.map((_, i) => ({ name: valueAt(doc, ['spec', 'env', i, 'name']), value: valueAt(doc, ['spec', 'env', i, 'value']) })) : [],
		envLocked: !empty && !(isSeq(env) && env.items.every((x) => isMap(x))),
		others,
		locked
	};
}

/** The way a document is written, so that a change keeps it. */
function style(source: string): ToStringOptions {
	const nested = /^\S.*:[ \t]*(?:#.*)?\n(?:[ \t]*(?:#.*)?\n)*( +)[^\s#-]/m.exec(source);
	return {
		lineWidth: 0,
		indent: nested ? nested[1].length : 2,
		indentSeq: !/^( *)[^\s#-].*:[ \t]*(?:#.*)?\n(?:[ \t]*(?:#.*)?\n)*\1- /m.test(source),
		flowCollectionPadding: !/[{[][^\s}\]]/.test(source)
	};
}

/** Changes one document of the text. */
function change(text: string, part: number, how: (doc: Document) => void): string {
	const parts = split(text);
	const doc = read(parts[part]);
	how(doc);
	const last = part === parts.length - 1;
	parts[part] = doc.toString(style(parts[part])).trimEnd() + (last && !parts[part].endsWith('\n') ? '' : '\n');
	return parts.join('');
}

/** Puts value in place of the one at path, and leaves every other character. */
function replace(text: string, part: number, path: Path, value: string | number): string | undefined {
	const parts = split(text);
	const source = parts[part];
	const node = read(source).getIn(path, true);
	if (!isScalar(node) || !node.range || node.range[0] === node.range[1] || node.anchor || node.tag) return;
	if (node.type === Scalar.BLOCK_FOLDED || node.type === Scalar.BLOCK_LITERAL) return;
	const scalar = new Scalar(value);
	if (typeof value === 'string' && node.type !== Scalar.PLAIN) scalar.type = node.type;
	// The second is for a text that ends early inside of { } or [ ].
	for (const written of [stringify(scalar, { lineWidth: 0 }).trimEnd(), JSON.stringify(value)]) {
		if (written.includes('\n')) continue;
		const next = source.slice(0, node.range[0]) + written + source.slice(node.range[1]);
		const doc = read(next);
		const old = read(source);
		old.setIn(path, value);
		if (!doc.errors.length && JSON.stringify(doc) === JSON.stringify(old)) {
			parts[part] = next;
			return parts.join('');
		}
	}
}

/** Sets a value, or removes it when it is undefined, with what is then empty around it. */
function set(text: string, part: number, path: Path, value: string | number | undefined): string {
	if (value === undefined) {
		if (read(split(text)[part]).getIn(path, true) === undefined) return text;
		return change(text, part, (doc) => {
			doc.deleteIn(path);
			for (let above = path.slice(0, -1); above.length > 1; above = above.slice(0, -1)) {
				const node = doc.getIn(above, true);
				if (!(isMap(node) || isSeq(node)) || node.items.length) break;
				doc.deleteIn(above);
			}
		});
	}
	return (
		replace(text, part, path, value) ??
		change(text, part, (doc) => {
			for (let i = 1; i < path.length; i++) {
				const above = doc.getIn(path.slice(0, i), true);
				if (isScalar(above) && above.value === null) doc.setIn(path.slice(0, i), doc.createNode({}));
			}
			doc.setIn(path, value);
		})
	);
}

/** Returns the text with a field of a workload changed; '' takes an optional one out. */
export function setField(text: string, part: number, field: Field, value: string): string {
	const clean = value.trim();
	if (clean === '' && field !== 'image') return set(text, part, fields[field], undefined);
	return set(text, part, fields[field], numbers.includes(field) && /^\d{1,9}$/.test(clean) ? Number(clean) : clean);
}

export const setEnv = (text: string, part: number, i: number, key: 'name' | 'value', value: string) => set(text, part, ['spec', 'env', i, key], value);

export const removeEnv = (text: string, part: number, i: number) => set(text, part, ['spec', 'env', i], undefined);

export function addEnv(text: string, part: number): string {
	return change(text, part, (doc) => {
		const env = doc.getIn(['spec', 'env'], true);
		const item = { name: free('NAME', '_', isSeq(env) ? env.items.map((x) => (isMap(x) ? String(x.get('name')) : '')) : []), value: '' };
		if (isSeq(env)) env.add(like(doc, env.items[0], item));
		else doc.setIn(['spec', 'env'], doc.createNode([item]));
	});
}

/** A new item of a list, written in { } if the others are. */
function like(doc: Document, other: unknown, item: object) {
	const node = doc.createNode(item);
	if (isMap(node) && isMap(other)) node.flow = other.flow;
	return node;
}

/** name, or name with the first number that is not taken. */
function free(name: string, between: string, taken: string[]): string {
	for (let i = 1; ; i++) {
		const next = i === 1 ? name : `${name}${between}${i}`;
		if (!taken.includes(next)) return next;
	}
}

const label = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

/** What is wrong with a new name, or ''. */
export function nameProblem(name: string, taken: string[]): string {
	if (!label.test(name)) return 'A name has only a-z, 0-9, and -, and begins and ends with a letter or a number.';
	return taken.includes(name) ? `${name} is there already.` : '';
}

export const renameBox = (text: string, model: Model, name: string) => (model.box ? set(text, model.box.part, ['metadata', 'name'], name) : text);

/** The place of a workload in the members of the Box, or -1. */
function memberOf(doc: Document, name: string): number {
	const members = doc.getIn(['spec', 'members'], true);
	return isSeq(members) ? members.items.findIndex((m) => isMap(m) && m.get('kind') === 'Workload' && m.get('name') === name) : -1;
}

/** Renames a workload, also where the Box, its Services, and its Autoscaler name it. */
export function renameWorkload(text: string, model: Model, w: WorkloadForm, name: string): string {
	let next = set(text, w.part, ['metadata', 'name'], name);
	for (const [part, source] of split(text).entries()) {
		const doc = read(source);
		if (!isMap(doc.contents)) continue;
		if (part === model.box?.part) {
			const i = memberOf(doc, w.name);
			if (i >= 0) next = set(next, part, ['spec', 'members', i, 'name'], name);
		} else if (ofWorkload.has(doc.get('kind')) && doc.getIn(['spec', 'workload']) === w.name) {
			next = set(next, part, ['spec', 'workload'], name);
		}
	}
	return next;
}

/** Adds a workload with a fixed number of replicas. */
export function addWorkload(text: string, model: Model): string {
	const taken = [...model.workloads.map((w) => w.name), ...model.others.filter((o) => o.startsWith('CronJob ')).map((o) => o.slice(8))];
	const name = free('web', '-', taken);
	let next = text;
	const member = { kind: 'Workload', name };
	if (model.box) {
		next = change(next, model.box.part, (doc) => {
			const members = doc.getIn(['spec', 'members'], true);
			if (isSeq(members)) members.add(like(doc, members.items[0], member));
			else doc.setIn(['spec', 'members'], doc.createNode([member]));
		});
	} else {
		next = (next.trim() ? next.trimEnd() + '\n---\n' : '') + `apiVersion: ${API}\nkind: Box\nmetadata:\n  name: my-box\nspec:\n  members:\n    - kind: Workload\n      name: ${name}\n`;
	}
	return (
		next.trimEnd() +
		`\n---\napiVersion: ${API}\nkind: Workload\nmetadata:\n  name: ${name}\nspec:\n  image: ""\n  replicas: 1\n  resources:\n    requests:\n      cpu: 100m\n      memory: 128Mi\n`
	);
}

/** Takes a workload and its place in the Box out. What uses it stays: see Model.warnings. */
export function removeWorkload(text: string, model: Model, w: WorkloadForm): string {
	let next = text;
	if (model.box) {
		const i = memberOf(read(split(text)[model.box.part]), w.name);
		if (i >= 0) next = change(next, model.box.part, (doc) => doc.deleteIn(['spec', 'members', i]));
	}
	return split(next)
		.filter((_, i) => i !== w.part)
		.join('');
}
