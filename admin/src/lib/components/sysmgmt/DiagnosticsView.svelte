<script lang="ts">
	import { Search, MapPin } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let op = $state('diag.ping');
	let target = $state('1.1.1.1');
	let output = $state('');
	let busy = $state(false);

	async function runDiag() {
		busy = true;
		output = 'Running...';
		try {
			const resp = await sysMgmtCall<{ output?: string; location?: Record<string, unknown> }>(deviceId, {
				op,
				diag_target: target
			});
			output = resp.output || JSON.stringify(resp.location ?? resp, null, 2);
		} catch (err) {
			output = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function fetchLocation() {
		busy = true;
		output = 'Fetching device location...';
		try {
			const resp = await sysMgmtCall<{ location?: Record<string, unknown> }>(deviceId, { op: 'loc.get' });
			output = JSON.stringify(resp.location ?? resp, null, 2);
		} catch (err) {
			output = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}
</script>

<div class="space-y-4">
	<div class="flex flex-wrap items-center gap-2">
		<Select bind:value={op}>
			<option value="diag.ping">Ping</option>
			<option value="diag.dns">DNS Lookup</option>
			<option value="diag.traceroute">Traceroute</option>
			<option value="diag.http">HTTP Check</option>
		</Select>
		<Input bind:value={target} placeholder="Host or URL..." class="max-w-sm" />
		<Button variant="default" onclick={runDiag} disabled={busy}><Search class="h-3.5 w-3.5" /> Run</Button>
		<Button variant="secondary" onclick={fetchLocation} disabled={busy}><MapPin class="h-3.5 w-3.5" /> Get Location</Button>
	</div>

	<pre class="rounded-md border border-border bg-surface p-4 text-xs font-mono whitespace-pre-wrap overflow-x-auto min-h-48">{output || 'Run a diagnostic test or fetch device location.'}</pre>
</div>
