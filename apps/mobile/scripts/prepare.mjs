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
 * Derive the shape of a themed (monochrome) Android icon from the artwork:
 * the whole cube, with the cat's ears, eyes, and mouth cut out. The launcher
 * tints the shape and uses only its alpha channel.
 */
async function monochromeArtwork() {
  const { data, info } = await sharp(iconSource)
    .removeAlpha()
    .raw()
    .toBuffer({ resolveWithObject: true });
  const [bgR, bgG, bgB] = [0xc9, 0xa7, 0xd8];
  const alpha = Buffer.alloc(info.width * info.height);
  for (let i = 0; i < alpha.length; i++) {
    const [r, g, b] = [data[i * 3], data[i * 3 + 1], data[i * 3 + 2]];
    const x = (i % info.width) / info.width;
    const y = Math.floor(i / info.width) / info.height;
    const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b;
    const bluish = b - r > 40;
    // The cube is blue or near white; the background and its shadow are purple.
    const cube = Math.hypot(r - bgR, g - bgG, b - bgB) > 40 && (bluish || luminance > 200);
    // The facial features are darker blue strokes on the front of the cube.
    // Skip the edge between the front and the side above the right ear.
    const onFace = x < 0.56 && y > 0.385 && !(x > 0.5 && y < 0.45);
    const feature = onFace && bluish && luminance < 185;
    alpha[i] = cube && !feature ? 255 : 0;
  }
  const white = Buffer.alloc(info.width * info.height * 3, 255);
  return sharp(white, { raw: { width: info.width, height: info.height, channels: 3 } })
    .joinChannel(alpha, { raw: { width: info.width, height: info.height, channels: 1 } })
    .median(3)
    .png()
    .toBuffer();
}

/**
 * Android launchers mask an adaptive icon to a shape that shows about the
 * central 66% of its 108dp layers. Scale the artwork down so the whole cube
 * stays visible, and fill the margin with the artwork's background colour.
 * Android 7 uses the square and round legacy icons.
 */
async function generateAndroidIcons() {
  const monochrome = await monochromeArtwork();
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
    await sharp({
      create: {
        width: layer,
        height: layer,
        channels: 4,
        background: { r: 0, g: 0, b: 0, alpha: 0 }
      }
    })
      .composite([
        { input: await sharp(monochrome).resize(artwork, artwork).toBuffer(), gravity: 'center' }
      ])
      .png()
      .toFile(fileURLToPath(new URL('ic_launcher_monochrome.png', directory)));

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
