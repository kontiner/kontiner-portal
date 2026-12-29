import { expect, it } from 'vitest';
import { formatLeft, installCommand, joinCommand, joinProblem, type Join } from './join.ts';

const join: Join = { server: 'https://10.0.0.5:9433', caSha256: 'sha256:ab', dataDir: '/var/lib/kontiner', name: '' };

it('writes the commands, without a token', () => {
	expect(joinCommand(join)).toBe('sudo kt node join --server https://10.0.0.5:9433 --ca-sha256 sha256:ab --data-dir /var/lib/kontiner');
	expect(joinCommand({ ...join, name: 'w-2', dataDir: '/srv/k', server: 'https://[fd00::5]:9433' })).toBe(
		"sudo kt node join --server 'https://[fd00::5]:9433' --ca-sha256 sha256:ab --data-dir /srv/k --name w-2"
	);
	const install = installCommand(join, '0.1.62');
	expect(install).toContain('/releases/download/v0.1.62/install.sh | sudo sh -s -- worker --server https://10.0.0.5:9433 --ca-sha256 sha256:ab --version v0.1.62');
	expect(install).not.toMatch(/data-dir|--name|TOKEN/);
	expect(installCommand({ ...join, dataDir: '/srv/k', name: 'w-2' }, 'v0.1.62')).toMatch(/--version v0\.1\.62 --worker-data-dir \/srv\/k --name w-2$/);
});

it('has no install command for a version that was not released', () => {
	for (const v of ['0.1.0-dev', '', '1.2', '1.2.3; rm']) expect(installCommand(join, v)).toBe('');
});

it('refuses what the worker cannot use, or a shell would read', () => {
	for (const good of [join, { ...join, server: 'https://master.lab.example' }, { ...join, server: 'https://[fd00::5]:9433' }, { ...join, name: 'w1.lab' }]) expect(joinProblem(good)).toBe('');
	for (const server of ['', 'http://10.0.0.5:9433', 'https://a/b', 'https://a:9433/', 'https://u@a', 'https://a;id', 'https://a b', 'https://localhost:9433', 'https://127.0.0.1:9433', 'https://[::1]:9433'])
		expect(joinProblem({ ...join, server }), server).not.toBe('');
	for (const dataDir of ['', 'var', '/', '/a b', '/a;id', '/$(id)', '/a\nb']) expect(joinProblem({ ...join, dataDir }), dataDir).not.toBe('');
	for (const name of ['W1', '-a', 'a-', 'a;id', 'a b', 'a..b', 'a'.repeat(254)]) expect(joinProblem({ ...join, name }), name).not.toBe('');
});

it('counts down', () => expect([900, 65, 9.9, 0].map(formatLeft)).toEqual(['15:00', '1:05', '0:09', '0:00']));
