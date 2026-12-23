package editing

import (
	"math"
	"strconv"
)

// StreamTurn 是 ffprobe 视频流里的旋转标记。手机竖拍常存成横的画面加这个标记，播放时再转正。
// 导入和导出都用这一份判断。
type StreamTurn struct {
	Tags     map[string]string `json:"tags"`
	SideData []struct {
		Rotation float64 `json:"rotation"`
	} `json:"side_data_list"`
}

// Turn 返回显示前要顺时针转的角度：0、90、180 或 270。
func (s StreamTurn) Turn() int {
	deg, _ := strconv.ParseFloat(s.Tags["rotate"], 64)
	for _, sd := range s.SideData {
		if sd.Rotation != 0 {
			deg = -sd.Rotation
		}
	}
	return ((int(math.Round(deg/90))*90)%360 + 360) % 360
}

// DisplaySize 把存储宽高换成转正后看到的宽高。
func DisplaySize(w, h, turn int) (int, int) {
	if turn == 90 || turn == 270 {
		return h, w
	}
	return w, h
}
