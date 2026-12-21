'use strict';
// The harness itself (harness.js), where what it promises shows nowhere else before it fails a whole file.
const test = require('node:test');
const assert = require('node:assert/strict');
const v8 = require('node:v8');
const vm = require('node:vm');
const { startServer, openUI, sleep } = require('./harness');

// gc runs the garbage collection of V8, which Node gives a script only with --expose-gc: set now, the flag gives it
// to a new context.
v8.setFlagsFromString('--expose-gc');
const gc = vm.runInNewContext('gc');

test('A closed window is let go, though node:test keeps its test and the hooks of it until the file is done', async (t) => {
  const server = await startServer({ sites: ['blog'] });
  const ui = await openUI(server);
  ui.closeAfter(t, { server });
  const page = new WeakRef(ui.window);
  await ui.close();
  for (let round = 0; round < 20 && page.deref(); round++) {
    await sleep(50);
    gc();
  }
  // a boolean: a message of assert that showed the window would take all of the heap
  assert.ok(page.deref() === undefined, 'the closed window is collected');
});
