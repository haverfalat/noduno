declare module '@novnc/novnc' {
	export interface RFBOptions {
		shared?: boolean;
		credentials?: {
			username?: string;
			password?: string;
			target?: string;
		};
		repeaterID?: string;
		wsProtocols?: string[];
	}

	export default class RFB extends EventTarget {
		constructor(target: HTMLElement, urlOrChannel: string | WebSocket, options?: RFBOptions);
		viewOnly: boolean;
		scaleViewport: boolean;
		resizeSession: boolean;
		clipViewport: boolean;
		background: string;
		qualityLevel: number;
		compressionLevel: number;
		disconnect(): void;
		sendCtrlAltDel(): void;
		sendCredentials(credentials: { username?: string; password?: string; target?: string }): void;
		clipboardPasteFrom(text: string): void;
		focus(): void;
	}
}
