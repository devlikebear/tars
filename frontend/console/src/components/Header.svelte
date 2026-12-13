<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { locale, locales, setLocale, t } from '../i18n'
  import { getEventsHistory, getTodayUsage, markEventsRead } from '../lib/api'
  import type { NotificationMessage, UsageToday } from '../lib/types'
  import ConsoleBrand from './ConsoleBrand.svelte'
  import ConsoleIcon from './ConsoleIcon.svelte'
  import StatusPill from './StatusPill.svelte'

  interface Props {
    serverHealth?: string
    unreadCount?: number
    onUnreadChange?: (count: number) => void
    onNavigate?: (path: string) => void
    navOpen?: boolean
    onToggleNav?: () => void
    authRole?: string
    onLogout?: () => void
    // Focus mode only ("Show all screens" off): the header keeps the language,
    // signing out and nothing that leads into the workbench — no menu
    // button, budget chip, status pill or notification list.
    focusOnly?: boolean
  }

  let {
    serverHealth = 'ok',
    unreadCount = 0,
    onUnreadChange,
    onNavigate,
    navOpen = false,
    onToggleNav,
    authRole = '',
    onLogout,
    focusOnly = false,
  }: Props = $props()

  let panelOpen = $state(false)
  let notifications: NotificationMessage[] = $state([])
  let panelLoading = $state(false)
  let lastId = $state(0)
  let readCursor = $state(0)
  let notifFilter: 'all' | 'unread' | 'read' = $state('all')
  let usageToday = $state<UsageToday | null>(null)
  let budgetTimer: ReturnType<typeof setInterval> | null = null

  let filteredNotifs = $derived.by(() => {
    // Sort newest first
    const sorted = [...notifications].sort((a, b) => {
      const ta = new Date(notificationTimestamp(a)).getTime()
      const tb = new Date(notificationTimestamp(b)).getTime()
      return tb - ta
    })
    if (notifFilter === 'unread') return sorted.filter((n) => (n.id ?? 0) > readCursor)
    if (notifFilter === 'read') return sorted.filter((n) => (n.id ?? 0) <= readCursor)
    return sorted
  })
  let budgetVisible = $derived(Boolean(usageToday?.budget_enabled && usageToday.budget_tokens > 0))
  let budgetPercent = $derived(Math.max(0, Math.round(usageToday?.usage_percent ?? 0)))

  function fmt(value?: string): string {
    const text = value?.trim()
    if (!text) return '\u2014'
    const date = new Date(text)
    if (Number.isNaN(date.getTime())) return text
    const now = new Date()
    const diff = now.getTime() - date.getTime()
    if (diff < 60_000) return $t.header.time.justNow
    if (diff < 3_600_000) return $t.header.time.minutesAgo(Math.floor(diff / 60_000))
    if (diff < 86_400_000) return $t.header.time.hoursAgo(Math.floor(diff / 3_600_000))
    return new Intl.DateTimeFormat($locale, { dateStyle: 'short', timeStyle: 'short' }).format(date)
  }

  function notificationTimestamp(item: NotificationMessage): string {
    return item.last_seen?.trim() || item.timestamp
  }

  function severityClass(severity: string): string {
    switch (severity) {
      case 'error': return 'notif-error'
      case 'warn': case 'warning': return 'notif-warn'
      case 'success': return 'notif-success'
      default: return 'notif-info'
    }
  }

  function formatTokenCount(value?: number): string {
    const n = Math.max(0, Math.round(value ?? 0))
    if (n >= 1_000_000) return `${trimNumber(n / 1_000_000)}M`
    if (n >= 1_000) return `${trimNumber(n / 1_000)}K`
    return String(n)
  }

  function trimNumber(value: number): string {
    return value >= 100 ? String(Math.round(value)) : value.toFixed(1).replace(/\.0$/, '')
  }

  async function loadUsageToday() {
    if (focusOnly) return
    try {
      usageToday = await getTodayUsage()
    } catch {
      usageToday = null
    }
  }

  function handleBudgetClick() {
    if (usageToday?.level !== 'error') return
    onNavigate?.('/console/analytics?focus=today')
  }

  function categoryIcon(category: string): string {
    switch (category) {
      case 'cron': return '\u23f0'
      case 'ops': return '\u2699'
      case 'usage': return '\u2261'
      case 'agentruntime': return '\u29bf'
      case 'chat': return '\u2709'
      default: return '\u2022'
    }
  }

  async function togglePanel() {
    panelOpen = !panelOpen
    if (panelOpen) {
      panelLoading = true
      try {
        const history = await getEventsHistory(50)
        notifications = history.items ?? []
        lastId = history.last_id ?? 0
        readCursor = history.read_cursor ?? 0
      } catch {
        notifications = []
      } finally {
        panelLoading = false
      }
    }
  }

  async function handleMarkAllRead() {
    if (lastId <= 0) return
    try {
      const result = await markEventsRead(lastId)
      readCursor = lastId
      unreadCount = result.unread_count
      onUnreadChange?.(result.unread_count)
    } catch {
      // ignore
    }
  }

  function handleClickOutside(e: MouseEvent) {
    const target = e.target as HTMLElement
    if (!target.closest('.header-notif-wrapper')) {
      panelOpen = false
    }
  }

  onMount(() => {
    void loadUsageToday()
    budgetTimer = setInterval(() => { void loadUsageToday() }, 60_000)
  })

  onDestroy(() => {
    if (budgetTimer) clearInterval(budgetTimer)
  })
</script>

<svelte:document onclick={handleClickOutside} />

<header class="header">
  <div class="header-left">
    {#if !focusOnly}
    <button
      type="button"
      class="hamburger-btn"
      class:active={navOpen}
      aria-label="Toggle navigation"
      aria-expanded={navOpen}
      onclick={onToggleNav}
    >
      <span class="hamburger-line"></span>
      <span class="hamburger-line"></span>
      <span class="hamburger-line"></span>
    </button>
    {/if}
    <h1 class="header-title">
      <span class="brand"><ConsoleBrand /></span>
      <span class="console-name">{$t.header.title}</span>
    </h1>
  </div>

  <div class="header-right">
    <div class="locale-toggle" role="group" aria-label={$t.header.locale.label}>
      {#each locales as option}
        <button
          type="button"
          class="locale-btn"
          class:active={$locale === option}
          aria-pressed={$locale === option}
          onclick={() => setLocale(option)}
        >
          {option === 'ko' ? $t.header.locale.ko : $t.header.locale.en}
        </button>
      {/each}
    </div>

    {#if !focusOnly && budgetVisible && usageToday}
      {@const usedTokens = formatTokenCount(usageToday.total_tokens)}
      {@const budgetTokens = formatTokenCount(usageToday.budget_tokens)}
      <button
        type="button"
        class="budget-chip {usageToday.level}"
        class:clickable={usageToday.level === 'error'}
        aria-label={$t.header.budget.label}
        aria-disabled={usageToday.level !== 'error'}
        title={$t.header.budget.title(usedTokens, budgetTokens, budgetPercent)}
        onclick={handleBudgetClick}
      >
        <span class="budget-chip-label">{usedTokens} / {budgetTokens}</span>
        <span class="budget-chip-percent">{budgetPercent}%</span>
      </button>
    {/if}

    {#if !focusOnly}
      <StatusPill {serverHealth} {onNavigate} />
    {/if}

    <!-- Focus mode only hides the role, so with no sign-out (auth off) the chip
         would be an empty box. -->
    {#if authRole && (!focusOnly || onLogout)}
      <div class="auth-chip">
        {#if !focusOnly}<span>{authRole}</span>{/if}
        {#if onLogout}
          <button type="button" onclick={onLogout}>{$t.header.auth.signOut}</button>
        {/if}
      </div>
    {/if}

    <!-- Notification badge + panel -->
    {#if !focusOnly}
    <div class="header-notif-wrapper">
      <button class="header-badge-btn" class:has-unread={unreadCount > 0} onclick={togglePanel} aria-label={$t.header.notifications} title={$t.header.notifications}>
        <ConsoleIcon name="bell" size={18} />
        {#if unreadCount > 0}
          <span class="badge-count">{unreadCount}</span>
        {/if}
      </button>

      {#if panelOpen}
        <div class="notif-panel">
          <div class="notif-panel-header">
            <span class="notif-panel-title">{$t.header.notifications}</span>
            <div class="notif-panel-actions">
              {#if unreadCount > 0}
                <button class="btn btn-ghost btn-sm" onclick={handleMarkAllRead}>{$t.header.markAllRead}</button>
              {/if}
            </div>
          </div>

          <div class="notif-filter-bar">
            <button class="notif-filter-tab" class:active={notifFilter === 'all'} onclick={() => { notifFilter = 'all' }}>{$t.header.filters.all}</button>
            <button class="notif-filter-tab" class:active={notifFilter === 'unread'} onclick={() => { notifFilter = 'unread' }}>{$t.header.filters.unread}</button>
            <button class="notif-filter-tab" class:active={notifFilter === 'read'} onclick={() => { notifFilter = 'read' }}>{$t.header.filters.read}</button>
          </div>

          <div class="notif-panel-body">
            {#if panelLoading}
              <div class="notif-empty">{$t.common.actions.loading}</div>
            {:else if filteredNotifs.length === 0}
              <div class="notif-empty">{notifFilter === 'unread' ? $t.header.empty.unread : notifFilter === 'read' ? $t.header.empty.read : $t.header.empty.all}</div>
            {:else}
              {#each filteredNotifs as item}
                <div class="notif-item {severityClass(item.severity)}" class:notif-unread={(item.id ?? 0) > readCursor}>
                  <div class="notif-item-top">
                    <span class="notif-cat-icon">{categoryIcon(item.category)}</span>
                    <strong class="notif-title">{item.title}</strong>
                    <span class="notif-time">{fmt(notificationTimestamp(item))}</span>
                  </div>
                  <p class="notif-message">{item.message}</p>
                  <div class="notif-meta">
                    <span class="badge badge-default">{item.category}</span>
                    {#if (item.occurrences ?? 0) > 1}
                      <span class="badge badge-default">x{item.occurrences}</span>
                    {/if}
                  </div>
                </div>
              {/each}
            {/if}
          </div>
        </div>
      {/if}
    </div>
    {/if}
  </div>
</header>

<style>
  .header {
    position: sticky;
    top: 0;
    z-index: 30;
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: var(--header-height);
    padding: 0 var(--space-6);
    background: #0e101bea;
    backdrop-filter: blur(16px);
    border-bottom: 1px solid var(--border-subtle);
  }

  .header-left {
    display: flex;
    align-items: center;
    gap: var(--space-4);
  }

  .header-title, .brand {
    display: flex;
    align-items: center;
    gap: 9px;
  }

  .brand {
    font-size: 17px;
  }

  :global(.shell-main:not(.no-nav)) .brand { display: none; }
  :global(.no-nav) .console-name { padding-left: 12px; border-left: 1px solid var(--border-default); }
  @media (max-width: 640px) {
    :global(.no-nav) .console-name { display: none; }
    .brand { font-size: 14px; }
    .header .header-right { gap: 6px; }
  }
  .header-title {
    font-size: var(--text-md);
    font-weight: 500;
    color: var(--text-secondary);
  }

  .header-right {
    display: flex;
    align-items: center;
    gap: var(--space-3);
  }

  .locale-toggle {
    display: inline-flex;
    align-items: center;
    padding: 2px;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-inset);
  }

  .locale-btn {
    min-width: 30px;
    height: 24px;
    border: none;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--text-tertiary);
    font-family: var(--font-display);
    font-size: var(--text-xs);
    font-weight: 600;
    cursor: pointer;
  }

  .locale-btn:hover,
  .locale-btn.active {
    background: var(--surface-active);
    color: var(--text-primary);
  }

  .budget-chip {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    height: 30px;
    padding: 0 var(--space-2);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-inset);
    color: var(--text-secondary);
    font-family: var(--font-mono);
    font-size: 11px;
    cursor: default;
  }

  .budget-chip.warning {
    border-color: color-mix(in srgb, var(--warning) 45%, var(--border-default));
    color: var(--warning);
  }

  .budget-chip.error {
    border-color: color-mix(in srgb, var(--error) 55%, var(--border-default));
    color: var(--error);
  }

  .budget-chip.clickable {
    cursor: pointer;
  }

  .budget-chip.clickable:hover {
    background: var(--surface-elevated);
  }

  .budget-chip-percent {
    color: var(--text-tertiary);
  }

  .header-meta {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .header-meta-value {
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    color: var(--text-primary);
  }

  .auth-chip {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    height: 30px;
    padding: 0 var(--space-2);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-inset);
    color: var(--text-secondary);
    font-size: var(--text-xs);
    text-transform: uppercase;
  }

  .auth-chip button {
    border: 0;
    background: transparent;
    color: var(--primary-text);
    cursor: pointer;
    text-transform: none;
    font-size: var(--text-xs);
  }

  .auth-chip button:hover {
    color: var(--primary);
  }

  /* ── Notification badge button ──────────── */
  .header-notif-wrapper {
    position: relative;
  }

  .header-badge-btn {
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: transparent;
    color: var(--text-tertiary);
    font-size: var(--text-md);
    cursor: pointer;
    transition: all var(--duration-fast) var(--ease-out);
  }
  .header-badge-btn:hover {
    background: var(--surface-elevated);
    border-color: var(--border-default);
    color: var(--text-primary);
  }
  .header-badge-btn.has-unread {
    border-color: var(--primary);
  }



  .badge-count {
    position: absolute;
    top: -5px;
    right: -5px;
    display: flex;
    align-items: center;
    justify-content: center;
    min-width: 16px;
    height: 16px;
    padding: 0 4px;
    border-radius: 8px;
    background: var(--primary);
    color: var(--primary-contrast);
    font-family: var(--font-display);
    font-size: 10px;
    font-weight: 600;
  }

  /* ── Notification panel ─────────────────── */
  .notif-panel {
    position: absolute;
    top: calc(100% + var(--space-2));
    right: 0;
    width: 400px;
    max-height: 500px;
    display: flex;
    flex-direction: column;
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.4);
    overflow: hidden;
    animation: panelIn 0.15s var(--ease-out);
    z-index: 50;
  }

  @keyframes panelIn {
    from { opacity: 0; transform: translateY(-4px); }
    to { opacity: 1; transform: translateY(0); }
  }

  .notif-panel-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: var(--space-3) var(--space-4);
    border-bottom: 1px solid var(--border-subtle);
  }

  .notif-panel-title {
    font-family: var(--font-display);
    font-size: var(--text-sm);
    font-weight: 600;
    color: var(--text-primary);
  }

  .notif-panel-actions {
    display: flex;
    gap: var(--space-2);
  }

  .notif-filter-bar {
    display: flex;
    gap: 2px;
    padding: var(--space-1) var(--space-3);
    border-bottom: 1px solid var(--border-subtle);
    background: var(--surface-elevated);
  }
  .notif-filter-tab {
    padding: 3px var(--space-2);
    border: none;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--text-tertiary);
    font-family: var(--font-display);
    font-size: 11px;
    font-weight: 500;
    cursor: pointer;
    transition: all var(--duration-fast) var(--ease-out);
  }
  .notif-filter-tab:hover { color: var(--text-primary); }
  .notif-filter-tab.active { background: var(--primary); color: var(--primary-contrast); }

  .notif-panel-body {
    flex: 1;
    overflow-y: auto;
  }

  .notif-empty {
    padding: var(--space-6);
    text-align: center;
    color: var(--text-tertiary);
    font-size: var(--text-sm);
  }

  /* ── Individual notification ────────────── */
  .notif-item {
    padding: var(--space-3) var(--space-4);
    border-bottom: 1px solid var(--border-subtle);
    border-left: 2px solid transparent;
    transition: background var(--duration-fast) var(--ease-out);
  }
  .notif-item:last-child { border-bottom: none; }
  .notif-item:hover { background: rgba(255, 255, 255, 0.02); }

  .notif-unread { background: rgba(var(--primary-rgb), 0.04); }
  .notif-unread .notif-title { color: var(--primary-text); }

  .notif-error { border-left-color: var(--error); }
  .notif-warn { border-left-color: var(--warning); }
  .notif-success { border-left-color: var(--success); }
  .notif-info { border-left-color: var(--primary); }

  .notif-item-top {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin-bottom: 2px;
  }

  .notif-cat-icon {
    font-size: var(--text-sm);
    flex-shrink: 0;
  }

  .notif-title {
    font-family: var(--font-display);
    font-size: var(--text-xs);
    font-weight: 500;
    color: var(--text-primary);
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .notif-time {
    font-size: 10px;
    color: var(--text-ghost);
    flex-shrink: 0;
  }

  .notif-message {
    font-size: var(--text-xs);
    color: var(--text-secondary);
    line-height: 1.4;
    margin-bottom: var(--space-1);
    display: -webkit-box;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .notif-meta {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .notif-meta-tag {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-ghost);
  }

  .hamburger-btn {
    display: none;
    flex-direction: column;
    justify-content: center;
    align-items: center;
    gap: 4px;
    width: 32px;
    height: 32px;
    border: none;
    border-radius: var(--radius-md);
    background: transparent;
    cursor: pointer;
    padding: var(--space-1);
    transition: background var(--duration-fast) var(--ease-out);
    flex-shrink: 0;
  }
  .hamburger-btn:hover {
    background: var(--surface-elevated);
  }
  .hamburger-line {
    display: block;
    width: 16px;
    height: 1.5px;
    background: var(--text-secondary);
    border-radius: 1px;
    transition: transform var(--duration-normal) var(--ease-out), opacity var(--duration-fast) var(--ease-out), background var(--duration-fast) var(--ease-out);
    transform-origin: center;
  }
  .hamburger-btn.active .hamburger-line:nth-child(1) {
    transform: translateY(5.5px) rotate(45deg);
    background: var(--primary);
  }
  .hamburger-btn.active .hamburger-line:nth-child(2) {
    opacity: 0;
  }
  .hamburger-btn.active .hamburger-line:nth-child(3) {
    transform: translateY(-5.5px) rotate(-45deg);
    background: var(--primary);
  }

  @media (max-width: 900px) {
    .hamburger-btn { display: flex; }
  }

  @media (max-width: 768px) {
    .header { padding: 0 var(--space-4); }
    .header-meta { display: none; }
    .notif-panel { width: calc(100vw - var(--space-8)); right: calc(-1 * var(--space-2)); }
  }
</style>
