// Comparing two states of a page (view-history.js shows them): the lines of the YAML, the words of a text and the
// data field by field. What stays is the longest common subsequence; what is left over came or went.
(function () {
  'use strict';
  const C = window.Camus;

  // Beyond this many cells of the table the middle of two lists counts as replaced as a whole (a page is far smaller).
  const MAX_CELLS = 4000000;

  // diffSeq(before, after, same): the steps that turn the list before into after, in order: {op: 'same' | 'del' |
  // 'add', value}. The common beginning and end are taken off first; the rest is compared cell by cell.
  function diffSeq(before, after, same = (x, y) => x === y) {
    let start = 0;
    while (start < before.length && start < after.length && same(before[start], after[start])) start++;
    let endBefore = before.length,
      endAfter = after.length;
    while (endBefore > start && endAfter > start && same(before[endBefore - 1], after[endAfter - 1])) {
      endBefore--;
      endAfter--;
    }
    const steps = before.slice(0, start).map((value) => ({ op: 'same', value }));
    steps.push(...middle(before.slice(start, endBefore), after.slice(start, endAfter), same));
    steps.push(...before.slice(endBefore).map((value) => ({ op: 'same', value })));
    return steps;
  }

  // The steps between two lists that share neither their first nor their last item.
  function middle(before, after, same) {
    const rows = before.length,
      cols = after.length;
    if (!rows || !cols || rows * cols > MAX_CELLS)
      return [...before.map((value) => ({ op: 'del', value })), ...after.map((value) => ({ op: 'add', value }))];
    // common[row * (cols + 1) + col]: the length of the longest common subsequence of before[row…] and after[col…]
    const width = cols + 1;
    const common = new Uint32Array((rows + 1) * width);
    for (let row = rows - 1; row >= 0; row--)
      for (let col = cols - 1; col >= 0; col--)
        common[row * width + col] = same(before[row], after[col])
          ? common[(row + 1) * width + col + 1] + 1
          : Math.max(common[(row + 1) * width + col], common[row * width + col + 1]);
    const steps = [];
    let row = 0,
      col = 0;
    while (row < rows && col < cols) {
      if (same(before[row], after[col])) {
        steps.push({ op: 'same', value: before[row++] });
        col++;
      } else if (common[(row + 1) * width + col] >= common[row * width + col + 1])
        steps.push({ op: 'del', value: before[row++] });
      else steps.push({ op: 'add', value: after[col++] });
    }
    while (row < rows) steps.push({ op: 'del', value: before[row++] });
    while (col < cols) steps.push({ op: 'add', value: after[col++] });
    return steps;
  }

  // The lines of two texts: [{op, value: line}].
  const diffLines = (before, after) => diffSeq(splitLines(before), splitLines(after));
  const splitLines = (text) => (text ? String(text).replace(/\n$/, '').split('\n') : []);

  // The words of two texts, as runs: [{op, text}], neighbors of the same kind joined. Words, spaces and every other
  // character are units of their own, so a changed word shows as that word and not as its whole line.
  function diffWords(before, after) {
    const runs = [];
    for (const step of diffSeq(tokens(before), tokens(after))) {
      const last = runs[runs.length - 1];
      if (last && last.op === step.op) last.text += step.value;
      else runs.push({ op: step.op, text: step.value });
    }
    return runs;
  }
  const tokens = (text) => String(text || '').match(/\s+|[\p{L}\p{N}_]+|[^\s\p{L}\p{N}_]/gu) || [];

  const isObject = (value) => value !== null && typeof value === 'object' && !Array.isArray(value);
  const same = (before, after) => JSON.stringify(before) === JSON.stringify(after);

  // compareData(before, after): what differs between two values (the data of a page), as a list of changes {path,
  // kind, before, after}. path is the way to the value (keys, and the places of list items). kind: added, removed,
  // changed, or moved (a list item that stayed as it was in another place: from → to). Objects are compared key by
  // key, lists of objects (content elements) item by item, everything else as a whole value.
  function compareData(before, after, path = []) {
    if (same(before, after)) return [];
    if (before === undefined) return [{ path, kind: 'added', after }];
    if (after === undefined) return [{ path, kind: 'removed', before }];
    if (isObject(before) && isObject(after)) {
      const keys = [...Object.keys(after), ...Object.keys(before).filter((key) => !(key in after))];
      return keys.flatMap((key) => compareData(before[key], after[key], [...path, key]));
    }
    if (Array.isArray(before) && Array.isArray(after) && [...before, ...after].some(isObject))
      return compareItems(before, after, path);
    return [{ path, kind: 'changed', before, after }];
  }

  // The items of two lists: an item that went and one that came in its place count as one that changed (compared
  // further); one that went and came back unchanged elsewhere moved.
  function compareItems(before, after, path) {
    const steps = diffSeq(before, after, same);
    const changes = [];
    let from = 0,
      to = 0;
    for (let i = 0; i < steps.length; i++) {
      const step = steps[i];
      if (step.op === 'same') {
        from++;
        to++;
      } else if (step.op === 'del' && steps[i + 1] && steps[i + 1].op === 'add' && !movedElsewhere(steps, i)) {
        changes.push(...compareData(step.value, steps[i + 1].value, [...path, to]));
        i++;
        from++;
        to++;
      } else if (step.op === 'del') changes.push({ path: [...path, from++], kind: 'removed', before: step.value });
      else changes.push({ path: [...path, to++], kind: 'added', after: step.value });
    }
    return joinMoves(changes);
  }
  // whether the item that goes at steps[i] comes back unchanged somewhere else (then it moved, it did not change)
  const movedElsewhere = (steps, i) =>
    steps.some((step, j) => j !== i + 1 && step.op === 'add' && same(step.value, steps[i].value));

  // An item removed in one place and added unchanged in another is one move.
  function joinMoves(changes) {
    const out = [];
    for (const change of changes) {
      const twin =
        change.kind === 'added' || change.kind === 'removed'
          ? out.find(
              (other) =>
                other.kind === (change.kind === 'added' ? 'removed' : 'added') &&
                !other.joined &&
                same(other.before === undefined ? other.after : other.before, change.before ?? change.after),
            )
          : null;
      if (!twin) {
        out.push(change);
        continue;
      }
      const removed = twin.kind === 'removed' ? twin : change,
        added = twin.kind === 'added' ? twin : change;
      Object.assign(twin, {
        kind: 'moved',
        joined: true,
        before: removed.before,
        after: added.after,
        from: removed.path[removed.path.length - 1],
        to: added.path[added.path.length - 1],
        path: added.path,
      });
    }
    return out.map(({ joined, ...change }) => change);
  }

  Object.assign(C, { compareData, diffLines, diffSeq, diffWords });
})();
