import * as api from './api.ts';

/** The signed-in user. undefined: not known yet; null: nobody. */
export const session = $state<{ user: api.User | null | undefined }>({ user: undefined });

/** Nodes run every Box's instances, so a user limited to some Boxes may not see them. */
export const seesNodes = (u: api.User) => u.boxes === null;

/** The server decides; this only avoids a button that cannot work. */
export const mayChange = (u: api.User | null | undefined, w: Pick<api.WorkloadDetail, 'box' | 'plugin'>) =>
	!w.plugin && (u?.role === 'admin' || (u?.role === 'operator' && w.box !== 'portal'));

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
