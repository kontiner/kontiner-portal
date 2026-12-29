/** How a new worker joins the cluster. The commands never hold the token: both ask for it. */
export interface Join {
	server: string;
	caSha256: string;
	dataDir: string;
	/** '' for the name of the computer. */
	name: string;
}

export const defaultDataDir = '/var/lib/kontiner';

/** What is wrong with the values, or ''. */
export function joinProblem({ server, dataDir, name }: Join): string {
	const host = /^https:\/\/([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:\d{1,5})?$/.exec(server)?.[1];
	if (!host) return 'The master is https://HOST:PORT, without a path.';
	if (host === 'localhost' || host === '[::1]' || host.startsWith('127.')) return 'The new node cannot reach the master at an address of the master itself.';
	if (!/^\/[A-Za-z0-9._/-]*[A-Za-z0-9._-]$/.test(dataDir)) return 'The data directory is an absolute path, of letters, numbers, and . _ - /';
	if (name && (name.length > 253 || !/^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/.test(name)))
		return 'A node name has only a-z, 0-9, - and ., and begins and ends with a letter or a number.';
	return '';
}

/** zsh takes [ ] for a pattern. */
const quote = (v: string) => (v.includes('[') ? `'${v}'` : v);

/** Joins with a kt that is installed already. */
export const joinCommand = ({ server, caSha256, dataDir, name }: Join) =>
	`sudo kt node join --server ${quote(server)} --ca-sha256 ${caSha256} --data-dir ${dataDir}${name && ` --name ${name}`}`;

/** Installs the master's version and joins; '' when that is not a released one. */
export function installCommand({ server, caSha256, dataDir, name }: Join, version: string): string {
	if (!/^v?\d+\.\d+\.\d+$/.test(version)) return '';
	const tag = 'v' + version.replace(/^v/, '');
	return (
		`curl -fsSL --proto '=https' --proto-redir '=https' https://github.com/savana-id/kontiner/releases/download/${tag}/install.sh | ` +
		`sudo sh -s -- worker --server ${quote(server)} --ca-sha256 ${caSha256} --version ${tag}` +
		(dataDir === defaultDataDir ? '' : ` --worker-data-dir ${dataDir}`) +
		(name && ` --name ${name}`)
	);
}

/** Minutes and seconds, such as 14:05. */
export const formatLeft = (seconds: number) => `${Math.floor(seconds / 60)}:${String(Math.floor(seconds % 60)).padStart(2, '0')}`;
