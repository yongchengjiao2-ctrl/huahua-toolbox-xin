package cutgw

import (
	"encoding/binary"
	"net/http"
)

// Only accept a non-fragmented MP4 proxy with one silent video track.
// The private staging service additionally validates the decoded stream.
func videoProxy(b []byte, us int64) bool {
	if http.DetectContentType(b) != "video/mp4" {
		return false
	}
	moov, ok := mp4Box(b, "moov")
	if !ok {
		return false
	}
	if _, ok = mp4Box(b, "mdat"); !ok {
		return false
	}
	trak, ok := mp4Box(moov, "trak")
	if !ok {
		return false
	}
	mdia, ok := mp4Box(trak, "mdia")
	if !ok {
		return false
	}
	h, ok := mp4Box(mdia, "hdlr")
	if !ok || len(h) < 12 || string(h[8:12]) != "vide" {
		return false
	}
	header, ok := mp4Box(mdia, "mdhd")
	if !ok || len(header) < 20 {
		return false
	}
	be := binary.BigEndian
	scale, duration := uint64(be.Uint32(header[12:])), uint64(be.Uint32(header[16:]))
	if header[0] == 1 {
		if len(header) < 32 {
			return false
		}
		scale, duration = uint64(be.Uint32(header[20:])), be.Uint64(header[24:])
	} else if header[0] != 0 {
		return false
	}
	if scale == 0 || duration == 0 || duration > 61*scale {
		return false
	}
	delta := int64(duration*1000000/scale) - us
	return delta >= -100000 && delta <= 50000
}
func mp4Box(data []byte, kind string) ([]byte, bool) {
	var found []byte
	for len(data) > 0 {
		if len(data) < 8 {
			return nil, false
		}
		size := int64(binary.BigEndian.Uint32(data))
		if size <= 8 && !(size == 8 && string(data[4:8]) == "free") || size > int64(len(data)) {
			return nil, false
		}
		if string(data[4:8]) == kind {
			if found != nil {
				return nil, false
			}
			found = data[8:size]
		}
		data = data[size:]
	}
	return found, found != nil
}

func (g *Gateway) SoundVideoReady(r Route) bool {
	return r.Mode == "video" && g.availableSFX(r)
}

// The published JSON request has a 32 MiB ceiling including base64 and metadata.
func SoundVideoValid(b []byte, duration int64) bool {
	return len(b) >= 12 && len(b) <= 22<<20 && duration >= 4000000 && duration <= 60000000 && videoProxy(b, duration)
}
