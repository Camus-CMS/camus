// The agent tests themselves, with a model that follows a script instead of thinking: it finds the controls by their
// names on the page it is sent, as a model would, so the page, the actions, the end of a task and its check are tried
// without a service. Needs Chrome and the binary ../../camus, as npm start does.

import assert from 'node:assert/strict';
import http from 'node:http';
import { after, before, test } from 'node:test';
import puppeteer from 'puppeteer-core';
import { report, runTask } from './agent.js';
import { chrome } from './camus.js';
import { TASKS } from './tasks.js';

// The runner ends a file that takes too long with SIGTERM, which Chrome's driver takes to close Chrome alone: without
// this the process would go on, and the job in the CI with it, for hours.
process.once('SIGTERM', () => process.exit(1));

let browser;
before(async () => {
  browser = await puppeteer.launch({ executablePath: chrome(), headless: true, args: ['--lang=en-US'] });
});
after(() => browser.close());

// scriptedModel answers as the chat completions of OpenAI do, each answer from script(the last message, the number
// of the answer, every message): a call of a tool, or text. It returns the model for runTask and what it was sent.
async function scriptedModel(t, script) {
  const sent = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => (body += chunk));
    req.on('end', async () => {
      const request = JSON.parse(body);
      sent.push(request);
      const answer = await script(request.messages.at(-1).content || '', sent.length, request.messages);
      const message = answer.tool
        ? {
            role: 'assistant',
            content: '',
            tool_calls: [
              {
                id: 'call_' + sent.length,
                type: 'function',
                function: { name: answer.tool, arguments: JSON.stringify(answer.args || {}) },
              },
            ],
          }
        : { role: 'assistant', content: answer.text };
      res.writeHead(200, { 'Content-Type': 'application/json' });
      const finish = answer.finish || (answer.tool ? 'tool_calls' : 'stop');
      res.end(JSON.stringify({ choices: [{ message, finish_reason: finish }], usage: { total_tokens: 100 } }));
    });
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => server.close());
  return { model: { url: `http://127.0.0.1:${server.address().port}`, name: 'scripted', key: '' }, sent };
}

// refOf is the number of a control on the page in a message, by its role and the start of its name.
const refOf = (page, role, name) => {
  const found = new RegExp(`\\[(\\d+)\\] ${role} "${name}`).exec(page);
  assert.ok(found, `no ${role} "${name}" on the page:\n${page}`);
  return Number(found[1]);
};

test('An agent changes the short description of a page and saves it: the content says it is done', async (t) => {
  const task = TASKS.find((entry) => entry.name === 'change-teaser');
  const { model, sent } = await scriptedModel(t, (last, answer) => {
    switch (answer) {
      case 1:
        return { tool: 'click', args: { ref: 999 } }; // a number the page does not have
      case 2:
        assert.match(last, /^That did not work: there is no \[999\]/);
        return { tool: 'note', args: { text: 'The teaser is called short description here.' } };
      case 3:
        return {
          tool: 'type',
          args: { ref: refOf(last, 'textbox', 'Short description'), text: 'Camus is ready for the summer.' },
        };
      case 4:
        return { tool: 'click', args: { ref: refOf(last, 'button', 'Save') } };
      case 5:
        assert.match(last, /\[\d+\] button "Save" \(disabled\)/, 'saved: nothing left to save');
        return { tool: 'done', args: { summary: 'Changed the teaser and saved.' } };
    }
    throw new Error('the script has no answer ' + answer);
  });
  const result = await runTask(browser, model, { ...task, start: '#/edit/sites/demo/news/hello-camus.yaml' });
  assert.equal(result.why, '');
  assert.equal(result.done, true);
  assert.equal(result.ended, 'done');
  assert.equal(result.said, 'Changed the teaser and saved.');
  assert.deepEqual(result.notes, ['The teaser is called short description here.']);
  assert.equal(result.steps.length, 3);
  assert.equal(result.tokens, 500);
  // the task and the page come first; the model is sent the page as it is, older pages left out
  assert.match(sent[0].messages[1].content, /^Your task: On the page “Hello Camus”[^]*The page now:\nPage "/);
  const lastSent = sent.at(-1).messages;
  assert.equal(lastSent.filter((m) => /The page now:/.test(m.content || '')).length, 1);
  assert.match(lastSent[1].content, /\(The page as it was then is left out\.\)$/);
  assert.match(report([result], model), /\| change-teaser \| yes \| done \| 3 \| 500 \|/);
});

test('An agent that says it is done is not believed: the check says what is missing', async (t) => {
  const task = TASKS.find((entry) => entry.name === 'change-teaser');
  const { model } = await scriptedModel(t, (last, answer) =>
    answer === 1
      ? {
          tool: 'type',
          args: { ref: refOf(last, 'textbox', 'Short description'), text: 'Camus is ready for the summer.' },
        }
      : { tool: 'done', args: { summary: 'Done.' } },
  );
  const result = await runTask(browser, model, { ...task, start: '#/edit/sites/demo/news/hello-camus.yaml' });
  assert.equal(result.ended, 'done');
  assert.equal(result.done, false);
  assert.match(result.why, /is only in a draft: it was not saved/);
  assert.match(report([result], model), /Not done: .*only in a draft/);
});

test('An agent that only talks is told to act, and one lost stops after its steps', async (t) => {
  const task = TASKS.find((entry) => entry.name === 'bring-back-deleted');
  const { model, sent } = await scriptedModel(t, () => ({ text: 'Let me think about it.' }));
  const result = await runTask(browser, model, task, { maxSteps: 3 });
  assert.equal(result.ended, 'out of steps');
  assert.equal(result.done, false);
  assert.equal(result.why, 'the page is still deleted');
  assert.equal(sent.length, 3);
  assert.equal(sent.at(-1).messages.at(-1).content, 'Act with a tool: on the page, or done, or give_up.');
});

// Two tasks at a time, each with a Camus of its own: one after the other they take minutes, more with every new task.
test('Every task is prepared, and not done before the agent does it', { concurrency: 2 }, async (t) => {
  const { model } = await scriptedModel(t, () => ({ tool: 'give_up', args: { reason: 'I only look.' } }));
  const look = async (task) => {
    const result = await runTask(browser, model, task);
    assert.equal(result.ended, 'gave up', result.why);
    assert.equal(result.said, 'I only look.');
    assert.equal(result.done, false);
    assert.doesNotMatch(result.why, /the run failed/);
  };
  await Promise.all(TASKS.map((task) => t.test(task.name, () => look(task))));
});

test('A model that does not answer in time ends the run, which says so', async (t) => {
  const task = TASKS.find((entry) => entry.name === 'change-teaser');
  const { model } = await scriptedModel(t, async () => {
    await new Promise((resolve) => setTimeout(resolve, 3000));
    return { tool: 'done', args: { summary: 'Too late.' } };
  });
  const result = await runTask(browser, { ...model, seconds: 1 }, task);
  assert.equal(result.ended, 'failed');
  assert.equal(result.done, false);
  assert.equal(result.why, 'the run failed: the model gave no answer within 1 seconds (AGENT_MODEL_SECONDS)');
});

test('A model that writes on without end is stopped at the limit of an answer', async (t) => {
  const task = TASKS.find((entry) => entry.name === 'change-teaser');
  const { model, sent } = await scriptedModel(t, () => ({ text: 'and so on, and so on', finish: 'length' }));
  const result = await runTask(browser, model, task);
  assert.equal(result.ended, 'failed');
  assert.equal(
    result.why,
    'the run failed: the answer of the model reached 8192 tokens without an end (AGENT_MODEL_OPTIONS)',
  );
  assert.equal(sent.length, 1);
  assert.equal(sent[0].temperature, 0);
  assert.equal(sent[0].max_tokens, 8192);
});

test('The options of a model change what a request asks for, and null leaves one out', async (t) => {
  const task = TASKS.find((entry) => entry.name === 'change-teaser');
  const { model, sent } = await scriptedModel(t, () => ({ tool: 'give_up', args: { reason: 'Only the request.' } }));
  const options = { temperature: null, max_tokens: null, max_completion_tokens: 4000, reasoning_effort: 'low' };
  const result = await runTask(browser, { ...model, options }, task);
  assert.equal(result.ended, 'gave up');
  assert.equal('temperature' in sent[0], false);
  assert.equal('max_tokens' in sent[0], false);
  assert.equal(sent[0].max_completion_tokens, 4000);
  assert.equal(sent[0].reasoning_effort, 'low');
  assert.equal(sent[0].model, 'scripted');
});
