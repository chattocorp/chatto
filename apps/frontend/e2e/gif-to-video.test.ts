import { readFileSync } from 'node:fs';
import { expect } from '@playwright/test';
import { test } from './setup';
import { TIMEOUTS } from './constants';
import { createAndLoginTestUser } from './fixtures/testUser';
import { withServerUser } from './fixtures/serverUser';
import { MessageComponent } from './pages/MessageComponent';

// Video processing (ffmpeg transcode) can take up to 60s for small test files on CI.
const VIDEO_PROCESSING_TIMEOUT = 60_000;

// The two frames alternate between red and blue on a transparent background.
function apngUpload(mimeType: string) {
  return {
    name: mimeType === 'image/png' ? 'loop.png' : 'loop.apng',
    mimeType,
    buffer: readFileSync('e2e/fixtures/test-animation.apng')
  };
}

test.describe('animated image to video conversion @ffmpeg', () => {
  test.use({ serverOptions: { env: { CHATTO_VIDEO_ENABLED: 'true' } } });
  test.setTimeout(120_000);

  test('animated GIF is converted to looping video player', async ({
    page,
    chatPage,
    roomPage,
    browser,
    serverURL
  }) => {
    const consoleErrors: string[] = [];
    const pageErrors: string[] = [];
    page.on('console', (msg) => {
      if (msg.type() === 'error') consoleErrors.push(msg.text());
    });
    page.on('pageerror', (err) => pageErrors.push(err.message));

    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    // Set up a second user who will observe the real-time processing event.
    await withServerUser(browser!, serverURL, async ({ page: page2, chatPage: chatPage2 }) => {
      await chatPage2.enterRoom('general');

      // Upload an animated GIF (2 frames, 64x64px)
      await roomPage.fileInput.setInputFiles('e2e/fixtures/test-animation.gif');

      // GIF preview appears as an <img> tag (browser renders it as an image)
      await expect(roomPage.attachmentPreview).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Send the message
      await roomPage.messageInput.press('Control+Enter');

      // Wait for preview to clear (message sent)
      await expect(roomPage.attachmentPreview).not.toBeVisible({
        timeout: TIMEOUTS.COMPLEX_OPERATION
      });

      // The backend detects the animated GIF and routes it through video processing.
      // On fast machines, processing may complete before the subscription delivers
      // the initial event, so the processing indicator may never be visible.
      // Use data-autoloop attribute which is always set on converted GIF videos.
      const gifVideo = page.locator('video[data-autoloop]');
      const failedIndicator = page.getByText('Video processing failed');

      // Wait for either the completed video or a failure message.
      await expect(gifVideo.or(failedIndicator)).toBeVisible({
        timeout: VIDEO_PROCESSING_TIMEOUT
      });

      // If processing failed, surface the error details.
      if (await failedIndicator.isVisible()) {
        const errorDetail = await page.locator('.text-muted\\/70').textContent();
        throw new Error(`Video processing failed: ${errorDetail}`);
      }

      // Verify the video element has correct autoplay/loop attributes.
      await expect(gifVideo).toHaveAttribute('autoplay', '');
      await expect(gifVideo).toHaveAttribute('loop', '');

      // No Vidstack player or controls should be rendered for converted GIFs.
      await expect(roomPage.mediaPlayer).not.toBeVisible({ timeout: TIMEOUTS.UI_FAST });

      const gifMessageLocator = page.locator('[role="article"]').filter({ has: gifVideo });
      const gifMessage = new MessageComponent(page, gifMessageLocator);
      await gifVideo.evaluate(async (video) => {
        video.dataset.reactionPlaybackMarker = 'preserve-me';
        await video.play();
      });
      await expect(gifVideo).not.toHaveJSProperty('paused', true);

      await gifMessage.reactViaToolbar('👍');
      await gifMessage.expectReaction('👍', 1);
      await expect(gifVideo).toHaveAttribute('data-reaction-playback-marker', 'preserve-me');
      await expect(gifVideo).not.toHaveJSProperty('paused', true);

      await gifMessage.toggleReaction('👍');
      await gifMessage.expectNoReaction('👍');
      await expect(gifVideo).toHaveAttribute('data-reaction-playback-marker', 'preserve-me');
      await expect(gifVideo).not.toHaveJSProperty('paused', true);

      // User 2: Should also see the converted video via real-time subscription.
      const gifVideo2 = page2.locator('video[data-autoloop]');
      await expect(gifVideo2).toBeVisible({ timeout: VIDEO_PROCESSING_TIMEOUT });

      // Filter for critical errors
      const criticalErrors = [
        ...consoleErrors.filter(
          (e) =>
            e.includes('lifecycle_outside_component') ||
            e.includes('Cannot read properties of undefined')
        ),
        ...pageErrors.filter(
          (e) =>
            e.includes('lifecycle_outside_component') ||
            e.includes('Cannot read properties of undefined')
        )
      ];
      expect(criticalErrors).toEqual([]);
    });
  });

  for (const mimeType of ['image/png', 'image/apng']) {
    test(`APNG uploaded as ${mimeType} plays as MP4 in the timeline and viewer`, async ({
      page,
      chatPage,
      roomPage
    }) => {
      const errors: string[] = [];
      page.on('pageerror', (error) => errors.push(error.message));
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await roomPage.fileInput.setInputFiles(apngUpload(mimeType));
      await expect(roomPage.attachmentPreview).toBeVisible();
      await roomPage.messageInput.press('Control+Enter');
      const video = page.locator('video[data-autoloop]');
      await expect(video).toBeVisible({ timeout: VIDEO_PROCESSING_TIMEOUT });
      await expect(video).toHaveJSProperty('paused', false);
      await expect(video).toHaveJSProperty('loop', true);
      await expect(video.locator('source')).toHaveAttribute('type', 'video/mp4');
      await video.click();
      const viewer = page.getByRole('dialog').locator('video[data-autoloop]');
      await expect(viewer).toBeVisible();
      await expect(viewer).toHaveJSProperty('paused', false);
      await expect(viewer).toHaveJSProperty('loop', true);
      expect(errors).toEqual([]);
    });
  }

  test('shows the default PNG in the timeline and viewer when APNG conversion fails', async ({
    page,
    chatPage,
    roomPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    const file = apngUpload('image/png');
    // Keep the frame count and default PNG, but omit the animation frames.
    // Each chunk starts with a four-byte length before its type.
    const { buffer } = file;
    file.buffer = Buffer.concat([
      buffer.subarray(0, buffer.indexOf('fcTL') - 4),
      buffer.subarray(buffer.indexOf('IDAT') - 4, buffer.lastIndexOf('fcTL') - 4),
      buffer.subarray(buffer.indexOf('IEND') - 4)
    ]);
    await roomPage.fileInput.setInputFiles(file);
    await expect(roomPage.attachmentPreview).toBeVisible();
    await roomPage.messageInput.press('Control+Enter');
    const image = roomPage.attachmentImage;
    await expect(image).toHaveJSProperty('naturalWidth', 256, {
      timeout: VIDEO_PROCESSING_TIMEOUT
    });
    await image.click();
    await expect(page.getByRole('dialog').getByAltText(file.name)).toHaveJSProperty(
      'naturalWidth',
      256
    );
  });

  for (const format of ['gif', 'png']) {
    test(`static ${format} stays an image`, async ({ page, chatPage, roomPage }) => {
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      const file =
        format === 'gif'
          ? 'e2e/fixtures/test-static.gif'
          : {
              name: 'still.png',
              mimeType: 'image/png',
              buffer: await page.screenshot({ clip: { x: 0, y: 0, width: 16, height: 16 } })
            };
      await roomPage.fileInput.setInputFiles(file);
      await expect(roomPage.attachmentPreview).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Send the message
      await roomPage.messageInput.press('Control+Enter');
      await expect(roomPage.attachmentPreview).not.toBeVisible({
        timeout: TIMEOUTS.COMPLEX_OPERATION
      });

      // The posted message should show an image, not a video player.
      await expect(roomPage.attachmentImage).toBeVisible({ timeout: TIMEOUTS.COMPLEX_OPERATION });

      await expect(page.locator('video[data-autoloop]')).toHaveCount(0);
      await expect(roomPage.mediaPlayer).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    });
  }
});

test.describe('APNG without video processing', () => {
  test.use({ serverOptions: { env: { CHATTO_VIDEO_ENABLED: 'false' } } });
  for (const mimeType of ['image/png', 'image/apng']) {
    test(`serves the original ${mimeType} animation in the timeline and viewer`, async ({
      page,
      chatPage,
      roomPage
    }) => {
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      const file = apngUpload(mimeType);
      await roomPage.fileInput.setInputFiles(file);
      await expect(roomPage.attachmentPreview).toBeVisible();
      const preview = (size: string) =>
        page.waitForResponse(
          (response) =>
            response.url().includes('/image/' + size + '/contain') &&
            response.headers()['content-type'] === 'image/apng'
        );
      const timeline = preview('960x400');
      await roomPage.messageInput.press('Control+Enter');
      expect(await (await timeline).body()).toEqual(file.buffer);
      const viewer = preview('2048x2048');
      await roomPage.attachmentImage.click();
      expect(await (await viewer).body()).toEqual(file.buffer);
      await expect(page.getByRole('dialog').getByAltText(file.name)).toBeVisible();
    });
  }
});
