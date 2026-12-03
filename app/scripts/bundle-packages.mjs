// Lists the npm packages whose files are in the app's JS bundle, from the
// bundle's source map (#49). Use it when a Dependabot alert names a package:
// a package that is not in this list runs only on the developer's PC (Expo
// CLI, Metro, jest) and is not shipped to phones.
//
// Make the bundle and its map the way the release build does, then run this:
//   npx expo export:embed --platform android --dev false --minify true
//     --entry-file node_modules/expo-router/entry.js
//     --bundle-output <dir>/index.android.bundle
//     --sourcemap-output <dir>/index.android.bundle.map
//     --assets-dest <dir>/assets
//   node scripts/bundle-packages.mjs <dir>/index.android.bundle.map [name ...]
// It prints one line per package: name, version (from node_modules) and the
// number of its files in the bundle. With names after the map it prints only
// those, and "<name> not in the bundle" for each one that is missing; it exits
// 1 when any named package is in the bundle.
// See docs/android-release.md section 2.

import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const app = join(dirname(fileURLToPath(import.meta.url)), '..');

/**
 * packageOf returns the package a source path belongs to (the last
 * node_modules on the path) and the folder of that copy, or null.
 */
export function packageOf(source) {
  const parts = source.replace(/\\/g, '/').split('/');
  const i = parts.lastIndexOf('node_modules');
  if (i < 0 || i + 1 >= parts.length) return null;
  const first = parts[i + 1];
  const scoped = first.startsWith('@');
  if (scoped && i + 2 >= parts.length) return null;
  const end = scoped ? i + 3 : i + 2;
  return { name: scoped ? `${first}/${parts[i + 2]}` : first, dir: parts.slice(0, end).join('/') };
}

/** sourcesOf returns every source of a map, also of an indexed map (Metro writes one with sections). */
export function sourcesOf(map) {
  const own = map.sources ?? [];
  const parts = (map.sections ?? []).flatMap((s) => (s.map ? sourcesOf(s.map) : []));
  return [...own, ...parts];
}

/** packagesIn counts the bundle's files per package and keeps the folders of its copies. */
export function packagesIn(map) {
  const found = new Map();
  for (const s of sourcesOf(map)) {
    const p = packageOf(s);
    if (!p) continue;
    const e = found.get(p.name) ?? { files: 0, dirs: new Set() };
    e.files += 1;
    e.dirs.add(p.dir);
    found.set(p.name, e);
  }
  return found;
}

/** versionsOf reads the versions of a package's copies (paths in the map start at the app folder). */
function versionsOf(e) {
  const vs = new Set();
  for (const d of e.dirs) {
    const f = join(app, d.replace(/^\/+/, ''), 'package.json');
    let v = '?';
    if (existsSync(f)) {
      try {
        v = JSON.parse(readFileSync(f, 'utf8')).version ?? '?';
      } catch {
        // keep '?'
      }
    }
    vs.add(v);
  }
  return [...vs].sort().join(',');
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const [mapFile, ...names] = process.argv.slice(2);
  if (!mapFile) {
    console.error('usage: node scripts/bundle-packages.mjs <bundle.map> [name ...]');
    process.exit(2);
  }
  const pkgs = packagesIn(JSON.parse(readFileSync(mapFile, 'utf8')));
  if (names.length === 0) {
    const all = [...pkgs.keys()].sort();
    for (const n of all) console.log(`${n} ${versionsOf(pkgs.get(n))} ${pkgs.get(n).files}`);
    console.log(`${all.length} packages`);
  } else {
    let found = false;
    for (const n of names) {
      const e = pkgs.get(n);
      if (e) {
        found = true;
        console.log(`${n} ${versionsOf(e)} ${e.files} files in the bundle`);
      } else {
        console.log(`${n} not in the bundle`);
      }
    }
    process.exit(found ? 1 : 0);
  }
}
