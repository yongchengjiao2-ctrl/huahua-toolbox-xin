package cut

// filmScene 是成片时间线上的一场戏，时间为成片时间。
type filmScene struct {
	StartUs, EndUs int64
	Title, Text    string // 剧本里的场次标题和全文（含动作描写）
}

// filmLine 是成片里的一句台词。Text 为剧本原文，时间为成片时间。
type filmLine struct {
	StartUs, EndUs int64
	Text           string
	ClipID         string
}
