import { access, cp, mkdir, rm } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

// Usage: node scripts/prepare.mjs <ios|android>
const platform = process.argv[2];
if (platform !== 'ios' && platform !== 'android') {
  throw new Error('Usage: prepare.mjs <ios|android>');
}

const iconSource = fileURLToPath(
  new URL('../../frontend/src/lib/assets/chatto-icon-maskable.png', import.meta.url)
);
// The flat background of the shared maskable artwork.
const iconBackground = '#c9a7d8';

/** App Store icons must have no alpha channel, even when every pixel is opaque. */
async function generateIOSIcon() {
  const destination = fileURLToPath(
    new URL('../ios/App/App/Assets.xcassets/AppIcon.appiconset/AppIcon-512@2x.png', import.meta.url)
  );
  await sharp(iconSource)
    .resize(1024, 1024)
    .flatten({ background: '#c5a4d4' })
    .removeAlpha()
    .png()
    .toFile(destination);
  const icon = await sharp(destination).metadata();
  if (icon.width !== 1024 || icon.height !== 1024 || icon.hasAlpha) {
    throw new Error('The iOS app icon must be 1024x1024 with no alpha channel.');
  }
}

/**
 * Android launchers mask an adaptive icon to a shape that shows about the
 * central 66% of its 108dp layers. Scale the artwork down so the whole cube
 * stays visible, and fill the margin with the artwork's background colour.
 * Android 7 uses the square and round legacy icons.
 */
async function generateAndroidIcons() {
  const densities = { mdpi: 1, hdpi: 1.5, xhdpi: 2, xxhdpi: 3, xxxhdpi: 4 };
  for (const [density, scale] of Object.entries(densities)) {
    const directory = new URL(`../android/app/src/main/res/mipmap-${density}/`, import.meta.url);
    await mkdir(directory, { recursive: true });

    const layer = Math.round(108 * scale);
    const artwork = Math.round(layer * 0.85);
    await sharp({
      create: { width: layer, height: layer, channels: 3, background: iconBackground }
    })
      .composite([
        { input: await sharp(iconSource).resize(artwork, artwork).toBuffer(), gravity: 'center' }
      ])
      .png()
      .toFile(fileURLToPath(new URL('ic_launcher_foreground.png', directory)));

    const legacy = Math.round(48 * scale);
    const square = await sharp(iconSource)
      .resize(legacy, legacy)
      .flatten({ background: iconBackground })
      .png()
      .toBuffer();
    await sharp(square).toFile(fileURLToPath(new URL('ic_launcher.png', directory)));
    const circle = Buffer.from(
      `<svg width="${legacy}" height="${legacy}"><circle cx="${legacy / 2}" cy="${legacy / 2}" r="${legacy / 2}"/></svg>`
    );
    await sharp(square)
      .composite([{ input: circle, blend: 'dest-in' }])
      .png()
      .toFile(fileURLToPath(new URL('ic_launcher_round.png', directory)));
  }
}

await (platform === 'ios' ? generateIOSIcon() : generateAndroidIcons());

// Copy only build artifacts; the shared frontend source remains authoritative.
const source = new URL('../../frontend/build/', import.meta.url);
const destination = new URL('../www/', import.meta.url);
await access(new URL('200.html', source));
await rm(destination, { recursive: true, force: true });
await mkdir(destination, { recursive: true });
await cp(source, destination, { recursive: true });
// Capacitor serves index.html for SPA routes. Use SvelteKit's fallback shell.
await cp(new URL('200.html', source), new URL('index.html', destination));
await cp(
  new URL('../node_modules/@capacitor/core/LICENSE', import.meta.url),
  new URL('capacitor-license.txt', destination)
);
await cp(
  new URL('../node_modules/@capacitor/keyboard/LICENSE', import.meta.url),
  new URL('capacitor-keyboard-license.txt', destination)
);
