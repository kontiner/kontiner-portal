import type { Page } from './page.ts';
import type { Order } from './sort.ts';

/** One row of GET /api/boxes. */
export interface Box {
	name: string;
	revision: number;
	/** 0: no revision has rolled out completely yet. */
	lastSucceededRevision: number;
	/** '' when unknown. */
	lastOperationPhase: string;
	instances: number;
	ready: number;
	updatedAt: string;
	/** Of its workloads, without CronJob runs. */
	cpu: Usage;
	memory: Usage;
}

/** CPU in cores, or memory in bytes, of all instances of a workload or a Box. */
export interface Usage {
	/** Missing when no instance's use is known. */
	used?: number;
	/** Some instances are missing from used. */
	partial: boolean;
	/** For all replicas, as is limit. Missing when the master is too old to say. */
	requested?: number;
	/** Missing when requested is, or when there is none. */
	limit?: number;
}

/** One row of a Box's workloads. */
export interface Workload {
	name: string;
	image: string;
	/** Wanted. */
	replicas: number;
	/** Placed. */
	instances: number;
	ready: number;
	cpu: Usage;
	memory: Usage;
}

export interface CronJob {
	name: string;
	schedule: string;
	/** Of the schedule. */
	timeZone: string;
	suspend: boolean;
	/** Runs in progress. */
	active: number;
	/** Why a due run has not started yet, or ''. */
	waiting: string;
	/** Missing when no run is planned. */
	next?: string;
	/** The latest run; missing before the first one. */
	last?: { phase: string; scheduled: string; reason: string };
}

export interface Service {
	name: string;
	/** ClusterIP or NodePort. */
	type: string;
	protocol: string;
	port: number;
	/** The port in the instance. */
	targetPort: number;
	/** Missing unless type is NodePort. */
	nodePort?: number;
	workload: string;
	/** Ready instances that it reaches. */
	endpoints: number;
}

export interface Ingress {
	name: string;
	host: string;
	path: string;
	service: string;
	/** Ready instances behind it. */
	backends: number;
}

/** A volume that the Box declares. */
export interface Volume {
	name: string;
	/** Ready, Creating, or Missing. */
	status: string;
	/** The nodes that hold a copy. */
	nodes: string[];
	/** The Box's instance that mounts it, or ''. */
	usedBy: string;
	/** Missing when not known; 0 means that it is empty. */
	usedBytes?: number;
	/** Missing when not known, or when unlimited says that there is none. */
	limitBytes?: number;
	unlimited: boolean;
}

export interface BoxDetail extends Box {
	workloads: Workload[];
	cronJobs: CronJob[];
	services: Service[];
	ingresses: Ingress[];
	volumes: Volume[];
	/** At most 10, newest first. */
	events: BoxEvent[];
}

export interface BoxEvent {
	time: string;
	/** '' from a master too old to say. */
	type: string;
	message: string;
}

export interface Instance {
	id: string;
	node: string;
	phase: string;
	ready: boolean;
	stopping: boolean;
	revision: number;
	/** What the worker last reported, or ''. */
	reason: string;
	/** Internal; missing until the worker reports it. */
	ip?: string;
	/** Missing when not known; 0 means that it uses nothing. */
	cpuCores?: number;
	memoryBytes?: number;
	/** Missing before the first report, and from an older master. */
	reportedAt?: string;
}

/** Of a workload or of a CronJob. */
export interface InstanceDetail extends Instance {
	workload?: string;
	cronJob?: string;
	/** A plugin manages it. */
	plugin?: boolean;
}

/** A Secret; its values never leave Kontiner. */
export interface Secret {
	name: string;
	keys: string[];
	/** A plugin keeps it in sync with Vault. */
	synced: boolean;
	updatedAt?: string;
}

/** The names of a Config's keys; the values are asked for one by one. */
export interface Config {
	name: string;
	keys: string[];
	/** A plugin keeps it in sync with Vault, so nobody changes it here. */
	synced: boolean;
	/** What a change is for; '' when the master is too old to change it safely. */
	version: string;
	updatedAt: string;
	/** Those that use it, and restart when it changes. */
	workloads: string[];
}

export interface LogLine {
	/** Missing for a line in an unknown form. */
	time?: string;
	/** stdout, stderr, or event for Kontiner's own notes. */
	stream: string;
	text: string;
}

export interface LogPage {
	lines: LogLine[];
	/** Give it back to get only the lines after these. */
	cursor: string;
	/** Lines before these were left out. */
	gap: boolean;
}

export interface WorkloadDetail extends Workload {
	box: string;
	/** The Box's revision. */
	revision: number;
	/** A plugin manages the workload or its Box, so nobody may change it here. */
	plugin: boolean;
	/** Every instance, also those being stopped. */
	items: Instance[];
	/** '' when the master does not say. */
	scaling: string;
	/** Left out when the workload has none. */
	autoscaler?: Autoscaler;
	/** Left out until the master has measured for a day. */
	advice?: Advice;
}

/** Changes the replicas by the CPU use: target and now are parts of the CPU request. */
export interface Autoscaler {
	min: number;
	max: number;
	target: number;
	now?: number;
}

/** What Kontiner recommends for each replica. */
export interface Advice extends Limits {
	/** False when the present ones are close enough. */
	change: boolean;
	reasons: string[];
}

export interface Node {
	name: string;
	arch: string;
	/** It reported lately and is not fenced. */
	ready: boolean;
	cordoned: boolean;
	draining: boolean;
	fenced: boolean;
	diskPressure: boolean;
	/** Missing when it never reported. */
	lastHeartbeat?: string;
	agentVersion: string;
	cpu: NodeUsage;
	memory: NodeUsage;
	/** In bytes; used and free are missing when not known. */
	disk: { used?: number; free?: number };
}

/** CPU in cores, or memory in bytes. What is not known is missing. */
export interface NodeUsage {
	/** Of the whole host, with what runs beside Kontiner. */
	used?: number;
	/** The part of all instances. */
	instances?: number;
	/** Some instances are missing from it. */
	partial: boolean;
	/** All that the host has. */
	capacity?: number;
	/** What instances may reserve in all. */
	allocatable: number;
}

export type Role = 'viewer' | 'operator' | 'admin';

export interface User {
	name: string;
	role: Role;
	/** null: every Box. */
	boxes: string[] | null;
	mustChangePassword: boolean;
}

/** A user as an admin sees it. */
export interface Account extends User {
	disabled: boolean;
}

/** An answer from the portal that is not a success, or no answer at all. */
export class ApiError extends Error {
	readonly code: string;

	constructor(code: string, message: string) {
		super(message);
		this.code = code;
	}
}

let signedOut = () => {};

/** Sets what to do when the session has ended. */
export function onSignedOut(f: () => void) {
	signedOut = f;
}

async function send<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
	let res: Response;
	try {
		res = await fetch(path, {
			method,
			signal,
			headers: {
				Accept: 'application/json',
				...(body === undefined ? {} : { 'Content-Type': 'application/json' })
			},
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch (err) {
		if (signal?.aborted) throw err;
		throw new ApiError('portal_unreachable', 'The portal does not answer.');
	}
	if (res.status === 204) return undefined as T;
	const answer = await res.json().catch(() => null);
	// A slow answer has begun with status 200 before the server knew of an error.
	if (!res.ok || answer === null || answer.error) {
		throw new ApiError(
			answer?.error?.code ?? 'unknown',
			answer?.error?.message ?? `The portal answered with status ${res.status}.`
		);
	}
	return answer as T;
}

let refreshing: Promise<User> | undefined;

/** Gets a new access token; calls at the same moment share one request. */
function refresh(): Promise<User> {
	refreshing ??= send<User>('POST', '/api/session/refresh').finally(() => (refreshing = undefined));
	return refreshing;
}

const noSession = (err: unknown) => err instanceof ApiError && err.code === 'no_session';

/** Like send, and once more with a new access token when it has expired. */
async function call<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
	try {
		return await send<T>(method, path, body, signal);
	} catch (err) {
		if (!noSession(err)) throw err;
	}
	try {
		await refresh();
		return await send<T>(method, path, body, signal);
	} catch (err) {
		if (noSession(err)) signedOut();
		throw err;
	}
}

/** The signed-in user, or null. */
export async function getSession(): Promise<User | null> {
	try {
		return await call<User>('GET', '/api/session');
	} catch (err) {
		if (noSession(err)) return null;
		throw err;
	}
}

/** Starts a change of replicas and returns the operation that rolls it out. */
export async function scaleWorkload(box: string, name: string, replicas: number, revision: number): Promise<string> {
	const path = `/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(name)}/scale`;
	return (await call<{ operation: string }>('POST', path, { replicas, revision })).operation;
}

/** Changes the image of a workload, if the Box is still at `revision`. */
export const setImage = (box: string, workload: string, image: string, revision: number) =>
	call<{ operation: string }>('POST', `/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(workload)}/image`, { image, revision });

/**
 * What each replica reserves and may use at most: CPU in thousandths of a
 * core, memory in bytes. A limit of 0 is not set.
 */
export interface Limits {
	cpuRequest: number;
	cpuLimit: number;
	memoryRequest: number;
	memoryLimit: number;
	pids: number;
}

export interface LimitsDetail extends Limits {
	revision: number;
	replicas: number;
	/** An instance stops before the next one starts. */
	volumes: boolean;
	/** '' when the master is too old to say. */
	scaling: string;
	/** The most that one instance uses now, and used in the past 7 days: cores and bytes. */
	used: { cpu?: number; memory?: number };
	peak: { cpu?: number; memory?: number };
}

const workloadPath = (box: string, workload: string) => `/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(workload)}`;

export const getLimits = (box: string, workload: string) => call<LimitsDetail>('GET', `${workloadPath(box, workload)}/limits`);

/** Changes the limits of a workload, if the Box is still at `revision`. */
export const setLimits = (box: string, workload: string, limits: Limits, revision: number) =>
	call<{ operation: string }>('POST', `${workloadPath(box, workload)}/limits`, { ...limits, revision });

/** Whether the nodes have room for the workload with these requests. */
export const getRoom = (box: string, workload: string, l: Limits) =>
	call<{ room: 'yes' | 'no' | 'unknown' }>('GET', `${workloadPath(box, workload)}/room?cpu=${l.cpuRequest}&memory=${l.memoryRequest}`);

/** Replaces every instance of a workload, if the Box is still at `revision`. */
export const restartWorkload = (box: string, workload: string, revision: number) =>
	call<{ operation: string }>('POST', `/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(workload)}/restart`, { revision });

/** What applying a manifest would change now. */
export interface ManifestPreview {
	box: string;
	/** The Box's, or 0 for one that does not exist yet. */
	revision: number;
	/** False when the Box has all of it already. */
	changed: boolean;
	changes: Change[];
	/** Shows the server that this was previewed. */
	token: string;
}

/** The desired revision of a Box as a manifest, with the values of variables and files. */
export interface LoadedManifest {
	box: string;
	revision: number;
	manifest: string;
}

/** Loads the manifest of a Box to edit it. The activity log says who did. */
export const loadManifest = (box: string) => call<LoadedManifest>('POST', `/api/boxes/${encodeURIComponent(box)}/manifest`);

/** Refused with box_changed when the Box is no longer as it was loaded. */
export const previewManifest = (manifest: string, loaded?: { box: string; revision: number }) =>
	call<ManifestPreview>('POST', '/api/manifest/preview', { manifest, loaded });

/** Applies what was previewed, if the Box is still at that revision. */
export const applyManifest = (manifest: string, { box, revision, token }: ManifestPreview) =>
	call<{ operation: string }>('POST', '/api/manifest', { manifest, box, revision, token });

/** The names of a workload's variables; the values are asked for one by one. */
export interface Environment {
	/** The Box's. */
	revision: number;
	names: string[];
}

const environmentOf = (box: string, workload: string) =>
	`/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(workload)}/environment`;

export const getEnvironment = (box: string, workload: string, signal?: AbortSignal) =>
	call<Environment>('GET', environmentOf(box, workload), undefined, signal);

/** The activity log records who asks. */
export const revealVariable = (box: string, workload: string, name: string) =>
	call<{ value: string }>('POST', `${environmentOf(box, workload)}/reveal`, { name });

/** Changes only these variables, if the Box is still at `revision`. */
export const setEnvironment = (box: string, workload: string, edits: { set: Record<string, string>; remove: string[] }, revision: number) =>
	call<{ operation: string }>('POST', environmentOf(box, workload), { ...edits, revision });

const configOf = (box: string, name: string) => `/api/boxes/${encodeURIComponent(box)}/configs/${encodeURIComponent(name)}`;

export const getConfigs = (box: string, signal?: AbortSignal) =>
	call<Config[]>('GET', `/api/boxes/${encodeURIComponent(box)}/configs`, undefined, signal);

/** The activity log records who asks. */
export const revealKey = (box: string, config: string, name: string) =>
	call<{ value: string; version: string }>('POST', `${configOf(box, config)}/reveal`, { name });

/** What became of a Config that was saved or deleted. */
export interface ConfigSaved {
	/** Rolls it out; '' when there is nothing to roll out now. */
	operation: string;
	/** It rolls out after a change that is in progress. */
	later?: boolean;
}

/** Changes only these keys, if the Config is still at `version`; with '' it makes a new one. */
export const setConfig = (box: string, name: string, edits: { set: Record<string, string>; remove: string[] }, version: string) =>
	call<ConfigSaved>('POST', configOf(box, name), { ...edits, version });

export const deleteConfig = (box: string, name: string, version: string) => call<ConfigSaved>('DELETE', configOf(box, name), { version });

export interface CommandResult {
	exitCode: number;
	stdout: string;
	stderr: string;
	/** Kontiner left some output out. */
	truncated: boolean;
	/** It was stopped at its time limit. */
	timedOut: boolean;
}

/** Runs a program with its arguments in an instance; no shell reads them. The password is the user's own. */
export const runCommand = (box: string, instance: string, command: string[], seconds: number, password: string) =>
	call<CommandResult>('POST', `/api/boxes/${encodeURIComponent(box)}/instances/${encodeURIComponent(instance)}/command`, { command, seconds, password });

/** What the server says about a terminal, besides its output. */
export interface TerminalState {
	open: boolean;
	exitCode?: number;
	code?: string;
	message?: string;
}

export const terminalAddress = (box: string, instance: string) =>
	`${location.origin.replace(/^http/, 'ws')}/api/boxes/${encodeURIComponent(box)}/instances/${encodeURIComponent(instance)}/terminal`;

/** Deletes one instance; Kontiner puts a new one in its place. The operation is '' when a change in progress does it. */
export const deleteInstance = (box: string, workload: string, id: string) =>
	call<{ operation: string }>(
		'DELETE',
		`/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(workload)}/instances/${encodeURIComponent(id)}`
	);

/** Where an instance can go, and what that takes. */
export interface MigrationPlan {
	instance: string;
	node: string;
	/** Why it cannot be migrated now, wherever to. */
	blocked?: string;
	/** It stops before the new one starts, for as long as its volumes take to copy. */
	downtime: boolean;
	volumes: { name: string; usedBytes?: number; limitBytes?: number; unlimited?: boolean }[];
	/** Every other node; reason is why it cannot take the instance. */
	targets: { node: string; reason?: string }[];
}

/** How far a migration is. */
export interface Migration {
	operation: string;
	phase: string;
	done: boolean;
	/** Why it failed or was aborted, and where the instance and its volumes are now. */
	reason?: string;
	instance: string;
	from: string;
	to: string;
	stage: string;
	newInstance?: string;
	/** Runs on `from` again after a failure. */
	restarted?: string;
	/** How often the volumes were sent, from 1. */
	attempt: number;
	volumes: { name: string; sizeBytes: number; sentBytes: number; verified: boolean }[];
}

const migrationOf = (box: string, instance: string) => `/api/boxes/${encodeURIComponent(box)}/instances/${encodeURIComponent(instance)}/migration`;

export const getMigrationPlan = (box: string, instance: string, signal?: AbortSignal) =>
	call<MigrationPlan>('GET', migrationOf(box, instance), undefined, signal);

/** Moves an instance, with its volumes, to a node. */
export const migrateInstance = (box: string, instance: string, node: string) =>
	call<{ operation: string }>('POST', migrationOf(box, instance), { node });

export const getMigration = (box: string, operation: string, signal?: AbortSignal) =>
	call<Migration>('GET', `/api/boxes/${encodeURIComponent(box)}/migrations/${encodeURIComponent(operation)}`, undefined, signal);

export const abortMigration = (box: string, operation: string) =>
	call<{ operation: string }>('POST', `/api/boxes/${encodeURIComponent(box)}/migrations/${encodeURIComponent(operation)}/abort`);

/** Returns a Box to an earlier revision, if it is still at `revision`. */
export const rollBack = (box: string, to: number, revision: number) =>
	call<{ operation: string }>('POST', `/api/boxes/${encodeURIComponent(box)}/rollback`, { to, revision });

/** Whether the master can delete a Box only if it is still as the user saw it; it deletes nothing. */
export const canDeleteBox = async (box: string) =>
	(await call<{ supported: boolean }>('GET', `/api/boxes/${encodeURIComponent(box)}/delete`)).supported;

/** Deletes a Box, if it is still at `revision`. `name` is what the user typed, and the password is their own. */
export const deleteBox = (box: string, name: string, password: string, revision: number) =>
	call<{ operation: string }>('POST', `/api/boxes/${encodeURIComponent(box)}/delete`, { name, password, revision });

export interface Operation {
	phase: string;
	/** phase is final. */
	done: boolean;
	/** Why it failed, or ''. */
	reason: string;
}

export const getOperation = (box: string, id: string, signal?: AbortSignal) =>
	call<Operation>('GET', `/api/boxes/${encodeURIComponent(box)}/operations/${encodeURIComponent(id)}`, undefined, signal);

export const signIn = (name: string, password: string) =>
	send<User>('POST', '/api/session', { name, password });

/** What one new worker needs to join the cluster. The token is a secret: it stays out of storage and URLs. */
export interface JoinToken {
	token: string;
	/** From now. */
	validSeconds: number;
	caSha256: string;
	/** The master's, such as 0.1.62. */
	version: string;
	/** The master, as the portal reaches it. */
	server: string;
}

export const createJoinToken = () => call<JoinToken>('POST', '/api/nodes/join-token');

/** Keeps new instances off a node; those that run there stay. */
export const cordonNode = (node: string) => call<void>('POST', `/api/nodes/${encodeURIComponent(node)}/cordon`);

/** Lets new instances on a node again. `endDrain`: the user knows that this ends its drain. */
export const uncordonNode = (node: string, endDrain: boolean) =>
	call<void>('POST', `/api/nodes/${encodeURIComponent(node)}/uncordon`, { endDrain });

export interface VolumeStatus {
	status: 'Ready' | 'Creating' | 'Missing';
	nodes: string[];
}

/** Asks a node to create a volume. `size`, in bytes, is only checked against its free disk. */
export const createVolume = (name: string, node: string, size: number) => call<void>('POST', '/api/volumes', { name, node, size });

export const getVolume = (name: string, signal?: AbortSignal) =>
	call<VolumeStatus>('GET', `/api/volumes/${encodeURIComponent(name)}`, undefined, signal);

/** What a drain does to an instance. */
export interface DrainInstance {
	id: string;
	node: string;
	outcome: 'moves' | 'stays' | 'stops' | 'finishes';
	reason?: string;
}

export interface DrainWorkload {
	box: string;
	/** Or the CronJob. */
	workload: string;
	cronJob?: boolean;
	replicas: number;
	instances: DrainInstance[];
	/** The nodes that the replacements are expected on. */
	targets?: string[];
	/** Ready on all nodes: now, at the lowest point, and in the end. */
	ready: number;
	minReady: number;
	readyAfter: number;
	downtime: boolean;
	reason?: string;
}

interface Amount {
	cpuMillis: number;
	memBytes: number;
}

export interface DrainTarget {
	name: string;
	/** Why it takes no new instances. */
	unavailable?: string;
	allocatable: Amount;
	allocated: Amount;
	allocatedAfter: Amount;
}

export interface DrainPreview {
	node: string;
	/** Stands for this outcome. */
	version: string;
	draining: boolean;
	/** Boxes that are changing now. */
	busy?: string[];
	workloads: DrainWorkload[];
	nodes: DrainTarget[];
	warnings?: string[];
}

export interface DrainStatus {
	draining: boolean;
	/** Only blocked instances are left. */
	done: boolean;
	remaining: { instance: string; box: string; workload: string; blocked?: string }[];
	/** Boxes with an instance left that nothing moves any more. */
	stopped: string[];
}

const drainOf = (node: string) => `/api/nodes/${encodeURIComponent(node)}/drain`;

export const previewDrain = (node: string) => call<DrainPreview>('GET', `${drainOf(node)}/preview`);

export const getDrain = (node: string, signal?: AbortSignal) => call<DrainStatus>('GET', drainOf(node), undefined, signal);

/** Drains a node, if that still does what the preview with this version showed. */
export const drainNode = (node: string, version: string, password: string) =>
	call<{ operations: { box: string; operation: string }[] }>('POST', drainOf(node), { version, password });

export const signOut = () => call<void>('DELETE', '/api/session');

export const changePassword = (current: string, next: string) =>
	call<User>('POST', '/api/password', { current, new: next });

export interface BoxQuery {
	/** Part of a name. */
	search?: string;
	order?: Order;
	page?: number;
}

export interface BoxPage extends Page {
	items: Box[];
	/** How many Boxes the user may see, without the search. */
	all: number;
}

/** One page of the Boxes: the server searches, sorts, and cuts. */
export function listBoxes({ search, order, page }: BoxQuery = {}, signal?: AbortSignal): Promise<BoxPage> {
	const q = new URLSearchParams();
	if (search) q.set('search', search);
	if (order) q.set('sort', order.column);
	if (order?.down) q.set('down', 'true');
	if (page && page > 1) q.set('page', String(page));
	return call<BoxPage>('GET', `/api/boxes${q.size ? `?${q}` : ''}`, undefined, signal);
}

/** The Boxes in a user's list that do not exist now. */
export const missingBoxes = async (user: string) =>
	(await call<{ items: string[] }>('GET', `/api/users/${encodeURIComponent(user)}/missing-boxes`)).items;

/** One of a node's instances that have not ended. */
export interface NodeInstance {
	id: string;
	box: string;
	/** One of these is set. */
	workload?: string;
	cronJob?: string;
	phase: string;
	ready: boolean;
	stopping: boolean;
}

export const listNodeInstances = (node: string, page: number, signal?: AbortSignal) =>
	call<Page & { items: NodeInstance[] }>('GET', `/api/nodes/${encodeURIComponent(node)}/instances?page=${page}`, undefined, signal);

export const getBox = (name: string, signal?: AbortSignal) =>
	call<BoxDetail>('GET', `/api/boxes/${encodeURIComponent(name)}`, undefined, signal);

/** CPU in cores, or memory or disk in bytes, at regular times. */
export interface UsageSeries {
	/** null where the use is not known, 0 where nothing ran. */
	values: (number | null)[];
	/** Indexes of values that some instances are missing from. */
	partial: number[];
}

export interface UsageHistory {
	/** false when the portal has no Prometheus; the rest is then empty. */
	on: boolean;
	/** The portal looks for the Prometheus of the cluster and turns this on by itself. */
	looking?: boolean;
	/** The time of the first value. */
	start?: string;
	/** Seconds between two values. */
	step: number;
	/** Each value is the average of the step before it. */
	averaged: boolean;
	/** A volume has only disk, and only it and a node have that. */
	cpu?: UsageSeries;
	memory?: UsageSeries;
	disk?: UsageSeries;
}

/** Up to now, or between two times in the form of Date.toISOString. */
export type UsageRange = { range: '1h' | '6h' | '24h' | '7d' } | { from: string; to: string };

/** Whose past usage: the workloads of a Box together, one of them, one instance, one volume, or the whole host of a node. */
export type UsageOf = { node: string } | { box: string; workload?: string; instance?: string; volume?: string };

export function usagePath(of: UsageOf): string {
	if ('node' in of) return `/api/nodes/${encodeURIComponent(of.node)}/usage`;
	const box = `/api/boxes/${encodeURIComponent(of.box)}`;
	if (of.workload !== undefined) return `${box}/workloads/${encodeURIComponent(of.workload)}/usage`;
	if (of.instance !== undefined) return `${box}/instances/${encodeURIComponent(of.instance)}/usage`;
	if (of.volume !== undefined) return `${box}/volumes/${encodeURIComponent(of.volume)}/usage`;
	return `${box}/usage`;
}

/** path is from usagePath. The server checks the range. */
export const getUsageHistory = (path: string, range: UsageRange, signal?: AbortSignal) =>
	call<UsageHistory>('GET', `${path}?${new URLSearchParams({ ...range })}`, undefined, signal);

/** What a revision did to one member of the Box. */
export interface Change {
	kind: string;
	name: string;
	/** added, removed, or changed. */
	change: string;
	/** Only in a comparison: it was made anew, or changed more than once, and can be the same again. */
	maybe?: boolean;
	/** Only the image and the replicas have from and to. maybe is as above. */
	fields: { name: string; from?: string; to?: string; maybe?: boolean }[];
}

/** What differs between two revisions of a Box. */
export interface Comparison {
	from: { revision: number; createdAt: string; caller: string };
	to: { revision: number; createdAt: string; caller: string };
	changes: Change[];
}

/** One row of a Box's history. */
export interface Revision {
	revision: number;
	createdAt: string;
	current: boolean;
	lastSucceeded: boolean;
	/** '' when unknown, as are action and phase. */
	caller: string;
	action: string;
	rolledBackTo?: number;
	phase: string;
	reason: string;
	changes: Change[];
}

export interface History {
	/** Newest first. */
	items: Revision[];
	/** The before of the following page, 0 on the last one. Few or no items do not mean that there are no older ones. */
	next: number;
}

/** query is from historyQuery. */
export const getHistory = (box: string, query: URLSearchParams, signal?: AbortSignal) =>
	call<History>('GET', `/api/boxes/${encodeURIComponent(box)}/revisions?${query}`, undefined, signal);

/** from is the older revision. The server checks both. */
export const getComparison = (box: string, from: string, to: string, signal?: AbortSignal) =>
	call<Comparison>('GET', `/api/boxes/${encodeURIComponent(box)}/comparison?${new URLSearchParams({ from, to })}`, undefined, signal);

export const getSecrets = (box: string, signal?: AbortSignal) =>
	call<Secret[]>('GET', `/api/boxes/${encodeURIComponent(box)}/secrets`, undefined, signal);

export const getInstance = (box: string, id: string, signal?: AbortSignal) =>
	call<InstanceDetail>('GET', `/api/boxes/${encodeURIComponent(box)}/instances/${encodeURIComponent(id)}`, undefined, signal);

export const getWorkload = (box: string, name: string, signal?: AbortSignal) =>
	call<WorkloadDetail>(
		'GET',
		`/api/boxes/${encodeURIComponent(box)}/workloads/${encodeURIComponent(name)}`,
		undefined,
		signal
	);

export const getLogs = (box: string, instance: string, cursor: string, signal?: AbortSignal) =>
	call<LogPage>(
		'GET',
		`/api/boxes/${encodeURIComponent(box)}/instances/${encodeURIComponent(instance)}/logs?${new URLSearchParams({ cursor })}`,
		undefined,
		signal
	);
export const listNodes = async (signal?: AbortSignal) =>
	(await call<{ items: Node[] }>('GET', '/api/nodes', undefined, signal)).items;

/** The certificate that the portal itself uses on the cluster. */
export interface Certificate {
	expires: string;
	/** It is time to renew it. */
	renew: boolean;
	expired: boolean;
}

export const getCertificate = (signal?: AbortSignal) => call<Certificate>('GET', '/api/certificate', undefined, signal);

/** A problem that goes on now. */
export interface Alert {
	id: string;
	kind: 'node_silent' | 'node_disk' | 'certificate' | 'workload_ready' | 'workload_memory' | 'rollout_failed' | 'workload_oom';
	/** NODE, BOX, BOX/WORKLOAD, or portal. */
	target: string;
	detail: string;
	startedAt: string;
}

export interface MailServer {
	/** '' is off. */
	host: string;
	port: number;
	security: 'starttls' | 'tls' | 'none';
	user: string;
	from: string;
	to: string[];
}

export interface AlertSettings {
	silentMinutes: number;
	diskPercent: number;
	certificateDays: number;
	readyMinutes: number;
	memoryPercent: number;
	mail: MailServer;
	hasPassword: boolean;
	/** Only the host: the rest of the address can hold a key. '' is off. */
	webhookHost: string;
}

export type Channel = 'email' | 'webhook';

export interface Alerts {
	active: Alert[];
	settings: AlertSettings;
	/** Why a channel cannot deliver now. */
	problems: Partial<Record<Channel, string>>;
}

export interface AlertChange {
	silentMinutes: number;
	diskPercent: number;
	certificateDays: number;
	readyMinutes: number;
	memoryPercent: number;
	mail: MailServer;
	/** null keeps the current one, as for webhook. */
	password: string | null;
	webhook: string | null;
}

export const getAlerts = (signal?: AbortSignal) => call<Alerts>('GET', '/api/alerts', undefined, signal);
export const saveAlerts = (change: AlertChange) => call<AlertSettings>('PUT', '/api/alerts/settings', change);
/** Sends a test by every channel; '' means that it was sent. */
export const testAlerts = async () => (await call<{ channels: Partial<Record<Channel, string>> }>('POST', '/api/alerts/test')).channels;

export async function listUsers(signal?: AbortSignal): Promise<Account[]> {
	return (await call<{ items: Account[] }>('GET', '/api/users', undefined, signal)).items;
}

const userPath = (name: string) => `/api/users/${encodeURIComponent(name)}`;

/** Returns the new user's first password. */
export async function addUser(name: string, role: Role, boxes: string[] | null): Promise<string> {
	return (await call<{ password: string }>('POST', '/api/users', { name, role, boxes })).password;
}

export const changeUser = (u: Pick<Account, 'name' | 'role' | 'boxes' | 'disabled'>) =>
	call<void>('PUT', userPath(u.name), { role: u.role, boxes: u.boxes, disabled: u.disabled });

export const deleteUser = (name: string) => call<void>('DELETE', userPath(name));

/** Returns the new password. */
export async function resetPassword(name: string): Promise<string> {
	return (await call<{ password: string }>('POST', `${userPath(name)}/password`)).password;
}

/** One line of the activity log. */
export interface Activity {
	id: number;
	at: string;
	user: string;
	action: string;
	target: string;
	result: string;
	/** The client's address; '' for a command on the server. */
	source: string;
}

/** Newest first. before continues after that entry; user keeps to one user. */
export function listActivity(user: string, before = 0): Promise<{ items: Activity[]; more: boolean }> {
	return call('GET', `/api/activity?${new URLSearchParams({ user, before: String(before) })}`);
}
