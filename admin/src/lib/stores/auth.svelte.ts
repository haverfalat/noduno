import { api, configureApi } from '$api/client';

const STORAGE_KEY = 'noduno.admin.auth';

interface StoredAuth {
	taskScope?: string;
	server: string;
	token: string;
	username: string;
	password?: string;
	remember?: boolean;
	admin: boolean;
}

function loadStored(): StoredAuth {
	try {
		const raw = localStorage.getItem(STORAGE_KEY);
		if (raw) return JSON.parse(raw);
	} catch {
		// ignore storage errors
	}
	const isTauriOrigin =
		typeof window !== 'undefined' &&
		(window.location.hostname === 'tauri.localhost' || window.location.protocol === 'tauri:');
	const defaultServer =
		typeof window !== 'undefined' && window.location.protocol.startsWith('http') && !isTauriOrigin
			? window.location.origin
			: 'http://127.0.0.1:8787';
	return { server: defaultServer, token: '', username: '', admin: false };
}

function newScope() {
	return crypto.getRandomValues(new Uint32Array(4)).join('-');
}

class AuthStore {
	taskScope = $state('');
	server = $state('');
	token = $state('');
	username = $state('');
	savedPassword = $state('');
	remember = $state(true);
	admin = $state(false);

	constructor() {
		const s = loadStored();
		this.taskScope = s.taskScope ?? '';
		this.server = s.server;
		this.token = s.token;
		this.username = s.username;
		this.savedPassword = s.password ?? '';
		this.remember = s.remember ?? true;
		this.admin = s.admin;
		if (this.token && !this.taskScope) {
			this.taskScope = newScope();
			this.persist();
		}
		configureApi(
			() => ({ server: this.server, token: this.token }),
			() => this.clear()
		);
	}

	watchSession() {
		const changed = (event: StorageEvent) => {
			if (event.key !== STORAGE_KEY && event.key !== null) return;
			if (loadStored().taskScope !== this.taskScope) {
				this.taskScope = '';
				this.token = '';
				this.admin = false;
			}
		};
		window.addEventListener('storage', changed);
		return () => window.removeEventListener('storage', changed);
	}

	get authenticated() {
		return this.token !== '';
	}

	persist() {
		try {
			localStorage.setItem(
				STORAGE_KEY,
				JSON.stringify({
					taskScope: this.taskScope,
					server: this.server,
					token: this.token,
					username: this.username,
					password: this.remember ? this.savedPassword : '',
					remember: this.remember,
					admin: this.admin
				})
			);
		} catch {
			// ignore
		}
	}

	async login(server: string, username: string, password: string, remember = this.remember) {
		this.server = server.trim().replace(/\/+$/, '');
		const res = await api.post<{ Token: string; Admin: boolean }>('/login', {
			Username: username.trim(),
			Password: password
		});
		this.taskScope = newScope();
		this.token = res.Token;
		this.username = username.trim();
		this.remember = remember;
		this.savedPassword = remember ? password : '';
		this.admin = res.Admin;
		this.persist();
	}

	async logout() {
		try {
			await api.post('/logout');
		} catch {
			// ignore network errors on logout
		}
		if (!this.remember) {
			this.savedPassword = '';
		}
		this.clear();
	}

	clear() {
		this.taskScope = '';
		this.token = '';
		this.admin = false;
		this.persist();
	}
}

export const auth = new AuthStore();
