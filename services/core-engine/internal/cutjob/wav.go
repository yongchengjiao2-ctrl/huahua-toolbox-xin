package cutjob

import "encoding/binary"

func WAVDuration(b []byte) int64 {
	le := binary.LittleEndian
	if len(b) < 44 || string(b[:4]) != "RIFF" || int(le.Uint32(b[4:])) != len(b)-8 || string(b[8:12]) != "WAVE" {
		return 0
	}
	var rate, frame, bytes int64
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return 0
		}
		size := int64(le.Uint32(b[4:]))
		end := 8 + size + size%2
		if end > int64(len(b)) {
			return 0
		}
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || size < 16 || le.Uint16(b[8:]) != 1 || le.Uint16(b[22:]) != 16 {
				return 0
			}
			frame = 2 * int64(le.Uint16(b[10:]))
			rate = int64(le.Uint32(b[12:]))
			if frame < 2 || frame > 4 || rate < 8000 || rate > 96000 || int64(le.Uint16(b[20:])) != frame || int64(le.Uint32(b[16:])) != frame*rate {
				return 0
			}
		case "data":
			if frame == 0 || size == 0 || size%frame != 0 || bytes != 0 {
				return 0
			}
			// Never settle a silent output that the desktop importer would reject.
			audible := false
			for n := int64(8); n < 8+size; n += 2 {
				sample := int16(le.Uint16(b[n:]))
				if sample > 1 || sample < -1 {
					audible = true
					break
				}
			}
			if !audible {
				return 0
			}
			bytes = size
		}
		b = b[end:]
	}
	if bytes == 0 {
		return 0
	}
	return bytes * 1000000 / (rate * frame)
}
