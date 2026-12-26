<script lang="ts">
	import { onMount } from 'svelte';
	import { Terminal } from '@xterm/xterm';
	import { FitAddon } from '@xterm/addon-fit';
	import '@xterm/xterm/css/xterm.css';
	import { Square, RotateCw, List, Bookmark } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import type { Device, ProcessInfo } from '$api/types';
	import { decodeBase64, encodeBase64 } from '$utils/media';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';
	import TerminalProcsModal from './TerminalProcsModal.svelte';
	import TerminalCommandsModal from './TerminalCommandsModal.svelte';

	interface Props {
		device: Device;
	}

	let { device }: Props = $props();
	let hostEl = $state<HTMLDivElement | null>(null);
	let term: Terminal | null = null;
	let fitAddon: FitAddon | null = null;
	let session: RemoteSession | null = null;

	let connected = $state(false);
	let status = $state('Connecting...');
	let selectedContext = $state<'system' | 'agent'>('agent');
	let selectedUser = $state('');
	let elevated = $state(false);
	let accounts = $state<string[]>([]);
	let procsOpen = $state(false);
	let procs = $state<ProcessInfo[]>([]);
	let cmdsOpen = $state(false);

	const isWindows = $derived(device.OS === 'windows');

	$effect(() => {
		if (!selectedUser) {
			selectedUser = device.Username || '';
			selectedContext = device.OS === 'windows' ? 'system' : 'agent';
			accounts =
				device.OS !== 'windows' && device.Username && device.Username !== 'root'
					? [device.Username, 'root']
					: device.Username ? [device.Username] : [];
		}
	});

	function formatWinContext(wc: { Account?: string; SessionID?: number | null } | undefined): string {
		if (!wc) return 'Windows terminal, execution identity unconfirmed';
		const account = wc.Account || 'Account unknown';
		if (wc.SessionID === undefined || wc.SessionID === null) return `Windows session unknown, ${account}`;
		if (wc.SessionID === 0) return `Service session 0, ${account}`;
		return `Interactive session ${wc.SessionID}, ${account}`;
	}

	function onContextChange(val: string) {
		selectedContext = val === 'system' ? 'system' : 'agent';
		if (!isWindows) {
			selectedUser = selectedContext === 'system' ? 'root' : device.Username;
			elevated = selectedContext === 'system';
		}
	}

	async function connect() {
		disconnect();
		term?.reset();
		const reqUser = selectedUser || device.Username;
		const reqCtx = selectedContext;
		const reqElev = elevated;
		status = `Connecting (${reqUser}${reqElev ? ' elevated' : ''})...`;
		try {
			const s = await openSession(device.ID, 'terminal');
			session = s;
			connected = true;
			fitAddon?.fit();
			s.send({ Kind: 'accounts' });
			s.send({ Kind: 'open', Columns: term?.cols ?? 120, Rows: term?.rows ?? 30, User: reqUser, Context: reqCtx, Elevated: reqElev });
			status = isWindows ? formatWinContext(undefined) : `Connected, runs as ${reqUser}${reqElev ? ' (elevated)' : ''}`;

			s.onMessage((msg) => {
				if (msg.Kind === 'output' && typeof msg.Data === 'string') term?.write(decodeBase64(msg.Data));
				else if (msg.Kind === 'context' && isWindows) status = formatWinContext(msg.WindowsContext as { Account?: string; SessionID?: number | null } | undefined);
				else if (msg.Kind === 'accounts' && Array.isArray(msg.Accounts) && msg.Accounts.length > 0) accounts = msg.Accounts as string[];
				else if (msg.Kind === 'proc.list' && Array.isArray(msg.Processes)) procs = msg.Processes as ProcessInfo[];
				else if (msg.Kind === 'exit') {
					term?.writeln(`\r\n[Exited, code ${msg.Exit ?? 0}]`);
					status = `Exited, code ${msg.Exit ?? 0}`;
					disconnect();
				} else if (typeof msg.Error === 'string' && msg.Error) {
					status = `Error: ${msg.Error}`;
					term?.writeln(`\r\n[Error: ${msg.Error}]`);
				}
			});
			s.onClose(() => {
				if (session === s) { session = null; connected = false; status = 'Disconnected'; }
			});
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			connected = false;
		}
	}

	function disconnect() {
		if (session) { session.close(); session = null; }
		connected = false;
	}

	onMount(() => {
		term = new Terminal({
			cursorBlink: true,
			fontSize: 13,
			fontFamily: 'Consolas, "Cascadia Code", Menlo, monospace',
			theme: { background: '#0b0b0d', foreground: '#e4e4e7' }
		});
		fitAddon = new FitAddon();
		term.loadAddon(fitAddon);
		if (hostEl) { term.open(hostEl); fitAddon.fit(); }
		term.onData((data) => {
			if (connected) session?.send({ Kind: 'input', Data: encodeBase64(new TextEncoder().encode(data)) });
		});
		const onResize = () => {
			fitAddon?.fit();
			if (connected && term) session?.send({ Kind: 'resize', Rows: term.rows, Columns: term.cols });
		};
		window.addEventListener('resize', onResize);
		void connect();
		return () => { window.removeEventListener('resize', onResize); disconnect(); term?.dispose(); };
	});
</script>

<div class="rounded-md border border-border bg-surface flex flex-col overflow-hidden h-[76vh]">
	<div class="shrink-0 border-b border-border px-3 py-2 flex flex-wrap items-center gap-2">
		<span class="text-xs text-muted-foreground">Context</span>
		<Select value={selectedContext} onchange={(e) => onContextChange((e.target as HTMLSelectElement).value)} class="w-auto min-w-32">
			{#if isWindows}
				<option value="system">System</option>
				<option value="agent">User</option>
			{:else}
				<option value="agent">User ({device.Username || 'user'})</option>
				<option value="system">System (root)</option>
			{/if}
		</Select>
		{#if !isWindows}
			<Select bind:value={selectedUser} class="w-auto min-w-28">
				{#each accounts as acc}<option value={acc}>{acc}</option>{/each}
			</Select>
			<label class="inline-flex items-center gap-1.5 px-2 h-7 text-xs cursor-pointer select-none">
				<input type="checkbox" bind:checked={elevated} class="accent-primary" /> Elevated
			</label>
		{/if}
		<Button size="sm" variant="default" onclick={connect}><RotateCw class="h-3.5 w-3.5" /> Restart shell</Button>
		{#if connected}
			<Button size="sm" variant="destructive" onclick={disconnect}><Square class="h-3.5 w-3.5" /> Disconnect</Button>
		{/if}
		<Button size="sm" variant="secondary" onclick={() => { procsOpen = true; session?.send({ Kind: 'proc.list' }); }} disabled={!connected}>
			<List class="h-3.5 w-3.5" /> Processes
		</Button>
		<Button size="sm" variant="secondary" onclick={() => (cmdsOpen = true)}>
			<Bookmark class="h-3.5 w-3.5" /> Saved Commands
		</Button>
	</div>

	<div bind:this={hostEl} class="flex-1 min-h-0 bg-[#0b0b0d] p-2"></div>
	<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center">
		<span class="truncate">{status}</span>
	</div>
</div>

<TerminalProcsModal
	bind:open={procsOpen}
	host={device.Host}
	{procs}
	onRefresh={() => session?.send({ Kind: 'proc.list' })}
	onKill={(pids) => {
		for (const pid of pids) session?.send({ Kind: 'proc.kill', PID: pid });
		setTimeout(() => session?.send({ Kind: 'proc.list' }), 400);
	}}
	onclose={() => (procsOpen = false)}
/>

<TerminalCommandsModal
	bind:open={cmdsOpen}
	host={device.Host}
	{connected}
	onRun={(script) => {
		const txt = script.endsWith('\n') ? script : `${script}\n`;
		session?.send({ Kind: 'input', Data: encodeBase64(new TextEncoder().encode(txt)) });
	}}
	onclose={() => (cmdsOpen = false)}
/>
