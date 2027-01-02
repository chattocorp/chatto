import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { q } from '$lib/test-utils';
import SimulatedChattoWordmark from './SimulatedChattoWordmark.svelte';
import {
  ballisticDisplacement,
  BoundedLruCache,
  BoundedObjectPool,
  canvasPixelRatio,
  claimParticleHits,
  CONSTRUCTION_DURATION,
  constructionFrame,
  constructionLaserFrame,
  createProjectionRotation,
  createStarFieldParticles,
  createWordmarkParticles,
  cursorGravity,
  EXPLOSION_DURATION,
  EXPLOSION_PARTICLE_FORCE_THRESHOLD,
  exponentialSample,
  explosionFrame,
  explosionParticleUnavailableDuration,
  explosionParticleOpacity,
  GAME_UI_REVEAL_SHOTS,
  glyphFloatOffset,
  IMPACT_LASER_DURATION,
  impactLaserFrame,
  LASER_COOLDOWN,
  laserBeamOrigin,
  laserCooldownProgress,
  laserGunCost,
  laserJitter,
  laserPowerRadiusScale,
  laserPowerSmokeScale,
  laserPowerUpgradeCost,
  MAX_LASER_GUNS,
  MAX_LASER_POWER,
  nextCooldownHudTime,
  nextReadyLaserIndex,
  projectParticle,
  projectParticleWithRotation,
  quantizeSpriteFontSize,
  radialForce,
  rebuildParticleFrame,
  rebuildStitchFrame,
  rayExitDistance,
  smokeFrame
} from './simulatedChattoWordmark';
import { NARROW_TOUCH_QUERY } from '$lib/utils/inputMediaQueries';

describe('SimulatedChattoWordmark', () => {
  beforeEach(() => {
    localStorage.removeItem('chatto.simulated-wordmark-game.v1');
  });

  it('renders the particle wordmark in one accessible canvas control', async () => {
    const { container } = await render(SimulatedChattoWordmark);
    const wordmark = q(container, 'button[aria-label="Fire a ready laser at Chatto"]');
    const canvas = q(container, 'canvas[aria-hidden="true"]') as HTMLCanvasElement;

    await new Promise((resolve) => requestAnimationFrame(resolve));
    expect(wordmark).toBeTruthy();
    expect(canvas.width).toBeGreaterThan(1);
    expect(wordmark?.parentElement?.classList.contains('rounded-lg')).toBe(true);
    expect(wordmark?.parentElement?.classList.contains('select-none')).toBe(true);
    expect(canvas.classList.contains('rounded-lg')).toBe(true);
    expect(Array.from(canvas.getContext('2d')!.getImageData(1, 1, 1, 1).data.slice(0, 3))).toEqual([
      5, 7, 12
    ]);
    expect(container.querySelectorAll('.emoji-point')).toHaveLength(0);
    expect(container.querySelector('[data-game-ui-visible="false"]')).not.toBeNull();
    expect(container.querySelector('[role="list"]')?.getAttribute('aria-label')).toBe(
      '1 laser gun'
    );
    expect(container.querySelectorAll('[role="listitem"]')).toHaveLength(1);
    expect(container.querySelector('[role="listitem"]')?.getAttribute('aria-label')).toBe(
      'Laser 1, power 1, ready'
    );
    expect(
      container.querySelector('button[aria-label="Upgrade laser 1 to power level 2 for 16 points"]')
    ).not.toBeNull();
    expect(container.querySelector('output')?.getAttribute('aria-label')).toBe('0 points');
    expect(container.textContent).toContain('1/10');
  });

  it('changes mobile rendering detail without changing the clicker score', async () => {
    const originalMatchMedia = window.matchMedia.bind(window);
    const listeners = new Set<EventListenerOrEventListenerObject>();
    let narrow = true;
    const narrowQuery = {
      get matches() {
        return narrow;
      },
      media: NARROW_TOUCH_QUERY,
      addEventListener: (_type: string, listener: EventListenerOrEventListenerObject) => {
        listeners.add(listener);
      },
      removeEventListener: (_type: string, listener: EventListenerOrEventListenerObject) => {
        listeners.delete(listener);
      }
    } as MediaQueryList;
    const reducedMotion = {
      matches: true,
      media: '(prefers-reduced-motion: reduce)',
      addEventListener: vi.fn(),
      removeEventListener: vi.fn()
    } as unknown as MediaQueryList;
    const dispatchChange = () => {
      const event = new Event('change') as MediaQueryListEvent;
      for (const listener of listeners) {
        if (typeof listener === 'function') listener(event);
        else listener.handleEvent(event);
      }
    };
    vi.spyOn(window, 'matchMedia').mockImplementation((query) =>
      query === NARROW_TOUCH_QUERY
        ? narrowQuery
        : query === '(prefers-reduced-motion: reduce)'
          ? reducedMotion
          : originalMatchMedia(query)
    );
    vi.spyOn(window, 'devicePixelRatio', 'get').mockReturnValue(3);
    const drawImage = vi.spyOn(CanvasRenderingContext2D.prototype, 'drawImage');
    const clearRect = vi.spyOn(CanvasRenderingContext2D.prototype, 'clearRect');
    const host = document.createElement('div');
    host.style.width = '400px';
    host.style.height = '200px';
    document.body.append(host);
    const view = await render(SimulatedChattoWordmark, {
      target: host,
      props: { contained: true }
    });
    try {
      const canvas = q(view.container, 'canvas') as HTMLCanvasElement;
      canvas.style.width = '400px';
      canvas.style.height = '200px';
      await expect.poll(() => canvas.width).toBe(400);
      await expect.poll(() => drawImage.mock.calls.length).toBeGreaterThan(250);
      const mobileDraws = drawImage.mock.calls.length / clearRect.mock.calls.length;
      expect(mobileDraws).toBe(324);
      expect(canvas.width).toBe(400);

      const previousDrawImages = drawImage.mock.calls.length;
      const previousFrames = clearRect.mock.calls.length;
      narrow = false;
      dispatchChange();
      await expect.poll(() => clearRect.mock.calls.length).toBeGreaterThan(previousFrames);
      expect(canvas.width).toBe(600);
      const desktopDraws =
        (drawImage.mock.calls.length - previousDrawImages) /
        (clearRect.mock.calls.length - previousFrames);
      expect(desktopDraws).toBe(696);

      narrow = true;
      dispatchChange();
      await expect.poll(() => canvas.width).toBe(400);
      (
        q(view.container, 'button[aria-label="Fire a ready laser at Chatto"]') as HTMLButtonElement
      ).click();
      await expect
        .poll(() => view.container.querySelector('output')?.getAttribute('aria-label'))
        .toMatch(/^[1-9]\d* points$/);
    } finally {
      await view.unmount();
      host.remove();
      expect(listeners.size).toBe(0);
      vi.restoreAllMocks();
    }
  });

  it('fades in the game UI after four successful shots from the first laser', async () => {
    const { container } = await render(SimulatedChattoWordmark, {
      props: { initialPoints: 100, initialLaserPowers: [7, 3] }
    });
    const wordmark = q(
      container,
      'button[aria-label="Fire a ready laser at Chatto"]'
    ) as HTMLButtonElement;

    await new Promise((resolve) => requestAnimationFrame(resolve));
    expect(container.querySelector('[data-game-ui-visible="false"]')).not.toBeNull();
    let now = performance.now();
    const performanceNow = vi.spyOn(performance, 'now').mockImplementation(() => now);
    for (let shot = 1; shot <= GAME_UI_REVEAL_SHOTS; shot += 1) {
      wordmark.click();
      await expect
        .poll(() => container.querySelector(`[data-game-ui-visible="${shot === 4}"]`))
        .not.toBeNull();
      if (shot === 1) {
        const pointsAfterFirstShot = container.querySelector('output')?.getAttribute('aria-label');
        wordmark.click();
        expect(container.querySelector('output')?.getAttribute('aria-label')).toBe(
          pointsAfterFirstShot
        );
      }
      now += LASER_COOLDOWN + 1;
    }
    performanceNow.mockRestore();
    expect(
      container.querySelector('[role="listitem"][aria-label^="Laser 1, power 7"]')
    ).not.toBeNull();
  });

  it('scores a shot and puts its only laser on cooldown', async () => {
    const { container } = await render(SimulatedChattoWordmark);
    const wordmark = q(
      container,
      'button[aria-label="Fire a ready laser at Chatto"]'
    ) as HTMLButtonElement;

    await new Promise((resolve) => requestAnimationFrame(resolve));
    wordmark.click();

    expect(container.querySelector('output')?.getAttribute('aria-label')).toBe('0 points');

    await expect
      .poll(() => container.querySelector('output')?.getAttribute('aria-label'))
      .toMatch(/^[1-9]\d* points$/);
    expect(container.querySelector('[role="listitem"]')?.getAttribute('data-ready')).toBe('false');
    const scoreAfterFirstShot = container.querySelector('output')?.getAttribute('aria-label');

    wordmark.click();
    expect(container.querySelector('output')?.getAttribute('aria-label')).toBe(scoreAfterFirstShot);
  });

  it('does not score particles twice while their first explosion is active', async () => {
    const matchMedia = vi.spyOn(window, 'matchMedia').mockReturnValue({
      matches: true,
      media: '(prefers-reduced-motion: reduce)',
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn()
    });
    let now = performance.now();
    const performanceNow = vi.spyOn(performance, 'now').mockImplementation(() => now);

    try {
      const { container } = await render(SimulatedChattoWordmark, {
        props: { initialLaserPowers: [7, 7, 7] }
      });
      await new Promise((resolve) => requestAnimationFrame(resolve));
      const wordmark = q(
        container,
        'button[aria-label="Fire a ready laser at Chatto"]'
      ) as HTMLButtonElement;

      for (let shot = 0; shot < GAME_UI_REVEAL_SHOTS; shot += 1) {
        wordmark.click();
        now += LASER_COOLDOWN + 1;
      }
      await expect
        .poll(() => container.querySelector('[data-game-ui-visible="true"]'))
        .not.toBeNull();
      now += EXPLOSION_DURATION + 1;

      const scoreBeforeHit = container.querySelector('output')?.getAttribute('aria-label');
      wordmark.click();
      await expect
        .poll(() => container.querySelector('output')?.getAttribute('aria-label'))
        .not.toBe(scoreBeforeHit);
      const scoreAfterFirstHit = container.querySelector('output')?.getAttribute('aria-label');
      expect(scoreAfterFirstHit).not.toBe(scoreBeforeHit);

      wordmark.click();
      await new Promise((resolve) => requestAnimationFrame(resolve));
      expect(container.querySelector('output')?.getAttribute('aria-label')).toBe(
        scoreAfterFirstHit
      );
    } finally {
      performanceNow.mockRestore();
      matchMedia.mockRestore();
    }
  });

  it('fires the final allowed laser without interrupting canvas rendering', async () => {
    const { container } = await render(SimulatedChattoWordmark, {
      props: { initialLaserPowers: Array.from({ length: MAX_LASER_GUNS }, () => 1) }
    });
    const wordmark = q(
      container,
      'button[aria-label="Fire a ready laser at Chatto"]'
    ) as HTMLButtonElement;

    await new Promise((resolve) => requestAnimationFrame(resolve));
    let now = performance.now();
    const performanceNow = vi.spyOn(performance, 'now').mockImplementation(() => now);
    for (let shot = 0; shot < GAME_UI_REVEAL_SHOTS; shot += 1) {
      wordmark.click();
      if (shot < GAME_UI_REVEAL_SHOTS - 1) now += LASER_COOLDOWN + 1;
    }
    for (let laser = 1; laser < MAX_LASER_GUNS; laser += 1) wordmark.click();

    await expect
      .poll(() =>
        container
          .querySelector(`[aria-label^="Laser ${MAX_LASER_GUNS}, power 1"]`)
          ?.getAttribute('data-ready')
      )
      .toBe('false');
    await new Promise((resolve) => requestAnimationFrame(resolve));
    performanceNow.mockRestore();
  });

  it('starts a fresh game when reopened', async () => {
    const first = await render(SimulatedChattoWordmark);
    const wordmark = q(
      first.container,
      'button[aria-label="Fire a ready laser at Chatto"]'
    ) as HTMLButtonElement;

    await new Promise((resolve) => requestAnimationFrame(resolve));
    wordmark.click();
    await expect
      .poll(() => first.container.querySelector('output')?.getAttribute('aria-label'))
      .toMatch(/^[1-9]\d* points$/);
    await first.unmount();

    const second = await render(SimulatedChattoWordmark);
    expect(second.container.querySelector('output')?.getAttribute('aria-label')).toBe('0 points');
    expect(second.container.querySelectorAll('[role="listitem"]')).toHaveLength(1);
    expect(
      second.container.querySelector('[role="listitem"][aria-label="Laser 1, power 1, ready"]')
    ).not.toBeNull();
  });

  it('offers and applies an individual upgrade beneath each laser', async () => {
    const { container } = await render(SimulatedChattoWordmark, {
      props: { initialPoints: 100, initialLaserPowers: [1, 3] }
    });

    await expect.poll(() => container.querySelectorAll('[role="listitem"]').length).toBe(2);
    expect(container.querySelector('[role="list"]')?.getAttribute('aria-label')).toBe(
      '2 laser guns'
    );
    const upgrade = q(
      container,
      'button[aria-label="Upgrade laser 2 to power level 4 for 38 points"]'
    ) as HTMLButtonElement;
    upgrade.click();

    await expect
      .poll(() => container.querySelector('[role="listitem"][aria-label^="Laser 2, power 4"]'))
      .not.toBeNull();
    expect(
      container.querySelector('[role="listitem"][aria-label="Laser 1, power 1, ready"]')
    ).not.toBeNull();
    expect(
      container.querySelector('button[aria-label="Upgrade laser 2 to power level 5 for 60 points"]')
    ).not.toBeNull();
    expect(container.querySelector('output')?.getAttribute('aria-label')).toBe('62 points');
  });

  it('caps each laser at the highest effective power', async () => {
    const { container } = await render(SimulatedChattoWordmark, {
      props: { initialPoints: 100_000, initialLaserPowers: [MAX_LASER_POWER + 10] }
    });

    await expect
      .poll(() =>
        container.querySelector(
          `button[aria-label="Laser 1 has reached maximum power ${MAX_LASER_POWER}"]`
        )
      )
      .not.toBeNull();
    const upgrade = q(
      container,
      `button[aria-label="Laser 1 has reached maximum power ${MAX_LASER_POWER}"]`
    ) as HTMLButtonElement;

    expect(upgrade.disabled).toBe(true);
    expect(upgrade.textContent).toContain(`${MAX_LASER_POWER}/${MAX_LASER_POWER}`);
    expect(container.querySelector('[role="listitem"]')?.getAttribute('aria-label')).toBe(
      `Laser 1, power ${MAX_LASER_POWER}, ready`
    );
  });

  it('fires every laser and completes the game when the tenth gun is bought', async () => {
    const finalLaserCost = laserGunCost(MAX_LASER_GUNS - 1);
    const { container } = await render(SimulatedChattoWordmark, {
      props: {
        initialPoints: finalLaserCost,
        initialLaserPowers: Array.from({ length: MAX_LASER_GUNS - 1 }, () => 1)
      }
    });

    await new Promise((resolve) => requestAnimationFrame(resolve));
    const wordmark = q(
      container,
      'button[aria-label="Fire a ready laser at Chatto"]'
    ) as HTMLButtonElement;
    wordmark.click();
    await expect
      .poll(() => container.querySelector('output')?.getAttribute('aria-label'))
      .not.toBe(`${finalLaserCost} points`);
    const availablePoints = Number.parseInt(
      container.querySelector('output')?.getAttribute('aria-label') ?? '0'
    );
    const earnedScore = availablePoints - finalLaserCost;
    const finalScore = earnedScore + createWordmarkParticles().length;
    const buyFinalLaser = q(
      container,
      `button[aria-label="Buy laser gun ${MAX_LASER_GUNS} for ${finalLaserCost} points"]`
    ) as HTMLButtonElement;
    buyFinalLaser.click();

    await expect.poll(() => container.querySelector('[data-game-completed="true"]')).not.toBeNull();
    expect(container.querySelectorAll('[role="listitem"]')).toHaveLength(MAX_LASER_GUNS);
    expect(
      Array.from(container.querySelectorAll('[role="listitem"]')).every(
        (laser) => laser.getAttribute('data-ready') === 'false'
      )
    ).toBe(true);
    await expect
      .poll(() =>
        container
          .querySelector('button[disabled][aria-label^="Chatto rebuilt. Final score:"]')
          ?.getAttribute('aria-label')
      )
      .toBe(`Chatto rebuilt. Final score: ${finalScore} points`);
  });

  it('shows the final score immediately when reduced motion is active', async () => {
    const matchMedia = vi.spyOn(window, 'matchMedia').mockReturnValue({
      matches: true,
      media: '(prefers-reduced-motion: reduce)',
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn()
    });
    const finalLaserCost = laserGunCost(MAX_LASER_GUNS - 1);

    try {
      const { container } = await render(SimulatedChattoWordmark, {
        props: {
          initialPoints: finalLaserCost,
          initialLaserPowers: Array.from({ length: MAX_LASER_GUNS - 1 }, () => 1)
        }
      });
      await new Promise((resolve) => requestAnimationFrame(resolve));
      const buyFinalLaser = q(
        container,
        `button[aria-label="Buy laser gun ${MAX_LASER_GUNS} for ${finalLaserCost} points"]`
      ) as HTMLButtonElement;
      buyFinalLaser.click();

      await expect
        .poll(() => container.querySelector('[role="status"]')?.textContent)
        .toContain('Chatto rebuilt. Final score: 600 points');
    } finally {
      matchMedia.mockRestore();
    }
  });

  it('ignores previously saved game state', async () => {
    localStorage.setItem(
      'chatto.simulated-wordmark-game.v1',
      JSON.stringify({ points: 143, power: 6, guns: 3 })
    );
    const { container } = await render(SimulatedChattoWordmark);

    await expect.poll(() => container.querySelectorAll('[role="listitem"]').length).toBe(1);
    expect(
      container.querySelector('[role="listitem"][aria-label="Laser 1, power 1, ready"]')
    ).not.toBeNull();
    expect(container.querySelector('output')?.getAttribute('aria-label')).toBe('0 points');
  });

  it('prices laser progression and tracks independent cooldowns', () => {
    expect(LASER_COOLDOWN).toBe(1500);
    expect(MAX_LASER_GUNS).toBe(10);
    expect(MAX_LASER_POWER).toBe(17);
    expect(laserGunCost(1)).toBe(48);
    expect(laserGunCost(2)).toBeGreaterThan(laserGunCost(1));
    expect(laserGunCost(10)).toBeGreaterThan(laserGunCost(9));
    expect(laserPowerUpgradeCost(1)).toBe(16);
    expect(laserPowerUpgradeCost(3)).toBeGreaterThan(laserPowerUpgradeCost(2));
    expect(laserPowerRadiusScale(1)).toBe(0.035);
    expect(laserPowerRadiusScale(2)).toBeGreaterThan(laserPowerRadiusScale(1));
    expect(laserPowerSmokeScale(1)).toBe(0.42);
    expect(laserPowerSmokeScale(6)).toBeGreaterThan(laserPowerSmokeScale(1));
    expect(nextReadyLaserIndex([2000, 900, 3000], 1000)).toBe(1);
    expect(nextReadyLaserIndex([2000, 3000], 1000)).toBe(-1);
    expect(laserCooldownProgress(1000, 2500)).toBe(0);
    expect(laserCooldownProgress(1750, 2500)).toBe(0.5);
    expect(laserCooldownProgress(2500, 2500)).toBe(1);
    expect(nextCooldownHudTime(1400, 1449, [{ readyAt: 1500 }])).toBe(1400);
    expect(nextCooldownHudTime(1400, 1450, [{ readyAt: 1500 }])).toBe(1450);
    expect(nextCooldownHudTime(1490, 1500, [{ readyAt: 1500 }])).toBe(1500);
    const origins = Array.from({ length: MAX_LASER_GUNS }, (_, index) =>
      laserBeamOrigin(index, 800, 400)
    );
    expect(origins).toHaveLength(MAX_LASER_GUNS);
    expect(new Set(origins.map(({ x, y }) => `${x},${y}`)).size).toBe(MAX_LASER_GUNS);
    expect(origins.every(({ x, y }) => x === 0 || x === 800 || y === 0 || y === 400)).toBe(true);
  });

  it('claims only particles that are present when a laser hits', () => {
    const particleAvailableAt = new Float64Array(4);
    const forces = [1, 0.5, 0, EXPLOSION_PARTICLE_FORCE_THRESHOLD];
    const unavailableDurations = [1000, 1500, 2000, 2500];

    expect(claimParticleHits(forces, particleAvailableAt, 100, unavailableDurations)).toEqual([
      true,
      true,
      false,
      true
    ]);
    expect(claimParticleHits(forces, particleAvailableAt, 101, unavailableDurations)).toEqual([
      false,
      false,
      false,
      false
    ]);
    expect(claimParticleHits([0, 0, 1, 0], particleAvailableAt, 101, unavailableDurations)).toEqual(
      [false, false, true, false]
    );
    expect(
      claimParticleHits(forces, particleAvailableAt, 100 + 2500, unavailableDurations)
    ).toEqual([true, true, false, true]);
    expect(explosionParticleUnavailableDuration(0, 0)).toBeLessThan(
      explosionParticleUnavailableDuration(1, 1)
    );
  });

  it('builds four depth layers for the rounded glyphs', () => {
    const particles = createWordmarkParticles();

    expect(particles).toHaveLength(600);
    expect(particles.filter((particle) => particle.z === 0)).toHaveLength(150);
    expect(new Set(particles.map((particle) => particle.glyph))).toEqual(
      new Set([0, 1, 2, 3, 4, 5])
    );
    expect(Math.min(...particles.map((particle) => particle.burstDistance))).toBe(180);
    expect(Math.max(...particles.map((particle) => particle.burstDistance))).toBe(300);
  });

  it('builds deterministic depth-sorted emoji space dust', () => {
    const stars = createStarFieldParticles();

    expect(stars).toHaveLength(96);
    expect(stars).toEqual(createStarFieldParticles());
    expect(stars.every((star) => star.x >= 0 && star.x <= 1)).toBe(true);
    expect(stars.every((star) => star.y >= 0 && star.y <= 1)).toBe(true);
    expect(stars.every((star, index) => index === 0 || stars[index - 1].depth <= star.depth)).toBe(
      true
    );
    expect(new Set(stars.map((star) => star.emoji))).toEqual(new Set(['✨', '⭐', '🌟']));
  });

  it('floats whole characters in a staggered wave during construction', () => {
    const elapsed = 500;

    expect(glyphFloatOffset(0, 0)).toBe(0);
    expect(glyphFloatOffset(elapsed, 0)).not.toBe(0);
    expect(glyphFloatOffset(elapsed, 0)).not.toBeCloseTo(glyphFloatOffset(elapsed, 1));
    expect(glyphFloatOffset(elapsed, 0, true)).toBe(0);
  });

  it('constructs rows from bottom to top with horizontal laser sweeps', () => {
    const bottomLeft = constructionFrame(160, { row: 6, layer: 0, x: 0.04 });
    const bottomRight = constructionFrame(160, { row: 6, layer: 0, x: 0.96 });
    const topLeft = constructionFrame(160, { row: 0, layer: 0, x: 0.04 });

    expect(bottomLeft.opacity).toBeGreaterThan(0);
    expect(bottomRight.opacity).toBe(0);
    expect(topLeft.opacity).toBe(0);
    expect(constructionLaserFrame(100, 6)?.progress).toBeGreaterThan(0);
    expect(constructionLaserFrame(100, 0)).toBeNull();
    expect(constructionFrame(CONSTRUCTION_DURATION, { row: 0, layer: 3, x: 0.96 })).toEqual({
      opacity: 1,
      scale: 1,
      glow: 0
    });
  });

  it('caps the large drawing surface backing resolution', () => {
    expect(canvasPixelRatio(1)).toBe(1);
    expect(canvasPixelRatio(2)).toBe(1.5);
    expect(canvasPixelRatio(3)).toBe(1.5);
  });

  it('bounds generated sprite resources and quantizes their font sizes', () => {
    const cache = new BoundedLruCache<number>(2);
    cache.set('first', 1);
    cache.set('second', 2);
    expect(cache.get('first')).toBe(1);
    cache.set('third', 3);

    expect(cache.size).toBe(2);
    expect(cache.get('second')).toBeUndefined();
    expect(cache.get('first')).toBe(1);
    expect(cache.get('third')).toBe(3);
    expect(quantizeSpriteFontSize(20.24)).toBe(20);
    expect(quantizeSpriteFontSize(20.26)).toBe(20.5);
    expect(quantizeSpriteFontSize(20.26, 4)).toBe(20);
  });

  it('bounds sprite bitmap weight even when entries have different sizes', () => {
    const cache = new BoundedLruCache<{ pixels: number }>(3, 16, ({ pixels }) => pixels * 4);
    cache.set('small', { pixels: 1 });
    cache.set('medium', { pixels: 2 });
    expect(cache.weight).toBe(12);
    cache.set('small', { pixels: 1 });
    expect(cache.weight).toBe(12);
    cache.set('large', { pixels: 2 });
    expect(cache.get('medium')).toBeUndefined();
    expect(cache.weight).toBe(12);
    cache.set('oversized', { pixels: 5 });
    expect(cache.get('oversized')).toBeUndefined();
    expect(cache.weight).toBe(12);
    cache.clear();
    expect(cache.weight).toBe(0);
  });

  it('reuses released rendering records and bounds the free pool', () => {
    const create = vi.fn(() => ({ value: 0 }));
    const pool = new BoundedObjectPool(1, create);
    const first = pool.acquire();
    first.value = 7;
    pool.release(first);
    expect(pool.acquire()).toBe(first);
    expect(create).toHaveBeenCalledTimes(1);
    const second = pool.acquire();
    pool.release(first);
    pool.release(second);
    expect(pool.size).toBe(1);
    pool.clear();
    expect(pool.size).toBe(0);
  });

  it('projects depth and Y rotation into screen coordinates', () => {
    const particle = createWordmarkParticles()[0];
    const flat = projectParticle(particle, 672, 134.4, 0, 0);
    const turned = projectParticle(particle, 672, 134.4, 0, 24);
    const cachedRotation = projectParticleWithRotation(
      particle,
      672,
      134.4,
      createProjectionRotation(0, 24)
    );

    expect(flat.x).not.toBe(turned.x);
    expect(flat.depth).not.toBe(turned.depth);
    expect(cachedRotation).toEqual(turned);
  });

  it('resets reusable projection and animation frames between particles', () => {
    const particle = createWordmarkParticles()[0];
    const projected = { x: 0, y: 0, depth: 0, scale: 1 };
    expect(
      projectParticleWithRotation(particle, 672, 134.4, createProjectionRotation(0, 0), projected)
    ).toBe(projected);
    expect(projected).toEqual(projectParticle(particle, 672, 134.4, 0, 0));

    const frame = { opacity: 0, scale: 0, glow: 0 };
    expect(constructionFrame(CONSTRUCTION_DURATION / 2, particle, frame)).toBe(frame);
    expect(constructionFrame(CONSTRUCTION_DURATION, particle, frame)).toEqual({
      opacity: 1,
      scale: 1,
      glow: 0
    });
    expect(rebuildParticleFrame(0.8, 0, 0, frame)).toBe(frame);
    expect(rebuildParticleFrame(0, 0, 0, frame)).toEqual({ opacity: 0, scale: 0.18, glow: 0 });

    const explosion = { offset: 0, rotation: 0, scaleDelta: 0, opacity: 1 };
    expect(explosionFrame(0.2, explosion)).toBe(explosion);
    expect(explosionFrame(1, explosion)).toEqual({
      offset: 0,
      rotation: 0,
      scaleDelta: 0,
      opacity: 1
    });
  });

  it('constrains explosion force to the local click radius', () => {
    expect(radialForce(0, 100)).toBe(1);
    expect(radialForce(50, 100)).toBe(0.25);
    expect(radialForce(100, 100)).toBe(0);
    expect(radialForce(500, 100)).toBe(0);
  });

  it('draws only nearby particles subtly toward the cursor', () => {
    const near = cursorGravity(5, 80);
    const far = cursorGravity(80, 80);

    expect(near.pull).toBeGreaterThan(0);
    expect(near.pull).toBeLessThanOrEqual(8);
    expect(far).toEqual({ pull: 0 });
  });

  it('scatters particles away before rebuilding them with lasers', () => {
    expect(EXPLOSION_DURATION).toBe(3000);
    expect(explosionFrame(0.1).offset).toBeCloseTo(0.1 / 0.42);
    expect(explosionFrame(0.42)).toEqual({
      offset: 1,
      rotation: 1,
      scaleDelta: -0.18,
      opacity: 0
    });
    expect(explosionFrame(0.58)).toEqual({
      offset: 0,
      rotation: 0,
      scaleDelta: 0,
      opacity: 0
    });
    expect(rebuildParticleFrame(0.4, 0, 0).opacity).toBe(0);
    expect(rebuildParticleFrame(0.7, 0, 0).opacity).toBe(1);
    expect(rebuildStitchFrame(0.44, 0, 0)?.progress).toBeGreaterThan(0);
    expect(rebuildParticleFrame(0.44, 0, 0).opacity).toBe(0);
    expect(rebuildStitchFrame(0.44, 1, 1)).toBeNull();
    expect(explosionFrame(1)).toEqual({
      offset: 0,
      rotation: 0,
      scaleDelta: 0,
      opacity: 1
    });
  });

  it('keeps exploded particles hidden until their laser rebuild reaches them', () => {
    expect(explosionParticleOpacity(EXPLOSION_PARTICLE_FORCE_THRESHOLD, 0)).toBe(0);
    expect(explosionParticleOpacity(0.5, 0.25)).toBe(0.25);
    expect(explosionParticleOpacity(EXPLOSION_PARTICLE_FORCE_THRESHOLD / 2, 0)).toBe(1);
  });

  it('applies constant gravity only throughout an exploded particle flight', () => {
    const initialVelocity = -200;
    const gravity = 320;
    const step = 0.2;
    const positions = [0, 1, 2, 3].map((index) =>
      ballisticDisplacement(initialVelocity, gravity, index * step)
    );
    const velocities = positions
      .slice(1)
      .map((position, index) => (position - positions[index]) / step);

    expect(velocities[1] - velocities[0]).toBeCloseTo(gravity * step);
    expect(velocities[2] - velocities[1]).toBeCloseTo(gravity * step);
    expect(ballisticDisplacement(50, 0, 0.5)).toBe(25);
    expect(ballisticDisplacement(50, gravity, -1)).toBe(0);
  });

  it('sends strong explosion rays beyond the drawing surface with jittered rebuilds', () => {
    expect(rayExitDistance(50, 50, 1, 0, 100, 100)).toBe(50);
    expect(rayExitDistance(50, 50, 0, -1, 100, 100)).toBe(50);
    expect(laserJitter(0, 3)).toEqual({
      progressOffset: 0,
      x: 0,
      y: 0,
      intensity: expect.any(Number)
    });
    expect(Math.abs(laserJitter(0.5, 3).x)).toBeGreaterThan(0);
    expect(laserJitter(0.5, 3).progressOffset).not.toBe(0);
    expect(laserJitter(1, 3).x).toBeCloseTo(0);
    expect(exponentialSample(0)).toBe(0);
    expect(exponentialSample(0.9)).toBeGreaterThan(exponentialSample(0.5));
  });

  it('accelerates impact lasers before releasing fading cloud smoke', () => {
    const earlyLaser = impactLaserFrame(IMPACT_LASER_DURATION * 0.25);
    const lateLaser = impactLaserFrame(IMPACT_LASER_DURATION * 0.75);

    expect(earlyLaser?.headProgress).toBeCloseTo(0.0625);
    expect(lateLaser?.headProgress).toBeCloseTo(0.5625);
    expect(impactLaserFrame(IMPACT_LASER_DURATION)).toBeNull();
    expect(smokeFrame(0, 50)).toBeNull();
    expect(smokeFrame(200, 50)?.opacity).toBeGreaterThan(0.5);
    expect(smokeFrame(850, 0)?.opacity).toBeLessThan(0.1);
  });
});

it.each([60, 120, 144])('keeps idle drawing at 30 FPS on a %i Hz display', async (refreshRate) => {
  let nextFrame: FrameRequestCallback | undefined;
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
    nextFrame = callback;
    return 1;
  });
  vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});
  const clearRect = vi.spyOn(CanvasRenderingContext2D.prototype, 'clearRect');
  const view = await render(SimulatedChattoWordmark);
  try {
    const start = performance.now() + CONSTRUCTION_DURATION + 100;
    nextFrame!(start);
    clearRect.mockClear();
    for (let index = 1; index <= refreshRate; index += 1) {
      // Browser timestamps can arrive just before a nominal frame boundary.
      const callback = nextFrame!;
      nextFrame = undefined;
      callback(start + (index * 1000) / refreshRate - 0.2);
      expect(nextFrame).toBeDefined();
    }
    expect(clearRect).toHaveBeenCalledTimes(30);
  } finally {
    await view.unmount();
    vi.restoreAllMocks();
  }
});

it('cancels wordmark frames when hidden or detached and resumes only when visible', async () => {
  let intersect!: IntersectionObserverCallback;
  const frames = new Map<number, FrameRequestCallback>();
  let nextFrame = 0;
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
    frames.set(++nextFrame, callback);
    return nextFrame;
  });
  vi.spyOn(window, 'cancelAnimationFrame').mockImplementation((id) => {
    frames.delete(id);
  });
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      constructor(callback: IntersectionObserverCallback) {
        intersect = callback;
      }
      observe() {}
      disconnect() {}
    }
  );
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    }
  );
  const view = await render(SimulatedChattoWordmark);
  let mounted = true;
  try {
    const intersection = (visible: boolean) =>
      intersect(
        [{ isIntersecting: visible } as IntersectionObserverEntry],
        {} as IntersectionObserver
      );
    expect(frames.size).toBe(1);
    intersection(false);
    expect(frames.size).toBe(0);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(frames.size).toBe(0);
    intersection(true);
    expect(frames.size).toBe(1);
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(frames.size).toBe(0);
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(frames.size).toBe(1);
    await view.unmount();
    mounted = false;
    expect(frames.size).toBe(0);
    intersection(true);
    expect(frames.size).toBe(0);
  } finally {
    if (mounted) await view.unmount();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  }
});
