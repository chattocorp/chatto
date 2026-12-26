import type { AdminSystemInfo } from '$lib/api/adminDiagnostics';

/** Keep only aggregate numbers and the connection state from earlier reads. */
export function systemReading(info: AdminSystemInfo) {
  const { nats, natsAvailable, projections, projectionsAvailable, durableWorkers } = info;
  const workers = durableWorkers.filter(
    (worker) => worker.health !== 'inactive' && worker.health !== 'unavailable'
  );
  const workerTotal = (key: 'pendingCount' | 'ackPendingCount' | 'redeliveredCount') =>
    natsAvailable && workers.length
      ? workers.reduce((sum, worker) => sum + BigInt(worker[key] || 0), 0n)
      : null;
  return {
    bytes: natsAvailable ? nats.totalBytes : null,
    messages: natsAvailable ? nats.totalMessages : null,
    pending: natsAvailable ? nats.totalConsumerPending : null,
    memory: projectionsAvailable ? projections.reduce((sum, p) => sum + p.estimatedBytes, 0) : null,
    entries: projectionsAvailable ? projections.reduce((sum, p) => sum + p.entryCount, 0) : null,
    lagging: projectionsAvailable ? projections.filter((p) => p.lag > 0).length : null,
    workerPending: workerTotal('pendingCount'),
    workerAck: workerTotal('ackPendingCount'),
    workerRedelivered: workerTotal('redeliveredCount'),
    livekit: info.livekit.connectionState
  };
}

export type SystemReading = ReturnType<typeof systemReading>;
export type SystemSnapshot = { info: AdminSystemInfo; readings: SystemReading[] };

/** A bounded window in the admin query, purged with the snapshot (ADR-062). */
export function nextSnapshot(info: AdminSystemInfo, previous?: SystemSnapshot): SystemSnapshot {
  return { info, readings: [...(previous?.readings.slice(-29) ?? []), systemReading(info)] };
}
