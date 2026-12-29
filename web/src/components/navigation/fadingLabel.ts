/** Keeps the label in place while the sidebar changes its width, so that nothing next to it moves. */
export const fadingLabel = (collapsed: boolean) => ({
  whiteSpace: 'nowrap',
  opacity: collapsed ? 0 : 1,
  visibility: collapsed ? 'hidden' : 'visible',
  transition: 'opacity 150ms, visibility 150ms',
})
