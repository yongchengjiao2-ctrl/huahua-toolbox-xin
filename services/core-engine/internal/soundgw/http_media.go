package soundgw

// maxMedia：设计的画面最多 22 MiB；60 秒 48 kHz 双声道 WAV 约 11 MiB，也在内。
// 内容本身（无声、时长和报价相符等）由任务库的 validate 核对。
const maxMedia = 22 << 20

var errTooLarge = fail(413, "media_too_large", "选区太大，请缩短后再试")
