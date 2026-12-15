// A small dropdown menu's behaviour (the focus board's ⋯ menus): it closes
// on Escape and on a press outside it, and the arrow keys, Home and End
// move between its items. Used as a Svelte action on the element that
// holds both the toggle button and the menu.

// nextMenuIndex is the item a key moves to from current (-1: none
// focused), wrapping at the ends; null for a key that does not move.
export function nextMenuIndex(current: number, count: number, key: string): number | null {
  if (count <= 0) return null
  switch (key) {
    case 'ArrowDown':
      return current < 0 ? 0 : (current + 1) % count
    case 'ArrowUp':
      return current <= 0 ? count - 1 : current - 1
    case 'Home':
      return 0
    case 'End':
      return count - 1
    default:
      return null
  }
}

export type PopupMenuOptions = { open: boolean; onClose: () => void }

export function popupMenu(node: HTMLElement, options: PopupMenuOptions) {
  let current = options
  const items = () => [...node.querySelectorAll<HTMLElement>('[role="menuitem"]')]

  function onKey(event: KeyboardEvent) {
    if (!current.open) return
    if (event.key === 'Escape') {
      event.preventDefault()
      current.onClose()
      node.querySelector<HTMLElement>('[aria-haspopup="menu"]')?.focus()
      return
    }
    const list = items()
    const next = nextMenuIndex(list.indexOf(document.activeElement as HTMLElement), list.length, event.key)
    if (next === null) return
    event.preventDefault()
    list[next].focus()
  }

  function onPointer(event: PointerEvent) {
    if (current.open && !node.contains(event.target as Node)) current.onClose()
  }

  document.addEventListener('keydown', onKey)
  document.addEventListener('pointerdown', onPointer, true)
  return {
    update(next: PopupMenuOptions) {
      current = next
    },
    destroy() {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('pointerdown', onPointer, true)
    },
  }
}
