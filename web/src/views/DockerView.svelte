<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import ActionIcon from '../components/ActionIcon.svelte';
  import Modal from '../components/Modal.svelte';
  import Pagination from '../components/Pagination.svelte';
  import { api, ApiError } from '../lib/api';
  import { auth } from '../lib/auth.svelte';
  import { formatDateTime } from '../lib/format';
  import { fmt, i18n } from '../lib/i18n.svelte';
  import { toast } from '../lib/toast.svelte';
  import type {
    ComposeStack,
    Container,
    DockerMaintenancePolicy,
    DockerStorageItem,
    Domain,
    Job,
    JobStatus,
    PaginatedResponse,
    User,
  } from '../lib/types';

  interface EnvEntry {
    key: string;
    value: string;
  }

  interface VolumeEntry {
    hostPath: string;
    containerPath: string;
  }

  let activeTab = $state<'containers' | 'stacks' | 'hostGuide'>('containers');

  const SAMPLE_COMPOSE_EXTRA_HOSTS = `services:
  app:
    image: your-app:latest
    extra_hosts:
      - "host.docker.internal:host-gateway"`;

  const SAMPLE_DOCKER_HOST_ENV = `# PostgreSQL (pastikan listen_addresses = '*' di System Configs)
DATABASE_URL="postgresql://db_user:db_password@host.docker.internal:5432/db_name"

# MariaDB / MySQL (pastikan bind-address = 0.0.0.0 di System Configs)
MYSQL_URL="mysql://db_user:db_password@host.docker.internal:3306/db_name"

# Redis Stako (PERHATIKAN tanda titik dua ':' sebelum password!)
REDIS_URL="redis://:your_redis_password@host.docker.internal:6380"

# RabbitMQ (gunakan user & vhost yang dibuat di menu Redis & RabbitMQ, bukan 'guest')
RABBITMQ_URL="amqp://app_mq:mq_password@host.docker.internal:5672/app"`;

  async function copyGuideSnippet(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(i18n.t.common.copied);
    } catch {
      toast.error(i18n.t.common.errorGeneric);
    }
  }

  // Containers state
  let containers = $state<Container[]>([]);
  let totalContainers = $state(0);
  let limit = 25;
  let offset = $state(0);
  let loadingContainers = $state(true);

  // Compose stacks state
  let stacks = $state<ComposeStack[]>([]);
  let loadingStacks = $state(true);

  // Supporting data
  let domains = $state<Domain[]>([]);
  let users = $state<User[]>([]);

  let canWrite = $derived(auth.user?.role !== 'readonly');
  let canSelectOwner = $derived(auth.user?.role === 'admin' || auth.user?.role === 'reseller');
  let isAdmin = $derived(auth.user?.role === 'admin');

  // Docker storage & daily auto-maintenance (admin-only)
  let storageItems = $state<DockerStorageItem[]>([]);
  let loadingStorage = $state(false);
  let savingPolicy = $state(false);
  let pruning = $state(false);
  let policy = $state<DockerMaintenancePolicy>({
    enabled: false,
    schedule_hour: 3,
    prune_dangling_images: true,
    prune_all_unused_images: false,
    prune_stopped_containers: true,
    prune_build_cache: true,
    prune_unused_volumes: false,
    older_than_hours: 24,
  });

  // Create container modal
  let createContainerOpen = $state(false);
  let cName = $state('');
  let cSource = $state<'image' | 'github' | 'local'>('image');
  let cImage = $state('');
  let cRepoUrl = $state('');
  let cRepoBranch = $state('main');
  let cLocalPath = $state('');
  let cDockerfile = $state('Dockerfile');
  let cPorts = $state('');
  let cDomainId = $state('');
  let cCpuLimit = $state('1.0');
  let cMemoryMb = $state(512);
  let cUserId = $state('');
  let cEnvEntries = $state<EnvEntry[]>([]);
  let cVolumes = $state<VolumeEntry[]>([]);
  let cFormError = $state('');
  let cSaving = $state(false);

  // Edit container modal
  let editTarget = $state<Container | null>(null);
  let eVolumes = $state<VolumeEntry[]>([]);
  let eEnvEntries = $state<EnvEntry[]>([]);
  let ePorts = $state('');
  let eCpuLimit = $state('');
  let eMemoryMb = $state(512);
  let eRedeploy = $state(true);
  let eFormError = $state('');
  let eSaving = $state(false);

  // Logs modal
  let logsTarget = $state<Container | null>(null);
  let logsText = $state('');
  let logsLoading = $state(false);

  // Delete container modal
  let deleteContainerTarget = $state<Container | null>(null);
  let deletingContainer = $state(false);

  // Connect Domain (Nginx Proxy) modal
  let proxyTarget = $state<Container | null>(null);
  let pDomainId = $state('');
  let pContainerPort = $state(8080);
  let pPath = $state('/');
  let pIssueSsl = $state(false);
  let pFormError = $state('');
  let pSaving = $state(false);

  // Deploy stack modal
  let deployStackOpen = $state(false);
  let sName = $state('');
  let sComposeYaml = $state('');
  let sUserId = $state('');
  let sFormError = $state('');
  let sSaving = $state(false);

  // Delete stack modal
  let deleteStackTarget = $state<ComposeStack | null>(null);
  let deletingStack = $state(false);

  function notifyJob(message: string, jobId?: string | null) {
    if (jobId) {
      toast.success(`${message} (${fmt(i18n.t.docker.jobToast, { jobId })})`, {
        href: `#/jobs/${jobId}`,
        label: i18n.t.docker.viewJob,
      });
    } else {
      toast.success(message);
    }
  }

  function formatApiError(err: unknown): string {
    if (err instanceof ApiError) {
      const fieldMsg = err.errors.map((x) => `${x.field}: ${x.message}`).join('; ');
      return fieldMsg || err.detail || err.title;
    }
    return i18n.t.common.errorGeneric;
  }

  function domainNameById(domainId: string | null): string | null {
    if (!domainId) return null;
    const found = domains.find((d) => d.id === domainId);
    return found ? found.domain : null;
  }

  function extractContainerPort(ports: string[] | undefined): number {
    if (!ports || ports.length === 0) return 8080;
    const first = ports[0].trim();
    const lastSeg = (first.split(':').pop() ?? '').split('/')[0].trim();
    const parsed = Number.parseInt(lastSeg, 10);
    return Number.isFinite(parsed) && parsed > 0 && parsed <= 65535 ? parsed : 8080;
  }

  async function loadContainers() {
    loadingContainers = true;
    try {
      const qs = new URLSearchParams({
        limit: String(limit),
        offset: String(offset),
      });
      const res = await api.get<PaginatedResponse<Container>>(`/docker/containers?${qs.toString()}`);
      containers = res.items;
      totalContainers = res.total;
    } catch (err) {
      toast.error(formatApiError(err));
    } finally {
      loadingContainers = false;
    }
  }

  async function loadStacks() {
    loadingStacks = true;
    try {
      const res = await api.get<{ items: ComposeStack[] }>('/docker/stacks');
      stacks = res.items;
    } catch (err) {
      toast.error(formatApiError(err));
    } finally {
      loadingStacks = false;
    }
  }

  async function loadDomains() {
    try {
      const res = await api.get<PaginatedResponse<Domain>>('/domains?limit=200&offset=0');
      domains = res.items;
    } catch {
      // ignore
    }
  }

  async function loadUsers() {
    if (!canSelectOwner) return;
    try {
      const res = await api.get<PaginatedResponse<User>>('/users?limit=200&offset=0');
      users = res.items;
    } catch {
      // ignore
    }
  }

  async function loadStorage() {
    if (!isAdmin) return;
    loadingStorage = true;
    try {
      const res = await api.get<{ items: DockerStorageItem[]; policy: DockerMaintenancePolicy }>('/docker/storage');
      storageItems = res.items ?? [];
      if (res.policy) {
        policy = res.policy;
      }
    } catch (err) {
      toast.error(formatApiError(err));
    } finally {
      loadingStorage = false;
    }
  }

  async function saveMaintenancePolicy(e: SubmitEvent) {
    e.preventDefault();
    savingPolicy = true;
    try {
      const res = await api.put<DockerMaintenancePolicy>('/docker/maintenance', {
        enabled: policy.enabled,
        schedule_hour: Number(policy.schedule_hour),
        prune_dangling_images: policy.prune_dangling_images,
        prune_all_unused_images: policy.prune_all_unused_images,
        prune_stopped_containers: policy.prune_stopped_containers,
        prune_build_cache: policy.prune_build_cache,
        prune_unused_volumes: policy.prune_unused_volumes,
        older_than_hours: Number(policy.older_than_hours),
      });
      policy = res;
      toast.success(i18n.t.docker.policySaved);
    } catch (err) {
      toast.error(formatApiError(err));
    } finally {
      savingPolicy = false;
    }
  }

  async function runPruneNow() {
    pruning = true;
    try {
      await api.put('/docker/maintenance', {
        enabled: policy.enabled,
        schedule_hour: Number(policy.schedule_hour),
        prune_dangling_images: policy.prune_dangling_images,
        prune_all_unused_images: policy.prune_all_unused_images,
        prune_stopped_containers: policy.prune_stopped_containers,
        prune_build_cache: policy.prune_build_cache,
        prune_unused_volumes: policy.prune_unused_volumes,
        older_than_hours: Number(policy.older_than_hours),
      });
      const res = await api.post<{ job_id?: string | null; policy?: DockerMaintenancePolicy }>('/docker/prune');
      if (res.policy) {
        policy = res.policy;
      }
      notifyJob(i18n.t.docker.pruneStarted, res.job_id);
      setTimeout(() => {
        loadStorage();
      }, 2000);
    } catch (err) {
      toast.error(formatApiError(err));
    } finally {
      pruning = false;
    }
  }

  interface RebuildState {
    jobId: string;
    name: string;
    status: JobStatus;
    error?: string | null;
    log?: string;
  }

  let rebuildStates = $state<Record<string, RebuildState>>({});
  let rebuildLogTarget = $state<RebuildState | null>(null);
  let rebuildPollTimer: ReturnType<typeof setInterval> | null = null;

  let activeRebuildCount = $derived(
    Object.values(rebuildStates).filter((s) => s.status === 'queued' || s.status === 'running').length
  );

  function stopRebuildPollingIfIdle() {
    const hasActive = Object.values(rebuildStates).some(
      (s) => s.status === 'queued' || s.status === 'running'
    );
    if (!hasActive && rebuildPollTimer) {
      clearInterval(rebuildPollTimer);
      rebuildPollTimer = null;
    }
  }

  async function pollRebuildJobs() {
    const activeEntries = Object.entries(rebuildStates).filter(
      ([, s]) => s.status === 'queued' || s.status === 'running'
    );
    if (activeEntries.length === 0) {
      stopRebuildPollingIfIdle();
      return;
    }

    let anyFinished = false;
    await Promise.all(
      activeEntries.map(async ([containerId, state]) => {
        try {
          const job = await api.get<Job>(`/jobs/${state.jobId}`);
          if (job.status === 'succeeded') {
            rebuildStates[containerId] = { ...state, status: 'succeeded', error: null, log: job.log };
            anyFinished = true;
            toast.success(fmt(i18n.t.docker.rebuildSucceeded, { name: state.name }), {
              href: `#/jobs/${state.jobId}`,
              label: i18n.t.docker.viewJob,
            });
          } else if (job.status === 'failed') {
            rebuildStates[containerId] = { ...state, status: 'failed', error: job.error, log: job.log };
            anyFinished = true;
            toast.error(
              fmt(i18n.t.docker.rebuildFailed, {
                name: state.name,
                error: job.error || i18n.t.common.errorGeneric,
              }),
              {
                href: `#/jobs/${state.jobId}`,
                label: i18n.t.docker.viewJob,
              }
            );
          } else if (job.status !== state.status) {
            rebuildStates[containerId] = { ...state, status: job.status };
          }
        } catch {
          // ignore transient poll errors
        }
      })
    );

    if (anyFinished) {
      await loadContainers();
      await loadStorage();
    }
    stopRebuildPollingIfIdle();
  }

  function ensureRebuildPolling() {
    if (rebuildPollTimer) return;
    rebuildPollTimer = setInterval(() => {
      void pollRebuildJobs();
    }, 2500);
  }

  async function syncActiveDockerJobs() {
    try {
      const res = await api.get<{ items: Job[] }>('/jobs?limit=25');
      let found = false;
      for (const job of res.items ?? []) {
        if (job.type !== 'docker.run' && job.type !== 'docker.rebuild_bg') continue;
        if (job.status !== 'queued' && job.status !== 'running') continue;
        const jobName = typeof job.payload?.name === 'string' ? job.payload.name : '';
        if (!jobName) continue;
        const matched = containers.find((c) => c.name === jobName);
        if (matched && !rebuildStates[matched.id]) {
          rebuildStates[matched.id] = {
            jobId: job.id,
            name: matched.name,
            status: job.status,
          };
          found = true;
        }
      }
      if (found) {
        ensureRebuildPolling();
      }
    } catch {
      // ignore
    }
  }

  function dismissRebuildState(containerId: string) {
    const next = { ...rebuildStates };
    delete next[containerId];
    rebuildStates = next;
  }

  onMount(async () => {
    await loadContainers();
    void syncActiveDockerJobs();
    loadStacks();
    loadDomains();
    loadUsers();
    loadStorage();
  });

  onDestroy(() => {
    if (rebuildPollTimer) {
      clearInterval(rebuildPollTimer);
      rebuildPollTimer = null;
    }
  });

  function parseVolumeEntry(spec: string): VolumeEntry {
    const parts = spec.split(':');
    if (parts.length <= 1) {
      return { hostPath: spec, containerPath: '' };
    }
    return {
      hostPath: parts[0],
      containerPath: parts.slice(1).join(':'),
    };
  }

  function serializeVolumeEntries(entries: VolumeEntry[]): string[] {
    const out: string[] = [];
    for (const entry of entries) {
      const host = entry.hostPath.trim();
      const container = entry.containerPath.trim();
      if (host && container) {
        out.push(`${host}:${container}`);
      }
    }
    return out;
  }

  function parsePortsInput(raw: string): string[] {
    return raw
      .split(',')
      .map((p) => p.trim())
      .filter((p) => p.length > 0);
  }

  function openCreateContainer() {
    cName = '';
    cSource = 'image';
    cImage = '';
    cRepoUrl = '';
    cRepoBranch = 'main';
    cLocalPath = '';
    cDockerfile = 'Dockerfile';
    cPorts = '';
    cDomainId = '';
    cCpuLimit = '1.0';
    cMemoryMb = 512;
    cUserId = auth.user?.id ?? '';
    cEnvEntries = [];
    cVolumes = [];
    cFormError = '';
    createContainerOpen = true;
  }

  function addEnvRow() {
    cEnvEntries = [...cEnvEntries, { key: '', value: '' }];
  }

  function removeEnvRow(idx: number) {
    cEnvEntries = cEnvEntries.filter((_, i) => i !== idx);
  }

  function addCreateVolumeRow() {
    cVolumes = [...cVolumes, { hostPath: '', containerPath: '' }];
  }

  function removeCreateVolumeRow(idx: number) {
    cVolumes = cVolumes.filter((_, i) => i !== idx);
  }

  function addEditVolumeRow() {
    eVolumes = [...eVolumes, { hostPath: '', containerPath: '' }];
  }

  function removeEditVolumeRow(idx: number) {
    eVolumes = eVolumes.filter((_, i) => i !== idx);
  }

  function addEditEnvRow() {
    eEnvEntries = [...eEnvEntries, { key: '', value: '' }];
  }

  function removeEditEnvRow(idx: number) {
    eEnvEntries = eEnvEntries.filter((_, i) => i !== idx);
  }

  function normalizeConnectionURLPassword(val: string): string {
    const m = val.match(
      /^((?:postgres|postgresql|mysql|mariadb|redis|rediss|mongodb|mongodb\+srv|amqp|amqps):\/\/)([^/:@]+):(.+)@([^/@?#]+(?:[/?#].*)?)$/i
    );
    if (!m) return val;
    const [, scheme, user, rawPass, hostRest] = m;
    // Encode reserved URL characters in password without double-encoding existing %XX sequences.
    const encodedPass = rawPass.replace(/%(?![0-9A-Fa-f]{2})|[^A-Za-z0-9\-_.~%!$&'()*+,;=]/g, (ch) =>
      ch === '%' ? '%25' : encodeURIComponent(ch)
    ).replace(/[!$&'()*+,;=:@/?#]/g, (ch) => encodeURIComponent(ch));
    return `${scheme}${user}:${encodedPass}@${hostRest}`;
  }

  function buildEnvMap(entries: EnvEntry[] = cEnvEntries): Record<string, string> {
    const out: Record<string, string> = {};
    for (const entry of entries) {
      const k = entry.key.trim();
      if (k) out[k] = normalizeConnectionURLPassword(entry.value);
    }
    return out;
  }

  async function submitCreateContainer(e: SubmitEvent) {
    e.preventDefault();
    cFormError = '';
    cSaving = true;
    try {
      const ports = parsePortsInput(cPorts);
      const volumes = serializeVolumeEntries(cVolumes);
      const env = buildEnvMap();

      const body: Record<string, unknown> = {
        name: cName.trim(),
        ports,
        volumes,
        memory_mb: Number(cMemoryMb) || 512,
      };
      if (cSource === 'github') {
        body.repo_url = cRepoUrl.trim();
        body.repo_branch = cRepoBranch.trim() || 'main';
        body.dockerfile = cDockerfile.trim() || 'Dockerfile';
        if (cImage.trim()) body.image = cImage.trim();
      } else if (cSource === 'local') {
        body.local_path = cLocalPath.trim();
        body.dockerfile = cDockerfile.trim() || 'Dockerfile';
        if (cImage.trim()) body.image = cImage.trim();
      } else {
        body.image = cImage.trim();
      }
      if (cCpuLimit.trim()) body.cpu_limit = cCpuLimit.trim();
      if (cDomainId) body.domain_id = cDomainId;
      if (Object.keys(env).length > 0) body.env = env;
      if (canSelectOwner && cUserId) body.user_id = cUserId;

      const res = await api.post<{ container: Container; job_id: string }>('/docker/containers', body);
      notifyJob(i18n.t.docker.createdContainer, res.job_id);
      createContainerOpen = false;
      await loadContainers();
    } catch (err) {
      cFormError = formatApiError(err);
    } finally {
      cSaving = false;
    }
  }

  async function triggerContainerAction(c: Container, action: 'start' | 'stop' | 'restart') {
    try {
      const res = await api.post<{ job_id: string }>(`/docker/containers/${c.id}/${action}`);
      notifyJob(fmt(i18n.t.docker.actionTriggered, { action }), res.job_id);
      await loadContainers();
    } catch (err) {
      toast.error(formatApiError(err));
    }
  }

  async function triggerRebuild(c: Container) {
    try {
      const res = await api.post<{ job_id: string }>(`/docker/containers/${c.id}/rebuild`);
      if (res.job_id) {
        rebuildStates[c.id] = {
          jobId: res.job_id,
          name: c.name,
          status: 'queued',
        };
        ensureRebuildPolling();
      }
      notifyJob(i18n.t.docker.rebuildTriggered, res.job_id);
      await loadContainers();
    } catch (err) {
      toast.error(formatApiError(err));
    }
  }

  async function openLogs(c: Container) {
    logsTarget = c;
    logsText = '';
    logsLoading = true;
    try {
      const res = await api.get<{ logs: string }>(`/docker/containers/${c.id}/logs`);
      logsText = res.logs || '';
    } catch (err) {
      logsText = formatApiError(err);
    } finally {
      logsLoading = false;
    }
  }

  async function confirmDeleteContainer() {
    if (!deleteContainerTarget) return;
    deletingContainer = true;
    try {
      const res = await api.delete<{ job_id: string }>(`/docker/containers/${deleteContainerTarget.id}`);
      notifyJob(i18n.t.docker.deletedContainer, res?.job_id);
      deleteContainerTarget = null;
      await loadContainers();
    } catch (err) {
      toast.error(formatApiError(err));
      deleteContainerTarget = null;
    } finally {
      deletingContainer = false;
    }
  }

  function openEditContainer(c: Container) {
    editTarget = c;
    eVolumes = (c.volumes ?? []).map(parseVolumeEntry);
    eEnvEntries = Object.entries(c.env ?? {}).map(([key, value]) => ({ key, value }));
    ePorts = (c.ports ?? []).join(', ');
    eCpuLimit = c.cpu_limit || '';
    eMemoryMb = c.memory_mb || 512;
    eRedeploy = true;
    eFormError = '';
  }

  async function submitEditContainer(e: SubmitEvent) {
    e.preventDefault();
    if (!editTarget) return;
    eFormError = '';
    eSaving = true;
    try {
      const body: Record<string, unknown> = {
        volumes: serializeVolumeEntries(eVolumes),
        env: buildEnvMap(eEnvEntries),
        ports: parsePortsInput(ePorts),
        memory_mb: Number(eMemoryMb) || 512,
        redeploy: eRedeploy,
      };
      if (eCpuLimit.trim()) {
        body.cpu_limit = eCpuLimit.trim();
      }
      const res = await api.patch<{ container: Container; job_id?: string | null }>(
        `/docker/containers/${editTarget.id}`,
        body
      );
      notifyJob(i18n.t.docker.updatedContainer, res?.job_id);
      editTarget = null;
      await loadContainers();
    } catch (err) {
      eFormError = formatApiError(err);
    } finally {
      eSaving = false;
    }
  }

  function openConnectProxy(c: Container) {
    proxyTarget = c;
    pDomainId = c.domain_id ?? domains[0]?.id ?? '';
    pContainerPort = extractContainerPort(c.ports);
    pPath = '/';
    pIssueSsl = false;
    pFormError = '';
  }

  async function submitConnectProxy(e: SubmitEvent) {
    e.preventDefault();
    if (!proxyTarget) return;
    pFormError = '';
    pSaving = true;
    try {
      const res = await api.post<{ container: Container; host_port: number; upstream: string; job_id?: string | null }>(
        `/docker/containers/${proxyTarget.id}/proxy`,
        {
          domain_id: pDomainId,
          container_port: Number(pContainerPort) || 8080,
          path: pPath.trim() || '/',
          issue_ssl: pIssueSsl,
        }
      );
      notifyJob(`${i18n.t.docker.proxyBound} (${res.upstream})`, res.job_id);
      proxyTarget = null;
      await loadContainers();
    } catch (err) {
      pFormError = formatApiError(err);
    } finally {
      pSaving = false;
    }
  }

  function openDeployStack() {
    sName = '';
    sComposeYaml = '';
    sUserId = auth.user?.id ?? '';
    sFormError = '';
    deployStackOpen = true;
  }

  async function submitDeployStack(e: SubmitEvent) {
    e.preventDefault();
    sFormError = '';
    sSaving = true;
    try {
      const body: Record<string, unknown> = {
        name: sName.trim(),
        compose_yaml: sComposeYaml,
      };
      if (canSelectOwner && sUserId) body.user_id = sUserId;

      const res = await api.post<{ stack: ComposeStack; job_id: string }>('/docker/stacks', body);
      notifyJob(i18n.t.docker.createdStack, res.job_id);
      deployStackOpen = false;
      await loadStacks();
    } catch (err) {
      sFormError = formatApiError(err);
    } finally {
      sSaving = false;
    }
  }

  async function confirmDeleteStack() {
    if (!deleteStackTarget) return;
    deletingStack = true;
    try {
      const res = await api.delete<{ job_id: string }>(`/docker/stacks/${deleteStackTarget.id}`);
      notifyJob(i18n.t.docker.deletedStack, res?.job_id);
      deleteStackTarget = null;
      await loadStacks();
    } catch (err) {
      toast.error(formatApiError(err));
      deleteStackTarget = null;
    } finally {
      deletingStack = false;
    }
  }
</script>

<div class="page-header">
  <div>
    <h1 class="page-title">{i18n.t.docker.title}</h1>
    <p class="page-subtitle">{i18n.t.docker.subtitle}</p>
  </div>
  {#if canWrite}
    {#if activeTab === 'containers'}
      <button type="button" class="btn btn-primary" onclick={openCreateContainer}>
        + {i18n.t.docker.createContainer}
      </button>
    {:else if activeTab === 'stacks'}
      <button type="button" class="btn btn-primary" onclick={openDeployStack}>
        + {i18n.t.docker.deployStack}
      </button>
    {/if}
  {/if}
</div>

<div class="tabs" role="tablist">
  <button
    type="button"
    role="tab"
    aria-selected={activeTab === 'containers'}
    class="tab-btn"
    class:active={activeTab === 'containers'}
    onclick={() => (activeTab = 'containers')}
  >
    {i18n.t.docker.tabContainers}
  </button>
  <button
    type="button"
    role="tab"
    aria-selected={activeTab === 'stacks'}
    class="tab-btn"
    class:active={activeTab === 'stacks'}
    onclick={() => (activeTab = 'stacks')}
  >
    {i18n.t.docker.tabStacks}
  </button>
  <button
    type="button"
    role="tab"
    aria-selected={activeTab === 'hostGuide'}
    class="tab-btn"
    class:active={activeTab === 'hostGuide'}
    onclick={() => (activeTab = 'hostGuide')}
  >
    {i18n.t.docker.tabHostGuide}
  </button>
</div>

{#if activeTab === 'containers'}
  <div class="toolbar">
    <div></div>
    <button type="button" class="btn btn-sm" onclick={loadContainers} disabled={loadingContainers}>
      {i18n.t.common.refresh}
    </button>
  </div>

  {#if activeRebuildCount > 0}
  <div class="alert alert-info mb-3" role="status">
    <span class="rebuild-spinner"></span>
    {fmt(i18n.t.docker.rebuildBanner, { count: activeRebuildCount })}
  </div>
{/if}

<div class="table-wrap">
    <table>
      <thead>
        <tr>
          <th>{i18n.t.docker.name}</th>
          <th>{i18n.t.docker.image}</th>
          <th>{i18n.t.docker.ports}</th>
          <th>{i18n.t.docker.resources}</th>
          <th>{i18n.t.common.status}</th>
          <th>{i18n.t.common.actions}</th>
        </tr>
      </thead>
      <tbody>
        {#if loadingContainers && containers.length === 0}
          <tr><td colspan="6" class="empty-state">{i18n.t.common.loading}</td></tr>
        {:else if containers.length === 0}
          <tr><td colspan="6" class="empty-state">{i18n.t.common.noData}</td></tr>
        {:else}
          {#each containers as c (c.id)}
            <tr>
              <td class="mono">
                <strong>{c.name}</strong>
                {#if c.domain_id}
                  {@const linkedDomain = domainNameById(c.domain_id)}
                  {#if linkedDomain}
                    <div class="mini-list-meta">
                      <span class="badge badge-info">{linkedDomain}</span>
                    </div>
                  {/if}
                {/if}
                {#if c.volumes && c.volumes.length > 0}
                  <div class="mini-list-meta">
                    <span class="badge" title={c.volumes.join(', ')}>{c.volumes.length} vol</span>
                  </div>
                {/if}
              </td>
              <td class="mono">
                {c.image}
                {#if c.repo_url}
                  <div class="mini-list-meta">{c.repo_url}@{c.repo_branch || 'main'}</div>
                {:else if c.local_path}
                  <div class="mini-list-meta"><span class="badge">{i18n.t.docker.localBadge}</span> {c.local_path}</div>
                {/if}
              </td>
              <td class="mono">{c.ports && c.ports.length > 0 ? c.ports.join(', ') : '—'}</td>
              <td class="mono">{c.cpu_limit || '—'} CPU / {c.memory_mb} MB</td>
              <td>
                <span class="badge {c.status === 'running' ? 'badge-success' : 'badge-warning'}">
                  {c.status === 'running' ? i18n.t.docker.statusRunning : i18n.t.docker.statusStopped}
                </span>
                {#if rebuildStates[c.id]}
                  {@const rb = rebuildStates[c.id]}
                  <div class="rebuild-status-row">
                    {#if rb.status === 'queued' || rb.status === 'running'}
                      <span class="badge badge-info">
                        <span class="rebuild-spinner"></span>
                        {i18n.t.docker.rebuildInProgress}
                      </span>
                    {:else if rb.status === 'succeeded'}
                      <span class="badge badge-success">
                        {i18n.t.docker.rebuildDoneBadge}
                        <button
                          type="button"
                          class="rebuild-dismiss-btn"
                          title={i18n.t.common.close}
                          aria-label={i18n.t.common.close}
                          onclick={() => dismissRebuildState(c.id)}
                        >
                          ×
                        </button>
                      </span>
                    {:else if rb.status === 'failed'}
                      <button
                        type="button"
                        class="badge badge-danger"
                        title={i18n.t.docker.viewRebuildLog}
                        onclick={() => (rebuildLogTarget = rb)}
                      >
                        {i18n.t.docker.rebuildFailedBadge} — {i18n.t.docker.viewRebuildLog}
                      </button>
                      <button
                        type="button"
                        class="rebuild-dismiss-btn"
                        title={i18n.t.common.close}
                        aria-label={i18n.t.common.close}
                        onclick={() => dismissRebuildState(c.id)}
                      >
                        ×
                      </button>
                    {/if}
                  </div>
                {/if}
              </td>
              <td>
                <div class="table-actions">
                  {#if canWrite}
                    {#if c.status !== 'running'}
                      <button
                        type="button"
                        class="btn btn-sm btn-icon"
                        title={i18n.t.docker.start}
                        aria-label={i18n.t.docker.start}
                        onclick={() => triggerContainerAction(c, 'start')}
                      >
                        <ActionIcon name="start" />
                      </button>
                    {:else}
                      <button
                        type="button"
                        class="btn btn-sm btn-icon"
                        title={i18n.t.docker.stop}
                        aria-label={i18n.t.docker.stop}
                        onclick={() => triggerContainerAction(c, 'stop')}
                      >
                        <ActionIcon name="stop" />
                      </button>
                    {/if}
                    <button
                      type="button"
                      class="btn btn-sm btn-icon"
                      title={i18n.t.docker.restart}
                      aria-label={i18n.t.docker.restart}
                      onclick={() => triggerContainerAction(c, 'restart')}
                    >
                      <ActionIcon name="restart" />
                    </button>
                    {#if c.repo_url || c.local_path}
                      {@const isRebuilding =
                        rebuildStates[c.id]?.status === 'queued' ||
                        rebuildStates[c.id]?.status === 'running'}
                      <button
                        type="button"
                        class="btn btn-sm btn-icon"
                        title={isRebuilding ? i18n.t.docker.rebuildInProgress : i18n.t.docker.rebuild}
                        aria-label={isRebuilding ? i18n.t.docker.rebuildInProgress : i18n.t.docker.rebuild}
                        disabled={isRebuilding}
                        onclick={() => triggerRebuild(c)}
                      >
                        <ActionIcon name="rebuild" />
                      </button>
                    {/if}
                  {/if}
                  <button
                    type="button"
                    class="btn btn-sm btn-icon"
                    title={i18n.t.docker.logs}
                    aria-label={i18n.t.docker.logs}
                    onclick={() => openLogs(c)}
                  >
                    <ActionIcon name="logs" />
                  </button>
                  {#if canWrite}
                    <button
                      type="button"
                      class="btn btn-sm btn-icon"
                      title={i18n.t.docker.editContainer}
                      aria-label={i18n.t.docker.editContainer}
                      onclick={() => openEditContainer(c)}
                    >
                      <ActionIcon name="edit" />
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm btn-icon"
                      title={i18n.t.docker.connectDomain}
                      aria-label={i18n.t.docker.connectDomain}
                      onclick={() => openConnectProxy(c)}
                    >
                      <ActionIcon name="link" />
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm btn-icon btn-danger"
                      title={i18n.t.common.delete}
                      aria-label={i18n.t.common.delete}
                      onclick={() => (deleteContainerTarget = c)}
                    >
                      <ActionIcon name="delete" />
                    </button>
                  {/if}
                </div>
              </td>
            </tr>
          {/each}
        {/if}
      </tbody>
    </table>
  </div>

  <Pagination
    total={totalContainers}
    {limit}
    {offset}
    onchange={(nextOffset) => {
      offset = nextOffset;
      loadContainers();
    }}
  />
{:else if activeTab === 'stacks'}
  <div class="toolbar">
    <div></div>
    <button type="button" class="btn btn-sm" onclick={loadStacks} disabled={loadingStacks}>
      {i18n.t.common.refresh}
    </button>
  </div>

  <div class="table-wrap">
    <table>
      <thead>
        <tr>
          <th>{i18n.t.docker.name}</th>
          <th>{i18n.t.common.status}</th>
          <th>{i18n.t.common.createdAt}</th>
          {#if canWrite}
            <th>{i18n.t.common.actions}</th>
          {/if}
        </tr>
      </thead>
      <tbody>
        {#if loadingStacks && stacks.length === 0}
          <tr><td colspan={canWrite ? 4 : 3} class="empty-state">{i18n.t.common.loading}</td></tr>
        {:else if stacks.length === 0}
          <tr><td colspan={canWrite ? 4 : 3} class="empty-state">{i18n.t.common.noData}</td></tr>
        {:else}
          {#each stacks as st (st.id)}
            <tr>
              <td class="mono"><strong>{st.name}</strong></td>
              <td>
                <span class="badge {st.status === 'running' ? 'badge-success' : 'badge-warning'}">
                  {st.status === 'running' ? i18n.t.docker.statusRunning : i18n.t.docker.statusStopped}
                </span>
              </td>
              <td>{formatDateTime(st.created_at, i18n.locale === 'id' ? 'id-ID' : 'en-US')}</td>
              {#if canWrite}
                <td>
                  <div class="table-actions">
                    <button
                      type="button"
                      class="btn btn-sm btn-icon btn-danger"
                      title={i18n.t.common.delete}
                      aria-label={i18n.t.common.delete}
                      onclick={() => (deleteStackTarget = st)}
                    >
                      <ActionIcon name="delete" />
                    </button>
                  </div>
                </td>
              {/if}
            </tr>
          {/each}
        {/if}
      </tbody>
    </table>
  </div>
{:else}
  {@const hg = i18n.t.docker.hostGuide}
  <div class="card">
    <h2 class="card-title">{hg.introTitle}</h2>
    <p class="docs-lead">{hg.introLead}</p>
    <div class="docs-note">{hg.firewallNote}</div>

    <div class="section-divider"></div>
    <div class="page-header">
      <h3 class="card-title">{hg.composeTitle}</h3>
      <button type="button" class="btn btn-sm" onclick={() => copyGuideSnippet(SAMPLE_COMPOSE_EXTRA_HOSTS)}>
        <ActionIcon name="copy" />
        {i18n.t.common.copy}
      </button>
    </div>
    <p class="docs-lead">{hg.composeDesc}</p>
    <pre class="json-box">{SAMPLE_COMPOSE_EXTRA_HOSTS}</pre>
  </div>

  <div class="grid-two mt-4">
    <div class="card">
      <h3 class="card-title">{hg.pgTitle}</h3>
      <ol class="docs-list">
        <li>{hg.pgStep1}</li>
        <li>{hg.pgStep2}</li>
        <li>{hg.pgStep3}</li>
      </ol>
    </div>

    <div class="card">
      <h3 class="card-title">{hg.mariaTitle}</h3>
      <ol class="docs-list">
        <li>{hg.mariaStep1}</li>
        <li>{hg.mariaStep2}</li>
      </ol>
    </div>

    <div class="card">
      <h3 class="card-title">{hg.redisTitle}</h3>
      <ol class="docs-list">
        <li>{hg.redisStep1}</li>
        <li>{hg.redisStep2}</li>
      </ol>
    </div>

    <div class="card">
      <h3 class="card-title">{hg.rabbitTitle}</h3>
      <ol class="docs-list">
        <li>{hg.rabbitStep1}</li>
        <li>{hg.rabbitStep2}</li>
      </ol>
    </div>
  </div>

  <div class="card mt-4">
    <div class="page-header">
      <h2 class="card-title">{hg.envTitle}</h2>
      <button type="button" class="btn btn-sm" onclick={() => copyGuideSnippet(SAMPLE_DOCKER_HOST_ENV)}>
        <ActionIcon name="copy" />
        {i18n.t.common.copy}
      </button>
    </div>
    <pre class="json-box">{SAMPLE_DOCKER_HOST_ENV}</pre>
  </div>
{/if}

{#if isAdmin}
  <div class="card mt-4">
    <div class="toolbar">
      <div>
        <h2 class="card-title">{i18n.t.docker.storageTitle}</h2>
        <p class="page-subtitle">{i18n.t.docker.storageSubtitle}</p>
      </div>
      <button type="button" class="btn btn-sm" onclick={loadStorage} disabled={loadingStorage}>
        {i18n.t.common.refresh}
      </button>
    </div>

    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>{i18n.t.docker.storageType}</th>
            <th>{i18n.t.docker.storageTotal}</th>
            <th>{i18n.t.docker.storageActive}</th>
            <th>{i18n.t.docker.storageSize}</th>
            <th>{i18n.t.docker.storageReclaimable}</th>
          </tr>
        </thead>
        <tbody>
          {#if loadingStorage && storageItems.length === 0}
            <tr><td colspan="5" class="empty-state">{i18n.t.common.loading}</td></tr>
          {:else if storageItems.length === 0}
            <tr><td colspan="5" class="empty-state">{i18n.t.common.noData}</td></tr>
          {:else}
            {#each storageItems as item (item.Type)}
              <tr>
                <td><strong>{item.Type}</strong></td>
                <td class="mono">{item.TotalCount}</td>
                <td class="mono">{item.Active}</td>
                <td class="mono">{item.Size}</td>
                <td class="mono">{item.Reclaimable}</td>
              </tr>
            {/each}
          {/if}
        </tbody>
      </table>
    </div>

    <form onsubmit={saveMaintenancePolicy}>
      <div class="form-group">
        <label class="checkbox-row">
          <input type="checkbox" bind:checked={policy.enabled} disabled={loadingStorage} />
          <span><strong>{i18n.t.docker.autoMaintenance}</strong></span>
        </label>
      </div>

      <div class="form-row">
        <div class="form-group">
          <label class="form-label" for="dm-schedule-hour">{i18n.t.docker.scheduleHour}</label>
          <select id="dm-schedule-hour" class="form-control" bind:value={policy.schedule_hour} disabled={loadingStorage}>
            {#each Array.from({ length: 24 }, (_, h) => h) as h (h)}
              <option value={h}>{String(h).padStart(2, '0')}:00</option>
            {/each}
          </select>
        </div>

        <div class="form-group">
          <label class="form-label" for="dm-older-than">{i18n.t.docker.olderThanHours}</label>
          <select id="dm-older-than" class="form-control" bind:value={policy.older_than_hours} disabled={loadingStorage}>
            <option value={0}>0</option>
            <option value={24}>24</option>
            <option value={72}>72</option>
            <option value={168}>168</option>
          </select>
        </div>
      </div>

      <div class="form-group">
        <div class="checkbox-group">
          <label class="checkbox-row">
            <input type="checkbox" bind:checked={policy.prune_dangling_images} disabled={loadingStorage} />
            <span>{i18n.t.docker.pruneDangling}</span>
          </label>
          <label class="checkbox-row">
            <input type="checkbox" bind:checked={policy.prune_all_unused_images} disabled={loadingStorage} />
            <span>{i18n.t.docker.pruneAllImages}</span>
          </label>
          <label class="checkbox-row">
            <input type="checkbox" bind:checked={policy.prune_stopped_containers} disabled={loadingStorage} />
            <span>{i18n.t.docker.pruneContainers}</span>
          </label>
          <label class="checkbox-row">
            <input type="checkbox" bind:checked={policy.prune_build_cache} disabled={loadingStorage} />
            <span>{i18n.t.docker.pruneBuildCache}</span>
          </label>
          <label class="checkbox-row">
            <input type="checkbox" bind:checked={policy.prune_unused_volumes} disabled={loadingStorage} />
            <span>{i18n.t.docker.pruneVolumes}</span>
          </label>
        </div>
      </div>

      {#if policy.last_run_at || policy.last_result}
        <p class="form-hint">
          {i18n.t.docker.lastRun}:
          {#if policy.last_run_at}
            {formatDateTime(policy.last_run_at, i18n.locale === 'id' ? 'id-ID' : 'en-US')}
          {/if}
          {#if policy.last_result}
            — <span class="mono">{policy.last_result}</span>
          {/if}
        </p>
      {/if}

      <div class="table-actions">
        <button type="submit" class="btn btn-primary" disabled={savingPolicy || loadingStorage}>
          {i18n.t.docker.savePolicy}
        </button>
        <button type="button" class="btn btn-danger" onclick={runPruneNow} disabled={pruning || loadingStorage}>
          {i18n.t.docker.cleanNow}
        </button>
      </div>
    </form>
  </div>
{/if}

<Modal
  open={createContainerOpen}
  title={i18n.t.docker.createContainer}
  size="lg"
  onclose={() => (createContainerOpen = false)}
>
  <form id="container-form" onsubmit={submitCreateContainer}>
    {#if cFormError}
      <div class="alert alert-danger" role="alert">{cFormError}</div>
    {/if}

    <div class="form-row">
      <div class="form-group">
        <label class="form-label" for="c-name">{i18n.t.docker.name}</label>
        <input
          id="c-name"
          type="text"
          class="form-control mono"
          bind:value={cName}
          placeholder="web-redis"
          required
        />
      </div>
      <div class="form-group">
        <label class="form-label" for="c-source">{i18n.t.docker.sourceType}</label>
        <select id="c-source" class="form-control" bind:value={cSource}>
          <option value="image">{i18n.t.docker.sourceImage}</option>
          <option value="github">{i18n.t.docker.sourceGithub}</option>
          <option value="local">{i18n.t.docker.sourceLocal}</option>
        </select>
      </div>
    </div>

    {#if cSource === 'image'}
      <div class="form-group">
        <label class="form-label" for="c-image">{i18n.t.docker.image}</label>
        <input
          id="c-image"
          type="text"
          class="form-control mono"
          bind:value={cImage}
          placeholder="nginx:alpine"
          required
        />
      </div>
    {:else if cSource === 'local'}
      <div class="form-group">
        <label class="form-label" for="c-local-path">{i18n.t.docker.localPath}</label>
        <input
          id="c-local-path"
          type="text"
          class="form-control mono"
          bind:value={cLocalPath}
          placeholder={i18n.t.docker.localPathPlaceholder}
          required
        />
        <p class="form-hint">{i18n.t.docker.localPathHint}</p>
      </div>
      <div class="form-row">
        <div class="form-group">
          <label class="form-label" for="c-dockerfile">{i18n.t.docker.dockerfile}</label>
          <input
            id="c-dockerfile"
            type="text"
            class="form-control mono"
            bind:value={cDockerfile}
            placeholder="Dockerfile"
          />
        </div>
        <div class="form-group">
          <label class="form-label" for="c-image">{i18n.t.docker.image}</label>
          <input
            id="c-image"
            type="text"
            class="form-control mono"
            bind:value={cImage}
            placeholder="myapp:latest"
          />
        </div>
      </div>
    {:else}
      <div class="form-group">
        <label class="form-label" for="c-repo-url">{i18n.t.docker.repoUrl}</label>
        <input
          id="c-repo-url"
          type="url"
          class="form-control mono"
          bind:value={cRepoUrl}
          placeholder={i18n.t.docker.repoUrlPlaceholder}
          required
        />
      </div>
      <div class="form-row">
        <div class="form-group">
          <label class="form-label" for="c-repo-branch">{i18n.t.docker.repoBranch}</label>
          <input
            id="c-repo-branch"
            type="text"
            class="form-control mono"
            bind:value={cRepoBranch}
            placeholder="main"
          />
        </div>
        <div class="form-group">
          <label class="form-label" for="c-dockerfile">{i18n.t.docker.dockerfile}</label>
          <input
            id="c-dockerfile"
            type="text"
            class="form-control mono"
            bind:value={cDockerfile}
            placeholder="Dockerfile"
          />
        </div>
      </div>
    {/if}

    <div class="form-row">
      <div class="form-group">
        <label class="form-label" for="c-ports">{i18n.t.docker.ports}</label>
        <input
          id="c-ports"
          type="text"
          class="form-control mono"
          bind:value={cPorts}
          placeholder="8080 or 127.0.0.1:8080:8080"
        />
        <p class="form-hint">{i18n.t.docker.portAutoHint}</p>
      </div>
      <div class="form-group">
        <label class="form-label" for="c-domain">{i18n.t.docker.domain}</label>
        <select id="c-domain" class="form-control" bind:value={cDomainId}>
          <option value="">{i18n.t.common.none}</option>
          {#each domains as d (d.id)}
            <option value={d.id}>{d.domain}</option>
          {/each}
        </select>
      </div>
    </div>

    <div class="form-row">
      <div class="form-group">
        <label class="form-label" for="c-cpu">{i18n.t.docker.cpuLimit}</label>
        <input
          id="c-cpu"
          type="text"
          class="form-control mono"
          bind:value={cCpuLimit}
          placeholder="1.0"
        />
      </div>
      <div class="form-group">
        <label class="form-label" for="c-mem">{i18n.t.docker.memoryMb}</label>
        <input
          id="c-mem"
          type="number"
          class="form-control"
          bind:value={cMemoryMb}
          min="64"
          step="64"
          required
        />
      </div>
    </div>

    {#if canSelectOwner && users.length > 0}
      <div class="form-group">
        <label class="form-label" for="c-owner">{i18n.t.docker.owner}</label>
        <select id="c-owner" class="form-control" bind:value={cUserId}>
          {#each users as u (u.id)}
            <option value={u.id}>{u.username} ({u.role})</option>
          {/each}
        </select>
      </div>
    {/if}

    <div class="form-group">
      <div class="env-header">
        <span class="form-label">{i18n.t.docker.volumes}</span>
        <button type="button" class="btn btn-sm" onclick={addCreateVolumeRow}>
          + {i18n.t.docker.addVolume}
        </button>
      </div>
      <p class="form-hint">{i18n.t.docker.volumesHint}</p>
      {#each cVolumes as vol, idx (idx)}
        <div class="env-row">
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.volumeHost}
            bind:value={vol.hostPath}
          />
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.volumeContainer}
            bind:value={vol.containerPath}
          />
          <button type="button" class="btn btn-sm btn-danger" onclick={() => removeCreateVolumeRow(idx)}>
            ×
          </button>
        </div>
      {/each}
    </div>

    <div class="form-group">
      <div class="env-header">
        <span class="form-label">{i18n.t.docker.envVars}</span>
        <button type="button" class="btn btn-sm" onclick={addEnvRow}>
          + {i18n.t.docker.addEnv}
        </button>
      </div>
      {#each cEnvEntries as entry, idx (idx)}
        <div class="env-row">
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.envKey}
            bind:value={entry.key}
          />
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.envValue}
            bind:value={entry.value}
          />
          <button type="button" class="btn btn-sm btn-danger" onclick={() => removeEnvRow(idx)}>
            ×
          </button>
        </div>
      {/each}
    </div>
  </form>

  {#snippet footer()}
    <button type="button" class="btn" onclick={() => (createContainerOpen = false)} disabled={cSaving}>
      {i18n.t.common.cancel}
    </button>
    <button type="submit" form="container-form" class="btn btn-primary" disabled={cSaving}>
      {cSaving ? i18n.t.common.loading : i18n.t.common.create}
    </button>
  {/snippet}
</Modal>

<Modal
  open={logsTarget !== null}
  title={logsTarget ? fmt(i18n.t.docker.logsTitle, { name: logsTarget.name }) : ''}
  size="lg"
  onclose={() => (logsTarget = null)}
>
  {#if logsLoading}
    <p>{i18n.t.common.loading}</p>
  {:else}
    <pre class="log-box">{logsText || i18n.t.docker.noLogs}</pre>
  {/if}
  {#snippet footer()}
    <button type="button" class="btn btn-primary" onclick={() => (logsTarget = null)}>
      {i18n.t.common.close}
    </button>
  {/snippet}
</Modal>

<Modal
  open={deleteContainerTarget !== null}
  title={i18n.t.docker.deleteContainerTitle}
  onclose={() => (deleteContainerTarget = null)}
>
  {#if deleteContainerTarget}
    <p>{fmt(i18n.t.docker.deleteContainerBody, { name: deleteContainerTarget.name })}</p>
  {/if}
  {#snippet footer()}
    <button
      type="button"
      class="btn"
      onclick={() => (deleteContainerTarget = null)}
      disabled={deletingContainer}
    >
      {i18n.t.common.cancel}
    </button>
    <button
      type="button"
      class="btn btn-danger"
      onclick={confirmDeleteContainer}
      disabled={deletingContainer}
    >
      {deletingContainer ? i18n.t.common.loading : i18n.t.common.delete}
    </button>
  {/snippet}
</Modal>

<Modal
  open={deployStackOpen}
  title={i18n.t.docker.deployStack}
  size="lg"
  onclose={() => (deployStackOpen = false)}
>
  <form id="stack-form" onsubmit={submitDeployStack}>
    {#if sFormError}
      <div class="alert alert-danger" role="alert">{sFormError}</div>
    {/if}

    <div class="form-group">
      <label class="form-label" for="s-name">{i18n.t.docker.name}</label>
      <input
        id="s-name"
        type="text"
        class="form-control mono"
        bind:value={sName}
        placeholder="my-stack"
        required
      />
    </div>

    {#if canSelectOwner && users.length > 0}
      <div class="form-group">
        <label class="form-label" for="s-owner">{i18n.t.docker.owner}</label>
        <select id="s-owner" class="form-control" bind:value={sUserId}>
          {#each users as u (u.id)}
            <option value={u.id}>{u.username} ({u.role})</option>
          {/each}
        </select>
      </div>
    {/if}

    <div class="form-group">
      <label class="form-label" for="s-yaml">{i18n.t.docker.composeYaml}</label>
      <textarea
        id="s-yaml"
        class="form-control mono"
        rows="12"
        bind:value={sComposeYaml}
        placeholder="services:\n  web:\n    image: nginx:alpine"
        required
      ></textarea>
    </div>
  </form>

  {#snippet footer()}
    <button type="button" class="btn" onclick={() => (deployStackOpen = false)} disabled={sSaving}>
      {i18n.t.common.cancel}
    </button>
    <button type="submit" form="stack-form" class="btn btn-primary" disabled={sSaving}>
      {sSaving ? i18n.t.common.loading : i18n.t.docker.deployStack}
    </button>
  {/snippet}
</Modal>

<Modal
  open={deleteStackTarget !== null}
  title={i18n.t.docker.deleteStackTitle}
  onclose={() => (deleteStackTarget = null)}
>
  {#if deleteStackTarget}
    <p>{fmt(i18n.t.docker.deleteStackBody, { name: deleteStackTarget.name })}</p>
  {/if}
  {#snippet footer()}
    <button
      type="button"
      class="btn"
      onclick={() => (deleteStackTarget = null)}
      disabled={deletingStack}
    >
      {i18n.t.common.cancel}
    </button>
    <button
      type="button"
      class="btn btn-danger"
      onclick={confirmDeleteStack}
      disabled={deletingStack}
    >
      {deletingStack ? i18n.t.common.loading : i18n.t.common.delete}
    </button>
  {/snippet}
</Modal>

<Modal
  open={proxyTarget !== null}
  title={i18n.t.docker.connectDomain}
  onclose={() => (proxyTarget = null)}
>
  <form id="proxy-form" onsubmit={submitConnectProxy}>
    {#if pFormError}
      <div class="alert alert-danger" role="alert">{pFormError}</div>
    {/if}

    {#if proxyTarget}
      <p class="form-hint mono">{proxyTarget.name}</p>
    {/if}

    <div class="form-group">
      <label class="form-label" for="p-domain">{i18n.t.docker.domain}</label>
      <select id="p-domain" class="form-control" bind:value={pDomainId} required>
        <option value="" disabled>{i18n.t.common.none}</option>
        {#each domains as d (d.id)}
          <option value={d.id}>{d.domain}</option>
        {/each}
      </select>
    </div>

    <div class="form-row">
      <div class="form-group">
        <label class="form-label" for="p-port">{i18n.t.docker.containerPort}</label>
        <input
          id="p-port"
          type="number"
          class="form-control mono"
          bind:value={pContainerPort}
          min="1"
          max="65535"
          required
        />
      </div>
      <div class="form-group">
        <label class="form-label" for="p-path">{i18n.t.docker.proxyPath}</label>
        <input
          id="p-path"
          type="text"
          class="form-control mono"
          bind:value={pPath}
          placeholder="/"
          required
        />
      </div>
    </div>

    <div class="checkbox-group">
      <label class="checkbox-row">
        <input type="checkbox" bind:checked={pIssueSsl} />
        <span>{i18n.t.docker.issueSsl}</span>
      </label>
    </div>
  </form>

  {#snippet footer()}
    <button type="button" class="btn" onclick={() => (proxyTarget = null)} disabled={pSaving}>
      {i18n.t.common.cancel}
    </button>
    <button type="submit" form="proxy-form" class="btn btn-primary" disabled={pSaving || !pDomainId}>
      {pSaving ? i18n.t.common.loading : i18n.t.common.save}
    </button>
  {/snippet}
</Modal>

<Modal
  open={editTarget !== null}
  title={i18n.t.docker.editContainer}
  size="lg"
  onclose={() => (editTarget = null)}
>
  <form id="edit-container-form" onsubmit={submitEditContainer}>
    {#if eFormError}
      <div class="alert alert-danger" role="alert">{eFormError}</div>
    {/if}

    {#if editTarget}
      <p class="form-hint mono">{editTarget.name}</p>
    {/if}

    <div class="form-group">
      <div class="env-header">
        <span class="form-label">{i18n.t.docker.volumes}</span>
        <button type="button" class="btn btn-sm" onclick={addEditVolumeRow}>
          + {i18n.t.docker.addVolume}
        </button>
      </div>
      <p class="form-hint">{i18n.t.docker.volumesHint}</p>
      {#each eVolumes as vol, idx (idx)}
        <div class="env-row">
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.volumeHost}
            bind:value={vol.hostPath}
          />
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.volumeContainer}
            bind:value={vol.containerPath}
          />
          <button type="button" class="btn btn-sm btn-danger" onclick={() => removeEditVolumeRow(idx)}>
            ×
          </button>
        </div>
      {/each}
    </div>

    <div class="form-group">
      <label class="form-label" for="e-ports">{i18n.t.docker.ports}</label>
      <input
        id="e-ports"
        type="text"
        class="form-control mono"
        bind:value={ePorts}
        placeholder="8080 or 127.0.0.1:8080:8080"
      />
      <p class="form-hint">{i18n.t.docker.portsHint}</p>
    </div>

    <div class="form-row">
      <div class="form-group">
        <label class="form-label" for="e-cpu">{i18n.t.docker.cpuLimit}</label>
        <input
          id="e-cpu"
          type="text"
          class="form-control mono"
          bind:value={eCpuLimit}
          placeholder="1.0"
        />
      </div>
      <div class="form-group">
        <label class="form-label" for="e-mem">{i18n.t.docker.memoryMb}</label>
        <input
          id="e-mem"
          type="number"
          class="form-control"
          bind:value={eMemoryMb}
          min="64"
          step="64"
          required
        />
      </div>
    </div>

    <div class="form-group">
      <div class="env-header">
        <span class="form-label">{i18n.t.docker.envVars}</span>
        <button type="button" class="btn btn-sm" onclick={addEditEnvRow}>
          + {i18n.t.docker.addEnv}
        </button>
      </div>
      {#each eEnvEntries as entry, idx (idx)}
        <div class="env-row">
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.envKey}
            bind:value={entry.key}
          />
          <input
            type="text"
            class="form-control mono"
            placeholder={i18n.t.docker.envValue}
            bind:value={entry.value}
          />
          <button type="button" class="btn btn-sm btn-danger" onclick={() => removeEditEnvRow(idx)}>
            ×
          </button>
        </div>
      {/each}
    </div>

    <div class="checkbox-group">
      <label class="checkbox-row">
        <input type="checkbox" bind:checked={eRedeploy} />
        <span>{i18n.t.docker.redeployOnSave}</span>
      </label>
    </div>
  </form>

  {#snippet footer()}
    <button type="button" class="btn" onclick={() => (editTarget = null)} disabled={eSaving}>
      {i18n.t.common.cancel}
    </button>
    <button type="submit" form="edit-container-form" class="btn btn-primary" disabled={eSaving}>
      {eSaving ? i18n.t.common.loading : i18n.t.common.save}
    </button>
  {/snippet}
</Modal>

<Modal
  open={rebuildLogTarget !== null}
  title={rebuildLogTarget ? fmt(i18n.t.docker.rebuildLogTitle, { name: rebuildLogTarget.name }) : ''}
  size="lg"
  onclose={() => (rebuildLogTarget = null)}
>
  {#if rebuildLogTarget}
    {#if rebuildLogTarget.error}
      <div class="alert alert-danger mb-3" role="alert">{rebuildLogTarget.error}</div>
    {/if}
    <pre class="log-box">{rebuildLogTarget.log || i18n.t.docker.noLogs}</pre>
  {/if}
  {#snippet footer()}
    {#if rebuildLogTarget}
      <a href={`#/jobs/${rebuildLogTarget.jobId}`} class="btn btn-sm">
        {i18n.t.docker.viewJob}
      </a>
    {/if}
    <button type="button" class="btn btn-sm btn-primary" onclick={() => (rebuildLogTarget = null)}>
      {i18n.t.common.close}
    </button>
  {/snippet}
</Modal>
