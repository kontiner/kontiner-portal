import * as api from './api.ts';

/** The signed-in user. undefined: not known yet; null: nobody. */
export const session = $state<{ user: api.User | null | undefined }>({ user: undefined });

/** Nodes run every Box's instances, so a user limited to some Boxes may not see them. */
export const seesNodes = (u: api.User) => u.boxes === null;

/** The server decides; this only avoids a button that cannot work. */
export const mayChange = (u: api.User | null | undefined, box: string) =>
	!box.startsWith('plugin-') && (u?.role === 'admin' || (u?.role === 'operator' && box !== 'portal'));

/** Whether the user may change any Box, or make one. */
export const mayApply = (u: api.User | null | undefined) => u?.role === 'admin' || u?.role === 'operator';

/** Values of environment variables; the server decides. */
export const mayReveal = (u: api.User | null | undefined, box: string) => u?.role === 'admin' || (u?.role === 'operator' && box !== 'portal');

/** The portal cannot delete itself. */
export const mayDelete = (u: api.User | null | undefined, box: string) => u?.role === 'admin' && box !== 'portal' && !box.startsWith('plugin-');

/** Moves an instance to another node: like all that is about nodes, for admins. */
export const mayMigrate = (u: api.User | null | undefined, box: string) => u?.role === 'admin' && !box.startsWith('plugin-');

/** Commands in an instance that no plugin manages. */
export const mayRun = (u: api.User | null | undefined) => u?.role === 'admin';

api.onSignedOut(() => (session.user = null));

export async function load() {
	session.user = await api.getSession();
}

export async function signIn(name: string, password: string) {
	session.user = await api.signIn(name, password);
}

export async function changePassword(current: string, next: string) {
	session.user = await api.changePassword(current, next);
}

export async function signOut() {
	await api.signOut();
	session.user = null;
}
