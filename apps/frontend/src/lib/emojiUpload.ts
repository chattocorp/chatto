type Dimensions = { width: number; height: number };

export type EmojiPreview = Dimensions & { file: File; url: string; still: string };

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
  let still = url;
  if (file.type === 'image/gif') {
    // Capture the first frame for reduced motion.
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    canvas.getContext('2d')?.drawImage(image, 0, 0);
    still = canvas.toDataURL();
  }
  return { file, url, width, height, still };
}
