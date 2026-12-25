/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

const assert = require('node:assert/strict');
const fs = require('node:fs');
const test = require('node:test');
const ts = require('typescript');

const previousTypeScriptLoader = require.extensions['.ts'];
require.extensions['.ts'] = (module, filename) => {
  const source = fs.readFileSync(filename, 'utf8');
  const output = ts.transpileModule(source, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2020,
      esModuleInterop: true,
    },
    fileName: filename,
  }).outputText;
  module._compile(output, filename);
};

const { EditorState } = require('@codemirror/state');
let createCodeMirrorAdapter;
try {
  ({ createCodeMirrorAdapter } = require('./adapter.ts'));
} finally {
  if (previousTypeScriptLoader) {
    require.extensions['.ts'] = previousTypeScriptLoader;
  } else {
    delete require.extensions['.ts'];
  }
}

function createEditorView(doc = '') {
  let state = EditorState.create({ doc });

  return {
    contentDOM: {
      addEventListener() {},
      focus() {},
      removeEventListener() {},
    },
    get state() {
      return state;
    },
    dispatch(spec) {
      state = state.update(spec).state;
    },
  };
}

for (const [name, command, expected] of [
  ['unordered', 'insertUnorderedList', '- '],
  ['ordered', 'insertOrderedList', '1. '],
]) {
  test(`${name} list toolbar command inserts a marker in an empty editor`, () => {
    const view = createEditorView();
    const editor = createCodeMirrorAdapter(view);

    editor[command]();

    assert.equal(view.state.doc.toString(), expected);
    assert.equal(view.state.selection.main.head, expected.length);
  });
}

for (const [rows, cols] of [
  [3, 3],
  [2, 4],
  [5, 2],
]) {
  test(`table command inserts ${rows} rows with ${cols} columns each`, () => {
    const view = createEditorView();
    const editor = createCodeMirrorAdapter(view);

    editor.insertTable(rows, cols);

    const lines = view.state.doc.toString().split('\n');
    const cells = lines.map((line) => line.split('|').slice(1, -1));

    // The delimiter line comes on top of the requested rows.
    assert.equal(lines.length, rows + 1);
    cells.forEach((row) => assert.equal(row.length, cols));
    cells[1].forEach((cell) => assert.equal(cell.trim(), '---'));
  });
}
