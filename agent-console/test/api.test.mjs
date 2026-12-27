import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/api.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 },
});
const { api, loadAuth, hasRole } = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);

function response(chunks) {
  const encoder = new TextEncoder();
  return new Response(new ReadableStream({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(encoder.encode(chunk));
      controller.close();
    },
  }), { headers: { 'Content-Type': 'text/event-stream' } });
}

async function stream(t, chunks) {
  t.mock.method(globalThis, 'fetch', async () => response(chunks));
  const events = [];
  await api.streamChat('test-token', { agentId: 1, message: 'hello' }, {
    onEvent(event) { events.push(event); },
  });
  return events;
}

test('streamChat keeps an event ID that follows its data', async (t) => {
  const events = await stream(t, ['event:token\ndata:{"content":"hello"}\nid:7\n\n',
    'event:done\ndata:{"final_answer":"hello"}\nid:8\n\n']);
  assert.deepEqual(events, [
    { type: 'token', seq: 7, raw: '{"content":"hello"}' },
    { type: 'done', seq: 8, raw: '{"final_answer":"hello"}' },
  ]);
});

test('streamChat dispatches multiline data once after the complete frame', async (t) => {
  const events = await stream(t, ['event:done\nid:8\ndata:{"final_answer":\ndata:"hello"}\n\n']);
  assert.deepEqual(events, [{ type: 'done', seq: 8, raw: '{"final_answer":\n"hello"}' }]);
});

test('streamChat parses chunked CRLF and preserves data whitespace', async (t) => {
  const events = await stream(t, ['event:done\r', '\nid:9\r', '\ndata:  complete  \r', '\n\r', '\n']);
  assert.deepEqual(events, [{ type: 'done', seq: 9, raw: ' complete  ' }]);
});

test('streamChat reports a stream that ends before a terminal event', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => response(['event:token\nid:1\ndata:{"content":"partial"}\n\n']));
  await assert.rejects(api.streamChat('test-token', { agentId: 1, message: 'hello' }, {
    onEvent() {},
  }), /SSE|流|中断/);
});

test('streamChat accepts an error event as a terminal response', async (t) => {
  assert.deepEqual(await stream(t, ['event:error\ndata:{"code":"OVERLOADED"}\n\n']), [
    { type: 'error', seq: undefined, raw: '{"code":"OVERLOADED"}' },
  ]);
});

test('streamChat consumes the authoritative completion marker without a business event', async (t) => {
  const events = await stream(t, ['event:session\ndata:{"session_id":"session-1"}\n\n',
    'event:stream_complete\ndata:{}\n\n']);
  assert.deepEqual(events, [{ type: 'session', seq: undefined, raw: '{"session_id":"session-1"}' }]);
});

test('streamChat still rejects a session-only resumed stream without completion proof', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => response(['event:session\ndata:{"session_id":"session-1"}\n\n']));
  await assert.rejects(api.streamChat('test-token', {
    agentId: 1, sessionId: 'session-1', requestId: 'request-1', message: '', resumeFromSeq: 9,
  }, { lastEventId: '9', onEvent() {} }), /SSE|流|中断/);
});

test('streamChat discards a frame without its terminating blank line', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => response(['event:done\nid:3\ndata:{"final_answer":"truncated"}']));
  const events = [];
  await assert.rejects(api.streamChat('test-token', { agentId: 1, message: 'hello' }, {
    onEvent(event) { events.push(event); },
  }), /SSE|流|中断/);
  assert.deepEqual(events, []);
});

test('registerTool sends the schema editor JSON as an object', async (t) => {
  let requestBody;
  t.mock.method(globalThis, 'fetch', async (_path, init) => {
    requestBody = JSON.parse(init.body);
    return Response.json({ id: 10, name: 'lookup' });
  });
  await api.registerTool('test-token', {
    name: 'lookup', description: 'Look up a record', type: 'http',
    schema: '{"type":"object","properties":{"id":{"type":"string"}}}',
    timeoutMs: 10000, requiresConfirmation: false, readOnly: true,
  });
  assert.deepEqual(requestBody.schema, {
    type: 'object', properties: { id: { type: 'string' } },
  });
});

test('registerTool rejects schema values that are not JSON objects before sending', async (t) => {
  const fetchMock = t.mock.method(globalThis, 'fetch', async () => Response.json({}));
  for (const schema of ['not-json', 'null', '[]', '"string"', '7']) {
    await assert.rejects(async () => api.registerTool('test-token', {
      name: 'lookup', description: '', type: 'http', schema,
      timeoutMs: 10000, requiresConfirmation: false, readOnly: true,
    }), /[Ss]chema|JSON/);
  }
  assert.equal(fetchMock.mock.callCount(), 0);
});

test('uploadDocument retains the pending document identity from a failed response', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => new Response('{}', {
    status: 503, headers: { 'X-Document-External-Id': 'document+%2B+A', 'X-Document-Id': '19' },
  }));
  await assert.rejects(api.uploadDocument('test-token', 1, { title: 'retry', content: '# markdown' }), (error) => {
    assert.equal(error.status, 503);
    assert.equal(error.documentExternalId, 'document + A');
    return true;
  });
});

test('uploadDocument creates a stable retry identity before a network failure', async (t) => {
  let sent;
  t.mock.method(globalThis, 'fetch', async (_path, init) => {
    sent = JSON.parse(init.body);
    throw new TypeError('network disconnected');
  });
  await assert.rejects(api.uploadDocument('test-token', 1, { title: 'retry', content: '# markdown' }), (error) => {
    assert.match(sent.externalId, /^[0-9a-f]{32}$/);
    assert.equal(error.documentExternalId, sent.externalId);
    return true;
  });
});

test('uploadDocument preserves the callers document identity across a failed retry', async (t) => {
  const payload = { title: 'retry', content: '# markdown', externalId: '  existing-document  ' };
  t.mock.method(globalThis, 'fetch', async (_path, init) => {
    assert.equal(JSON.parse(init.body).externalId, 'existing-document');
    return new Response('{}', { status: 503, headers: { 'X-Document-External-Id': '%invalid' } });
  });
  await assert.rejects(api.uploadDocument('test-token', 1, payload), (error) => {
    assert.equal(error.documentExternalId, 'existing-document');
    return true;
  });
  assert.equal(payload.externalId, '  existing-document  ');
});

test('loadAuth rejects malformed persisted sessions before rendering role-dependent pages', (t) => {
  let raw;
  const original = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true, value: { getItem: () => raw },
  });
  t.after(() => {
    if (original) Object.defineProperty(globalThis, 'localStorage', original);
    else delete globalThis.localStorage;
  });
  for (const value of [
    null, [], { token: 't', username: 'u' },
    { token: 1, username: 'u', roles: [] },
    { token: 't', username: {}, roles: [] },
    { token: 't', username: 'u', roles: 'ADMIN' },
    { token: 't', username: 'u', roles: [null] },
    { token: 't', username: 'u', roles: ['UNKNOWN'] },
  ]) {
    raw = JSON.stringify(value);
    assert.equal(loadAuth(), null, raw);
  }
  raw = '{"token":"t","username":"u","roles":["DEVELOPER"]}';
  const valid = loadAuth();
  assert.deepEqual(valid, { token: 't', username: 'u', roles: ['DEVELOPER'] });
  assert.equal(hasRole(valid, 'DEVELOPER'), true);
});
