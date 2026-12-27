import assert from 'node:assert/strict';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { build, loadConfigFromFile } from 'vite';

test('production assets are byte-identical for LF, CRLF and CR HTML inputs', async () => {
  const root = await mkdtemp(path.join(tmpdir(), 'aegis-vite-lines-'));
  try {
    const loaded = await loadConfigFromFile({ command: 'build', mode: 'production' }, fileURLToPath(new URL('../vite.config.ts', import.meta.url)));
    assert.ok(loaded, 'project Vite configuration must load');
    await writeFile(path.join(root, 'main.js'), 'document.querySelector("#root").textContent = "verified";\n');
    const source = '<!doctype html>\n<html>\n<head><title>Build test</title></head>\n<body>\n<div id="root"></div>\n<script type="module" src="/main.js"></script>\n</body>\n</html>\n';
    async function output(input) {
      await writeFile(path.join(root, 'index.html'), input);
      const result = await build({ ...loaded.config, configFile: false, root, logLevel: 'silent',
        build: { ...loaded.config.build, outDir: path.join(root, 'dist'), write: false } });
      const entries = (Array.isArray(result) ? result : [result]).flatMap(bundle => bundle.output);
      return Object.fromEntries(entries.map(item => [item.fileName, Buffer.from(item.type === 'chunk' ? item.code : item.source)]));
    }
    const lf = await output(source);
    const crlf = await output(source.replaceAll('\n', '\r\n'));
    const cr = await output(source.replaceAll('\n', '\r'));
    assert.deepEqual(crlf, lf);
    assert.deepEqual(cr, lf);
    assert.equal(lf['index.html'].includes(13), false, 'generated HTML must use LF');
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
