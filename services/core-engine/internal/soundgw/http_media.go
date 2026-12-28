package soundgw

import (
	"encoding/binary"

	"huahua-toolbox/core-engine/internal/cutgw"
)

// maxMedia：设计的画面最多 22 MiB；60 秒 48 kHz 双声道 WAV 约 11 MiB，也在内。
const maxMedia = 22 << 20

var errTooLarge = fail(413, "media_too_large", "选区太大，请缩短后再试")

// checkMedia 核对上传的内容和报价是同一段：时长不符就可能花 4 秒的钱做 60 秒。
func checkMedia(a Action, b []byte, us int64) error {
	if a == Design {
		// 只接受一条视频轨、没有声音、时长相符的 MP4，原声不会被带上去。
		if !cutgw.SoundVideoValid(b, us) {
			return fail(400, "media_invalid", "画面和选区对不上，请重新生成")
		}
		return nil
	}
	if d := wavMicros(b); d <= 0 || d < us-50_000 || d > us+50_000 {
		return fail(400, "media_invalid", "声音和选区对不上，请重新生成")
	}
	return nil
}

// wavMicros 只认完整的 16 位 PCM 单声道或双声道 WAV，其他返回 0。
func wavMicros(b []byte) int64 {
	le := binary.LittleEndian
	if len(b) < 44 || string(b[:4]) != "RIFF" || int64(le.Uint32(b[4:])) != int64(len(b))-8 || string(b[8:12]) != "WAVE" {
		return 0
	}
	var rate, align, size int64
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return 0
		}
		n := int64(le.Uint32(b[4:]))
		end := 8 + n + n%2
		if end > int64(len(b)) {
			return 0
		}
		p := b[8 : 8+n]
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || n < 16 || le.Uint16(p) != 1 || le.Uint16(p[14:]) != 16 {
				return 0
			}
			channels, hz := int64(le.Uint16(p[2:])), int64(le.Uint32(p[4:]))
			if channels < 1 || channels > 2 || hz < 8000 || hz > 96000 || int64(le.Uint16(p[12:])) != channels*2 || int64(le.Uint32(p[8:])) != hz*channels*2 {
				return 0
			}
			align = channels * 2
			rate = hz * align
		case "data":
			if rate == 0 || size != 0 || n == 0 || n%align != 0 {
				return 0
			}
			size = n
		}
		b = b[end:]
	}
	if size == 0 {
		return 0
	}
	return size * 1_000_000 / rate
}
