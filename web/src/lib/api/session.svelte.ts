import { ask, onSignInNeeded, Problem } from './client';
import type { SignIn, User } from './types';

type State = 'starting' | 'setup' | 'signed-out' | 'signed-in' | 'proxy' | 'unreachable';

// 'Firefox on Windows' stands in the list of devices later, so people know which one to sign out.
function browserLabel(): string {
	const agent = typeof navigator === 'undefined' ? '' : navigator.userAgent;
	// Edge and Opera can also say Chrome, and Chrome can say Safari.
	const browsers = [
		['Edge', /Edg(?:e|A|iOS)?\//],
		['Opera', /(?:OPR|Opera|OPiOS)\//],
		['Firefox', /(?:Firefox|FxiOS)\//],
		['Chrome', /(?:Chrome|CriOS)\//],
		['Safari', /Safari\//]
	] as const;
	// Android and Apple phones can also name the systems they are based on.
	const systems = [
		['Windows', /Windows/],
		['Android', /Android/],
		['iPad', /iPad/],
		['iPhone', /iPhone/],
		['macOS', /Macintosh|Mac OS X/],
		['Linux', /Linux/]
	] as const;
	const browser = browsers.find(([, pattern]) => pattern.test(agent))?.[0];
	const system = systems.find(([, pattern]) => pattern.test(agent))?.[0];

	if (!browser) {
		return 'Browser';
	}

	return system ? `${browser} on ${system}` : browser;
}

// Session knows whether somebody is signed in. The cookie itself is invisible to scripts, so only the server can tell.
// The browser remembers only yes or no, so the hint is still there after a reload. The password itself is never kept.
const markKey = 'almagest-made-password';

function readMark(): boolean {
	try {
		return localStorage.getItem(markKey) !== null;
	} catch {
		// Some browsers allow no saved data.
		return false;
	}
}

class Session {
	state = $state<State>('starting');
	user = $state<User | null>(null);
	// True after a sign-in with a password that Almagest made.
	#made = $state(readMark());

	constructor() {
		onSignInNeeded((kind) => this.#forget(kind === 'setup-needed' ? 'setup' : 'signed-out'));
	}

	get passwordIsMade(): boolean {
		return this.#made;
	}

	get isOwner(): boolean {
		return this.user?.role === 'owner';
	}

	// 'proxy' and 'unreachable' have a button that calls this again.
	async start(): Promise<void> {
		try {
			this.#remember(await ask('getCurrentSignIn'));
		} catch (error) {
			const kind = error instanceof Problem ? error.kind : undefined;

			switch (kind) {
				case 'setup-needed':
					this.#forget('setup');
					break;
				case 'sign-in-needed':
					this.#forget('signed-out');
					break;
				case 'proxy-not-trusted':
					this.#forget('proxy');
					break;
				default:
					this.#forget('unreachable');
			}
		}
	}

	async signIn(username: string, password: string): Promise<void> {
		const label = browserLabel();
		this.#remember(await ask('logIn', { body: { username, password, label } }));
		// "K7QMX-2RVTA-PLN4C-WZ3HD" has the form of such a password. Nobody chooses one like it by hand.
		this.#mark(/^[A-Z2-7]{5}(-[A-Z2-7]{5}){3}$/.test(password));
	}

	async changePassword(oldPassword: string, newPassword: string): Promise<void> {
		await ask('changePassword', { body: { oldPassword, newPassword } });
		this.#mark(false);
	}

	async setUp(code: string, username: string, password: string): Promise<void> {
		try {
			await ask('setUpOwner', { body: { code, username, password } });
		} catch (error) {
			if (error instanceof Problem && error.kind === 'setup-done') {
				this.#forget('signed-out');
			}

			throw error;
		}

		try {
			await this.signIn(username, password);
		} catch (error) {
			// The account exists now, so the person can try again without the code.
			this.#forget('signed-out');
			throw error;
		}
	}

	async signOut(): Promise<void> {
		try {
			await ask('logOut');
		} catch (error) {
			// 401 means that this sign-in was over already. With every other mistake the cookie may still work.
			if (!(error instanceof Problem) || error.status !== 401) {
				throw error;
			}
		}

		this.#forget('signed-out');
	}

	#mark(made: boolean): void {
		this.#made = made;

		try {
			if (made) {
				localStorage.setItem(markKey, 'yes');
			} else {
				localStorage.removeItem(markKey);
			}
		} catch {
			// Then the hint is there until the next reload.
		}
	}

	#remember(signIn: SignIn): void {
		this.user = signIn.user;
		this.state = 'signed-in';
	}

	#forget(state: Exclude<State, 'starting' | 'signed-in'>): void {
		this.user = null;
		this.#mark(false);
		this.state = state;
	}
}

// There is one for the whole page.
export const session = new Session();
