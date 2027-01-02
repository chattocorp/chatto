import { basename } from 'node:path';
import { BaseSequencer, type TestSpecification } from 'vitest/node';

// Approximate seconds for client files over seven seconds on GitHub Actions
// (run 53304557684). These are scheduling hints, never a list of tests to run.
// Use the same weights on every runner, regardless of local Vitest cache state.
const seconds = new Map([
  // Adjusted for shorter layout, sheet and preview waits.
  ['MessageComposer.svelte.spec.ts', 48],
  ['RoomSidebar.svelte.spec.ts', 17],
  ['external-identity-settings.svelte.spec.ts', 17],
  ['MarkdownHtml.svelte.spec.ts', 15],
  ['AttachmentViewerModal.svelte.spec.ts', 13],
  ['LinkHover.svelte.spec.ts', 13],
  ['EntityLink.svelte.spec.ts', 11],
  ['VoiceCallPanel.svelte.spec.ts', 11],
  ['RoomList.svelte.spec.ts', 8],
  ['EventList.diagrams.svelte.spec.ts', 8]
]);

function weight(file: TestSpecification) {
  return seconds.get(basename(file.moduleId)) ?? 1;
}

/** Balance client shards by estimated work and start long files before short ones. */
export class ClientTestSequencer extends BaseSequencer {
  private get clientShard() {
    const { project, shard } = this.ctx.config;
    return project.length === 1 && project[0] === 'client' ? shard : undefined;
  }

  override async shard(files: TestSpecification[]) {
    const shard = this.clientShard;
    if (!shard) return super.shard(files);

    // Discovery order can differ between runners. Break ties by path so each
    // file has exactly one owner even if the runners enumerate files differently.
    const ordered = files.toSorted(
      (a, b) =>
        weight(b) - weight(a) || (a.moduleId < b.moduleId ? -1 : a.moduleId > b.moduleId ? 1 : 0)
    );
    const loads = Array<number>(shard.count).fill(0);
    return ordered.filter((file) => {
      const owner = loads.indexOf(Math.min(...loads));
      loads[owner] += weight(file);
      return owner + 1 === shard.index;
    });
  }

  override async sort(files: TestSpecification[]) {
    const ordered = await super.sort(files);
    // Keep Vitest's order for ties. A small file can still occupy a worker
    // for several seconds, for example when it samples animation frames.
    return this.clientShard ? ordered.sort((a, b) => weight(b) - weight(a)) : ordered;
  }
}
