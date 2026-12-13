<script lang="ts">
  const paths = {
    easy: 'M10 3q0 8 8 8-8 0-8 9 0-9-8-9 8 0 8-8ZM19 2v5m-2.5-2.5h5M19 16v5m-2.5-2.5h5',
    agentruntime: 'M9 3h6v6H9zM3 16h6v5H3zM15 16h6v5h-6zM12 9v4m-6 3v-3h12v3',
    extensions: 'M3 3h7v7H3zM14 6.5h7M17.5 3v7M3 14h7v7H3zM14 14h7v7h-7z',
    sysprompt: 'M5 3h10l4 4v14H5zM8 10l3 3-3 3m5 0h3',
    overview: 'M3 4h7v10H3zM14 4h7v6h-7zM3 18h7v2H3zM14 14h7v6h-7z',
    ops: 'M12 2 3 6v6q0 6 9 10 9-4 9-10V6zM8 12l3 3 5-6',
    pulse: 'M2 12h5l3-9 4 18 3-9h5',
    reflection: 'M20 15A9 9 0 0 1 9 4a9 9 0 1 0 11 11ZM17 3v6m-3-3h6',
    cron: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0ZM12 7v5l4 2',
    logs: 'M3 6l4 4-4 4m7-3h10M3 19h17',
    analytics: 'M4 20V10m8 10V4m8 16v-7',
    search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0ZM15 15l6 6',
    focus: 'M8 3H5a2 2 0 0 0-2 2v3m13-5h3a2 2 0 0 1 2 2v3M3 16v3a2 2 0 0 0 2 2h3m13-5v3a2 2 0 0 1-2 2h-3M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0',
    board: 'M3 4h18v16H3zM9 4v16M9 10h12',
    release: 'M5 14c1-6 8-12 16-11 1 8-5 15-11 16zM7 9H4l-2 5h3m10 3v3l-5 2v-3M6 18l-3 3M17 9a2 2 0 1 1-4 0 2 2 0 0 1 4 0',
    template: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
    memory: 'M2 7l10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5',
    config: 'M3 7h5m4 0h9M3 17h9m4 0h5M12 7a2 2 0 1 1-4 0 2 2 0 0 1 4 0M16 17a2 2 0 1 1-4 0 2 2 0 0 1 4 0',
    task: 'M4 5h5l2 2h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2ZM9 13.5h6m-3-3v6',
    chat: 'M21 11.5a9 8.5 0 0 1-12 8L3 21l1.5-5A9 8.5 0 1 1 21 11.5ZM8 11.5h.1m3.9 0h.1m3.9 0h.1',
    arrow: 'M4 12h16m-6-6 6 6-6 6',
    phone: 'M7 2h10a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1ZM11 18h2',
    bell: 'M4 17c4-5 0-13 8-13s4 8 8 13zM10 20q2 3 4 0M12 4V2',
    plus: 'M5 12h14M12 5v14',
  }
  let { name, size = 17 }: { name: keyof typeof paths; size?: number } = $props()
</script>

<svg aria-hidden="true" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
  <path d={paths[name]} />
</svg>
