<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import ActionIcon from '../components/ActionIcon.svelte';
  import { api, ApiError } from '../lib/api';
  import { formatBytes, formatDateTime } from '../lib/format';
  import { fmt, i18n } from '../lib/i18n.svelte';
  import { toast } from '../lib/toast.svelte';
  import type { TrafficAnalyticsResponse, TrafficHistoryPoint } from '../lib/types';

  let data = $state<TrafficAnalyticsResponse | null>(null);
  let loading = $state(true);
  let refreshing = $state(false);
  let error = $state('');
  let historyTab = $state<'daily' | 'monthly'>('daily');
  let autoRefresh = $state(false);
  let installingVnstat = $state(false);
  let timerId: ReturnType<typeof setInterval> | null = null;

  let localeCode = $derived(i18n.locale === 'id' ? 'id-ID' : 'en-US');

  function formatRate(bps: number): string {
    if (!Number.isFinite(bps) || bps <= 0) return '0 B/s';
    return `${formatBytes(Math.round(bps))}/s`;
  }

  function formatMbps(bps: number): string {
    if (!Number.isFinite(bps) || bps <= 0) return '0.00 Mbps';
    const mbps = (bps * 8) / 1_000_000;
    if (mbps < 0.01) {
      const kbps = (bps * 8) / 1_000;
      return `${kbps.toFixed(1)} Kbps`;
    }
    return `${mbps.toFixed(2)} Mbps`;
  }

  async function loadTraffic(silent = false) {
    if (!silent) {
      if (!data) loading = true;
      else refreshing = true;
    }
    error = '';
    try {
      data = await api.get<TrafficAnalyticsResponse>('/monitoring/traffic');
    } catch (err) {
      const msg = err instanceof ApiError ? err.detail || err.title : i18n.t.common.errorGeneric;
      if (!silent) error = msg;
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  function toggleAutoRefresh() {
    autoRefresh = !autoRefresh;
    if (timerId) {
      clearInterval(timerId);
      timerId = null;
    }
    if (autoRefresh) {
      timerId = setInterval(() => {
        loadTraffic(true);
      }, 5000);
    }
  }

  async function installVnstat() {
    installingVnstat = true;
    try {
      const res = await api.post<{ job_id?: string }>('/system/services/vnstat/install', {});
      if (res?.job_id) {
        toast.success(i18n.t.traffic.vnstatInstallQueued, {
          href: `#/jobs/${res.job_id}`,
          label: i18n.t.sysServices.viewJob,
        });
      } else {
        toast.success(i18n.t.traffic.vnstatInstallQueued);
      }
    } catch (err) {
      toast.error(err instanceof ApiError ? err.detail || err.title : i18n.t.common.errorGeneric);
    } finally {
      installingVnstat = false;
    }
  }

  async function copyIp(ip: string) {
    try {
      await navigator.clipboard.writeText(ip);
      toast.success(`${i18n.t.common.copied} (${ip})`);
    } catch {
      toast.error(i18n.t.common.errorGeneric);
    }
  }

  onMount(() => {
    loadTraffic(false);
  });

  onDestroy(() => {
    if (timerId) {
      clearInterval(timerId);
      timerId = null;
    }
  });

  let activeHistory = $derived<TrafficHistoryPoint[]>(
    data ? (historyTab === 'daily' ? data.daily ?? [] : data.monthly ?? []) : []
  );

  let chartMaxBytes = $derived.by(() => {
    let m = 1;
    for (const pt of activeHistory) {
      if (pt.rx_bytes > m) m = pt.rx_bytes;
      if (pt.tx_bytes > m) m = pt.tx_bytes;
    }
    return m;
  });

  const SVG_WIDTH = 760;
  const SVG_HEIGHT = 210;
  const PAD_LEFT = 70;
  const PAD_RIGHT = 16;
  const PAD_TOP = 16;
  const PAD_BOTTOM = 34;
  const PLOT_W = SVG_WIDTH - PAD_LEFT - PAD_RIGHT;
  const PLOT_H = SVG_HEIGHT - PAD_TOP - PAD_BOTTOM;

  function shortLabel(lbl: string): string {
    if (lbl.length === 10) return lbl.slice(5); // MM-DD
    return lbl;
  }
</script>

<div class="page-header">
  <div>
    <h1 class="page-title">{i18n.t.traffic.title}</h1>
    <p class="page-subtitle">{i18n.t.traffic.subtitle}</p>
  </div>
  <div class="quick-actions">
    <button
      type="button"
      class="btn btn-sm"
      class:btn-primary={autoRefresh}
      onclick={toggleAutoRefresh}
    >
      {autoRefresh ? i18n.t.traffic.autoRefreshOn : i18n.t.traffic.autoRefreshOff}
    </button>
    <button
      type="button"
      class="btn btn-sm"
      onclick={() => loadTraffic(false)}
      disabled={loading || refreshing}
    >
      {i18n.t.common.refresh}
    </button>
  </div>
</div>

{#if error}
  <div class="alert alert-danger" role="alert">{error}</div>
{/if}

{#if loading && !data}
  <p>{i18n.t.common.loading}</p>
{:else if data}
  <div class="grid-cards">
    <div class="card">
      <div class="stat-label">{i18n.t.traffic.inboundTitle}</div>
      <div class="stat-value">{formatRate(data.total_rx_bps)}</div>
      <div class="stat-sub">
        {formatMbps(data.total_rx_bps)} · {fmt(i18n.t.traffic.totalSinceBoot, { bytes: formatBytes(data.total_rx_bytes) })}
      </div>
      {#if data.primary_interface}
        <div class="stat-sub mono">{fmt(i18n.t.traffic.primaryIface, { iface: data.primary_interface })}</div>
      {/if}
    </div>

    <div class="card">
      <div class="stat-label">{i18n.t.traffic.outboundTitle}</div>
      <div class="stat-value">{formatRate(data.total_tx_bps)}</div>
      <div class="stat-sub">
        {formatMbps(data.total_tx_bps)} · {fmt(i18n.t.traffic.totalSinceBoot, { bytes: formatBytes(data.total_tx_bytes) })}
      </div>
      {#if data.primary_interface}
        <div class="stat-sub mono">{fmt(i18n.t.traffic.primaryIface, { iface: data.primary_interface })}</div>
      {/if}
    </div>

    <div class="card">
      <div class="stat-label">{i18n.t.traffic.tcpConnectionsTitle}</div>
      <div class="stat-value">{data.connections?.total ?? 0}</div>
      <div class="stat-sub">
        {fmt(i18n.t.traffic.tcpConnectionsSub, {
          est: data.connections?.established ?? 0,
          tw: data.connections?.time_wait ?? 0,
          listen: data.connections?.listen ?? 0,
        })}
      </div>
    </div>

    <div class="card">
      <div class="stat-label">{i18n.t.traffic.httpSummaryTitle}</div>
      <div class="stat-value">{(data.http_summary?.total_requests ?? 0).toLocaleString(localeCode)}</div>
      <div class="stat-sub">
        {fmt(i18n.t.traffic.httpSummarySub, {
          bytes: formatBytes(data.http_summary?.total_bytes_sent ?? 0),
          ips: data.http_summary?.unique_ips ?? 0,
        })}
      </div>
    </div>
  </div>

  {#if data.timestamp}
    <p class="form-hint mt-3">
      {fmt(i18n.t.traffic.lastUpdated, { time: formatDateTime(data.timestamp, localeCode) })}
    </p>
  {/if}

  <div class="card mt-4">
    <div class="card-header-row">
      <div>
        <h2 class="card-title">{i18n.t.traffic.historyTitle}</h2>
        {#if data.vnstat_interface}
          <p class="form-hint mono">{data.vnstat_interface}</p>
        {/if}
      </div>
      {#if data.vnstat_installed}
        <div class="quick-actions">
          <button
            type="button"
            class="btn btn-sm"
            class:btn-primary={historyTab === 'daily'}
            onclick={() => (historyTab = 'daily')}
          >
            {i18n.t.traffic.dailyTab}
          </button>
          <button
            type="button"
            class="btn btn-sm"
            class:btn-primary={historyTab === 'monthly'}
            onclick={() => (historyTab = 'monthly')}
          >
            {i18n.t.traffic.monthlyTab}
          </button>
        </div>
      {/if}
    </div>

    {#if !data.vnstat_installed}
      <div class="traffic-callout">
        <div>
          <strong>{i18n.t.traffic.vnstatNotInstalledTitle}</strong>
          <p class="form-hint">{i18n.t.traffic.vnstatNotInstalledDesc}</p>
        </div>
        <button
          type="button"
          class="btn btn-sm btn-primary"
          onclick={installVnstat}
          disabled={installingVnstat}
        >
          <ActionIcon name="install" />
          {i18n.t.traffic.installVnstatBtn}
        </button>
      </div>
    {:else if activeHistory.length === 0}
      <p class="form-hint">{i18n.t.traffic.noHistoryYet}</p>
    {:else}
      <div class="traffic-legend">
        <span class="traffic-legend-item">
          <span class="traffic-legend-dot traffic-legend-rx"></span>
          {i18n.t.traffic.rxCol}
        </span>
        <span class="traffic-legend-item">
          <span class="traffic-legend-dot traffic-legend-tx"></span>
          {i18n.t.traffic.txCol}
        </span>
      </div>

      <div class="traffic-chart-wrap">
        <svg
          class="traffic-chart-svg"
          viewBox="0 0 {SVG_WIDTH} {SVG_HEIGHT}"
          role="img"
          aria-label={i18n.t.traffic.historyTitle}
        >
          {#each [0, 0.5, 1] as frac (frac)}
            {@const yPos = PAD_TOP + PLOT_H - frac * PLOT_H}
            <line
              x1={PAD_LEFT}
              y1={yPos}
              x2={SVG_WIDTH - PAD_RIGHT}
              y2={yPos}
              class="traffic-grid-line"
            />
            <text
              x={PAD_LEFT - 8}
              y={yPos + 4}
              text-anchor="end"
              class="traffic-axis-label"
            >
              {formatBytes(Math.round(chartMaxBytes * frac))}
            </text>
          {/each}

          {#each activeHistory as pt, idx (pt.label)}
            {@const slotW = PLOT_W / activeHistory.length}
            {@const barW = Math.max(4, Math.min(20, Math.floor(slotW * 0.32)))}
            {@const centerX = PAD_LEFT + idx * slotW + slotW / 2}
            {@const rxH = Math.max(2, Math.round((pt.rx_bytes / chartMaxBytes) * PLOT_H))}
            {@const txH = Math.max(2, Math.round((pt.tx_bytes / chartMaxBytes) * PLOT_H))}
            <rect
              x={centerX - barW - 1}
              y={PAD_TOP + PLOT_H - rxH}
              width={barW}
              height={rxH}
              rx="2"
              class="traffic-bar-rx"
            >
              <title>{pt.label} RX: {formatBytes(pt.rx_bytes)}</title>
            </rect>
            <rect
              x={centerX + 1}
              y={PAD_TOP + PLOT_H - txH}
              width={barW}
              height={txH}
              rx="2"
              class="traffic-bar-tx"
            >
              <title>{pt.label} TX: {formatBytes(pt.tx_bytes)}</title>
            </rect>
            <text
              x={centerX}
              y={SVG_HEIGHT - 10}
              text-anchor="middle"
              class="traffic-axis-label"
            >
              {shortLabel(pt.label)}
            </text>
          {/each}
        </svg>
      </div>

      <div class="table-wrap mt-3">
        <table>
          <thead>
            <tr>
              <th>{i18n.t.traffic.periodCol}</th>
              <th>{i18n.t.traffic.rxCol}</th>
              <th>{i18n.t.traffic.txCol}</th>
              <th>{i18n.t.traffic.totalCol}</th>
            </tr>
          </thead>
          <tbody>
            {#each [...activeHistory].reverse() as row (row.label)}
              <tr>
                <td class="mono">{row.label}</td>
                <td class="mono">{formatBytes(row.rx_bytes)}</td>
                <td class="mono">{formatBytes(row.tx_bytes)}</td>
                <td class="mono">{formatBytes(row.rx_bytes + row.tx_bytes)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </div>

  <div class="card mt-4">
    <div class="card-header-row">
      <div>
        <h2 class="card-title">{i18n.t.traffic.domainsTitle}</h2>
        <p class="form-hint">{i18n.t.traffic.domainsSubtitle}</p>
      </div>
      <a href="#/domains" class="btn btn-sm">{i18n.t.nav.domains}</a>
    </div>

    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>{i18n.t.traffic.domainCol}</th>
            <th>{i18n.t.traffic.ownerCol}</th>
            <th>{i18n.t.traffic.requestsCol}</th>
            <th>{i18n.t.traffic.uniqueIpsCol}</th>
            <th>{i18n.t.traffic.bandwidthCol}</th>
            <th>{i18n.t.traffic.statusBreakdownCol}</th>
          </tr>
        </thead>
        <tbody>
          {#if !data.domains || data.domains.length === 0}
            <tr>
              <td colspan="6" class="empty-state">{i18n.t.traffic.noDomainTraffic}</td>
            </tr>
          {:else}
            {#each data.domains as dom (dom.domain)}
              <tr>
                <td class="mono">{dom.domain}</td>
                <td>{dom.username}</td>
                <td class="mono">{dom.requests.toLocaleString(localeCode)}</td>
                <td class="mono">{dom.unique_ips.toLocaleString(localeCode)}</td>
                <td class="mono">{formatBytes(dom.bytes_sent)}</td>
                <td>
                  <div class="traffic-status-pills">
                    <span class="badge badge-success">2xx: {dom.status_2xx}</span>
                    {#if dom.status_3xx > 0}
                      <span class="badge badge-info">3xx: {dom.status_3xx}</span>
                    {/if}
                    {#if dom.status_4xx > 0}
                      <span class="badge badge-warning">4xx: {dom.status_4xx}</span>
                    {/if}
                    {#if dom.status_5xx > 0}
                      <span class="badge badge-danger">5xx: {dom.status_5xx}</span>
                    {/if}
                  </div>
                </td>
              </tr>
            {/each}
          {/if}
        </tbody>
      </table>
    </div>
  </div>

  <div class="grid-two mt-4">
    <div class="card">
      <div class="card-header-row">
        <h2 class="card-title">{i18n.t.traffic.topIpsTitle}</h2>
        <a href="#/firewall" class="btn btn-sm">{i18n.t.nav.firewall}</a>
      </div>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{i18n.t.traffic.ipCol}</th>
              <th>{i18n.t.traffic.requestsCol}</th>
              <th>{i18n.t.traffic.bandwidthCol}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {#if !data.top_ips || data.top_ips.length === 0}
              <tr>
                <td colspan="4" class="empty-state">{i18n.t.traffic.noTopIps}</td>
              </tr>
            {:else}
              {#each data.top_ips as row (row.ip)}
                <tr>
                  <td class="mono">{row.ip}</td>
                  <td class="mono">{row.requests.toLocaleString(localeCode)}</td>
                  <td class="mono">{formatBytes(row.bytes_sent)}</td>
                  <td>
                    <button
                      type="button"
                      class="btn btn-sm btn-icon"
                      title={i18n.t.common.copy}
                      aria-label={i18n.t.common.copy}
                      onclick={() => copyIp(row.ip)}
                    >
                      <ActionIcon name="copy" />
                    </button>
                  </td>
                </tr>
              {/each}
            {/if}
          </tbody>
        </table>
      </div>
    </div>

    <div class="card">
      <h2 class="card-title">{i18n.t.traffic.interfacesTitle}</h2>
      <div class="table-wrap mt-3">
        <table>
          <thead>
            <tr>
              <th>{i18n.t.traffic.ifaceCol}</th>
              <th>{i18n.t.traffic.typeCol}</th>
              <th>{i18n.t.traffic.liveRateCol}</th>
              <th>RX / TX</th>
              <th>{i18n.t.traffic.errorsDropsCol}</th>
            </tr>
          </thead>
          <tbody>
            {#each data.interfaces ?? [] as iface (iface.name)}
              <tr>
                <td class="mono">{iface.name}</td>
                <td>
                  <span class="badge" class:badge-info={!iface.is_virtual}>
                    {iface.is_virtual ? i18n.t.traffic.virtualBadge : i18n.t.traffic.physicalBadge}
                  </span>
                </td>
                <td class="mono">
                  ↓ {formatRate(iface.rx_bps)}<br />↑ {formatRate(iface.tx_bps)}
                </td>
                <td class="mono">
                  ↓ {formatBytes(iface.rx_bytes)}<br />↑ {formatBytes(iface.tx_bytes)}
                </td>
                <td class="mono">
                  {iface.rx_errors + iface.tx_errors} / {iface.rx_drops + iface.tx_drops}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  </div>
{/if}
