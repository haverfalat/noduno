<script lang="ts">
	import { bgTasks } from '$stores/bgTasks.svelte';
	import { untrack } from 'svelte';
	import { ShieldAlert, Unlock, Check } from 'lucide-svelte';
	import { api } from '$api/client';
	import { sysMgmtCall } from '$api/session';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface LockState {
		internet_disabled: boolean;
		screen_locked: boolean;
		input_locked: boolean;
		monitor_off: boolean;
		lock_message?: string;
	}

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	let { open = $bindable(), targets, onclose }: Props = $props();

	let internetDisabled = $state(false);
	let screenLocked = $state(false);
	let inputLocked = $state(false);
	let monitorOff = $state(false);
	let lockMessage = $state('');
	let status = $state('');
	let busy = $state(false);

	const singleTarget = $derived(targets.length === 1 ? targets[0] : null);

	function summarize(st?: LockState): string {
		if (!st) return 'No active restrictions';
		const active: string[] = [];
		if (st.internet_disabled) active.push('Internet Blocked');
		if (st.screen_locked) active.push('Screen Locked');
		if (st.input_locked) active.push('Input Locked');
		if (st.monitor_off) active.push('Monitor Off');
		return active.length ? active.join(' + ') : 'Unlocked (all restrictions cleared)';
	}

	async function loadCurrent() {
		if (!singleTarget || !singleTarget.Online) {
			status = targets.length > 1 ? `Configure restrictions for ${targets.length} selected device(s).` : 'Device is offline.';
			return;
		}
		status = 'Checking current restriction state...';
		try {
			const resp = await sysMgmtCall<{ lock?: LockState }>(singleTarget.ID, { op: 'lock.status' });
			if (resp.lock) {
				internetDisabled = !!resp.lock.internet_disabled;
				screenLocked = !!resp.lock.screen_locked;
				inputLocked = !!resp.lock.input_locked;
				monitorOff = !!resp.lock.monitor_off;
				lockMessage = resp.lock.lock_message ?? '';
			}
			status = `Current: ${summarize(resp.lock)}`;
		} catch (err) {
			status = `Unable to query lock state: ${err instanceof Error ? err.message : String(err)}`;
		}
	}

	async function applyState(st: LockState) {
		if (targets.length === 0) return;
		busy = true;
		status = 'Applying restrictions...';
		const task = bgTasks.begin({ kind: 'task', label: 'Applying restrictions to ' + targets.length + ' device(s)' });
		try {
			if (singleTarget) {
				const resp = await sysMgmtCall<{ lock?: LockState }>(singleTarget.ID, {
					op: 'lock.apply',
					lock: st
				});
				if (resp.lock) {
					internetDisabled = !!resp.lock.internet_disabled;
					screenLocked = !!resp.lock.screen_locked;
					inputLocked = !!resp.lock.input_locked;
					monitorOff = !!resp.lock.monitor_off;
					lockMessage = resp.lock.lock_message ?? '';
				}
				status = `Active: ${summarize(resp.lock ?? st)}`;
			} else {
				await api.post('/bulk/actions', {
					action_id: 'device.restrict',
					device_ids: targets.map((d) => d.ID),
					params: {
						internet_disabled: String(st.internet_disabled),
						screen_locked: String(st.screen_locked),
						input_locked: String(st.input_locked),
						monitor_off: String(st.monitor_off),
						lock_message: st.lock_message ?? ''
					}
				});
				status = `Queued restrictions on ${targets.length} device(s).`;
			}
		} catch (err) {
			status = `Error: ${err instanceof Error ? err.message : String(err)}`;
		} finally {
			busy = false;
			task.finish();
		}
	}

	function applyFocusPreset() {
		internetDisabled = true;
		screenLocked = true;
		inputLocked = true;
		monitorOff = false;
	}

	function applyBlackoutPreset() {
		internetDisabled = true;
		screenLocked = true;
		inputLocked = true;
		monitorOff = true;
	}

	function unlockAll() {
		internetDisabled = false;
		screenLocked = false;
		inputLocked = false;
		monitorOff = false;
		void applyState({
			internet_disabled: false,
			screen_locked: false,
			input_locked: false,
			monitor_off: false,
			lock_message: ''
		});
	}

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => void loadCurrent());
		} else if (!isOpen) {
			wasOpen = false;
		}
	});
</script>

<Modal
	bind:open
	title={singleTarget ? `Device Restrictions, ${singleTarget.Host}` : `Device Restrictions (${targets.length} devices)`}
	widthClass="max-w-xl"
	{onclose}
>
	<div class="space-y-3.5 text-xs">
		{#if status}
			<div class="rounded-md border border-border bg-surface-alt/50 px-3 py-2 text-muted-foreground">
				{status}
			</div>
		{/if}

		<div class="space-y-2.5">
			<label class="flex items-start gap-2.5 cursor-pointer">
				<input type="checkbox" bind:checked={internetDisabled} class="mt-0.5 accent-primary" />
				<span>Disable Internet (keeps Noduno API &amp; remote control connected)</span>
			</label>
			<label class="flex items-start gap-2.5 cursor-pointer">
				<input type="checkbox" bind:checked={screenLocked} class="mt-0.5 accent-primary" />
				<span>Lock Screen Overlay (fullscreen lock icon + message, blocks Task Manager)</span>
			</label>
			<label class="flex items-start gap-2.5 cursor-pointer">
				<input type="checkbox" bind:checked={inputLocked} class="mt-0.5 accent-primary" />
				<span>Lock Keyboard &amp; Mouse Input (remote Admin control still works)</span>
			</label>
			<label class="flex items-start gap-2.5 cursor-pointer">
				<input type="checkbox" bind:checked={monitorOff} class="mt-0.5 accent-primary" />
				<span>Disable Monitor (blackout + locked until Admin re-enables)</span>
			</label>
		</div>

		<label class="block space-y-1">
			<span class="text-muted-foreground">Lock Message</span>
			<Input bind:value={lockMessage} placeholder="Optional message shown on lock screen..." />
		</label>

		<div class="flex flex-wrap items-center gap-2 pt-1">
			<Button size="sm" variant="secondary" onclick={applyFocusPreset}>
				<ShieldAlert class="h-3.5 w-3.5" /> Preset: Focus Lock (Net + Screen + Input)
			</Button>
			<Button size="sm" variant="secondary" onclick={applyBlackoutPreset}>
				<ShieldAlert class="h-3.5 w-3.5" /> Preset: Blackout (All)
			</Button>
		</div>
	</div>

	{#snippet footer()}
		<Button variant="secondary" onclick={unlockAll} disabled={busy}>
			<Unlock class="h-3.5 w-3.5" /> {singleTarget ? 'Unlock All' : 'Unlock All Targets'}
		</Button>
		<Button variant="ghost" onclick={onclose}>Close</Button>
		<Button
			variant="default"
			disabled={busy || targets.length === 0}
			onclick={() =>
				applyState({
					internet_disabled: internetDisabled,
					screen_locked: screenLocked,
					input_locked: inputLocked,
					monitor_off: monitorOff,
					lock_message: lockMessage.trim()
				})}
		>
			<Check class="h-3.5 w-3.5" /> {singleTarget ? 'Apply Combination' : 'Apply to Targets'}
		</Button>
	{/snippet}
</Modal>
