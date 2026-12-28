// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package assets

import (
	"bytes"
	"encoding/binary"

	"github.com/disintegration/gift"
)

// imageorient handles JPEG. For PNG and WebP, inspect the metadata before
// validating the crop and apply the same transform after reserving pixels.
func emojiOrientation(data []byte, format string) gift.Filter {
	switch format {
	case "png":
		for pos := 8; pos+12 <= len(data); {
			chunk := data[pos:]
			n := uint64(binary.BigEndian.Uint32(chunk))
			if n > uint64(len(chunk)-12) {
				break
			}
			switch string(chunk[4:8]) {
			case "eXIf":
				return exifOrientation(chunk[8 : 8+n])
			case "IDAT", "IEND":
				return nil
			}
			pos += 12 + int(n)
		}
	case "webp":
		for pos := 12; pos+8 <= len(data); {
			chunk := data[pos:]
			n := uint64(binary.LittleEndian.Uint32(chunk[4:]))
			if n > uint64(len(chunk)-8) {
				break
			}
			if string(chunk[:4]) == "EXIF" {
				return exifOrientation(chunk[8 : 8+n])
			}
			pos += 8 + int(n) + int(n%2)
		}
	}
	return nil
}

// Read only the single SHORT orientation in the first TIFF directory.
// Ignore missing or malformed metadata and never follow nested offsets.
func exifOrientation(data []byte) gift.Filter {
	data = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
	if len(data) < 8 {
		return nil
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return nil
	}
	offset := uint64(order.Uint32(data[4:]))
	if offset < 8 || offset+2 > uint64(len(data)) {
		return nil
	}
	count := order.Uint16(data[offset:])
	entries := data[offset+2:]
	for range count {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x112 && order.Uint16(entries[2:]) == 3 && order.Uint32(entries[4:]) == 1 {
			switch order.Uint16(entries[8:]) {
			case 2:
				return gift.FlipHorizontal()
			case 3:
				return gift.Rotate180()
			case 4:
				return gift.FlipVertical()
			case 5:
				return gift.Transpose()
			case 6:
				return gift.Rotate270()
			case 7:
				return gift.Transverse()
			case 8:
				return gift.Rotate90()
			}
			return nil
		}
		entries = entries[12:]
	}
	return nil
}
