// Dragging with the pointer: a handle that, pressed and moved a few pixels, picks up what it belongs to and drops it
// where a line shows. The content elements use it in the form (elements.js) and in the page (inline/elements.js). It
// works with the pointer events, not with the drag and drop of the browser: a first version of dragging in the page
// with that one moved elements in Firefox only, not in Chrome or Safari; this one behaves the same in every browser,
// with a finger too.
//
// C.drag.press(e, handle, how) takes over from the pointerdown event e on handle. A click (pressed and let go without
// moving) only gives the handle the focus, which Safari does not do for a button by itself: the keys of the handle need
// it. how:
//   name       the text of the chip that follows the pointer
//   icon       a node in front of it
//   classes    {chip, line, dragging}: the class of the chip, of the line, and of <html> while dragging (the page and
//              the UI style them each in their own way)
//   begin()    the drag begins: the pointer has moved far enough
//   spotAt(under, point)  where it lands when it is let go at point ({x, y}) over the element under: a spot with
//              .line ({top, left, width}, where the line goes; with a height an upright line, between things side by
//              side, and the class "upright") and .label (what the line names, data-spot), or null where it cannot go
//   drop(spot) it was let go there
//   end()      the drag is over, dropped or not (after drop)
//   edges()    optional: {top, bottom} of the part of the window that shows the page (below a sticky head, above a
//              bar); near them the page scrolls along, or the part of it that scrolls on its own around the handle
//              (the form of the editor beside its preview), near the edges of that
// Escape puts it back.
//
// C.drag.gapAt(items, y): the position between items standing one above the other at height y (0 above the first).
// C.drag.lineAt(items, gap, box): where the line goes for that position; box is the list, for an empty one.
(function () {
  'use strict';
  const C = (window.Camus = window.Camus || {});

  const START = 5; // pixels the pointer moves before a drag begins: less is a click
  const EDGE = 48; // pixels from an edge where the page scrolls along

  function gapAt(items, y) {
    return items.filter((item) => {
      const box = item.getBoundingClientRect();
      return box.top + box.height / 2 < y;
    }).length;
  }

  function lineAt(items, gap, box) {
    const above = items[gap - 1] && items[gap - 1].getBoundingClientRect();
    const below = items[gap] && items[gap].getBoundingClientRect();
    const whole = box.getBoundingClientRect();
    let top = whole.top + whole.height / 2;
    if (above && below) top = (above.bottom + below.top) / 2;
    else if (below) top = below.top - 6;
    else if (above) top = above.bottom + 6;
    const across = below || above || whole;
    return { top, left: across.left, width: across.width };
  }

  // The nearest box around node that scrolls on its own and has something to scroll; null for the window.
  function scrollerOf(node) {
    for (let box = node.parentElement; box && box !== document.body; box = box.parentElement) {
      const overflow = getComputedStyle(box).overflowY;
      if ((overflow === 'auto' || overflow === 'scroll') && box.scrollHeight > box.clientHeight + 1) return box;
    }
    return null;
  }

  function make(className, ...kids) {
    const el = document.createElement('div');
    el.className = className;
    el.setAttribute('aria-hidden', 'true');
    el.append(...kids);
    return el;
  }

  function press(e, handle, how) {
    if (e.button !== 0) return;
    e.preventDefault(); // no text gets selected on the way
    handle.focus({ preventScroll: true });
    try {
      handle.setPointerCapture(e.pointerId); // the moves stay with the handle, also outside the window
    } catch {
      /* not in every browser; the moves reach the document anyway */
    }
    const start = { x: e.clientX, y: e.clientY };
    let drag = null; // once it has begun: {chip, line, x, y, spot, frame}

    // The pointer is at drag.x, drag.y: the chip follows it, the line shows where it lands.
    const follow = () => {
      Object.assign(drag.chip.style, { left: drag.x + 14 + 'px', top: drag.y + 14 + 'px' });
      const under = document.elementFromPoint ? document.elementFromPoint(drag.x, drag.y) : null;
      drag.spot = how.spotAt(under, { x: drag.x, y: drag.y });
      drag.line.hidden = !drag.spot;
      if (!drag.spot) return;
      const { top, left, width, height } = drag.spot.line;
      Object.assign(drag.line.style, {
        top: top + 'px',
        left: left + 'px',
        width: width + 'px',
        height: height ? height + 'px' : '',
      });
      drag.line.classList.toggle('upright', !!height);
      drag.line.dataset.spot = drag.spot.label || '';
    };
    // Near the top or the bottom the page scrolls along (or the box around the handle that scrolls on its own), the
    // faster the nearer the pointer is to the edge.
    const scroller = scrollerOf(handle);
    const scrollAlong = () => {
      const edges = how.edges ? how.edges() : { top: 0, bottom: window.innerHeight };
      let { top, bottom } = edges;
      let [scrolled, room] = [window.scrollY, document.documentElement.scrollHeight - window.innerHeight];
      if (scroller) {
        const box = scroller.getBoundingClientRect();
        [top, bottom] = [Math.max(top, box.top), Math.min(bottom, box.bottom)];
        [scrolled, room] = [scroller.scrollTop, scroller.scrollHeight - scroller.clientHeight];
      }
      let step = 0;
      if (drag.y < top + EDGE && scrolled > 0) step = drag.y - (top + EDGE);
      else if (drag.y > bottom - EDGE && scrolled < room) step = drag.y - (bottom - EDGE);
      if (step) {
        (scroller || window).scrollBy(0, Math.round(step / 3));
        follow();
      }
      drag.frame = requestAnimationFrame(scrollAlong);
    };
    const begin = (x, y) => {
      drag = { chip: make(how.classes.chip, how.icon, how.name), line: make(how.classes.line), x, y, spot: null };
      drag.line.hidden = true;
      document.body.append(drag.line, drag.chip);
      document.documentElement.classList.add(how.classes.dragging);
      how.begin();
      follow();
      drag.frame = requestAnimationFrame(scrollAlong);
    };
    const own = (ev) => ev.pointerId === e.pointerId;
    const move = (ev) => {
      if (!own(ev)) return;
      if (!drag) {
        if (Math.hypot(ev.clientX - start.x, ev.clientY - start.y) >= START) begin(ev.clientX, ev.clientY);
        return;
      }
      drag.x = ev.clientX;
      drag.y = ev.clientY;
      follow();
    };
    // The drag is over: dropped at spot, or put back (no spot).
    const finish = (spot) => {
      document.removeEventListener('pointermove', move);
      document.removeEventListener('pointerup', up);
      document.removeEventListener('pointercancel', up);
      document.removeEventListener('keydown', escape, true);
      if (!drag) return;
      cancelAnimationFrame(drag.frame);
      drag.chip.remove();
      drag.line.remove();
      document.documentElement.classList.remove(how.classes.dragging);
      if (spot) how.drop(spot);
      how.end();
    };
    const up = (ev) => {
      if (!own(ev)) return;
      if (drag && ev.type === 'pointerup') {
        drag.x = ev.clientX;
        drag.y = ev.clientY;
        follow();
        finish(drag.spot);
      } else finish(null);
    };
    const escape = (ev) => {
      if (ev.key !== 'Escape' || !drag) return;
      ev.preventDefault();
      ev.stopPropagation(); // it puts the dragged one back; the handle keeps the focus
      finish(null);
    };
    document.addEventListener('pointermove', move);
    document.addEventListener('pointerup', up);
    document.addEventListener('pointercancel', up);
    document.addEventListener('keydown', escape, true);
  }

  C.drag = { press, gapAt, lineAt };
})();
