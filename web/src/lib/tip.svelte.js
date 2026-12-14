// A shared popover for hover and keyboard focus. Elements opt in with
// use:tip={(event) => ({ title, rows, ... })}; the function runs when the
// pointer enters, moves, and once a second while the popover stays open, so the
// numbers do not go stale under a resting pointer.
export const tipState = $state({ open: false, x: 0, y: 0, data: null });

export function tip(node, fn) {
  let get = fn;
  let last = null;
  let timer = 0;

  const show = (e) => {
    last = e;
    const data = get(e);
    tipState.data = data;
    tipState.open = !!data;
    if (e.clientX !== undefined) {
      tipState.x = e.clientX;
      tipState.y = e.clientY;
    }
  };
  const enter = (e) => {
    show(e);
    clearInterval(timer);
    timer = setInterval(() => last && show(last), 1000);
  };
  const leave = () => {
    clearInterval(timer);
    tipState.open = false;
  };
  const focus = () => {
    const el = node.contains(document.activeElement) ? document.activeElement : node;
    const r = el.getBoundingClientRect();
    tipState.x = r.left + r.width / 2;
    tipState.y = r.bottom - 8;
    last = {};
    tipState.data = get({});
    tipState.open = !!tipState.data;
  };

  node.addEventListener('pointerenter', enter);
  node.addEventListener('pointermove', show);
  node.addEventListener('pointerleave', leave);
  node.addEventListener('focusin', focus); // also when a child gets focus
  node.addEventListener('focusout', leave);
  return {
    update(next) {
      get = next;
    },
    destroy() {
      leave();
      node.removeEventListener('pointerenter', enter);
      node.removeEventListener('pointermove', show);
      node.removeEventListener('pointerleave', leave);
      node.removeEventListener('focusin', focus);
      node.removeEventListener('focusout', leave);
    }
  };
}
