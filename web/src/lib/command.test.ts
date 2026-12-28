import { expect, test } from 'vitest';
import { needsShell, split } from './command.ts';

test('split', () => {
	for (const [line, want] of [
		['', []],
		['  ls   -l\t/tmp \n', ['ls', '-l', '/tmp']],
		[`echo 'a  b' "c d"e ""`, ['echo', 'a  b', 'c de', '']],
		[`a\\ b \\" '\\' "\\"\\\\\\n"`, ['a b', '"', '\\', '"\\\\n']],
		[`sh -c 'echo "$HOME" | wc -c'`, ['sh', '-c', 'echo "$HOME" | wc -c']],
		['cat a|b $X *', ['cat', 'a|b', '$X', '*']],
		[`it"'"s 'é "'`, ["it's", 'é "']]
	] as [string, string[]][]) expect(split(line), line).toEqual(want);
	for (const line of [`echo 'a`, `echo "a`, `echo "a\\"`, 'echo \\']) expect(() => split(line), line).toThrow();
});

test('needsShell', () => {
	for (const line of ['a | b', 'a > b', 'echo $HOME', 'echo "$HOME"', 'ls *', 'a && b', 'a; b', 'echo `id`', 'ls ~']) expect(needsShell(line), line).toBe(true);
	for (const line of ['ls -l /tmp', `sh -c 'a | b $X'`, 'echo \\$X', 'echo "a | b; *"', "echo '`'"]) expect(needsShell(line), line).toBe(false);
});
