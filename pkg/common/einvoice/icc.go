package einvoice

import (
	"bytes"
	"encoding/binary"
	"math"
)

// srgbProfile baut ein kleines ICC-Profil (Version 2) für sRGB. PDF/A verlangt
// ein Profil, damit die Farben eindeutig sind.
func srgbProfile() []byte {
	fixed := func(values ...float64) []byte {
		out := []byte{}
		for _, value := range values {
			out = binary.BigEndian.AppendUint32(out, uint32(int32(math.Round(value*65536))))
		}
		return out
	}
	xyz := func(values ...float64) []byte { return append([]byte("XYZ \x00\x00\x00\x00"), fixed(values...)...) }
	name := []byte("sRGB\x00")
	description := append([]byte("desc\x00\x00\x00\x00"), binary.BigEndian.AppendUint32(nil, uint32(len(name)))...)
	description = append(append(description, name...), make([]byte, 4+4+2+1+67)...)
	gamma := []byte("curv\x00\x00\x00\x00\x00\x00\x00\x01\x02\x33") // 2,2
	tags := []struct {
		name string
		data []byte
	}{
		{"desc", description}, {"cprt", []byte("text\x00\x00\x00\x00Public Domain\x00")}, {"wtpt", xyz(0.9505, 1, 1.0891)},
		// Grundfarben auf Normlicht D50 umgerechnet
		{"rXYZ", xyz(0.4360747, 0.2225045, 0.0139322)}, {"gXYZ", xyz(0.3850649, 0.7168786, 0.0971045)}, {"bXYZ", xyz(0.1430804, 0.0606169, 0.7141733)},
		{"rTRC", gamma}, {"gTRC", gamma}, {"bTRC", gamma},
	}
	table := binary.BigEndian.AppendUint32(nil, uint32(len(tags)))
	var data bytes.Buffer
	for _, tag := range tags {
		table = append(table, tag.name...)
		table = binary.BigEndian.AppendUint32(table, uint32(128+4+12*len(tags)+data.Len()))
		table = binary.BigEndian.AppendUint32(table, uint32(len(tag.data)))
		data.Write(tag.data)
		data.Write(make([]byte, (4-len(tag.data)%4)%4))
	}
	header := make([]byte, 128)
	binary.BigEndian.PutUint32(header, uint32(128+len(table)+data.Len()))
	copy(header[8:], "\x02\x10\x00\x00mntrRGB XYZ ")
	copy(header[24:], "\x07\xea\x00\x01\x00\x01\x00\x00\x00\x00\x00\x00") // 01.01.2026
	copy(header[36:], "acsp")
	copy(header[68:], fixed(0.9642, 1, 0.8249))
	return append(append(header, table...), data.Bytes()...)
}
