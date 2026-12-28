type Dimensions = { width: number; height: number };

export type EmojiPreview = Dimensions & { file: File; url: string; src: string; still: string };

/** The preview and upload use the same square in source pixels. */
export function emojiCrop({ width, height }: Dimensions, zoom: number, x: number, y: number) {
  const side = Math.max(1, Math.round((Math.min(width, height) * 100) / zoom));
  return {
    left: Math.round(((width - side) * x) / 100),
    top: Math.round(((height - side) * y) / 100),
    side
  };
}

/** The caller owns the object URL. Return no preview for oversized images. */
export async function decodeEmojiPreview(
  file: File,
  url: string
): Promise<EmojiPreview | undefined> {
  const image = new Image();
  image.src = url;
  await image.decode();
  const { naturalWidth: width, naturalHeight: height } = image;
  if (width > 2048 || height > 2048) return;
  if (file.type === 'image/webp') {
    const data = await file.arrayBuffer();
    const orientation = webpOrientation(new DataView(data));
    if (orientation) {
      // Decode a copy with orientation reset. WebKit applies WebP EXIF,
      // Chromium ignores it. The original file is always sent unchanged.
      const raw = await createImageBitmap(new Blob([data], { type: file.type }));
      try {
        const canvas = document.createElement('canvas');
        const { width: w, height: h } = raw;
        canvas.width = orientation >= 5 ? h : w;
        canvas.height = orientation >= 5 ? w : h;
        const matrices: Record<number, [number, number, number, number, number, number]> = {
          2: [-1, 0, 0, 1, w, 0],
          3: [-1, 0, 0, -1, w, h],
          4: [1, 0, 0, -1, 0, h],
          5: [0, 1, 1, 0, 0, 0],
          6: [0, 1, -1, 0, h, 0],
          7: [0, -1, -1, 0, h, w],
          8: [0, -1, 1, 0, 0, w]
        };
        const ctx = canvas.getContext('2d')!;
        ctx.setTransform(...matrices[orientation]);
        ctx.drawImage(raw, 0, 0);
        const src = canvas.toDataURL();
        return { file, url, src, still: src, width: canvas.width, height: canvas.height };
      } finally {
        raw.close();
      }
    }
  }
  let still = url;
  if (file.type === 'image/gif') {
    // Capture the first frame for reduced motion.
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    canvas.getContext('2d')?.drawImage(image, 0, 0);
    still = canvas.toDataURL();
  }
  return { file, url, src: url, width, height, still };
}

/** Find the orientation in the first TIFF directory and reset it on the preview copy. */
function webpOrientation(data: DataView): number | undefined {
  for (let pos = 12; pos + 8 <= data.byteLength;) {
    const size = data.getUint32(pos + 4, true);
    const end = pos + 8 + size;
    if (end > data.byteLength) return;
    if (data.getUint32(pos) !== 0x45584946) {
      // EXIF
      pos = end + (size % 2);
      continue;
    }
    let start = pos + 8;
    if (size >= 6 && data.getUint32(start) === 0x45786966 && data.getUint16(start + 4) === 0)
      start += 6;
    if (start + 8 > end) return;
    const little = data.getUint16(start) === 0x4949;
    if (!little && data.getUint16(start) !== 0x4d4d) return;
    if (data.getUint16(start + 2, little) !== 42) return;
    const directory = start + data.getUint32(start + 4, little);
    if (directory < start + 8 || directory + 2 > end) return;
    const count = data.getUint16(directory, little);
    for (let i = 0; i < count; i++) {
      const tag = directory + 2 + i * 12;
      if (tag + 12 > end) return;
      if (
        data.getUint16(tag, little) !== 0x112 ||
        data.getUint16(tag + 2, little) !== 3 ||
        data.getUint32(tag + 4, little) !== 1
      )
        continue;
      const orientation = data.getUint16(tag + 8, little);
      if (orientation < 2 || orientation > 8) return;
      data.setUint16(tag + 8, 1, little);
      return orientation;
    }
    return;
  }
}
