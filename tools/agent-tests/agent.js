// Tests in which an agent that knows nothing of the code of Camus goes through its editorial UI as an editor: each
// task of tasks.js in words, in Chrome, in a Camus of its own on the demo content. The agent sees the page as a
// screen reader presents it and acts with clicks, keys and text (see browser.js); whether the task was done, the
// content and the API say, not the agent. What it found unclear on the way it notes, for the makers of the UI.
//
// The model is any service that speaks the chat completions of OpenAI with tools: OpenAI, a gateway before another
// provider, or Ollama on the machine (http://localhost:11434/v1).
//
//	AGENT_MODEL_URL=https://api.openai.com/v1 AGENT_MODEL=<model> AGENT_MODEL_KEY=<key> npm start
//	npm start -- create-page menu        only the tasks whose names contain one of the words
//	npm start -- --report report.md      the report into a file as well
//
// AGENT_MODEL_SECONDS is how long an answer of the model may take (300 by default): more for a slow model on the
// computer. The request asks for temperature 0 and at most 8192 tokens an answer (max_tokens), so that a model that
// writes on without end fails instead of running for ever; AGENT_MODEL_OPTIONS, an object in JSON, adds to these or,
// with null, leaves one out, for a service that wants others. The reasoning models of OpenAI, for instance, refuse
// both:
//
//	AGENT_MODEL_OPTIONS='{"temperature": null, "max_tokens": null, "max_completion_tokens": 8192}'
//
// The exit code is 1 when a task was not done. A model is not a person: a task it fails may be hard for people too,
// or only for the model, and a task it does may still be hard for people. Read its notes and the steps it took.

import fs from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { act, settle, snapshot, TOOLS } from './browser.js';
import { chrome, startCamus } from './camus.js';
import { TASKS } from './tasks.js';

// DEFAULT_OPTIONS are the parameters of a request besides the conversation, as AGENT_MODEL_OPTIONS may change them.
const DEFAULT_OPTIONS = { temperature: 0, max_tokens: 8192 };

// MAX_STEPS bounds the actions of a task: an editor who needs more is lost.
const MAX_STEPS = 40;

// The marker of the page in a message: older pages are left out of what the model is sent again.
const PAGE_NOW = '\n\nThe page now:\n';

export const SYSTEM = `You are an editor of a website. You use its content management system, Camus, in a web browser \
for the first time: you know nothing of how it is built and have no manual, only what the browser shows you.

You see the page as a screen reader presents it: its headings, its texts, and the controls you can use, each with a \
number in brackets. Act with the tools: click, type into a field, choose from a list, press a key, upload a file. \
After each action you see the page as it is then.

Work as a careful editor would: look around before you act, read what the page says after an action, and check the \
result. Do only what the task asks. When something was unclear, hard to find or surprising, say so with note, in a \
sentence, as feedback for the makers of the system. When the task is done, call done and say what you did; when you \
cannot do it, call give_up and say where you got stuck.`;

// model is the service the agent thinks with, from the environment.
export function modelFromEnvironment() {
  const url = process.env.AGENT_MODEL_URL;
  const name = process.env.AGENT_MODEL;
  if (!url || !name) throw new Error('set AGENT_MODEL_URL and AGENT_MODEL (and AGENT_MODEL_KEY where it needs one)');
  // a model on the computer may take minutes for an answer about a long page
  const seconds = Number(process.env.AGENT_MODEL_SECONDS) || 300;
  let options;
  try {
    options = JSON.parse(process.env.AGENT_MODEL_OPTIONS || '{}');
  } catch (error) {
    throw new Error('AGENT_MODEL_OPTIONS is no JSON: ' + error.message, { cause: error });
  }
  if (typeof options !== 'object' || options === null || Array.isArray(options))
    throw new Error('AGENT_MODEL_OPTIONS is no object of JSON');
  return { url: url.replace(/\/+$/, ''), name, key: process.env.AGENT_MODEL_KEY || '', seconds, options };
}

// chat sends the conversation to the model and returns its message and what it counted of tokens.
async function chat(model, messages) {
  const request = { ...DEFAULT_OPTIONS, ...model.options };
  for (const [key, value] of Object.entries(request)) if (value === null) delete request[key];
  const body = JSON.stringify({ ...request, model: model.name, messages, tools: TOOLS, tool_choice: 'auto' });
  const headers = {
    'Content-Type': 'application/json',
    ...(model.key ? { Authorization: 'Bearer ' + model.key } : {}),
  };
  const answer = await post(model.url + '/chat/completions', headers, body, model.seconds || 300);
  if (answer.status !== 200) throw new Error(`the model answered ${answer.status}: ${answer.text.slice(0, 500)}`);
  const parsed = JSON.parse(answer.text);
  const choice = parsed.choices[0];
  if (choice.finish_reason === 'length') {
    const limit = request.max_tokens || request.max_completion_tokens || 'its';
    throw new Error(`the answer of the model reached ${limit} tokens without an end (AGENT_MODEL_OPTIONS)`);
  }
  return { message: choice.message, tokens: (parsed.usage && parsed.usage.total_tokens) || 0 };
}

// post sends a body and returns the status and the text of the answer, or fails after the seconds given. Not fetch:
// the fetch of Node gives up on an answer whose headers take more than 300 seconds, whatever its signal allows, and a
// slow model on the computer sends its headers only with the whole answer.
function post(url, headers, body, seconds) {
  return new Promise((resolve, reject) => {
    const target = new URL(url);
    const request = (target.protocol === 'https:' ? https : http).request(
      target,
      { method: 'POST', headers: { ...headers, 'Content-Length': Buffer.byteLength(body) } },
      (response) => {
        let text = '';
        response.setEncoding('utf8');
        response.on('data', (chunk) => (text += chunk));
        response.on('end', () => {
          clearTimeout(timer);
          resolve({ status: response.statusCode, text });
        });
        response.on('error', reject);
      },
    );
    const timer = setTimeout(
      () => request.destroy(new Error(`the model gave no answer within ${seconds} seconds (AGENT_MODEL_SECONDS)`)),
      seconds * 1000,
    );
    request.on('error', (error) => {
      clearTimeout(timer);
      reject(error);
    });
    request.end(body);
  });
}

// withoutOldPages leaves the pages out of all but the last message that shows one: the model needs the page as it is.
function withoutOldPages(messages) {
  const showsPage = (message) => typeof message.content === 'string' && message.content.includes(PAGE_NOW);
  const last = messages.findLastIndex(showsPage);
  return messages.map((message, i) =>
    i < last && showsPage(message)
      ? {
          ...message,
          content:
            message.content.slice(0, message.content.indexOf(PAGE_NOW)) + '\n\n(The page as it was then is left out.)',
        }
      : message,
  );
}

// argumentsOf is what a call of a tool gives, an empty object where the model wrote no JSON.
function argumentsOf(call) {
  try {
    return JSON.parse(call.function.arguments || '{}');
  } catch {
    return {};
  }
}

// answerCall does one call of a tool of the model, notes it in the result, and returns what the model is told of it.
async function answerCall(call, { page, refs, task, result }) {
  const name = call.function.name;
  const args = argumentsOf(call);
  if (name === 'done' || name === 'give_up') {
    result.ended = name === 'done' ? 'done' : 'gave up';
    result.said = String(args.summary || args.reason || '');
    return 'Noted.';
  }
  if (name === 'note') {
    result.notes.push(String(args.text || ''));
    return 'Noted.';
  }
  const step = `${name} ${JSON.stringify(args)}`;
  try {
    const said = await act(page, refs, { name, args, files: task.files });
    result.steps.push(step);
    return said;
  } catch (error) {
    result.steps.push(`${step}: ${error.message}`);
    return 'That did not work: ' + error.message;
  }
}

// runTask lets the agent do a task in Camus, and checks it: the result says whether it was done, how the agent ended
// (done, gave up, ran out of steps, or the run failed), what it noted and did.
export async function runTask(browser, model, task, { maxSteps = MAX_STEPS, log = () => {} } = {}) {
  const began = Date.now();
  const camus = await startCamus();
  // cookies know no port: a context of its own keeps those of a task from another that runs at the same time
  const context = await browser.createBrowserContext();
  const page = await context.newPage();
  const result = { name: task.name, done: false, ended: '', said: '', notes: [], steps: [], tokens: 0 };
  try {
    if (task.setup) await task.setup(camus);
    await page.setViewport({ width: 1400, height: 900 });
    // not until nothing loads any more: a new server takes long over the hints of the dashboard, on a small machine
    // longer than a page may take; settle gives what still loads a few seconds
    await page.goto(camus.base + '/_camus/ui/' + (task.start || ''), { waitUntil: 'load' });
    await settle(page);
    let seen = await snapshot(page);
    const messages = [
      { role: 'system', content: SYSTEM },
      { role: 'user', content: 'Your task: ' + task.task + PAGE_NOW + seen.text },
    ];
    for (let step = 0; step < maxSteps && !result.ended; step++) {
      const { message, tokens } = await chat(model, withoutOldPages(messages));
      result.tokens += tokens;
      messages.push({ role: 'assistant', content: message.content || '', tool_calls: message.tool_calls });
      const calls = message.tool_calls || [];
      if (!calls.length) messages.push({ role: 'user', content: 'Act with a tool: on the page, or done, or give_up.' });
      for (const [i, call] of calls.entries()) {
        const before = result.steps.length;
        let said = await answerCall(call, { page, refs: seen.refs, task, result });
        if (result.steps.length > before) log(`  ${task.name} ${result.steps.length}: ${result.steps.at(-1)}`);
        // after the last call of the answer, the page as it is then
        if (i === calls.length - 1 && !result.ended) {
          await settle(page);
          seen = await snapshot(page);
          said += PAGE_NOW + seen.text;
        }
        messages.push({ role: 'tool', tool_call_id: call.id, content: said });
      }
    }
    result.ended ||= 'out of steps';
    const checked = await task.check(camus);
    result.done = checked === true;
    result.why = checked === true ? '' : String(checked);
  } catch (error) {
    result.ended ||= 'failed';
    result.why = 'the run failed: ' + error.message;
  } finally {
    result.seconds = Math.round((Date.now() - began) / 1000);
    await context.close().catch(() => {});
    camus.stop();
  }
  return result;
}

// report is the results in Markdown.
export function report(results, model) {
  const lines = [`# Agents in the editorial UI`, '', `Model: ${model.name}`, ''];
  lines.push('| Task | Done | Agent | Actions | Tokens | Seconds |', '|---|---|---|---:|---:|---:|');
  for (const res of results)
    lines.push(
      `| ${res.name} | ${res.done ? 'yes' : 'no'} | ${res.ended} | ${res.steps.length} | ${res.tokens} | ${res.seconds} |`,
    );
  for (const res of results) {
    lines.push('', `## ${res.name}`, '');
    if (!res.done) lines.push(`Not done: ${res.why}`, '');
    if (res.said) lines.push(`The agent: ${res.said}`, '');
    if (res.notes.length) lines.push('Its notes:', '', ...res.notes.map((note) => `* ${note}`), '');
    lines.push(
      '<details><summary>Its actions</summary>',
      '',
      ...res.steps.map((s, i) => `${i + 1}. ${s}`),
      '',
      '</details>',
    );
  }
  return lines.join('\n') + '\n';
}

async function main() {
  const args = process.argv.slice(2);
  const reportAt = args.includes('--report') ? args[args.indexOf('--report') + 1] : '';
  const words = args.filter((arg, i) => arg !== '--report' && args[i - 1] !== '--report');
  const model = modelFromEnvironment();
  const tasks = TASKS.filter((task) => !words.length || words.some((word) => task.name.includes(word)));
  const browser = await puppeteer.launch({ executablePath: chrome(), headless: true, args: ['--lang=en-US'] });
  const results = [];
  try {
    for (const task of tasks) {
      console.log(`${task.name} …`);
      const result = await runTask(browser, model, task, { log: console.log });
      console.log(`${task.name}: ${result.done ? 'done' : 'NOT DONE (' + result.why + ')'}, ${result.ended}`);
      results.push(result);
    }
  } finally {
    await browser.close();
  }
  const text = report(results, model);
  console.log('\n' + text);
  if (reportAt) fs.writeFileSync(reportAt, text);
  if (process.env.GITHUB_STEP_SUMMARY) fs.appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
  process.exitCode = results.every((res) => res.done) ? 0 : 1;
}

if (process.argv[1] === fileURLToPath(import.meta.url))
  main().catch((error) => {
    console.error(error);
    process.exitCode = 2;
  });
