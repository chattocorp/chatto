// Tests CI job selection: the path filters in .github/workflows/ci.yml together
// with the combination rules in tools/ci-select-jobs.mjs.
//
// A pull request that changes the workflow selects all jobs, so its own CI run
// cannot show a filter that skips too much. These tests are that check.

import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';
import picomatch from 'picomatch';
import { parse } from 'yaml';
import { jobOutputs, selectJobs } from './ci-select-jobs.mjs';

const root = path.resolve(import.meta.dirname, '..');
const workflowSource = readFileSync(path.join(root, '.github/workflows/ci.yml'), 'utf8');
const workflow = parse(workflowSource);
const filterStep = workflow.jobs.changes.steps.find((step) => step.id === 'filter');

// Match as dorny/paths-filter does with `predicate-quantifier: some-with-excludes`:
// a file matches when one pattern includes it and no negated pattern excludes it.
assert.equal(filterStep.with['predicate-quantifier'], 'some-with-excludes');
const filters = Object.fromEntries(
  Object.entries(parse(filterStep.with.filters)).map(([name, patterns]) => {
    const includes = patterns
      .filter((p) => !p.startsWith('!'))
      .map((p) => picomatch(p, { dot: true }));
    const excludes = patterns
      .filter((p) => p.startsWith('!'))
      .map((p) => picomatch(p.slice(1), { dot: true }));
    return [name, (file) => includes.some((m) => m(file)) && !excludes.some((m) => m(file))];
  })
);

const pullRequest = { event: 'pull_request', headRef: 'feature', sameRepository: true };
const releasePullRequest = { ...pullRequest, headRef: 'sweet/release-package-root-0123' };
const push = { event: 'push' };

/** Returns the sorted names of the job groups that the changed files select. */
function selected(files, context = pullRequest) {
  const changed = Object.fromEntries(
    Object.entries(filters).map(([name, matches]) => [name, files.some(matches)])
  );
  return Object.entries(selectJobs(changed, context))
    .filter(([, value]) => value)
    .map(([name]) => name)
    .sort();
}

const everything = [
  'authling',
  'botto',
  'chatto',
  'desktop',
  'desktop-capture',
  'docs',
  'go',
  'knip',
  'runling',
  'translatto',
  'web',
  'whatto'
];

const releaseFiles = [
  '.sweet.yml',
  '.sweet/notes/fix-something.md',
  'CHANGELOG.md',
  'cli/version.go',
  'apps/frontend/package.json',
  'apps/desktop/package.json',
  'packages/chatto-client/package.json'
];

test('frontend changes skip the Go and desktop jobs', () => {
  assert.deepEqual(selected(['apps/frontend/src/lib/Message.svelte']), ['chatto', 'web']);
  assert.deepEqual(selected(['apps/frontend/src/lib/Message.svelte', 'docs/RELEASING.md']), [
    'chatto',
    'web'
  ]);
});

test('Go changes skip the workspace and desktop jobs', () => {
  assert.deepEqual(selected(['cli/internal/core/message.go']), ['chatto', 'go']);
  assert.deepEqual(selected(['pkg/events/store.go']), ['authling', 'chatto', 'go']);
  assert.deepEqual(selected(['authling/internal/server.go']), ['authling', 'chatto', 'go']);
});

/**
 * Evaluates the publishing condition's JavaScript-compatible expression subset.
 * Model the implicit success() guard too: without a status function, GitHub
 * skips a job when any dependency was skipped. actionlint checks the syntax.
 */
function publishesImage(
  needs,
  { event = 'push', ref = 'refs/heads/main', cancelled = false } = {}
) {
  const condition = workflow.jobs['publish-main-image'].if.replace(/^\$\{\{|\}\}$/g, '').trim();
  const results = Object.values(needs).map(({ result }) => result);
  if (!/\b(always|cancelled|failure|success)\s*\(/.test(condition)) {
    if (!results.every((result) => result === 'success')) return false;
  }
  const expression = condition
    .replaceAll('needs.*.result', 'results')
    .replace(/needs\.([\w-]+)/g, (_, name) => `needs['${name}']`);
  return runInNewContext(expression, {
    needs,
    results,
    github: { event_name: event, ref },
    cancelled: () => cancelled,
    always: () => true,
    success: () => results.every((result) => result === 'success'),
    failure: () => results.includes('failure'),
    contains: (values, value) => values.includes(value)
  });
}

/** Creates successful or intentionally skipped dependencies from the path selection. */
function imageDependencies(files) {
  const groups = selected(files, push);
  const outputs = Object.fromEntries(
    Object.keys(workflow.jobs.changes.outputs).map((name) => [name, String(groups.includes(name))])
  );
  const needs = Object.fromEntries(
    workflow.jobs['publish-main-image'].needs.map((name) => [name, { result: 'success' }])
  );
  needs.changes.outputs = outputs;
  // Apply each dependency's actual selection condition, with successful ancestors.
  for (const [name, dependency] of Object.entries(needs)) {
    const condition = workflow.jobs[name].if;
    if (!condition) continue;
    const expression = condition.replace(/^\$\{\{|\}\}$/g, '').trim();
    const runs = runInNewContext(expression, {
      needs: { changes: needs.changes },
      github: { event_name: 'push', ref: 'refs/heads/main' },
      always: () => true,
      cancelled: () => false
    });
    dependency.result = runs ? 'success' : 'skipped';
  }
  return needs;
}

for (const file of ['apps/frontend/src/lib/Message.svelte', 'cli/internal/core/message.go']) {
  test(`main images publish with optional checks skipped for ${file}`, () => {
    const needs = imageDependencies([file]);
    assert.ok(Object.values(needs).some(({ result }) => result === 'skipped'));
    assert.equal(publishesImage(needs), true);

    for (const name of Object.keys(needs)) {
      for (const result of ['failure', 'cancelled']) {
        assert.equal(
          publishesImage({ ...needs, [name]: { ...needs[name], result } }),
          false,
          `${name}: ${result}`
        );
      }
    }
    assert.equal(
      publishesImage({ ...needs, 'build-main-image-contexts': { result: 'skipped' } }),
      false
    );
    assert.equal(publishesImage(needs, { cancelled: true }), false);
    assert.equal(publishesImage(needs, { event: 'pull_request' }), false);
    assert.equal(publishesImage(needs, { ref: 'refs/heads/release-0.5' }), false);
  });
}

test('main images publish for shared changes but not documentation-only changes', () => {
  assert.equal(publishesImage(imageDependencies(['mise.toml'])), true);
  assert.equal(publishesImage(imageDependencies(['README.md'])), false);
});

test('changes that affect both toolchains select both', () => {
  for (const file of ['proto/chatto/api/v1/message.proto', 'docker/Dockerfile.goreleaser']) {
    const jobs = selected([file]);
    assert.ok(jobs.includes('go') && jobs.includes('web'), file);
  }
  // The server tests build the frontend and test its build tooling.
  for (const file of ['apps/frontend/vite.config.ts', 'apps/frontend/scripts/build.mjs']) {
    assert.deepEqual(selected([file]), ['chatto', 'go', 'web'], file);
  }
});

test('shared desktop inputs select desktop checks only on a push', () => {
  const file = 'packages/chatto-client/src/client.ts';
  assert.deepEqual(selected([file]), ['botto', 'chatto', 'runling', 'web']);
  assert.ok(selected([file], push).includes('desktop'));
});

test('desktop validation stays in CI and full packaging runs nightly and at release', () => {
  const desktop = workflow.jobs.desktop;
  assert.equal(desktop.if, "${{ needs.changes.outputs.desktop == 'true' }}");
  assert.deepEqual(
    desktop.strategy.matrix.include.map(({ platform }) => platform),
    ['linux', 'macos', 'windows']
  );
  const commands = desktop.steps.map((step) => step.run).join('\n');
  assert.match(commands, /mise test-desktop/);
  assert.match(commands, /build-push-to-talk\.mjs/);
  assert.match(commands, /test-x11\.py/);
  assert.doesNotMatch(
    commands,
    /desktop-build|build:windows-installer|build:macos-dmg|build:linux-appimage/
  );
  assert.ok(workflow.jobs.release.needs.includes('desktop'));

  const nightly = parse(
    readFileSync(path.join(root, '.github/workflows/desktop-nightly.yml'), 'utf8')
  );
  const release = parse(readFileSync(path.join(root, '.github/workflows/release.yml'), 'utf8'));
  assert.ok(nightly.on.schedule.length);
  assert.deepEqual(Object.keys(nightly.on).sort(), ['schedule', 'workflow_dispatch']);
  const platforms = ['linux', 'linux-arm64', 'macos', 'macos-intel', 'macos-universal', 'windows'];
  for (const job of [nightly.jobs.desktop, release.jobs['build-desktop-release']]) {
    assert.deepEqual(job.strategy.matrix.include.map(({ platform }) => platform).sort(), platforms);
    assert.ok(job.steps.some((step) => step.run?.includes('mise desktop-build')));
  }
});

test('desktop changes select desktop checks', () => {
  assert.deepEqual(selected(['apps/desktop/main.mjs']), ['desktop']);
  assert.deepEqual(selected(['apps/frontend/src/lib/desktop/bridge.ts']), [
    'chatto',
    'desktop',
    'web'
  ]);
  assert.deepEqual(selected(['tools/test-desktop-linux.sh']), ['desktop']);
  // Only the helper's own files run its Swift tests, also on a push.
  assert.ok(!selected(['apps/desktop/main.mjs'], push).includes('desktop-capture'));
  assert.ok(!selected(['apps/desktop/package.json'], push).includes('desktop-capture'));
  for (const file of [
    'apps/desktop/native/macos-capture-probe/Sources/Probe/Capture.swift',
    'tools/test-desktop-macos-capture.sh',
    '.github/actions/cache-macos-capture-probe/action.yml'
  ]) {
    assert.ok(selected([file]).includes('desktop-capture'), file);
  }
});

test('Authling image inputs select the Authling jobs, which build the image', () => {
  for (const file of [
    'authling/Dockerfile',
    '.github/workflows/build-authling-image.yml',
    'tools/release/authling-image-metadata.sh',
    'tools/release/publish-authling-image.sh'
  ]) {
    assert.ok(selected([file]).includes('authling'), file);
  }
  // Image inputs at the root are common files.
  for (const file of ['go.work', 'go.work.sum', 'LICENSE']) {
    assert.deepEqual(selected([file]), everything, file);
  }
  assert.equal(
    workflow.jobs['authling-image'].if,
    "${{ needs.changes.outputs.authling == 'true' }}"
  );
});

test('only packaging changes exercise the production images on pull requests', () => {
  const job = workflow.jobs['build-main-image-contexts'];
  function builds(file, context = pullRequest, ref = 'refs/heads/main') {
    const groups = selected([file], context);
    return runInNewContext(job.if, {
      github: { event_name: context.event, ref },
      needs: {
        changes: {
          outputs: {
            chatto: String(groups.includes('chatto')),
            images: String(groups.includes('images'))
          }
        }
      }
    });
  }
  assert.deepEqual(selected(['.github/workflows/ci.yml']), [...everything, 'images'].sort());
  for (const file of [
    '.github/workflows/ci.yml',
    'docker/main.hcl',
    'docker/Dockerfile.goreleaser',
    'apps/frontend/nginx.conf'
  ]) {
    assert.equal(builds(file), true, file);
    assert.equal(builds(file, push, 'refs/heads/release-0.5'), false);
  }
  assert.equal(builds('cli/main.go'), false);
  assert.equal(builds('cli/main.go', push), true);
  assert.equal(builds('README.md', push), false);
});

test('shared build and dependency configuration selects all jobs', () => {
  for (const file of [
    'mise.toml',
    'pnpm-lock.yaml',
    'pnpm-workspace.yaml',
    'package.json',
    'turbo.json',
    '.github/actions/setup/action.yml',
    'tools/ci-select-jobs.mjs',
    '.github/workflows/a-new-workflow.yml'
  ]) {
    assert.deepEqual(selected([file]), everything, file);
  }
});

test('files that have unconditional checks select no product jobs', () => {
  for (const file of [
    'README.md',
    'docs/architecture/INDEX.md',
    'NOTICE',
    'LICENSES/MIT.txt',
    '.sweet.config.yml',
    '.sweet/notes/fix-something.md',
    'cli/CHANGELOG.md',
    'tools/ci-selection.test.mjs',
    '.github/workflows/desktop-nightly.yml',
    '.github/workflows/release.yml',
    '.github/workflows/npm.yml',
    '.github/workflows/publish-releases.yml',
    '.github/workflows/release-gate.yml',
    'tools/release/publish-images.sh',
    '.github/workflows/build-docs-image.yml',
    '.github/workflows/build-whatto-image.yml',
    'experimental/gobotto/main.go'
  ]) {
    assert.deepEqual(selected([file]), [], file);
  }
  assert.deepEqual(selected(['knip.ts']), ['knip']);
});

test('Whatto Chatto and the documents that it shows select only its job', () => {
  for (const file of [
    'apps/whatto-chatto/src/routes/+page.svelte',
    'docs/adr/ADR-001.md',
    'docs/fdr/INDEX.md',
    'docs/GLOSSARY.md'
  ]) {
    assert.deepEqual(selected([file]), ['whatto'], file);
  }
});

test('the parts of the web app that Whatto Chatto shows also select its job', () => {
  for (const file of [
    'apps/frontend/src/lib/ui/form/Button.svelte',
    'apps/frontend/src/styles/controls.css',
    'apps/frontend/src/app.css'
  ]) {
    assert.deepEqual(selected([file]), ['chatto', 'web', 'whatto'], file);
  }
});

test('a release pull request selects no product jobs', () => {
  assert.deepEqual(selected(releaseFiles, releasePullRequest), []);
  assert.equal(jobOutputs({ common: true, go: true }, releasePullRequest).desktop, 'false');
});

test('release files select their products outside a release pull request', () => {
  const jobs = ['botto', 'chatto', 'desktop', 'go', 'runling', 'web'];
  // An ordinary branch, a fork that uses the release branch name, and the
  // push to main after the merge.
  assert.deepEqual(selected(releaseFiles), jobs);
  assert.deepEqual(selected(releaseFiles, { ...releasePullRequest, sameRepository: false }), jobs);
  assert.deepEqual(selected(releaseFiles, push), jobs);
});

test('a release pull request with another change selects jobs as an ordinary pull request', () => {
  const files = [...releaseFiles, 'docs/RELEASING.md', 'cli/internal/core/message.go'];
  assert.deepEqual(selected(files, releasePullRequest), selected(files));
  assert.ok(selected(files, releasePullRequest).includes('go'));
});

test('the release filter covers the version files of every Sweet manifest', () => {
  const manifests = execFileSync('git', ['ls-files', ':(glob)**/.sweet.yml'], {
    cwd: root,
    encoding: 'utf8'
  })
    .trim()
    .split('\n');
  assert.ok(manifests.includes('.sweet.yml') && manifests.includes('authling/.sweet.yml'));
  for (const manifest of manifests) {
    const versionFiles = parse(readFileSync(path.join(root, manifest), 'utf8'))['version-files'];
    const files = [
      manifest,
      ...(versionFiles ?? []).map((file) =>
        path.posix.join(path.posix.dirname(manifest), file.path)
      )
    ];
    for (const file of files) {
      assert.equal(filters['non-release'](file), false, `${file} is not a release file`);
    }
  }
});

test('every selection output that a job reads exists', () => {
  const produced = Object.keys(jobOutputs({}, pullRequest)).sort();
  assert.deepEqual(Object.keys(workflow.jobs.changes.outputs).sort(), produced);
  for (const [name, expression] of Object.entries(workflow.jobs.changes.outputs)) {
    assert.equal(expression, `\${{ steps.select.outputs.${name} }}`);
  }
  const read = new Set(
    [...workflowSource.matchAll(/needs\.changes\.outputs\.([\w-]+)/g)].map((match) => match[1])
  );
  for (const name of read) assert.ok(produced.includes(name), `Unknown output: ${name}`);
  for (const name of produced) assert.ok(read.has(name), `Unused output: ${name}`);
});

// Product jobs own these unit suites. Package/server tests are separate checks.
const suiteOwners = [
  [
    '@chatto/translatto',
    'test-translatto-package',
    'translatto',
    'mise x -- pnpm --filter @chatto/translatto test'
  ],
  ['runling', 'test-runling', 'runling', 'mise test-runling'],
  ['@chatto/runling-bot', 'test-runling', 'runling', 'mise test-runling-bot'],
  [
    '@chatto/example-botto',
    'test-botto',
    'botto',
    'sudo unshare --net -- env PI_OFFLINE=1 "$(mise which node)" node_modules/vitest/vitest.mjs run'
  ],
  ['whatto-chatto', 'check-whatto', 'whatto', 'pnpm turbo run test --filter=whatto-chatto']
];

/** Resolve the real Turbo graph, including dependency tasks, without running suites. */
function testGraph(filters, taskName = 'test') {
  const output = execFileSync(
    process.execPath,
    [
      'tools/turbo.mjs',
      'run',
      taskName,
      '--concurrency=1',
      ...filters.map((filter) => `--filter=${filter}`),
      '--dry=json'
    ],
    { cwd: root, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }
  );
  const tasks = JSON.parse(output).tasks.filter(
    (task) => task.task === taskName && task.command !== '<NONEXISTENT>'
  );
  for (const task of tasks) assert.equal(task.resolvedTaskDefinition.cache, false, task.taskId);
  return tasks.map((task) => task.package);
}

function ownerRuns(jobName, groups) {
  const outputs = Object.fromEntries(
    Object.keys(workflow.jobs.changes.outputs).map((group) => [
      group,
      String(groups.includes(group))
    ])
  );
  return runInNewContext(workflow.jobs[jobName].if.replace(/^\$\{\{|\}\}$/g, '').trim(), {
    needs: { changes: { outputs } },
    always: () => true
  });
}

test('development checks run beside Go tests and still block publication on failure', () => {
  const development = workflow.jobs['test-cli-development'];
  const chatto = workflow.jobs['test-cli-chatto'];
  assert.equal(development.needs, 'changes');
  assert.equal(development.if, chatto.if);
  assert.ok(ownerRuns('test-cli-development', ['go']));
  assert.ok(!ownerRuns('test-cli-development', ['authling']));
  for (const command of ['mise test-chatto-build', 'mise x -- node tools/dev-seed-smoke.mjs']) {
    assert.ok(development.steps.some((step) => step.run === command && !step.if));
    assert.ok(!chatto.steps.some((step) => step.run === command));
  }

  const gate = workflow.jobs['test-cli'];
  assert.ok(gate.needs.includes('test-cli-development'));
  assert.ok(workflow.jobs.release.needs.includes('test-cli-development'));
  assert.ok(workflow.jobs['publish-main-image'].needs.includes('test-cli'));
  const step = gate.steps.find((step) => step.name === 'Verify CLI test and lint jobs');
  assert.equal(step.env.DEVELOPMENT_RESULT, '${{ needs.test-cli-development.result }}');
  const verify = (changed, result) =>
    execFileSync('bash', ['-eu', '-c', step.run], {
      env: {
        CHATTO_CHANGED: String(changed),
        SHARED_RESULT: 'success',
        CHATTO_RESULT: changed ? 'success' : 'skipped',
        DEVELOPMENT_RESULT: result,
        LINT_RESULT: changed ? 'success' : 'skipped'
      }
    });
  verify(true, 'success');
  verify(false, 'skipped');
  for (const result of ['failure', 'cancelled', 'skipped']) {
    assert.throws(() => verify(true, result));
  }
});

test('Storybook builds independently and the required workspace check waits for both tasks', () => {
  const job = workflow.jobs['check-workspace-tasks'];
  assert.equal(job.needs, 'changes');
  assert.equal(job.strategy['fail-fast'], false);
  assert.deepEqual(job.strategy.matrix.task, ['code', 'storybook']);
  const commands = (task) =>
    job.steps
      .filter((step) => step.run && runInNewContext(step.if, { matrix: { task } }))
      .map((step) => step.run);
  assert.deepEqual(commands('code'), [
    'pnpm run check',
    'pnpm run lint',
    'pnpm turbo run build --filter=@chatto/example-web-app'
  ]);
  assert.deepEqual(commands('storybook'), ['pnpm run build:storybook']);

  const gate = workflow.jobs['check-workspace'];
  assert.deepEqual(gate.needs, ['changes', 'check-workspace-tasks']);
  assert.ok(workflow.jobs.release.needs.includes('check-workspace'));
  assert.ok(workflow.jobs['publish-main-image'].needs.includes('check-workspace'));
  for (const group of ['web', 'desktop', 'docs']) {
    const expected = group !== 'docs';
    assert.equal(ownerRuns('check-workspace-tasks', [group]), expected);
    assert.equal(ownerRuns('check-workspace', [group]), expected);
  }
  const [step] = gate.steps;
  assert.equal(step.env.CHECKS_RESULT, '${{ needs.check-workspace-tasks.result }}');
  const verify = (result) =>
    execFileSync('bash', ['-eu', '-c', step.run], { env: { CHECKS_RESULT: result } });
  verify('success');
  for (const result of ['failure', 'cancelled', 'skipped']) {
    assert.throws(() => verify(result));
  }
});

test('frontend runners partition the local suite and keep browser setup', () => {
  const job = workflow.jobs['test-workspace-packages'];
  const tasks = job.steps.filter((step) => step.run?.startsWith('pnpm turbo run '));
  const pack = job.steps.find((item) => item.run === 'pnpm --filter @chatto/client test:package');
  const runs = job.strategy.matrix.include.map((matrix) => {
    const selected = tasks.filter((step) =>
      runInNewContext(step.if.replace(/^\${{ | }}$/g, ''), { matrix })
    );
    assert.equal(selected.length, 1, matrix.name);
    const [step] = selected;
    assert.equal(runInNewContext(pack.if, { matrix }), matrix.name === 'packages');
    if (matrix.name === 'packages') {
      assert.equal(matrix.playwright, false);
      assert.equal(step.name, 'Run workspace unit tests');
      return 'packages';
    }
    assert.match(step.run, /--filter=chatto-frontend/);
    if (matrix.name === 'frontend server') {
      assert.equal(matrix.playwright, false);
      assert.match(step.run, /turbo run test:server-and-tooling /);
      return 'server';
    }
    assert.equal(matrix.playwright, true);
    if (!matrix.shard) {
      assert.match(step.run, /turbo run test:focused .* -- --project=storybook$/);
      return 'storybook';
    }
    assert.equal(step.env.SHARD, '${{ matrix.shard }}');
    assert.match(step.run, /turbo run test:focused .* -- --project=client "--shard=\$SHARD"/);
    return matrix.shard;
  });
  assert.deepEqual(runs.sort(), ['1/2', '2/2', 'packages', 'server', 'storybook']);
  assert.deepEqual(testGraph(['chatto-frontend'], 'test:focused'), ['chatto-frontend']);
  const { scripts } = JSON.parse(
    readFileSync(path.join(root, 'apps/frontend/package.json'), 'utf8')
  );
  assert.equal(
    scripts['test:unit:run'],
    `${scripts['test:focused']} --project=client && pnpm run test:server-and-tooling && ${scripts['test:focused']} --project=storybook`
  );
  assert.equal(
    scripts['test:server-and-tooling'],
    'vitest --run --project=server && pnpm run test:performance-comparison && pnpm run test:e2e-sharding && pnpm run test:lint-rules'
  );
});

test('expanded unit task graph preserves previous coverage with exactly one owner', () => {
  const before = testGraph(['!./experimental/*']);
  for (const name of [
    'chatto-frontend',
    '@chatto/client',
    '@chatto/ci',
    ...suiteOwners.map(([name]) => name)
  ]) {
    assert.ok(before.includes(name), `Missing baseline unit suite: ${name}`);
  }
  const job = workflow.jobs['test-workspace-packages'];
  const step = job.steps.find((step) => step.name === 'Run workspace unit tests');
  const filters = [...step.run.matchAll(/--filter=([^\s'"\n]+)/g)].map((match) => match[1]);
  // The split frontend suite has one logical owner across the matrix.
  const graph = [
    ...testGraph(filters),
    ...testGraph(['chatto-frontend'], 'test:server-and-tooling')
  ];
  assert.deepEqual(
    [...graph].sort(),
    before.filter((name) => !suiteOwners.some(([suite]) => suite === name)).sort()
  );
  for (const [, jobName, , command] of suiteOwners) {
    assert.equal(
      workflow.jobs[jobName].steps.filter((step) => step.run === command && !step.if).length,
      1,
      `${jobName}: ${command}`
    );
  }
  // Dedicated Turbo commands retain dependency builds, but no dependency tests.
  for (const name of ['runling', '@chatto/runling-bot', 'whatto-chatto']) {
    assert.deepEqual(testGraph([name]), [name]);
  }
  const scenarios = [];
  const products = ['translatto', 'runling', 'botto', 'whatto', 'web'];
  for (let mask = 0; mask < 2 ** products.length; mask++) {
    scenarios.push(products.filter((_, bit) => mask & (1 << bit)));
  }
  // Use real path filters as well as every combination of owner selections.
  for (const file of [
    'apps/frontend/src/lib/Message.svelte',
    'ci/docker/image.ts',
    'docker/Dockerfile.goreleaser',
    'packages/unrelated/src/index.ts',
    'packages/translatto/src/index.ts',
    'packages/runling/src/index.ts',
    'examples/runling-bot/index.ts',
    'examples/botto/index.ts',
    'apps/whatto-chatto/src/routes/+page.svelte',
    'docs/adr/ADR-102.md',
    'packages/chatto-client/src/client.ts',
    'packages/api-types/src/index.ts',
    'proto/chatto/api/v1/message.proto',
    'pnpm-lock.yaml',
    'turbo.json',
    'mise.toml',
    '.github/actions/setup/action.yml',
    'packages/translatto/package.json',
    'README.md'
  ]) {
    for (const context of [pullRequest, push, releasePullRequest])
      scenarios.push(selected([file], context));
  }
  for (const groups of scenarios) {
    const expected = new Set(groups.includes('web') ? before : []);
    const actual = groups.includes('web') ? [...graph] : [];
    for (const [suite, owner, product] of suiteOwners) {
      if (groups.includes(product)) expected.add(suite);
      if (ownerRuns(owner, groups)) actual.push(suite);
    }
    assert.deepEqual([...new Set(actual)].sort(), [...expected].sort(), groups.join(','));
    assert.equal(actual.length, new Set(actual).size, `Duplicate tests: ${groups}`);
  }
});

test('extra product checks retain their previous selection and unit prerequisites remain', () => {
  const extras = [
    [
      'test-translatto-package',
      'translatto',
      [
        'mise x -- pnpm --filter @chatto/translatto check',
        'mise x -- pnpm --filter @chatto/translatto test:package'
      ]
    ],
    [
      'test-runling',
      'runling',
      [
        'mise check-runling',
        'mise test-runling-package',
        'mise x -- pnpm --filter runling test:server'
      ]
    ],
    ['test-botto', 'botto', ['mise x -- pnpm --filter @chatto/example-botto check']],
    [
      'check-whatto',
      'whatto',
      ['pnpm turbo run check --filter=whatto-chatto', 'pnpm turbo run build --filter=whatto-chatto']
    ]
  ];
  for (const [owner, product, commands] of extras) {
    for (const command of commands) {
      const step = workflow.jobs[owner].steps.find((step) => step.run === command);
      assert.equal(step?.if, `needs.changes.outputs.${product} == 'true'`, command);
    }
  }
  const artifact = workflow.jobs['test-translatto-package'].steps.find((step) =>
    step.uses?.startsWith('actions/upload-artifact@')
  );
  assert.equal(artifact.if, "needs.changes.outputs.translatto == 'true'");
  const clean = workflow.jobs['test-runling'].steps.find(
    (step) => step.name === 'Verify runtime build after clean'
  );
  assert.equal(clean.if, "needs.changes.outputs.runling == 'true'");
  assert.match(clean.run, /mise clean\s+mise x -- pnpm --filter runling build:runtime/);
  const prerequisite = workflow.jobs['test-botto'].steps.find(
    (step) => step.run === 'mise x -- pnpm --filter runling build:runtime'
  );
  assert.ok(prerequisite && !prerequisite.if);
});

test('stable workspace gate waits for all suite owners and rejects non-success', () => {
  const gate = workflow.jobs['test-workspace'];
  const owners = ['test-workspace-packages', ...new Set(suiteOwners.map(([, owner]) => owner))];
  assert.deepEqual([...gate.needs].sort(), ['changes', ...owners].sort());
  assert.match(gate.if, /always\(\).*needs.changes.outputs.web == 'true'/);
  const step = gate.steps.find((step) => step.name === 'Verify workspace test jobs');
  const success = {};
  for (const owner of owners) {
    const name = Object.keys(step.env).find(
      (key) => step.env[key] === `\${{ needs.${owner}.result }}`
    );
    assert.ok(name, owner);
    success[name] = 'success';
  }
  execFileSync('bash', ['-eu', '-c', step.run], { env: success });
  for (const name of Object.keys(success)) {
    for (const result of ['failure', 'cancelled', 'skipped']) {
      assert.throws(
        () =>
          execFileSync('bash', ['-eu', '-c', step.run], { env: { ...success, [name]: result } }),
        `${name}: ${result}`
      );
    }
  }
});
