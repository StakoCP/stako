<script lang="ts">
  import { onMount } from 'svelte';
  import ActionIcon from '../components/ActionIcon.svelte';
  import Modal from '../components/Modal.svelte';
  import { api, ApiError } from '../lib/api';
  import { fmt, i18n } from '../lib/i18n.svelte';
  import { toast } from '../lib/toast.svelte';

  interface OpenApiParameter {
    name: string;
    in: string;
    required?: boolean;
    description?: string;
    schema?: { type?: string };
  }

  interface OpenApiMediaType {
    schema?: unknown;
    example?: unknown;
  }

  interface OpenApiRequestBody {
    required?: boolean;
    description?: string;
    content?: Record<string, OpenApiMediaType>;
  }

  interface OpenApiResponse {
    description?: string;
    content?: Record<string, OpenApiMediaType>;
  }

  interface OpenApiOperation {
    summary?: string;
    description?: string;
    tags?: string[];
    operationId?: string;
    parameters?: OpenApiParameter[];
    requestBody?: OpenApiRequestBody;
    responses?: Record<string, OpenApiResponse>;
  }

  interface OpenApiSpec {
    openapi?: string;
    info?: {
      title?: string;
      version?: string;
      description?: string;
    };
    paths?: Record<string, Record<string, OpenApiOperation>>;
  }

  interface EndpointRow {
    method: string;
    path: string;
    tag: string;
    summary: string;
    parameters: OpenApiParameter[];
    requestExample: unknown;
    hasRequestExample: boolean;
    responseStatus: string;
    responseDescription: string;
    responseExample: unknown;
    hasResponseExample: boolean;
    validationErrorExample: unknown;
    hasValidationErrorExample: boolean;
  }

  const HTTP_METHODS = ['get', 'post', 'put', 'patch', 'delete', 'head', 'options'];
  const SUCCESS_STATUS_CODES = ['200', '201', '202', '204'];

  const SAMPLE_AUTH_CURL = `curl -sS -H "Authorization: Bearer stk_your_api_token" \\
  https://panel.example.com/api/v1/system/info`;

  const SAMPLE_CLI = `stako serve --config /etc/stako/stako.toml
stako user list
stako backup run --all
stako doctor`;

  const SAMPLE_PLUGIN_MANIFEST = `{
  "id": "community-example",
  "name": "Example Extension",
  "version": "1.0.0",
  "author": "Community",
  "description": "MIT-licensed Stako plugin manifest",
  "hooks": [{ "event": "domain.created", "url": "https://example.com/hook" }],
  "pages": [{ "slug": "example-page", "title": "Example", "url": "https://example.com/ui", "roles": ["admin"] }],
  "apps": [{ "slug": "example-app", "name": "Example App", "type": "docker", "category": "Tools", "version": "1.0" }]
}`;

  const SAMPLE_WILDCARD_CURL = `# 1) Create main proxy domain with wildcard alias (*.yoursaas.com)
DOMAIN_ID=$(curl -sS -X POST https://panel.example.com:8443/api/v1/domains \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "domain": "yoursaas.com",
    "aliases": ["*.yoursaas.com"],
    "template": "proxy",
    "proxy_target": "http://127.0.0.1:20001"
  }' | jq -r '.id')

# 2) Issue Wildcard Let's Encrypt SSL via DNS-01 (e.g. Cloudflare)
curl -sS -X POST "https://panel.example.com:8443/api/v1/domains/\${DOMAIN_ID}/ssl" \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "challenge": "dns-01",
    "wildcard": true,
    "dns_provider": "cloudflare"
  }'`;

  const SAMPLE_ALIAS_PATCH_CURL = `# Direct replacement for editing server_addr.conf manually:
# Stako validates aliases, renders Nginx, runs 'nginx -t', and reloads automatically.
curl -sS -X PATCH "https://panel.example.com:8443/api/v1/domains/\${MAIN_DOMAIN_ID}" \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "aliases": [
      "*.yoursaas.com",
      "shop.customer-one.com",
      "store.customer-two.id"
    ]
  }'`;

  const SAMPLE_DEDICATED_CURL = `# 1) Register customer custom domain as a dedicated reverse proxy vhost
DOMAIN_ID=$(curl -sS -X POST https://panel.example.com:8443/api/v1/domains \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "domain": "customer-shop.com",
    "aliases": ["www.customer-shop.com"],
    "template": "proxy",
    "proxy_target": "http://127.0.0.1:20001"
  }' | jq -r '.id')

# 2) Issue automatic Let's Encrypt SSL (HTTP-01) & enable auto-renewal
curl -sS -X POST "https://panel.example.com:8443/api/v1/domains/\${DOMAIN_ID}/ssl" \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{"challenge": "http-01"}'

# Alternative: Bind an existing domain directly to a Docker container port + SSL
curl -sS -X POST "https://panel.example.com:8443/api/v1/docker/containers/\${CONTAINER_ID}/proxy" \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{"domain_id": "'"\${DOMAIN_ID}"'", "container_port": 8080, "path": "/", "issue_ssl": true}'

# 3) Offboarding: Remove customer domain cleanly when disconnected
curl -sS -X DELETE "https://panel.example.com:8443/api/v1/domains/\${DOMAIN_ID}" \\
  -H "Authorization: Bearer stk_your_api_token"`;

  const SAMPLE_DEDICATED_NODE = `import dns from 'node:dns/promises';

const STAKO_API = process.env.STAKO_API_URL!; // e.g. "https://panel.example.com:8443/api/v1"
const STAKO_TOKEN = process.env.STAKO_API_TOKEN!; // e.g. "stk_..."
const VPS_PUBLIC_IP = process.env.VPS_PUBLIC_IP!; // e.g. "203.0.113.10"

export async function attachCustomerDomain(customDomain: string, upstreamPort = 20001) {
  // 1. Pre-check DNS so we do not burn Let's Encrypt HTTP-01 rate limits
  const resolvedIps = await dns.resolve4(customDomain);
  if (!resolvedIps.includes(VPS_PUBLIC_IP)) {
    throw new Error(\`DNS \${customDomain} (\${resolvedIps.join(', ')}) does not point to \${VPS_PUBLIC_IP}\`);
  }

  const headers = {
    Authorization: \`Bearer \${STAKO_TOKEN}\`,
    'Content-Type': 'application/json',
  };

  // 2. Create Nginx proxy vhost (Stako runs nginx -t & reloads automatically)
  const createRes = await fetch(\`\${STAKO_API}/domains\`, {
    method: 'POST',
    headers,
    body: JSON.stringify({
      domain: customDomain,
      template: 'proxy',
      proxy_target: \`http://127.0.0.1:\${upstreamPort}\`,
    }),
  });
  if (!createRes.ok) {
    throw new Error(\`Create domain failed: \${await createRes.text()}\`);
  }
  const { id: domainId } = (await createRes.json()) as { id: string };

  // 3. Issue Let's Encrypt HTTP-01 SSL certificate
  const sslRes = await fetch(\`\${STAKO_API}/domains/\${domainId}/ssl\`, {
    method: 'POST',
    headers,
    body: JSON.stringify({ challenge: 'http-01' }),
  });
  if (!sslRes.ok) {
    throw new Error(\`Domain created (\${domainId}), but SSL failed: \${await sslRes.text()}\`);
  }

  return { domainId, domain: customDomain, ssl: 'active' };
}

export async function detachCustomerDomain(domainId: string) {
  const res = await fetch(\`\${STAKO_API}/domains/\${domainId}\`, {
    method: 'DELETE',
    headers: { Authorization: \`Bearer \${STAKO_TOKEN}\` },
  });
  if (!res.ok) throw new Error(\`Delete domain failed: \${await res.text()}\`);
}`;

  const SAMPLE_DOCKER_VOLUMES = `# Container A & Container B can both listen on internal port 8080:
# Stako allocates 127.0.0.1:20001 and 127.0.0.1:20002 automatically without port conflicts.
curl -sS -X POST https://panel.example.com:8443/api/v1/docker/containers \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "name": "saas-app-prod",
    "image": "ghcr.io/your-org/saas-app:latest",
    "ports": ["8080"],
    "volumes": [
      "/home/mad/apps/saas-app/uploads:/app/uploads",
      "/home/mad/apps/saas-app/storage:/app/storage"
    ],
    "restart_policy": "unless-stopped"
  }'`;

  const SAMPLE_CUSTOM_NGINX = `# Safely inject per-domain Nginx directives (validated with nginx -t + auto-reloaded)
curl -sS -X PUT "https://panel.example.com:8443/api/v1/domains/\${DOMAIN_ID}/custom-nginx" \\
  -H "Authorization: Bearer stk_your_api_token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "snippet": "client_max_body_size 100M;\\nproxy_read_timeout 300s;\\nproxy_set_header X-Tenant-Domain $host;"
  }'`;

  type DocsTab = 'openapi' | 'customDomain';
  let activeTab = $state<DocsTab>('openapi');
  let spec = $state<OpenApiSpec | null>(null);
  let loading = $state(true);
  let loadError = $state('');
  let selectedTag = $state('');
  let searchQuery = $state('');
  let showRaw = $state(false);
  let selectedEndpoint = $state<EndpointRow | null>(null);

  async function loadSpec() {
    loading = true;
    loadError = '';
    try {
      spec = await api.get<OpenApiSpec>('/openapi.json');
    } catch (err) {
      const msg = err instanceof ApiError ? err.detail || err.title : i18n.t.common.errorGeneric;
      loadError = msg;
      toast.error(msg);
    } finally {
      loading = false;
    }
  }

  onMount(loadSpec);

  let allEndpoints = $derived.by<EndpointRow[]>(() => {
    if (!spec?.paths) return [];
    const rows: EndpointRow[] = [];
    for (const [path, pathItem] of Object.entries(spec.paths)) {
      if (!pathItem || typeof pathItem !== 'object') continue;
      for (const [methodKey, op] of Object.entries(pathItem)) {
        const lower = methodKey.toLowerCase();
        if (!HTTP_METHODS.includes(lower) || !op || typeof op !== 'object') continue;
        const reqEx = op.requestBody?.content?.['application/json']?.example;
        const responses = op.responses ?? {};
        const responseStatus =
          SUCCESS_STATUS_CODES.find((code) => code in responses) ??
          Object.keys(responses).find((code) => code.startsWith('2')) ??
          '';
        const resObj = responseStatus ? responses[responseStatus] : undefined;
        const resEx = resObj?.content?.['application/json']?.example;
        const valEx = responses['422']?.content?.['application/json']?.example;

        rows.push({
          method: lower.toUpperCase(),
          path,
          tag: op.tags && op.tags.length > 0 ? op.tags[0] : 'General',
          summary: op.summary || op.description || op.operationId || '',
          parameters: Array.isArray(op.parameters) ? op.parameters : [],
          requestExample: reqEx,
          hasRequestExample: reqEx !== undefined,
          responseStatus,
          responseDescription: resObj?.description ?? '',
          responseExample: resEx,
          hasResponseExample: resEx !== undefined,
          validationErrorExample: valEx,
          hasValidationErrorExample: valEx !== undefined,
        });
      }
    }
    return rows.sort((a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method));
  });

  let availableTags = $derived.by<string[]>(() => {
    const set = new Set<string>();
    for (const row of allEndpoints) {
      if (row.tag) set.add(row.tag);
    }
    return Array.from(set).sort((a, b) => a.localeCompare(b));
  });

  let filteredEndpoints = $derived.by<EndpointRow[]>(() => {
    const q = searchQuery.trim().toLowerCase();
    return allEndpoints.filter((row) => {
      if (selectedTag && row.tag !== selectedTag) return false;
      if (!q) return true;
      return (
        row.path.toLowerCase().includes(q) ||
        row.method.toLowerCase().includes(q) ||
        row.tag.toLowerCase().includes(q) ||
        row.summary.toLowerCase().includes(q)
      );
    });
  });

  function methodBadgeClass(method: string): string {
    switch (method.toUpperCase()) {
      case 'GET':
        return 'badge badge-success';
      case 'POST':
        return 'badge badge-info';
      case 'PUT':
      case 'PATCH':
        return 'badge badge-warning';
      case 'DELETE':
        return 'badge badge-danger';
      default:
        return 'badge';
    }
  }

  function formatJson(value: unknown): string {
    if (typeof value === 'string') return value;
    return JSON.stringify(value, null, 2);
  }

  function buildCurlExample(row: EndpointRow): string {
    const origin =
      typeof window !== 'undefined' ? window.location.origin : 'https://panel.example.com';
    const lines = [
      `curl -X ${row.method} "${origin}/api/v1${row.path}" \\`,
      `  -H "Authorization: Bearer <API_KEY>"`,
    ];
    if (row.hasRequestExample) {
      lines[lines.length - 1] += ' \\';
      lines.push(`  -H "Content-Type: application/json" \\`);
      lines.push(`  -d '${formatJson(row.requestExample)}'`);
    }
    return lines.join('\n');
  }

  async function copyText(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(i18n.t.common.copied);
    } catch {
      toast.error(i18n.t.common.errorGeneric);
    }
  }

  async function copySpecUrl() {
    const url =
      typeof window !== 'undefined'
        ? `${window.location.origin}/api/v1/openapi.json`
        : '/api/v1/openapi.json';
    await copyText(url);
  }
</script>

<div class="page-header">
  <div>
    <h1 class="page-title">{i18n.t.docs.title}</h1>
    <p class="page-subtitle">{i18n.t.docs.subtitle}</p>
  </div>
  <div class="table-actions">
    {#if spec?.info?.version}
      <span class="badge badge-primary">v{spec.info.version}</span>
    {/if}
    <button type="button" class="btn btn-sm" onclick={loadSpec} disabled={loading}>
      {i18n.t.common.refresh}
    </button>
  </div>
</div>

{#if loadError}
  <div class="alert alert-danger" role="alert">{loadError}</div>
{/if}

<div class="tabs" role="tablist" aria-label={i18n.t.docs.title}>
  <button
    type="button"
    role="tab"
    aria-selected={activeTab === 'openapi'}
    class="tab-btn"
    class:active={activeTab === 'openapi'}
    onclick={() => (activeTab = 'openapi')}
  >
    {i18n.t.docs.tabOpenApi}
  </button>
  <button
    type="button"
    role="tab"
    aria-selected={activeTab === 'customDomain'}
    class="tab-btn"
    class:active={activeTab === 'customDomain'}
    onclick={() => (activeTab = 'customDomain')}
  >
    {i18n.t.docs.tabCustomDomain}
  </button>
</div>

{#if activeTab === 'openapi'}
  <div class="card">
    <div class="page-header">
      <h2 class="card-title">{i18n.t.docs.quickLinksTitle}</h2>
      {#if spec?.openapi}
        <span class="badge badge-info">OpenAPI {spec.openapi}</span>
      {/if}
    </div>
    <div class="toolbar-filters">
      <a
        href="/api/v1/openapi.json"
        target="_blank"
        rel="noopener"
        class="btn btn-primary btn-sm"
      >
        {i18n.t.docs.openJson}
      </a>
      <a
        href="/api/v1/openapi.yaml"
        target="_blank"
        rel="noopener"
        class="btn btn-sm"
      >
        {i18n.t.docs.openYaml}
      </a>
      <a
        href="/api/v1/docs"
        target="_blank"
        rel="noopener"
        class="btn btn-sm"
      >
        {i18n.t.docs.openHtmlDocs}
      </a>
      <button type="button" class="btn btn-sm" onclick={copySpecUrl}>
        {i18n.t.docs.copySpecUrl}
      </button>
    </div>
  </div>

  <div class="card">
    <h2 class="card-title">{i18n.t.docs.guidesTitle}</h2>
    <div class="grid-two">
      <div class="card">
        <h3 class="card-title">{i18n.t.docs.authGuideTitle}</h3>
        <p class="page-subtitle">{i18n.t.docs.authGuideBody}</p>
        <div class="section-divider"></div>
        <pre class="json-box">{SAMPLE_AUTH_CURL}</pre>
      </div>

      <div class="card">
        <h3 class="card-title">{i18n.t.docs.cliGuideTitle}</h3>
        <p class="page-subtitle">{i18n.t.docs.cliGuideBody}</p>
        <div class="section-divider"></div>
        <pre class="json-box">{SAMPLE_CLI}</pre>
      </div>
    </div>

    <div class="section-divider"></div>
    <h3 class="card-title">{i18n.t.docs.pluginGuideTitle}</h3>
    <p class="page-subtitle">{i18n.t.docs.pluginGuideBody}</p>
    <div class="section-divider"></div>
    <pre class="json-box">{SAMPLE_PLUGIN_MANIFEST}</pre>
  </div>

  <div class="card">
    <div class="page-header">
      <h2 class="card-title">{i18n.t.docs.explorerTitle}</h2>
      <button type="button" class="btn btn-sm" onclick={() => (showRaw = !showRaw)}>
        {showRaw ? i18n.t.docs.hideRaw : i18n.t.docs.showRaw}
      </button>
    </div>

    <div class="toolbar">
      <div class="toolbar-filters">
        <select
          class="form-control"
          bind:value={selectedTag}
          aria-label={i18n.t.docs.tag}
        >
          <option value="">{i18n.t.docs.allTags}</option>
          {#each availableTags as tag (tag)}
            <option value={tag}>{tag}</option>
          {/each}
        </select>
        <input
          type="text"
          class="form-control"
          placeholder={i18n.t.docs.searchPlaceholder}
          bind:value={searchQuery}
          aria-label={i18n.t.docs.searchPlaceholder}
        />
        <span class="badge badge-primary">
          {fmt(i18n.t.docs.totalEndpoints, { count: filteredEndpoints.length })}
        </span>
      </div>
    </div>

    {#if loading}
      <div class="empty-state">{i18n.t.common.loading}</div>
    {:else if filteredEndpoints.length === 0}
      <div class="empty-state">{i18n.t.docs.noEndpoints}</div>
    {:else}
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>{i18n.t.docs.method}</th>
              <th>{i18n.t.docs.endpoint}</th>
              <th>{i18n.t.docs.tag}</th>
              <th>{i18n.t.docs.summary}</th>
              <th>{i18n.t.common.actions}</th>
            </tr>
          </thead>
          <tbody>
            {#each filteredEndpoints as row (`${row.method}:${row.path}`)}
              <tr onclick={() => (selectedEndpoint = row)}>
                <td><span class={methodBadgeClass(row.method)}>{row.method}</span></td>
                <td class="mono">/api/v1{row.path}</td>
                <td><span class="badge">{row.tag}</span></td>
                <td>{row.summary || '—'}</td>
                <td>
                  <div class="table-actions">
                    <button
                      type="button"
                      class="btn btn-sm"
                      title={i18n.t.docs.viewExample}
                      aria-label={i18n.t.docs.viewExample}
                      onclick={(e) => {
                        e.stopPropagation();
                        selectedEndpoint = row;
                      }}
                    >
                      <ActionIcon name="eye" />
                      {i18n.t.docs.viewExample}
                    </button>
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}

    {#if showRaw && spec}
      <div class="section-divider"></div>
      <h3 class="card-title">{i18n.t.docs.rawSpecTitle}</h3>
      <pre class="log-box">{JSON.stringify(spec, null, 2)}</pre>
    {/if}
  </div>
{:else}
  {@const cd = i18n.t.docs.customDomain}

  <div class="card">
    <h2 class="card-title">{cd.overviewTitle}</h2>
    <p class="docs-lead">{cd.overviewLead}</p>

    <div class="section-divider"></div>
    <h3 class="card-title">{cd.whyTitle}</h3>
    <ul class="docs-list">
      <li>{cd.whyStep1}</li>
      <li>{cd.whyStep2}</li>
      <li>{cd.whyStep3}</li>
      <li>{cd.whyStep4}</li>
    </ul>

    <div class="section-divider"></div>
    <h3 class="card-title">{cd.matrixTitle}</h3>
    <div class="table-wrap mt-3">
      <table>
        <thead>
          <tr>
            <th>{cd.colPattern}</th>
            <th>{cd.colUseCase}</th>
            <th>{cd.colSsl}</th>
            <th>{cd.colApi}</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td><strong>{cd.pat1Name}</strong></td>
            <td>{cd.pat1Use}</td>
            <td>{cd.pat1Ssl}</td>
            <td class="mono">POST /domains<br />POST /domains/&#123;id&#125;/ssl</td>
          </tr>
          <tr>
            <td><strong>{cd.pat2aName}</strong></td>
            <td>{cd.pat2aUse}</td>
            <td>{cd.pat2aSsl}</td>
            <td class="mono">PATCH /domains/&#123;id&#125;</td>
          </tr>
          <tr>
            <td><span class="badge badge-success">Recommended</span><br /><strong>{cd.pat2bName}</strong></td>
            <td>{cd.pat2bUse}</td>
            <td>{cd.pat2bSsl}</td>
            <td class="mono">POST /domains<br />POST /domains/&#123;id&#125;/ssl<br />DELETE /domains/&#123;id&#125;</td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="page-header">
      <h2 class="card-title">{cd.opt1Title}</h2>
      <button type="button" class="btn btn-sm" onclick={() => copyText(SAMPLE_WILDCARD_CURL)}>
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <p class="docs-lead">{cd.opt1Desc}</p>
    <ol class="docs-list">
      <li>{cd.opt1Step1}</li>
      <li>{cd.opt1Step2}</li>
      <li>{cd.opt1Step3}</li>
      <li>{cd.opt1Step4}</li>
    </ol>
    <div class="section-divider"></div>
    <pre class="json-box">{SAMPLE_WILDCARD_CURL}</pre>
  </div>

  <div class="card">
    <div class="page-header">
      <h2 class="card-title">{cd.opt2aTitle}</h2>
      <button type="button" class="btn btn-sm" onclick={() => copyText(SAMPLE_ALIAS_PATCH_CURL)}>
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <p class="docs-lead">{cd.opt2aDesc}</p>
    <ol class="docs-list">
      <li>{cd.opt2aStep1}</li>
      <li>{cd.opt2aStep2}</li>
    </ol>
    <div class="docs-note">{cd.opt2aNote}</div>
    <div class="section-divider"></div>
    <pre class="json-box">{SAMPLE_ALIAS_PATCH_CURL}</pre>
  </div>

  <div class="card">
    <h2 class="card-title">{cd.opt2bTitle}</h2>
    <p class="docs-lead">{cd.opt2bDesc}</p>
    <ol class="docs-list">
      <li>{cd.opt2bStep1}</li>
      <li>{cd.opt2bStep2}</li>
      <li>{cd.opt2bStep3}</li>
      <li>{cd.opt2bStep4}</li>
      <li>{cd.opt2bStep5}</li>
    </ol>

    <div class="section-divider"></div>
    <div class="page-header">
      <h3 class="card-title">{cd.opt2bCurlLabel}</h3>
      <button type="button" class="btn btn-sm" onclick={() => copyText(SAMPLE_DEDICATED_CURL)}>
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <pre class="json-box">{SAMPLE_DEDICATED_CURL}</pre>

    <div class="section-divider"></div>
    <div class="page-header">
      <h3 class="card-title">{cd.opt2bNodeLabel}</h3>
      <button type="button" class="btn btn-sm" onclick={() => copyText(SAMPLE_DEDICATED_NODE)}>
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <pre class="json-box">{SAMPLE_DEDICATED_NODE}</pre>
  </div>

  <div class="card">
    <div class="page-header">
      <h2 class="card-title">{cd.dockerTitle}</h2>
      <button type="button" class="btn btn-sm" onclick={() => copyText(SAMPLE_DOCKER_VOLUMES)}>
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <p class="docs-lead">{cd.dockerDesc}</p>
    <ul class="docs-list">
      <li>{cd.dockerItem1}</li>
      <li>{cd.dockerItem2}</li>
      <li>{cd.dockerItem3}</li>
    </ul>
    <div class="section-divider"></div>
    <pre class="json-box">{SAMPLE_DOCKER_VOLUMES}</pre>
  </div>

  <div class="card">
    <div class="page-header">
      <h2 class="card-title">{cd.nginxTitle}</h2>
      <button type="button" class="btn btn-sm" onclick={() => copyText(SAMPLE_CUSTOM_NGINX)}>
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <p class="docs-lead">{cd.nginxDesc}</p>
    <div class="docs-note">{cd.nginxNote}</div>
    <pre class="json-box">{SAMPLE_CUSTOM_NGINX}</pre>

    <div class="section-divider"></div>
    <h3 class="card-title">{cd.bestPracticesTitle}</h3>
    <ul class="docs-list">
      <li>{cd.bp1}</li>
      <li>{cd.bp2}</li>
      <li>{cd.bp3}</li>
      <li>{cd.bp4}</li>
    </ul>
  </div>
{/if}

<Modal
  open={selectedEndpoint !== null}
  title={selectedEndpoint
    ? fmt(i18n.t.docs.detailTitle, {
        method: selectedEndpoint.method,
        path: `/api/v1${selectedEndpoint.path}`,
      })
    : ''}
  size="lg"
  onclose={() => (selectedEndpoint = null)}
>
  {#if selectedEndpoint}
    <div class="toolbar">
      <div class="toolbar-filters">
        <span class={methodBadgeClass(selectedEndpoint.method)}>{selectedEndpoint.method}</span>
        <code class="mono">/api/v1{selectedEndpoint.path}</code>
        <span class="badge">{selectedEndpoint.tag}</span>
      </div>
    </div>
    {#if selectedEndpoint.summary}
      <p class="page-subtitle">{selectedEndpoint.summary}</p>
    {/if}

    {#if selectedEndpoint.parameters.length > 0}
      <div class="section-divider"></div>
      <h3 class="card-title">{i18n.t.docs.parametersTitle}</h3>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>In</th>
              <th>Required</th>
            </tr>
          </thead>
          <tbody>
            {#each selectedEndpoint.parameters as param (`${param.in}:${param.name}`)}
              <tr>
                <td class="mono">{param.name}</td>
                <td><span class="badge">{param.in}</span></td>
                <td>
                  {#if param.required}
                    <span class="badge badge-warning">required</span>
                  {:else}
                    <span class="badge">optional</span>
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}

    <div class="section-divider"></div>
    <div class="page-header">
      <h3 class="card-title">{i18n.t.docs.requestExampleTitle}</h3>
      {#if selectedEndpoint.hasRequestExample}
        <button
          type="button"
          class="btn btn-sm"
          onclick={() => copyText(formatJson(selectedEndpoint!.requestExample))}
        >
          <ActionIcon name="copy" />
          {i18n.t.docs.copyBtn}
        </button>
      {/if}
    </div>
    {#if selectedEndpoint.hasRequestExample}
      <pre class="log-box">{formatJson(selectedEndpoint.requestExample)}</pre>
    {:else}
      <p class="page-subtitle">{i18n.t.docs.noRequestBody}</p>
    {/if}

    <div class="section-divider"></div>
    <div class="page-header">
      <h3 class="card-title">{i18n.t.docs.curlExampleTitle}</h3>
      <button
        type="button"
        class="btn btn-sm"
        onclick={() => copyText(buildCurlExample(selectedEndpoint!))}
      >
        <ActionIcon name="copy" />
        {i18n.t.docs.copyBtn}
      </button>
    </div>
    <pre class="log-box">{buildCurlExample(selectedEndpoint)}</pre>

    {#if selectedEndpoint.responseStatus}
      <div class="section-divider"></div>
      <div class="page-header">
        <h3 class="card-title">
          {fmt(i18n.t.docs.responseExampleTitle, { status: selectedEndpoint.responseStatus })}
        </h3>
        {#if selectedEndpoint.hasResponseExample}
          <button
            type="button"
            class="btn btn-sm"
            onclick={() => copyText(formatJson(selectedEndpoint!.responseExample))}
          >
            <ActionIcon name="copy" />
            {i18n.t.docs.copyBtn}
          </button>
        {/if}
      </div>
      {#if selectedEndpoint.hasResponseExample}
        <pre class="log-box">{formatJson(selectedEndpoint.responseExample)}</pre>
      {:else if selectedEndpoint.responseDescription}
        <p class="page-subtitle">{selectedEndpoint.responseDescription}</p>
      {/if}
    {/if}

    {#if selectedEndpoint.hasValidationErrorExample}
      <div class="section-divider"></div>
      <div class="page-header">
        <h3 class="card-title">
          {fmt(i18n.t.docs.responseExampleTitle, { status: '422' })}
        </h3>
        <button
          type="button"
          class="btn btn-sm"
          onclick={() => copyText(formatJson(selectedEndpoint!.validationErrorExample))}
        >
          <ActionIcon name="copy" />
          {i18n.t.docs.copyBtn}
        </button>
      </div>
      <pre class="log-box">{formatJson(selectedEndpoint.validationErrorExample)}</pre>
    {/if}
  {/if}

  {#snippet footer()}
    <button type="button" class="btn btn-sm" onclick={() => (selectedEndpoint = null)}>
      {i18n.t.common.close}
    </button>
  {/snippet}
</Modal>
