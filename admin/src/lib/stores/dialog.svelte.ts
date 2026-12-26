export type DialogKind = 'confirm' | 'prompt';

export interface ActiveDialog {
	kind: DialogKind;
	title: string;
	message: string;
	defaultValue: string;
	resolve: (val: boolean | string | null) => void;
}

class DialogStore {
	current = $state<ActiveDialog | null>(null);

	confirm(message: string, title = 'Confirm'): Promise<boolean> {
		return new Promise<boolean>((resolve) => {
			this.current = {
				kind: 'confirm',
				title,
				message,
				defaultValue: '',
				resolve: (v) => resolve(Boolean(v))
			};
		});
	}

	prompt(message: string, defaultValue = '', title = 'Input'): Promise<string | null> {
		return new Promise<string | null>((resolve) => {
			this.current = {
				kind: 'prompt',
				title,
				message,
				defaultValue,
				resolve: (v) => resolve(typeof v === 'string' ? v : null)
			};
		});
	}

	finish(value: boolean | string | null) {
		const cur = this.current;
		this.current = null;
		cur?.resolve(value);
	}
}

export const dialogStore = new DialogStore();
export const confirmDialog = (message: string, title = 'Confirm') => dialogStore.confirm(message, title);
export const promptDialog = (message: string, defaultValue = '', title = 'Input') =>
	dialogStore.prompt(message, defaultValue, title);
