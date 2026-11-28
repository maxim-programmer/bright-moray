package imaging

import "encoding/binary"

// jpegOrientation читает EXIF-ориентацию из JPEG. Любая неполадка в данных — 1 (без поворота):
// картинка важнее метаданных, ошибкой это не считается.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		switch {
		case marker == 0xFF: // байты-заполнители между сегментами
			i++
			continue
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8): // маркеры без длины
			i += 2
			continue
		case marker == 0xDA || marker == 0xD9: // началась сама картинка / конец файла — заголовки кончились
			return 1
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		if segLen < 2 || i+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 { // APP1 — здесь живёт EXIF
			if o := exifOrientation(data[i+4 : i+2+segLen]); o != 0 {
				return o
			}
		}
		i += 2 + segLen
	}
	return 1
}

// exifOrientation разбирает содержимое APP1: заголовок "Exif", TIFF и первый каталог (IFD0),
// в котором ищет тег 0x0112. 0 — тег не найден или данные некорректны.
func exifOrientation(seg []byte) int {
	if len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
		return 0
	}
	t := seg[6:] // TIFF: смещения в нём считаются от его начала
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(t[2:4]) != 42 {
		return 0
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12 // запись каталога: тег(2) тип(2) число(4) значение(4)
		if e+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}
