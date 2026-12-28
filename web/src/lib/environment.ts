/** What the user does to the environment: names only where values are hidden. */
export interface Edits {
	/** New values of variables that exist, by name. */
	changed: Record<string, string>;
	removed: string[];
	added: { name: string; value: string }[];
}

/** What is wrong with the edits, or ''. */
export function problemOf(edits: Edits, names: string[]): string {
	const seen = new Set(names);
	for (const { name } of edits.added) {
		if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name) || name.length > 256) {
			return `${name === '' ? 'Each new variable needs a name' : `“${name}” is not a valid name`}: only letters, digits, and _, not starting with a digit.`;
		}
		if (seen.has(name)) return `${name} is there already.`;
		seen.add(name);
	}
	return '';
}

export const nothing = (e: Edits) => Object.keys(e.changed).length + e.removed.length + e.added.length === 0;

/** The edits without those of variables that are gone. */
export function keepExisting(edits: Edits, names: string[]): Edits {
	return {
		changed: Object.fromEntries(Object.entries(edits.changed).filter(([name]) => names.includes(name))),
		removed: edits.removed.filter((name) => names.includes(name)),
		added: edits.added
	};
}

/** The edited variables that are gone. */
export const goneFrom = (edits: Edits, names: string[]) => [...Object.keys(edits.changed), ...edits.removed].filter((name) => !names.includes(name));

export function request(edits: Edits): { set: Record<string, string>; remove: string[] } {
	return { set: { ...edits.changed, ...Object.fromEntries(edits.added.map((a) => [a.name, a.value])) }, remove: edits.removed };
}

/** The entries to copy into the manifest; a JSON string is one of YAML too. */
export function toYAML(edits: Edits): string {
	const { set } = request(edits);
	return ['spec:', '  env:', ...Object.entries(set).map(([name, value]) => `    - { name: ${name}, value: ${JSON.stringify(value)} }`)].join('\n');
}
