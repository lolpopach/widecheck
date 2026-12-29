// host for pi-tui: node pi.mjs input|editor   (the package is resolved from cwd)
import { createRequire } from 'node:module'; import { pathToFileURL } from 'node:url'; import fs from 'node:fs'; import path from 'node:path';
const base = ['@mariozechner/pi-tui', '@earendil-works/pi-tui'].map(n => path.join(import.meta.dirname, 'node_modules', n)).find(fs.existsSync);
const main = JSON.parse(fs.readFileSync(base + '/package.json')).main;
const p = await import(pathToFileURL(path.join(base, main)));
const tui = new p.TUI(new p.ProcessTerminal()); const id = s => s;
let w;
if (process.argv[2] === 'editor') {
  const theme = { borderColor: id, selectList: { selectedPrefix: id, selectedText: id, description: id, scrollInfo: id, noMatch: id } };
  w = new p.Editor(tui, theme); w.setAutocompleteProvider(new p.CombinedAutocompleteProvider([{ name: 'help', description: 'Show help' }, { name: 'clear', description: 'Clear' }], process.cwd()));
} else w = new p.Input();
tui.addChild(new p.Text('Title', 0, 0)); tui.addChild(w); tui.addChild(new p.Text('footer line', 0, 0)); tui.setFocus(w);
tui.addInputListener?.(d => { if (d === '\x03') { tui.stop(); process.exit(0); } });
tui.start();
