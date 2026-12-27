<script lang="ts">
	import { trackBatch } from '$stores/bgTasks.svelte';
	import { Play } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import type { Device } from '$api/types';
	import Modal from '$components/ui/Modal.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Switch from '$components/ui/Switch.svelte';
	import Badge from '$components/ui/Badge.svelte';

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	let { open = $bindable(false), targets, onclose }: Props = $props();
	let opType = $state<'popup' | 'lock' | 'unlock' | 'url' | 'restart_agent' | 'reboot' | 'shutdown'>('popup');
	let popupTitle = $state('Notice from Administrator');
	let popupMsg = $state('');
	let targetUrl = $state('https://');
	let lockScreen = $state(true);
	let lockInput = $state(false);
	let lockNet = $state(false);
	let running = $state(false);
	let results = $state<{ host: string; status: 'ok' | 'error' | 'skipped'; detail: string }[]>([]);

	async function execute() {
		running = true;
		results = [];
		const list = targets;
		await trackBatch('Bulk action on ' + list.length + ' devices',
			list.map(async (d) => {
				if (!d.Online) {
					results = [...results, { host: d.Host, status: 'skipped', detail: 'Offline' }];
					return;
				}
				try {
					let frame: Record<string, unknown> = {};
					switch (opType) {
						case 'popup':
							frame = { op: 'ui.popup', popup: { title: popupTitle, message: popupMsg, buttons: ['OK'] } };
							break;
						case 'lock':
							frame = { op: 'lock.apply', lock: { screen_locked: lockScreen, input_locked: lockInput, internet_disabled: lockNet } };
							break;
						case 'unlock':
							frame = { op: 'lock.clear' };
							break;
						case 'url':
							frame = { op: 'open.url', path: targetUrl };
							break;
						case 'restart_agent':
							frame = { op: 'agent.restart' };
							break;
						case 'reboot':
							frame = { op: 'power.action', power_action: 'reboot' };
							break;
						case 'shutdown':
							frame = { op: 'power.action', power_action: 'shutdown' };
							break;
					}
					await sysMgmtCall(d.ID, frame, 25000);
					results = [...results, { host: d.Host, status: 'ok', detail: 'Completed' }];
				} catch (err) {
					results = [...results, { host: d.Host, status: 'error', detail: err instanceof Error ? err.message : String(err) }];
				}
			})
		);
		running = false;
	}
</script>

<Modal bind:open title={`Bulk Action (${targets.length} target${targets.length === 1 ? '' : 's'})`} widthClass="max-w-2xl" {onclose}>
	<div class="space-y-4">
		<label class="block space-y-1">
			<span class="text-xs text-muted-foreground">Action</span>
			<Select bind:value={opType} class="w-full">
				<option value="popup">Send Popup Message</option>
				<option value="lock">Apply Device Restrictions</option>
				<option value="unlock">Clear All Restrictions</option>
				<option value="url">Open Website URL</option>
				<option value="restart_agent">Restart Noduno Agent</option>
				<option value="reboot">Reboot Computers</option>
				<option value="shutdown">Shutdown Computers</option>
			</Select>
		</label>

		{#if opType === 'popup'}
			<Input bind:value={popupTitle} placeholder="Popup title" />
			<textarea
				bind:value={popupMsg}
				rows="3"
				placeholder="Message..."
				class="w-full rounded-md border border-border bg-muted p-2.5 text-sm text-foreground"
			></textarea>
		{:else if opType === 'lock'}
			<div class="space-y-2">
				<Switch bind:checked={lockScreen} label="Lock Screen Overlay" />
				<Switch bind:checked={lockInput} label="Block Input" />
				<Switch bind:checked={lockNet} label="Disable Internet" />
			</div>
		{:else if opType === 'url'}
			<Input bind:value={targetUrl} placeholder="https://example.com" />
		{/if}

		{#if results.length > 0}
			<div class="rounded-md border border-border overflow-hidden max-h-52 overflow-y-auto">
				<table class="w-full text-xs">
					<thead class="bg-surface-alt text-muted-foreground">
						<tr><th class="text-left px-2.5 py-1.5">Host</th><th class="text-left px-2.5 py-1.5">Status</th><th class="text-left px-2.5 py-1.5">Detail</th></tr>
					</thead>
					<tbody class="divide-y divide-border/50">
						{#each results as r}
							<tr>
								<td class="px-2.5 py-1.5 font-medium">{r.host}</td>
								<td class="px-2.5 py-1.5"><Badge variant={r.status === 'ok' ? 'success' : r.status === 'error' ? 'destructive' : 'muted'}>{r.status}</Badge></td>
								<td class="px-2.5 py-1.5 text-muted-foreground">{r.detail}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={onclose}>Close</Button>
		<Button variant="default" onclick={execute} disabled={running || targets.length === 0}>
			<Play class="h-3.5 w-3.5" /> {running ? 'Running...' : `Run on ${targets.length} Device(s)`}
		</Button>
	{/snippet}
</Modal>
