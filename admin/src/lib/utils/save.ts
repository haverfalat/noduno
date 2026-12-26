import { downloadBlob } from '$utils/media';

function tauriInvoke<T>(cmd: string, args: Record<string, unknown>): Promise<T> | null {
	if (typeof window === 'undefined') return null;
	const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a: unknown) => Promise<T> } })
		.__TAURI_INTERNALS__?.invoke;
	return inv ? inv(cmd, args) : null;
}

export async function autoSaveRecording(blob: Blob, filename: string, host: string): Promise<string> {
	const bytes = Array.from(new Uint8Array(await blob.arrayBuffer()));
	const p = tauriInvoke<string>('save_recording', { host: host || 'device', filename, data: bytes });
	if (p) {
		try {
			const savedPath = await p;
			return `Saved to ${savedPath}`;
		} catch {
			// fall back to browser download
		}
	}
	downloadBlob(blob, filename);
	return `Saved ${filename}`;
}

export async function saveWithDialog(blob: Blob, defaultName: string): Promise<string | null> {
	const bytes = Array.from(new Uint8Array(await blob.arrayBuffer()));
	const p = tauriInvoke<string | null>('save_file_as', { defaultName, data: bytes });
	if (p) {
		const savedPath = await p;
		return savedPath ? `Saved successfully to ${savedPath}` : null;
	}
	downloadBlob(blob, defaultName);
	return `Saved successfully: ${defaultName}`;
}

export async function saveFolderFromZip(zipBytes: Uint8Array, folderName: string): Promise<string | null> {
	const p = tauriInvoke<string | null>('save_zip_as_folder', {
		folderName,
		data: Array.from(zipBytes)
	});
	if (p) {
		const savedDir = await p;
		return savedDir ? `Saved folder to ${savedDir}` : null;
	}
	const copy = new Uint8Array(zipBytes.byteLength);
	copy.set(zipBytes);
	const zipName = `${folderName || 'folder'}.zip`;
	downloadBlob(new Blob([copy], { type: 'application/zip' }), zipName);
	return `Saved successfully: ${zipName}`;
}
