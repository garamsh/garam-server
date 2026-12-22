// The functions the platform calls on a Cowork page's or canvas's Yjs
// state (ADR-0338). Every state and update is a Uint8Array in Yjs's
// update encoding; the Go adapter converts at the boundary. A node's
// content is the Y.Text named "content", as the desktop's documents'
// (ADR-0228), and an index into it counts UTF-16 code units, as a
// JavaScript string does.
import * as Y from "yjs";

const FIELD = "content";

// Whose an update replayed by takeBack is.
const MINE = "mine";
const OTHERS = "others";

// Documents held open, each until closed.
const docs = new Map();
let nextHandle = 1;

function doc(handle) {
  const d = docs.get(handle);
  if (!d) throw new Error("no document " + handle);
  return d;
}

// firstFrom answers where in held, sorted by clock, the first one at
// clock or after it is.
function firstFrom(held, clock) {
  let low = 0;
  let high = held.length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (held[middle].clock < clock) low = middle + 1;
    else high = middle;
  }
  return low;
}

globalThis.engine = {
  open(state) {
    const d = new Y.Doc();
    if (state && state.length > 0) Y.applyUpdate(d, state);
    const handle = nextHandle++;
    docs.set(handle, d);
    return handle;
  },
  close(handle) {
    const d = docs.get(handle);
    if (d) d.destroy();
    docs.delete(handle);
  },
  // apply merges an update, throwing on bytes Yjs cannot decode.
  apply(handle, update) {
    Y.applyUpdate(doc(handle), update);
  },
  state: (handle) => Y.encodeStateAsUpdate(doc(handle)),
  stateVector: (handle) => Y.encodeStateVector(doc(handle)),
  // diff answers what the state holds that a state vector does not,
  // as one update: what an editor that held that vector is missing.
  // It throws on bytes that are not a state vector.
  diff: (handle, vector) => Y.encodeStateAsUpdate(doc(handle), vector),
  // pending reports whether the state holds an update it cannot
  // integrate yet, because an update it builds on is missing.
  pending(handle) {
    const store = doc(handle).store;
    return store.pendingStructs !== null || store.pendingDs !== null;
  },
  text: (handle) => doc(handle).getText(FIELD).toString(),
  // breaks answers the ID of the item each line break of the text is,
  // in order, as "client:clock": the ID of the block it opens
  // (ADR-0356 decision 13).
  breaks(handle) {
    const ids = [];
    for (let item = doc(handle).getText(FIELD)._start; item; item = item.right) {
      if (item.deleted || !(item.content instanceof Y.ContentString)) continue;
      const text = item.content.str;
      for (let i = text.indexOf("\n"); i >= 0; i = text.indexOf("\n", i + 1))
        ids.push(item.id.client + ":" + (item.id.clock + i));
    }
    return ids.join(" ");
  },
  // idsAt answers the ID of the character at each of the offsets of the
  // text, both written as a list with spaces between: what a relative
  // position holds to. It throws on an offset past the text.
  idsAt(handle, offsets) {
    const at = offsets.split(" ").map(Number);
    const order = at.map((_, i) => i).sort((a, b) => at[a] - at[b]);
    const ids = [];
    let index = 0;
    let next = 0;
    for (let item = doc(handle).getText(FIELD)._start; item && next < order.length; item = item.right) {
      if (item.deleted || !(item.content instanceof Y.ContentString)) continue;
      for (; next < order.length && at[order[next]] < index + item.length; next++)
        ids[order[next]] = item.id.client + ":" + (item.id.clock + at[order[next]] - index);
      index += item.length;
    }
    if (next < order.length) throw new Error("an offset is past the content");
    return ids.join(" ");
  },
  // offsetsOf answers where the characters ids names stand now, in
  // pairs: the first of a pair by the offset before it and the second by
  // the one after it, as relative positions of association 0 and -1
  // read. A deleted one answers where it stood, and one the text never
  // held -1. The text is gone over once, and each item looks up those
  // it holds, so asking for many costs little more than asking for one.
  offsetsOf(handle, ids) {
    const wanted = new Map();
    const at = ids.split(" ").map((id, i) => {
      const [client, clock] = id.split(":").map(Number);
      if (!wanted.has(client)) wanted.set(client, []);
      wanted.get(client).push({ clock, i });
      return -1;
    });
    for (const held of wanted.values()) held.sort((a, b) => a.clock - b.clock);
    let index = 0;
    for (let item = doc(handle).getText(FIELD)._start; item; item = item.right) {
      const live = !item.deleted && item.content instanceof Y.ContentString;
      const held = wanted.get(item.id.client) || [];
      for (let n = firstFrom(held, item.id.clock); n < held.length; n++) {
        const within = held[n].clock - item.id.clock;
        if (within >= item.length) break;
        at[held[n].i] = index + (live ? within + (held[n].i % 2) : 0);
      }
      if (live) index += item.length;
    }
    return at.join(" ");
  },
  // takeBack replays updates over state and answers the update that
  // undoes the ones flagged in mine, keeping what the others did. The
  // replay collects no garbage, so text that was deleted can return.
  takeBack(state, updates, mine) {
    const d = new Y.Doc({ gc: false });
    Y.applyUpdate(d, state);
    const undo = new Y.UndoManager(d.getText(FIELD), {
      trackedOrigins: new Set([MINE]),
      captureTimeout: Number.MAX_SAFE_INTEGER,
    });
    updates.forEach((u, i) => Y.applyUpdate(d, u, mine[i] ? MINE : OTHERS));
    const before = Y.encodeStateVector(d);
    while (undo.undoStack.length > 0) undo.undo();
    const made = Y.encodeStateAsUpdate(d, before);
    undo.destroy();
    d.destroy();
    return made;
  },
  // edit applies a delta of retain, delete and insert operations, as a
  // JSON array, in one transaction, and answers the update it made.
  edit(handle, deltaJSON) {
    const d = doc(handle);
    const before = Y.encodeStateVector(d);
    const text = d.getText(FIELD);
    const delta = JSON.parse(deltaJSON);
    let length = 0;
    for (const op of delta) length += (op.retain || 0) + (op.delete || 0);
    if (length > text.length) throw new Error("the delta reaches past the content");
    d.transact(() => text.applyDelta(delta));
    return Y.encodeStateAsUpdate(d, before);
  },
};
