/**
 * Splits a command line into the program and its arguments, as a shell does
 * with spaces, quotes, and backslashes. Nothing else has a meaning, since no
 * shell reads the command. Throws when a quote is not closed.
 */
export function split(line: string): string[] {
	const out: string[] = [];
	let word: string | undefined;
	let quote = '';
	for (let i = 0; i < line.length; i++) {
		const c = line[i];
		if (quote === "'") {
			if (c === "'") quote = '';
			else word += c;
		} else if (c === '\\') {
			const next = line[++i];
			if (next === undefined) throw new Error('The command ends with a backslash.');
			// Inside double quotes a backslash only frees these.
			word = (word ?? '') + (quote && !'"\\$`'.includes(next) ? c + next : next);
		} else if (c === quote) {
			quote = '';
		} else if (!quote && (c === '"' || c === "'")) {
			quote = c;
			word ??= '';
		} else if (!quote && /\s/.test(c)) {
			if (word !== undefined) out.push(word);
			word = undefined;
		} else {
			word = (word ?? '') + c;
		}
	}
	if (quote) throw new Error(`A quote (${quote}) is not closed.`);
	if (word !== undefined) out.push(word);
	return out;
}

/** Whether the line has something, outside quotes, that only a shell would act on. */
export function needsShell(line: string): boolean {
	const bare = line.replace(/\\[\s\S]|'[^']*'/g, '').replace(/"([^"]*)"/g, (_, inside: string) => inside.replace(/[^$`]/g, ''));
	return /[|&;<>$`*?~]/.test(bare);
}
