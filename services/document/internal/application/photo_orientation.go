package application

import (
	"bytes"
	"encoding/binary"
)

// readJPEGHeader walks the segments before the picture data. It returns the
// EXIF orientation (1 if there is none) and whether the file is an ordinary,
// non-progressive JPEG.
func readJPEGHeader(data []byte) (orientation int, baseline bool) {
	orientation = 1
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker, size := data[pos+1], int(binary.BigEndian.Uint16(data[pos+2:]))
		if marker == 0xff {
			pos++
			continue
		}
		if size < 2 || pos+2+size > len(data) {
			return orientation, false
		}
		segment := data[pos+4 : pos+2+size]
		switch {
		case marker == 0xe1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")):
			orientation = tiffOrientation(segment[6:])
		case marker == 0xc0 || marker == 0xc1:
			return orientation, true
		case marker == 0xc2 || marker == 0xda || marker == 0xd9:
			return orientation, false
		}
		pos += 2 + size
	}
	return orientation, false
}

// readWebPOrientation looks for the EXIF chunk of an extended WebP file.
func readWebPOrientation(data []byte) int {
	for pos := 12; pos+8 <= len(data); {
		size := int(binary.LittleEndian.Uint32(data[pos+4:]))
		if size > len(data)-pos-8 {
			return 1
		}
		if string(data[pos:pos+4]) == "EXIF" {
			return tiffOrientation(bytes.TrimPrefix(data[pos+8:pos+8+size], []byte("Exif\x00\x00")))
		}
		pos += 8 + size + size%2
	}
	return 1
}

// tiffOrientation reads tag 0x0112 of the first image directory.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if string(tiff[:2]) == "MM" {
		order = binary.BigEndian
	}
	offset := uint64(order.Uint32(tiff[4:]))
	if offset+2 > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[offset+2:]
	for range order.Uint16(tiff[offset:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			if value := int(order.Uint16(entries[8:])); value >= 1 && value <= 8 {
				return value
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}
