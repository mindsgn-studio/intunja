import React, {useEffect, useRef, useState} from 'react';
import {Box, Text, render, useApp, useInput} from 'ink';

import {BridgeClient, type BridgeSnapshot, type BridgeTorrent} from './bridge.js';

type StatusTone = 'info' | 'success' | 'error';
type InputMode = 'normal' | 'magnet';

type StatusMessage = {
	tone: StatusTone;
	message: string;
};

function clamp(value: number, min: number, max: number): number {
	return Math.min(Math.max(value, min), max);
}

function truncate(value: string, max: number): string {
	if (value.length <= max) {
		return value.padEnd(max, ' ');
	}

	return `${value.slice(0, Math.max(1, max - 1))}…`;
}

function formatBytes(bytes: number): string {
	const unit = 1024;
	if (bytes < unit) {
		return `${bytes} B`;
	}

	const suffixes = ['KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
	let value = bytes;
	let suffixIndex = -1;
	while (value >= unit && suffixIndex < suffixes.length - 1) {
		value /= unit;
		suffixIndex += 1;
	}

	return `${value.toFixed(1)} ${suffixes[suffixIndex]}`;
}

function formatRate(bytesPerSecond: number): string {
	return `${formatBytes(Math.max(0, Math.round(bytesPerSecond)))}/s`;
}

function torrentStatus(torrent: BridgeTorrent): string {
	if (!torrent.loaded) {
		return 'Loading';
	}
	if (torrent.started) {
		return 'Active';
	}
	return 'Stopped';
}

function statusColor(tone: StatusTone): 'cyan' | 'green' | 'red' {
	switch (tone) {
		case 'success':
			return 'green';
		case 'error':
			return 'red';
		default:
			return 'cyan';
	}
}

function App(): React.JSX.Element {
	const {exit} = useApp();
	const bridgeRef = useRef<BridgeClient | null>(null);
	const requestInFlightRef = useRef(false);
	const [snapshot, setSnapshot] = useState<BridgeSnapshot | null>(null);
	const [selectedIndex, setSelectedIndex] = useState(0);
	const [status, setStatus] = useState<StatusMessage>({
		tone: 'info',
		message: 'Connecting to Go bridge...'
	});
	const [backendLog, setBackendLog] = useState('');
	const [inputMode, setInputMode] = useState<InputMode>('normal');
	const [magnetValue, setMagnetValue] = useState('');

	const torrents = snapshot?.torrents ?? [];
	const selectedTorrent = torrents[selectedIndex] ?? null;
	const stdoutWidth = process.stdout.columns ?? 100;
	const nameColumnWidth = clamp(stdoutWidth - 40, 18, 48);

	useEffect(() => {
		const bridge = new BridgeClient({
			onStderrLine: line => {
				setBackendLog(line);
			}
		});
		bridgeRef.current = bridge;
		let disposed = false;

		const updateSnapshot = async (request: Parameters<BridgeClient['request']>[0], successMessage?: string) => {
			if (requestInFlightRef.current) {
				return;
			}

			requestInFlightRef.current = true;
			try {
				const response = await bridge.request(request);
				if (disposed) {
					return;
				}

				if (!response.ok) {
					setStatus({
						tone: 'error',
						message: response.error ?? 'Bridge request failed'
					});
				} else if (successMessage) {
					setStatus({
						tone: 'success',
						message: successMessage
					});
				}

				if (response.snapshot) {
					setSnapshot(response.snapshot);
				}
			} catch (error) {
				if (!disposed) {
					setStatus({
						tone: 'error',
						message: error instanceof Error ? error.message : String(error)
					});
				}
			} finally {
				requestInFlightRef.current = false;
			}
		};

		const connect = async () => {
			try {
				await bridge.start();
				await updateSnapshot({command: 'snapshot'}, 'Bridge ready');
			} catch (error) {
				if (!disposed) {
					setStatus({
						tone: 'error',
						message: error instanceof Error ? error.message : String(error)
					});
				}
			}
		};

		void connect();

		const timer = setInterval(() => {
			void updateSnapshot({command: 'snapshot'});
		}, 1000);

		return () => {
			disposed = true;
			clearInterval(timer);
			bridge.close();
			bridgeRef.current = null;
		};
	}, []);

	useEffect(() => {
		setSelectedIndex(current => {
			if (torrents.length === 0) {
				return 0;
			}

			return clamp(current, 0, torrents.length - 1);
		});
	}, [torrents.length]);

	const refreshSnapshot = async (request: Parameters<BridgeClient['request']>[0], successMessage?: string) => {
		const bridge = bridgeRef.current;
		if (!bridge) {
			setStatus({tone: 'error', message: 'Bridge is not connected'});
			return;
		}

		if (requestInFlightRef.current) {
			return;
		}

		requestInFlightRef.current = true;
		try {
			const response = await bridge.request(request);
			if (!response.ok) {
				setStatus({
					tone: 'error',
					message: response.error ?? 'Bridge request failed'
				});
			} else if (successMessage) {
				setStatus({
					tone: 'success',
					message: successMessage
				});
			}

			if (response.snapshot) {
				setSnapshot(response.snapshot);
			}
		} catch (error) {
			setStatus({
				tone: 'error',
				message: error instanceof Error ? error.message : String(error)
			});
		} finally {
			requestInFlightRef.current = false;
		}
	};

	useInput((input, key) => {
		if (inputMode === 'magnet') {
			if (key.escape) {
				setInputMode('normal');
				setMagnetValue('');
				setStatus({tone: 'info', message: 'Magnet input cancelled'});
				return;
			}

			if (key.return) {
				const magnetUri = magnetValue.trim();
				if (!magnetUri) {
					setStatus({tone: 'error', message: 'Magnet link cannot be empty'});
					return;
				}

				setInputMode('normal');
				setStatus({tone: 'info', message: 'Adding magnet link...'});
				void refreshSnapshot(
					{command: 'addMagnet', magnetUri},
					'Magnet link added successfully'
				);
				setMagnetValue('');
				return;
			}

			if (key.backspace || key.delete) {
				setMagnetValue(current => current.slice(0, -1));
				return;
			}

			if (!key.ctrl && !key.meta && input) {
				setMagnetValue(current => current + input);
			}
			return;
		}

		if (key.ctrl && input === 'c') {
			exit();
			return;
		}

		switch (input) {
			case 'q':
				exit();
				return;
			case 'j':
				setSelectedIndex(current => clamp(current + 1, 0, Math.max(0, torrents.length - 1)));
				return;
			case 'k':
				setSelectedIndex(current => clamp(current - 1, 0, Math.max(0, torrents.length - 1)));
				return;
			case 'm':
				setInputMode('magnet');
				setMagnetValue('');
				setStatus({tone: 'info', message: 'Paste a magnet link and press Enter'});
				return;
			case 'r':
				void refreshSnapshot({command: 'snapshot'}, 'Snapshot refreshed');
				return;
			case 's':
				if (selectedTorrent) {
					void refreshSnapshot(
						{command: 'startTorrent', infoHash: selectedTorrent.infoHash},
						`Started ${selectedTorrent.name || selectedTorrent.infoHash}`
					);
				}
				return;
			case 'p':
				if (selectedTorrent) {
					void refreshSnapshot(
						{command: 'stopTorrent', infoHash: selectedTorrent.infoHash},
						`Stopped ${selectedTorrent.name || selectedTorrent.infoHash}`
					);
				}
				return;
			case 'd':
				if (selectedTorrent) {
					void refreshSnapshot(
						{command: 'deleteTorrent', infoHash: selectedTorrent.infoHash},
						`Deleted ${selectedTorrent.name || selectedTorrent.infoHash}`
					);
				}
				return;
			default:
				break;
		}

		if (key.upArrow) {
			setSelectedIndex(current => clamp(current - 1, 0, Math.max(0, torrents.length - 1)));
		}

		if (key.downArrow) {
			setSelectedIndex(current => clamp(current + 1, 0, Math.max(0, torrents.length - 1)));
		}
	});

	return (
		<Box flexDirection="column" paddingX={1}>
			<Text color="cyanBright">Intunja Ink TUI</Text>
			<Text dimColor>
				{snapshot
					? `Version ${snapshot.version} | Torrents ${torrents.length} | Download dir ${snapshot.config.downloadDirectory} | Port ${snapshot.config.incomingPort}`
					: 'Waiting for torrent snapshot...'}
			</Text>
			<Text dimColor>Go bridge keeps the existing torrent engine alive while Ink handles the UI layer.</Text>
			<Box marginTop={1} flexDirection="column">
				<Text color="cyan">
					{`${truncate('Name', nameColumnWidth)}  ${'Prog'.padEnd(6, ' ')}  ${'Size'.padEnd(10, ' ')}  ${'Down'.padEnd(10, ' ')}  Status`}
				</Text>
				{torrents.length === 0 ? (
					<Text dimColor>No torrents yet. Press m to add a magnet link.</Text>
				) : (
					torrents.map((torrent, index) => {
						const line = `${truncate(torrent.name || torrent.infoHash, nameColumnWidth)}  ${`${torrent.percent.toFixed(1)}%`.padEnd(6, ' ')}  ${formatBytes(torrent.size).padEnd(10, ' ')}  ${formatRate(torrent.downloadRate).padEnd(10, ' ')}  ${torrentStatus(torrent)}`;
						return (
							<Text key={torrent.infoHash} inverse={index === selectedIndex}>
								{line}
							</Text>
						);
					})
				)}
			</Box>

			<Box marginTop={1} flexDirection="column">
				<Text color="cyan">Selection</Text>
				{selectedTorrent ? (
					<>
						<Text>{selectedTorrent.name || selectedTorrent.infoHash}</Text>
						<Text dimColor>
							{`Info hash ${selectedTorrent.infoHash} | ${formatBytes(selectedTorrent.downloaded)} downloaded of ${formatBytes(selectedTorrent.size)} | ${torrentStatus(selectedTorrent)}`}
						</Text>
						<Text dimColor>{`Files ${selectedTorrent.files.length} | Rate ${formatRate(selectedTorrent.downloadRate)}`}</Text>
					</>
				) : (
					<Text dimColor>No torrent selected</Text>
				)}
			</Box>

			{inputMode === 'magnet' ? (
				<Box marginTop={1} flexDirection="column">
					<Text color="yellow">Enter magnet URI</Text>
					<Text>{magnetValue || 'magnet:?xt=urn:btih:...'}</Text>
				</Box>
			) : null}

			<Box marginTop={1}>
				<Text color={statusColor(status.tone)}>{status.message}</Text>
			</Box>

			{backendLog ? (
				<Box>
					<Text dimColor>{backendLog}</Text>
				</Box>
			) : null}

			<Box marginTop={1}>
				<Text dimColor>[m] magnet  [s] start  [p] stop  [d] delete  [r] refresh  [↑/↓ or j/k] navigate  [q] quit</Text>
			</Box>
		</Box>
	);
}

render(<App />);
