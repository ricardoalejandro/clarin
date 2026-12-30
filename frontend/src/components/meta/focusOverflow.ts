// Only a value that actually scrolls should add a stop to the review dialog.
export function focusOverflow(node: HTMLElement | null) {
  if (!node) return
  const update = () => {
    if (node.scrollHeight > node.clientHeight || node.scrollWidth > node.clientWidth) node.tabIndex = 0
    else node.removeAttribute('tabindex')
  }
  update()
  if (typeof ResizeObserver === 'undefined') return
  const observer = new ResizeObserver(update)
  observer.observe(node)
  return () => observer.disconnect()
}
