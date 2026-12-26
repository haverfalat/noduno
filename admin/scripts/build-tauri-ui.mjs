import { spawnSync } from 'node:child_process';

const res = spawnSync('bun', ['run', 'vite', 'build'], {
	stdio: 'inherit',
	shell: true,
	env: { ...process.env, TAURI_BUILD: '1' }
});
process.exit(res.status ?? 1);
