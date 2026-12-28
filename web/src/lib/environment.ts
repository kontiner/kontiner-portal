/** What the user does to the environment: names only where values are hidden. */
export interface Edits {
	/** New values of variables that exist, by name. */
	changed: Record<string, string>;
	removed: string[];
	added: { name: string; value: string }[];
}

/** What the names may look like, in words that follow a colon. */
export interface Names {
	pattern: RegExp;
	rule: string;
	/** What one is called: a variable, a key. */
	what: string;
}

export const variables: Names = { pattern: /^[A-Za-z_][A-Za-z0-9_]{0,255}$/, rule: 'only letters, digits, and _, not starting with a digit', what: 'variable' };
export const keys: Names = { pattern: /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/, rule: 'only letters, digits, _, ., and -, not starting with . or -', what: 'key' };

/** What is wrong with the edits, or ''. */
export function problemOf(edits: Edits, names: string[], { pattern, rule, what } = variables): string {
	const seen = new Set(names);
	for (const { name } of edits.added) {
		if (!pattern.test(name)) {
			return `${name === '' ? `Each new ${what} needs a name` : `“${name}” is not a valid name`}: ${rule}.`;
		}
		if (seen.has(name)) return `${name} is there already.`;
		seen.add(name);
	}
	return '';
}

/**
 * The same edits of a Config that has other keys by now. Every value that the
 * user typed is kept: one of a key that is gone adds it again, and one of a
 * new key that is there already changes it.
 */
export function rebase(edits: Edits, names: string[]): Edits {
	const gone = Object.entries(edits.changed).filter(([name]) => !names.includes(name));
	return {
		changed: {
			...Object.fromEntries(Object.entries(edits.changed).filter(([name]) => names.includes(name))),
			...Object.fromEntries(edits.added.filter((a) => names.includes(a.name)).map((a) => [a.name, a.value]))
		},
		removed: edits.removed.filter((name) => names.includes(name)),
		added: [...edits.added.filter((a) => !names.includes(a.name)), ...gone.map(([name, value]) => ({ name, value }))]
	};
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
