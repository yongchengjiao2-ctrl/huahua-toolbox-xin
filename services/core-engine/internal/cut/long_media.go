package cut

import "time"

// 长素材：读一遍要多久取决于时长和电脑快慢，不能用固定上限。上限只用来收掉卡死的 FFmpeg。

// scanTime 用在要把一段素材从头读到尾的地方：基础时间之外，每秒素材再给 4 秒。
func scanTime(base time.Duration, us int64) time.Duration {
	return base + 4*time.Duration(max(0, us))*time.Microsecond
}

// seekTime 用在跳到某一刻取画面的地方。一般很快；没有索引的文件要从头找，时长越长越慢。
func seekTime(base time.Duration, us int64) time.Duration {
	return base + time.Duration(max(0, us))*time.Microsecond/10
}
