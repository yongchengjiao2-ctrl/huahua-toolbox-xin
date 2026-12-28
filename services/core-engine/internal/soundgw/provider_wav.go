package soundgw

import (
	"encoding/binary"
	"errors"
)

const maxWAV = 32 << 20

var errWAV = errors.New("声音文件不完整")

type pcm struct {
	durationUs     int64
	rate, channels int
	data           []byte // 交错的 16 位采样
}

// silent：每个采样都不超过 ±1，和本机导入时的判断一致。
func (p pcm) silent() bool {
	for i := 0; i+1 < len(p.data); i += 2 {
		if v := int16(binary.LittleEndian.Uint16(p.data[i:])); v > 1 || v < -1 {
			return false
		}
	}
	return true
}

// parseWAV 只接受完整的 PCM16 单声道或双声道 RIFF。
func parseWAV(b []byte) (pcm, error) {
	le := binary.LittleEndian
	if len(b) < 44 || len(b) > maxWAV || string(b[:4]) != "RIFF" || int64(le.Uint32(b[4:])) != int64(len(b)-8) || string(b[8:12]) != "WAVE" {
		return pcm{}, errWAV
	}
	var p pcm
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return pcm{}, errWAV
		}
		size := int64(le.Uint32(b[4:]))
		end := 8 + size + size%2
		if end > int64(len(b)) {
			return pcm{}, errWAV
		}
		body := b[8 : 8+size]
		switch string(b[:4]) {
		case "fmt ":
			if p.rate != 0 || size < 16 || le.Uint16(body) != 1 || le.Uint16(body[14:]) != 16 {
				return pcm{}, errWAV
			}
			p.channels, p.rate = int(le.Uint16(body[2:])), int(le.Uint32(body[4:]))
			align := p.channels * 2
			if p.channels < 1 || p.channels > 2 || p.rate < 8000 || p.rate > 96000 || int(le.Uint16(body[12:])) != align || int(le.Uint32(body[8:])) != p.rate*align {
				return pcm{}, errWAV
			}
		case "data":
			if p.rate == 0 || p.data != nil || size == 0 || size%int64(p.channels*2) != 0 {
				return pcm{}, errWAV
			}
			p.data = body
		}
		b = b[end:]
	}
	if p.data == nil {
		return pcm{}, errWAV
	}
	p.durationUs = int64(len(p.data)) * 1_000_000 / int64(p.rate*p.channels*2)
	return p, nil
}
