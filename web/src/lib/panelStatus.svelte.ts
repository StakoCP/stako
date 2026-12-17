type PanelState = 'online' | 'updating' | 'reconnecting';

let state = $state<PanelState>('online');
let activeJobId = $state<string | null>(null);
let attempts = $state(0);
let pollTimer: ReturnType<typeof setInterval> | null = null;
let sawOffline = false;

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

async function probeHealth() {
  attempts += 1;
  try {
    const res = await fetch('/api/v1/health', {
      method: 'GET',
      credentials: 'same-origin',
      cache: 'no-store',
    });
    if (!res.ok) {
      if (res.status === 502 || res.status === 503 || res.status === 504) {
        sawOffline = true;
        if (state === 'online') state = 'reconnecting';
      }
      return;
    }

    // Health endpoint responded 200 OK.
    // If we were tracking a panel.update job, check whether it has finished.
    if (activeJobId && !sawOffline) {
      try {
        const jRes = await fetch(`/api/v1/jobs/${encodeURIComponent(activeJobId)}`, {
          method: 'GET',
          credentials: 'same-origin',
          cache: 'no-store',
        });
        if (jRes.ok) {
          const job = (await jRes.json()) as { status?: string };
          if (job.status === 'queued' || job.status === 'running') {
            return; // Still updating
          }
        }
      } catch {
        sawOffline = true;
        return;
      }
    }

    // Server is back up and update finished!
    stopPolling();
    const wasUpdatingOrReconnecting = state !== 'online';
    state = 'online';
    activeJobId = null;
    attempts = 0;
    sawOffline = false;

    if (wasUpdatingOrReconnecting && typeof window !== 'undefined') {
      window.location.reload();
    }
  } catch {
    sawOffline = true;
    if (state === 'online') state = 'reconnecting';
  }
}

function startPolling() {
  if (pollTimer) return;
  pollTimer = setInterval(() => {
    void probeHealth();
  }, 3000);
}

export const panelStatus = {
  get current(): PanelState {
    return state;
  },
  get isDisrupted(): boolean {
    return state !== 'online';
  },
  get attempts(): number {
    return attempts;
  },
  startUpdateMonitor(jobId?: string | null) {
    state = 'updating';
    activeJobId = jobId ?? null;
    attempts = 0;
    sawOffline = false;
    startPolling();
  },
  reportOffline() {
    sawOffline = true;
    if (state === 'online') {
      state = 'reconnecting';
      attempts = 0;
    }
    startPolling();
  },
  clear() {
    stopPolling();
    state = 'online';
    activeJobId = null;
    attempts = 0;
    sawOffline = false;
  },
};
