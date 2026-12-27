// Docker Studio "Yığınlar" only lists real Compose projects: managed stacks
// or external projects that still have a Compose path / containers. Stale
// store link receipts (removed external projects with no containers) stay in
// state.stacks so Store can offer "Bağı kaldır", but they are not stacks.
export function studioStacks(stacks) {
  return (Array.isArray(stacks) ? stacks : []).filter((st) => st
    && (st.managed || String(st.external_compose_path || '').trim() !== '' || Number(st.total) > 0));
}
