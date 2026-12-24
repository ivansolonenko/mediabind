import { ref, computed } from 'vue';

// One button hides the sidebar on wide screens (remembered in the browser) and slides it in over the page
// on narrow ones (not remembered: it starts out of the way every time). `mq` is the narrow-screen media query.
type MediaQuery = Pick<MediaQueryList, 'matches'>;
type Store = Pick<Storage, 'getItem' | 'setItem'>;

export function useSidebar(mq: MediaQuery, storage: Store) {
  const read = () => { try { return storage.getItem('sidebar') === 'collapsed'; } catch { return false; } };
  const narrow = ref(mq.matches);
  const collapsed = ref(read());
  const drawerOpen = ref(false);
  const hidden = computed(() => (narrow.value ? !drawerOpen.value : collapsed.value));

  function toggle() {
    if (narrow.value) { drawerOpen.value = !drawerOpen.value; return; }
    collapsed.value = !collapsed.value;
    try { storage.setItem('sidebar', collapsed.value ? 'collapsed' : 'open'); } catch { /* ignore */ }
  }
  const close = () => { drawerOpen.value = false; };
  const onResize = () => { narrow.value = mq.matches; if (!narrow.value) close(); };
  const onKeydown = (e: KeyboardEvent) => { if (e.key === 'Escape') close(); };
  return { narrow, collapsed, drawerOpen, hidden, toggle, close, onResize, onKeydown };
}
