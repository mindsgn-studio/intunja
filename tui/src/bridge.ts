import {spawn, type ChildProcessWithoutNullStreams} from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import readline from 'node:readline';
import {fileURLToPath} from 'node:url';

export type BridgeFile = {
	path: string;
	size: number;
	chunks: number;
	completed: number;
	started: boolean;
	percent: number;
};

export type BridgeTorrent = {
	infoHash: string;
	name: string;
	loaded: boolean;
	downloaded: number;
	size: number;
	started: boolean;
	dropped: boolean;
	percent: number;
	downloadRate: number;
	files: BridgeFile[];
};

export type BridgeSnapshot = {
	version: string;
	config: {
		autoStart: boolean;
		disableEncryption: boolean;
		downloadDirectory: string;
		enableUpload: boolean;
		enableSeeding: boolean;
		incomingPort: number;
	};
	torrents: BridgeTorrent[];
};

type BridgeRequest = {
	id?: string;
	command: 'snapshot' | 'addMagnet' | 'startTorrent' | 'stopTorrent' | 'deleteTorrent';
	magnetUri?: string;
	infoHash?: string;
};

type BridgeResponse = {
	id?: string;
	ok: boolean;
	error?: string;
	snapshot?: BridgeSnapshot;
};

type BridgeOptions = {
	onStderrLine?: (line: string) => void;
};

type PendingRequest = {
	resolve: (value: BridgeResponse) => void;
	reject: (reason?: unknown) => void;
};

function resolveBridgeCommand(): {command: string; args: string[]; cwd: string} {
	const appRoot = path.resolve(fileURLToPath(new URL('..', import.meta.url)));
	const repoRoot = path.resolve(appRoot, '..');
	const coreDir = path.join(repoRoot, 'core');

	const override = process.env.INTUNJA_BRIDGE_BIN;
	if (override) {
		return {
			command: override,
			args: ['bridge'],
			cwd: coreDir
		};
	}

	const compiledBinary = path.join(coreDir, 'intunja');
	if (fs.existsSync(compiledBinary)) {
		return {
			command: compiledBinary,
			args: ['bridge'],
			cwd: coreDir
		};
	}

	return {
		command: 'go',
		args: ['run', '.', 'bridge'],
		cwd: coreDir
	};
}

export class BridgeClient {
	private readonly pending = new Map<string, PendingRequest>();
	private readonly options: BridgeOptions;
	private proc?: ChildProcessWithoutNullStreams;
	private nextId = 1;

	constructor(options: BridgeOptions = {}) {
		this.options = options;
	}

	async start(): Promise<void> {
		if (this.proc) {
			return;
		}

		const bridge = resolveBridgeCommand();
		this.proc = spawn(bridge.command, bridge.args, {
			cwd: bridge.cwd,
			stdio: ['pipe', 'pipe', 'pipe'],
			env: process.env
		});

		const stdoutReader = readline.createInterface({input: this.proc.stdout});
		stdoutReader.on('line', line => {
			if (!line.trim()) {
				return;
			}

			let response: BridgeResponse;
			try {
				response = JSON.parse(line) as BridgeResponse;
			} catch (error) {
				this.rejectAll(new Error(`bridge returned invalid JSON: ${String(error)}`));
				return;
			}

			const requestId = response.id;
			if (!requestId) {
				return;
			}

			const pending = this.pending.get(requestId);
			if (!pending) {
				return;
			}

			this.pending.delete(requestId);
			pending.resolve(response);
		});

		const stderrReader = readline.createInterface({input: this.proc.stderr});
		stderrReader.on('line', line => {
			this.options.onStderrLine?.(line);
		});

		this.proc.on('exit', code => {
			this.proc = undefined;
			this.rejectAll(new Error(`bridge exited with code ${code ?? 'unknown'}`));
		});

		this.proc.on('error', error => {
			this.proc = undefined;
			this.rejectAll(error);
		});
	}

	async request(request: BridgeRequest): Promise<BridgeResponse> {
		if (!this.proc) {
			throw new Error('bridge is not running');
		}

		const id = String(this.nextId++);
		const payload = JSON.stringify({...request, id});

		return new Promise<BridgeResponse>((resolve, reject) => {
			this.pending.set(id, {resolve, reject});
			this.proc?.stdin.write(`${payload}\n`, error => {
				if (!error) {
					return;
				}

				this.pending.delete(id);
				reject(error);
			});
		});
	}

	close(): void {
		if (!this.proc) {
			return;
		}

		this.proc.stdin.end();
		this.proc.kill();
		this.proc = undefined;
		this.rejectAll(new Error('bridge closed'));
	}

	private rejectAll(error: Error): void {
		for (const pending of this.pending.values()) {
			pending.reject(error);
		}
		this.pending.clear();
	}
}
