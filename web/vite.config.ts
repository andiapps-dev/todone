import { createHash } from 'node:crypto';
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { join, relative, resolve, sep } from 'node:path';
import { defineConfig, type Plugin, type ResolvedConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// One identity per build, compiled into the page (__BUILD_ID__) and written next to the app (build.json) for the
// server to read, so a page can tell whether it is the build the server is serving now (see lib/buildcheck.ts).
// It must differ between two builds of the same release, which is what rebuilding for dev does.
const appVersionForId = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')).version as string;
const buildId = `${appVersionForId}-${Date.now().toString(36)}`;

// After the build, list every emitted file and generate sw.js from the template
// with a version that is a hash of their contents.
function serviceWorker(): Plugin {
  let config: ResolvedConfig;
  return {
    name: 'todone-service-worker',
    apply: 'build',
    configResolved(c) {
      config = c;
    },
    closeBundle() {
      const out = resolve(config.root, config.build.outDir);
      const files: string[] = [];
      const walk = (dir: string) => {
        for (const name of readdirSync(dir)) {
          const p = join(dir, name);
          if (statSync(p).isDirectory()) walk(p);
          else files.push('/' + relative(out, p).split(sep).join('/'));
        }
      };
      walk(out);
      // The browser extension is a download, not part of the offline app.
      // The red dev icons are only ever served under the normal icon names (by the dev instance), so they are
      // not cached under their own; they still count towards the version so changing one reaches the dev app.
      const isDevIcon = (f: string) => f.startsWith('/icons/dev/');
      const precache = files.filter((f) => f !== '/sw.js' && f !== '/index.html' && !f.startsWith('/extension/') && !isDevIcon(f)).sort();
      const hash = createHash('sha256');
      for (const f of ['/index.html', ...precache, ...files.filter(isDevIcon).sort()]) {
        hash.update(f);
        hash.update(readFileSync(join(out, f)));
      }
      writeFileSync(join(out, 'build.json'), JSON.stringify({ build: buildId }) + '\n');
      const version = hash.digest('hex').slice(0, 12);
      const tpl = readFileSync(resolve(config.root, 'sw.template.js'), 'utf8');
      writeFileSync(
        join(out, 'sw.js'),
        tpl.replace('__VERSION__', version).replace('__PRECACHE__', JSON.stringify(['/', ...precache], null, 2)),
      );
    },
  };
}

// The built app is embedded into the Go server (static/app) and served at the
// site root. In the dev container web.sh mounts that folder at /out.
// The release number (package.json, kept equal to the server's by a Go test) is shown in the account menu.
const appVersion = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')).version as string;

export default defineConfig({
  base: '/',
  define: { __APP_VERSION__: JSON.stringify(appVersion), __BUILD_ID__: JSON.stringify(buildId) },
  plugins: [svelte(), serviceWorker()],
  // Under vitest the Svelte components must load their browser build to be mounted in jsdom.
  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  ssr: process.env.VITEST ? { resolve: { conditions: ['browser'], externalConditions: ['browser'] } } : undefined,
  build: {
    outDir: process.env.OUT_DIR ?? '../static/app',
    emptyOutDir: true,
    sourcemap: false,
    target: 'es2022',
  },
  server: {
    proxy: process.env.TODONE_API ? { '/api': process.env.TODONE_API, '/auth': process.env.TODONE_API } : undefined,
  },
  test: {
    include: ['tests/**/*.test.ts'],
    environment: 'node',
    // Screen tests start the whole app; under coverage, beside the browser suite, the first in a file can pass 5s.
    testTimeout: 15_000,
    server: { deps: { inline: [/svelte/] } },
    // Only used by `./coverage.sh` (vitest run --coverage); plain test runs are unaffected.
    coverage: {
      provider: 'v8',
      include: ['src/**/*.ts', 'src/**/*.svelte'],
      exclude: ['src/**/*.d.ts'],
      reporter: ['text-summary', 'json-summary', 'html'],
      reportsDirectory: 'coverage',
    },
  },
});
