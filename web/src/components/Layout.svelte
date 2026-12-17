<script lang="ts">
  import { onMount, type Snippet } from 'svelte';
  import { api, ApiError } from '../lib/api';
  import { auth } from '../lib/auth.svelte';
  import { fmt, i18n } from '../lib/i18n.svelte';
  import { panelStatus } from '../lib/panelStatus.svelte';
  import { router } from '../lib/router.svelte';
  import { themeStore } from '../lib/theme.svelte';
  import { toast } from '../lib/toast.svelte';
  import type { Job, PluginPageNav, SystemCapabilities, UserRole } from '../lib/types';

  interface Props {
    children: Snippet;
  }

  let { children }: Props = $props();
  let mobileOpen = $state(false);
  let exitingImpersonation = $state(false);
  let pluginPages = $state<PluginPageNav[]>([]);
  let appVersion = $state('');

  onMount(async () => {
    try {
      const h = await api.get<{ version?: string }>('/health', { skipAuthRedirect: true, skipReauth: true });
      if (h?.version) appVersion = h.version;
    } catch {
      // ignore
    }
    if (!auth.user) return;
    try {
      const res = await api.get<{ items: PluginPageNav[] }>('/plugins/pages');
      pluginPages = res.items ?? [];
    } catch {
      pluginPages = [];
    }
    if (auth.user.role === 'admin') {
      try {
        const jobsRes = await api.get<{ items: Job[] }>('/jobs?limit=10');
        const activeUpd = (jobsRes.items ?? []).find(
          (j) => j.type === 'panel.update' && (j.status === 'queued' || j.status === 'running')
        );
        if (activeUpd) {
          panelStatus.startUpdateMonitor(activeUpd.id);
        }
      } catch {
        // api.ts automatically reports offline state if server is unreachable
      }
    }
  });

  interface NavItem {
    path: string;
    label: () => string;
    activeNames: string[];
    roles: UserRole[];
    capability?: keyof SystemCapabilities;
  }

  interface NavGroup {
    id: string;
    label: () => string;
    items: NavItem[];
  }

  const navGroups: NavGroup[] = [
    {
      id: 'overview',
      label: () => i18n.t.navGroups.overview,
      items: [
        {
          path: '/dashboard',
          label: () => i18n.t.nav.dashboard,
          activeNames: ['dashboard'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
      ],
    },
    {
      id: 'usersAccess',
      label: () => i18n.t.navGroups.usersAccess,
      items: [
        {
          path: '/users',
          label: () => i18n.t.nav.users,
          activeNames: ['users'],
          roles: ['admin', 'reseller'],
        },
        {
          path: '/packages',
          label: () => i18n.t.nav.packages,
          activeNames: ['packages'],
          roles: ['admin', 'reseller'],
        },
        {
          path: '/account',
          label: () => i18n.t.nav.account,
          activeNames: ['account'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
      ],
    },
    {
      id: 'webApps',
      label: () => i18n.t.navGroups.webApps,
      items: [
        {
          path: '/domains',
          label: () => i18n.t.nav.domains,
          activeNames: ['domains'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'web',
        },
        {
          path: '/dns',
          label: () => i18n.t.nav.dns,
          activeNames: ['dns'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'dns',
        },
        {
          path: '/apps',
          label: () => i18n.t.nav.apps,
          activeNames: ['apps'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
        {
          path: '/wordpress',
          label: () => i18n.t.nav.wordpress,
          activeNames: ['wordpress'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
        {
          path: '/git-deploy',
          label: () => i18n.t.nav.gitDeploy,
          activeNames: ['git-deploy'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
        {
          path: '/docker',
          label: () => i18n.t.nav.docker,
          activeNames: ['docker'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'docker',
        },
        {
          path: '/catalog',
          label: () => i18n.t.nav.catalog,
          activeNames: ['catalog'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
      ],
    },
    {
      id: 'dataMail',
      label: () => i18n.t.navGroups.dataMail,
      items: [
        {
          path: '/databases',
          label: () => i18n.t.nav.databases,
          activeNames: ['databases'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'databases',
        },
        {
          path: '/services',
          label: () => i18n.t.nav.services,
          activeNames: ['services'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'redis_rabbitmq',
        },
        {
          path: '/ftp',
          label: () => i18n.t.nav.ftp,
          activeNames: ['ftp'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'ftp',
        },
        {
          path: '/files',
          label: () => i18n.t.nav.files,
          activeNames: ['files'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
        {
          path: '/mail',
          label: () => i18n.t.nav.mail,
          activeNames: ['mail'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
          capability: 'mail',
        },
        {
          path: '/cron',
          label: () => i18n.t.nav.cron,
          activeNames: ['cron'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
        {
          path: '/backups',
          label: () => i18n.t.nav.backups,
          activeNames: ['backups'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
      ],
    },
    {
      id: 'networkSecurity',
      label: () => i18n.t.navGroups.networkSecurity,
      items: [
        {
          path: '/ips',
          label: () => i18n.t.nav.ips,
          activeNames: ['ips'],
          roles: ['admin', 'reseller'],
        },
        {
          path: '/firewall',
          label: () => i18n.t.nav.firewall,
          activeNames: ['firewall'],
          roles: ['admin'],
          capability: 'firewall',
        },
        {
          path: '/security',
          label: () => i18n.t.nav.security,
          activeNames: ['security'],
          roles: ['admin'],
        },
        {
          path: '/audit',
          label: () => i18n.t.nav.audit,
          activeNames: ['audit'],
          roles: ['admin'],
        },
      ],
    },
    {
      id: 'systemOps',
      label: () => i18n.t.navGroups.systemOps,
      items: [
        {
          path: '/monitoring',
          label: () => i18n.t.nav.monitoring,
          activeNames: ['monitoring'],
          roles: ['admin'],
        },
        {
          path: '/traffic',
          label: () => i18n.t.nav.traffic,
          activeNames: ['traffic'],
          roles: ['admin'],
        },
        {
          path: '/logs',
          label: () => i18n.t.nav.logs,
          activeNames: ['logs'],
          roles: ['admin'],
        },
        {
          path: '/nodes',
          label: () => i18n.t.nav.nodes,
          activeNames: ['nodes'],
          roles: ['admin'],
        },
        {
          path: '/migrations',
          label: () => i18n.t.nav.migrations,
          activeNames: ['migrations'],
          roles: ['admin'],
        },
        {
          path: '/configs',
          label: () => i18n.t.nav.configs,
          activeNames: ['configs'],
          roles: ['admin'],
        },
        {
          path: '/system-services',
          label: () => i18n.t.nav.systemServices,
          activeNames: ['system-services'],
          roles: ['admin'],
        },
        {
          path: '/plugins',
          label: () => i18n.t.nav.plugins,
          activeNames: ['plugins'],
          roles: ['admin'],
        },
        {
          path: '/docs',
          label: () => i18n.t.nav.docs,
          activeNames: ['docs'],
          roles: ['admin'],
        },
        {
          path: '/terminal',
          label: () => i18n.t.nav.terminal,
          activeNames: ['terminal'],
          roles: ['admin', 'reseller', 'user'],
        },
        {
          path: '/webhooks',
          label: () => i18n.t.nav.webhooks,
          activeNames: ['webhooks'],
          roles: ['admin', 'reseller'],
        },
        {
          path: '/jobs',
          label: () => i18n.t.nav.jobs,
          activeNames: ['jobs', 'job-detail'],
          roles: ['admin', 'reseller', 'user', 'readonly'],
        },
      ],
    },
  ];

  let visibleGroups = $derived(
    navGroups
      .map((g) => ({
        ...g,
        items: g.items.filter(
          (item) =>
            auth.user &&
            item.roles.includes(auth.user.role) &&
            (!item.capability || auth.capabilities[item.capability])
        ),
      }))
      .filter((g) => g.items.length > 0)
  );

  function closeMobile() {
    mobileOpen = false;
  }

  async function handleExitImpersonation() {
    exitingImpersonation = true;
    try {
      await auth.exitImpersonation();
      if (auth.user) {
        toast.success(fmt(i18n.t.impersonation.exited, { username: auth.user.username }));
      }
      router.navigate('/dashboard');
    } catch (err) {
      toast.error(err instanceof ApiError ? err.detail || err.title : i18n.t.common.errorGeneric);
    } finally {
      exitingImpersonation = false;
    }
  }
</script>

<div class="app-shell">
  <div
    class="sidebar-overlay"
    class:open={mobileOpen}
    role="presentation"
    onclick={closeMobile}
  ></div>

  <aside class="sidebar" class:open={mobileOpen} aria-label="Sidebar">
    <div class="sidebar-brand">
      <span class="brand-mark">S</span>
      <span>{i18n.t.appName}</span>
      {#if appVersion}
        <span class="badge mono">v{appVersion}</span>
      {/if}
    </div>
    <nav class="sidebar-nav">
      {#each visibleGroups as group (group.id)}
        <div class="nav-group" role="group" aria-label={group.label()}>
          <div class="nav-group-label">{group.label()}</div>
          {#each group.items as item (item.path)}
            <a
              href={`#${item.path}`}
              class="nav-link"
              class:active={item.activeNames.includes(router.current.name)}
              onclick={closeMobile}
            >
              <span>{item.label()}</span>
            </a>
          {/each}
        </div>
      {/each}
      {#if pluginPages.length > 0}
        <div class="nav-group" role="group" aria-label={i18n.t.navGroups.extensions}>
          <div class="nav-group-label">{i18n.t.navGroups.extensions}</div>
          {#each pluginPages as pg (`${pg.plugin_id}:${pg.slug}`)}
            <a
              href={`#/plugins/${pg.slug}`}
              class="nav-link"
              class:active={router.current.name === 'plugin-page' && router.current.params.slug === pg.slug}
              onclick={closeMobile}
            >
              <span>{pg.title}</span>
            </a>
          {/each}
        </div>
      {/if}
    </nav>
  </aside>

  <div class="main-area">
    {#if panelStatus.isDisrupted}
      <div class="panel-update-banner" role="status" aria-live="polite">
        <span class="rebuild-spinner"></span>
        <span>
          {fmt(
            panelStatus.current === 'updating'
              ? i18n.t.panelStatus.updatingBanner
              : i18n.t.panelStatus.reconnectingBanner,
            { attempts: panelStatus.attempts }
          )}
        </span>
      </div>
    {/if}

    {#if auth.impersonator && auth.user}
      <div class="impersonation-banner" role="status">
        <span>
          {fmt(i18n.t.impersonation.banner, {
            username: auth.user.username,
            role: i18n.t.roles[auth.user.role],
          })}
        </span>
        <button
          type="button"
          class="btn btn-sm"
          onclick={handleExitImpersonation}
          disabled={exitingImpersonation}
        >
          {exitingImpersonation ? i18n.t.common.loading : i18n.t.impersonation.exit}
        </button>
      </div>
    {/if}

    <header class="topbar">
      <div class="topbar-left">
        <button
          type="button"
          class="btn btn-sm menu-toggle"
          aria-label="Toggle navigation"
          onclick={() => (mobileOpen = !mobileOpen)}
        >
          ☰
        </button>
      </div>
      <div class="topbar-right">
        {#if auth.user}
          <span>{auth.user.username}</span>
          <span class="badge badge-primary">{i18n.t.roles[auth.user.role]}</span>
        {/if}
        <button
          type="button"
          class="btn btn-sm"
          onclick={() => i18n.toggleLocale()}
          aria-label="Language"
        >
          {i18n.locale.toUpperCase()}
        </button>
        <button
          type="button"
          class="btn btn-sm"
          onclick={() => themeStore.toggle()}
          aria-label={themeStore.current === 'dark' ? i18n.t.common.themeLight : i18n.t.common.themeDark}
        >
          {themeStore.current === 'dark' ? '☀' : '☾'}
        </button>
        <button
          type="button"
          class="btn btn-sm"
          onclick={() => auth.logout()}
        >
          {i18n.t.common.logout}
        </button>
      </div>
    </header>

    <main class="content">
      {@render children()}
    </main>
  </div>
</div>
