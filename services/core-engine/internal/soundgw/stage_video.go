package soundgw

import (
	"encoding/binary"
	"errors"
	"net/http"
)

const maxVideo = 22 << 20

var errVideo = errors.New("画面必须是无声的 H.264 MP4，时长要和选区一致")

// checkVideo 核对：完整、不分片的 MP4，只有一条 H.264 视频流、没有声音，
// 时长和订单相差不超过 0.1 秒，12–60 帧，画幅在供应商允许的范围内。
// 用 Go 直接读容器，服务器上不需要装 ffprobe。
func checkVideo(b []byte, durationUs int64) error {
	if len(b) > maxVideo || durationUs < MinDesignUs || durationUs > MaxUs || http.DetectContentType(b) != "video/mp4" {
		return errVideo
	}
	top, ok := boxes(b)
	if !ok || len(top["ftyp"]) != 1 || len(top["moov"]) != 1 || len(top["mdat"]) != 1 || len(top["mdat"][0]) == 0 {
		return errVideo
	}
	for name := range top {
		if name != "ftyp" && name != "moov" && name != "mdat" && name != "free" {
			return errVideo
		}
	}
	one := func(parent []byte, path ...string) []byte {
		for _, name := range path {
			m, ok := boxes(parent)
			if !ok || len(m[name]) != 1 {
				return nil
			}
			parent = m[name][0]
		}
		return parent
	}
	mdia := one(top["moov"][0], "trak", "mdia") // 多于一条流时 one 返回 nil
	hdlr, mdhd := one(mdia, "hdlr"), one(mdia, "mdhd")
	stsd, stts := one(mdia, "minf", "stbl", "stsd"), one(mdia, "minf", "stbl", "stts")
	if len(hdlr) < 12 || string(hdlr[8:12]) != "vide" || len(mdhd) < 20 || len(stsd) < 8 || len(stts) < 8 {
		return errVideo
	}
	be := binary.BigEndian
	scale := uint64(be.Uint32(mdhd[12:]))
	if mdhd[0] == 1 {
		if len(mdhd) < 32 {
			return errVideo
		}
		scale = uint64(be.Uint32(mdhd[20:]))
	}
	entry, ok := boxes(stsd[8:])
	if !ok || be.Uint32(stsd[4:]) != 1 || scale == 0 {
		return errVideo
	}
	avc := append(entry["avc1"], entry["avc3"]...)
	if len(avc) != 1 || len(avc[0]) < 78 {
		return errVideo
	}
	w, h := int(be.Uint16(avc[0][24:])), int(be.Uint16(avc[0][26:]))
	n := uint64(be.Uint32(stts[4:]))
	if uint64(len(stts)-8) != n*8 {
		return errVideo
	}
	var frames, ticks uint64
	for i := uint64(0); i < n; i++ {
		c, d := uint64(be.Uint32(stts[8+i*8:])), uint64(be.Uint32(stts[12+i*8:]))
		frames, ticks = frames+c, ticks+c*d
		if frames > 60*61 || ticks > 61*scale {
			return errVideo
		}
	}
	if ticks == 0 {
		return errVideo
	}
	us := int64(ticks * 1_000_000 / scale)
	if d := us - durationUs; d > 100_000 || d < -100_000 {
		return errVideo
	}
	if fps := float64(frames) * float64(scale) / float64(ticks); fps < 11.9 || fps > 60.1 {
		return errVideo
	}
	if w < 300 || w > 6000 || h < 300 || h > 6000 || w*h < 172800 || w*h > 2086876 || w*5 < h*2 || w*2 > h*5 {
		return errors.New("画幅不符合要求")
	}
	return nil
}

func boxes(b []byte) (map[string][][]byte, bool) {
	out := map[string][][]byte{}
	for len(b) > 0 {
		if len(b) < 8 {
			return nil, false
		}
		n := int64(binary.BigEndian.Uint32(b))
		if n < 8 || n > int64(len(b)) {
			return nil, false
		}
		out[string(b[4:8])] = append(out[string(b[4:8])], b[8:n])
		b = b[n:]
	}
	return out, true
}
