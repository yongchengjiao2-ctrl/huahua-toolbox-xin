package cut

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// MCP（Model Context Protocol）服务：Streamable HTTP（POST /mcp）+ stdio 桥接。
// 任何支持 MCP 的编程工具（Claude Code、Codex、Cursor、Trae、Cline…）都能直接操控花花剪辑。
// 所有修改走与界面相同的 Op，实时出现在界面上（带光标动画），可撤销。

const mcpProtocol = "2025-06-18"

var mcpSupported = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	run         func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error)
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any  { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any  { return map[string]any{"type": "number", "description": desc} }
func boo(desc string) map[string]any  { return map[string]any{"type": "boolean", "description": desc} }
func intg(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
func arr(item map[string]any, desc string) map[string]any {
	return map[string]any{"type": "array", "items": item, "description": desc}
}
func anyObj(desc string) map[string]any { return map[string]any{"type": "object", "description": desc} }

var projectIDProp = str("草稿 ID；不传则使用花花剪辑当前打开的草稿")

// opTool 把一个时间线操作暴露为同名 MCP 工具。
func opTool(name, title, desc string, props map[string]any, required ...string) mcpTool {
	props["projectId"] = projectIDProp
	if !sharedOps[name] && outerOps[name] == "" && name != "dissolve_compound" {
		props["compoundId"] = str("要改复合片段里面时，填那个复合片段的 ID；时间从它的开头算。不填就是主时间线")
	}
	return mcpTool{Name: name, Title: title, Description: desc, InputSchema: obj(props, required...),
		run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
			var a map[string]json.RawMessage
			_ = json.Unmarshal(args, &a)
			pid := ""
			if v, ok := a["projectId"]; ok {
				_ = json.Unmarshal(v, &pid)
				delete(a, "projectId")
			}
			clean, _ := json.Marshal(a)
			return e.answerMCP(ctx, pid, Actor{Kind: "mcp", Name: client, Color: "#22D3EE"}, title, []Op{{Type: name, Args: clean}}, false, func(j *mcpJob) map[string]any {
				return map[string]any{"ok": true, "result": j.results[0], "rev": j.project.Rev, "durationUs": j.project.DurationUs()}
			})
		}}
}

// offCentreAsk：字幕挪到侧边的唯一放行办法。
const offCentreAsk = "仅当用户亲口要求把字幕放到侧边或左右滑动时才传 true。不传时字幕保持水平居中，左右位置不生效，左右滑动的动画换成淡入淡出；标题、花字、贴纸不受影响"

var styleSchema = anyObj("文字样式 {size(相对画布高, 0.055 常规), color, stroke, strokeWidth, background, bold, align, animation(pop|typewriter|fade|bounce|karaoke), highlight}")

func mcpTools() []mcpTool {
	us := func(d string) map[string]any { return intg(d + "（微秒，1 秒 = 1000000）") }
	tools := []mcpTool{
		designSoundTool(),
		reviewTakesTool(),
		{Name: "get_editor_info", Title: "软件信息", Description: "花花剪辑版本、当前打开的草稿、时间单位与可用操作说明。先调用它。",
			InputSchema: obj(map[string]any{}),
			run: func(ctx context.Context, e *Engine, client string, _ json.RawMessage) (any, error) {
				skill, mode, pending := e.mcpMethod()
				return map[string]any{
					"selectedSkill": skill, "soundMode": mode, "choicePending": pending, "app": "花花剪辑 HuahuaCut", "version": e.Version, "activeProjectId": e.Active(), "timeUnit": "microseconds",
					"tracks":   "文本轨在主轨上方；主轨（main=true）磁吸，删除自动补位；其它轨道重叠时自动新建轨道",
					"workflow": "小改动直接调用操作工具；多步剪辑用 submit_edit_plan 边想边提交：按「镜头 → 字幕 → 声音」分小批，每批 4～12 步，想好一批就提交一批，不用等上一批做完。界面会马上开始做，用户看得到过程。不要等全部想完再一次提交，也不要逐步发起调用",
					"export":   "仅保留草稿，剪辑完成后由用户手动导出。",
					"skills":   "剪辑任务（切点、字幕、文稿匹配、配音、音频整理、导出质检等）先 list_skills，再 get_skill 读取方法照做；脚本要用 ffmpeg 时设 FFMPEG_PATH / FFPROBE_PATH 为下面的路径",
					"ops":      OpTypes, "settings": e.GetSettings(), "ffmpeg": e.FFmpeg.Available,
					"ffmpegPath": e.FFmpeg.FFmpegPath, "ffprobePath": e.FFmpeg.FFprobePath,
				}, nil
			}},
		{Name: "list_projects", Title: "草稿列表", Description: "列出全部草稿（按最近修改排序）。", InputSchema: obj(map[string]any{}),
			run: func(ctx context.Context, e *Engine, client string, _ json.RawMessage) (any, error) {
				return map[string]any{"projects": e.ListProjects(), "activeProjectId": e.Active()}, nil
			}},
		{Name: "create_project", Title: "新建草稿", Description: "新建草稿并在花花剪辑中打开。",
			InputSchema: obj(map[string]any{"name": str("草稿名"), "ratio": str("画幅 original（跟随素材实际大小）| 9:16 | 16:9 | 1:1 | 4:3 | 3:4 | 21:9，默认 9:16"),
				"shortSide": intg("短边分辨率 720 | 1080 | 1440 | 2160，默认 1080"), "fps": intg("24 | 25 | 30 | 50 | 60，默认 30"),
				"script": str("剧本 / 文案（AI 粗剪、配音、字幕的依据，之后可用 set_project 修改）"), "template": str("成片类型 talk 口播 | sell 带货 | vlog | mix 混剪 | drama 短剧/影视解说 | free 自由剪辑")}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[ProjectOptions](args)
				p, err := e.CreateProjectWith(a)
				if err != nil {
					return nil, err
				}
				return p, e.openForUI(client, p.ID)
			}},
		{Name: "open_project", Title: "打开草稿", Description: "在花花剪辑界面中打开草稿，之后不传 projectId 的工具都作用于它。",
			InputSchema: obj(map[string]any{"projectId": str("草稿 ID")}, "projectId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ProjectID string `json:"projectId"`
				}](args)
				if err := e.openForUI(client, a.ProjectID); err != nil {
					return nil, err
				}
				return map[string]any{"ok": true}, nil
			}},
		{Name: "get_project", Title: "读取时间线", Description: "读取草稿完整状态：素材、轨道、片段（含 ID 与时间）、标记点。复合片段（kind=compound）的内容在 compound.tracks 里，时间从它的开头算。声音设计来的轨道带 soundKind（full 完整音轨、fx 特殊音效、foley 拟音、music 音乐、voice 人声、ambience 环境声），片段带 soundDesign；只能读，生成要在界面上做。",
			InputSchema: obj(map[string]any{"projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ProjectID string `json:"projectId"`
				}](args)
				p, err := e.GetProject(a.ProjectID)
				if err != nil {
					return nil, err
				}
				return map[string]any{"project": p, "durationUs": p.DurationUs(), "history": e.HistoryInfo(p.ID)}, nil
			}},
		{Name: "import_media", Title: "导入素材", Description: "按本机绝对路径导入视频 / 音频 / 图片。导入文件夹会在素材面板里保留成同名文件夹（含子文件夹）。只进素材库，不进时间线。",
			InputSchema: obj(map[string]any{"paths": arr(str("路径"), "文件或文件夹的绝对路径"), "folder": str("放进素材面板的哪个文件夹，如「外景/第一天」，空 = 最外层"), "projectId": projectIDProp}, "paths"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					Paths     []string `json:"paths"`
					Folder    string   `json:"folder"`
					ProjectID string   `json:"projectId"`
				}](args)
				r, err := e.Import(ctx, a.ProjectID, Actor{Kind: "mcp", Name: client}, ImportRequest{Paths: a.Paths, Folder: a.Folder})
				if err != nil {
					for i, f := range r.Failed {
						if i == 5 || len(r.Failed) == 1 {
							break
						}
						err = fmt.Errorf("%w；%s：%s", err, filepath.Base(f.Path), f.Error)
					}
					return nil, err
				}
				return map[string]any{"imported": r.Imported, "failed": r.Failed, "existing": r.Existing, "updated": r.Updated}, nil
			}},
		{Name: "search_music", Title: "找音乐音效", Description: "仅在显式配置的本地索引或洛雪下载中搜索，不读取工具箱共享库，返回 id、名称、时长、BPM。用 import_music 导入后再 add_clip 放进时间线。",
			InputSchema: obj(map[string]any{"query": str("关键词：名字、风格、情绪，如「轻快」「鼓点」「转场 嗖」"), "kind": str("音乐 | 音效 | lx（洛雪音乐下载），默认音乐")}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct{ Query, Kind string }](args)
				if a.Kind == "" {
					a.Kind = "音乐"
				}
				r := e.Music.Search(a.Query, a.Kind, 1, 15)
				return map[string]any{"items": r.Items, "total": r.Total}, nil
			}},
		{Name: "open_lx_search", Title: "打开洛雪音乐搜索", Description: "仅在本次已选择洛雪时，打开本机洛雪搜索。由用户在洛雪内下载，返回后用 search_music(kind=lx) 获取结果。", InputSchema: obj(map[string]any{"query": str("曲名或情绪关键词")}, "query"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				_, mode, pending := e.mcpMethod()
				if pending || mode != "lx" {
					return nil, fmt.Errorf("请先在剪辑中确认选择洛雪音乐")
				}
				a, err := decode[struct{ Query string }](args)
				if err != nil || strings.TrimSpace(a.Query) == "" || len(a.Query) > 256 {
					return nil, fmt.Errorf("请输入洛雪搜索词")
				}
				if err = e.Music.OpenLX(a.Query); err != nil {
					return nil, err
				}
				return map[string]any{"opened": true, "hint": "在洛雪中完成下载后重新搜索本机下载目录"}, nil
			}},
		{Name: "import_music", Title: "导入音乐音效", Description: "把 search_music 找到的音乐 / 音效导入草稿素材库，返回素材（mediaId），之后用 add_clip 放进音频轨。",
			InputSchema: obj(map[string]any{"id": str("search_music 返回的 id"), "projectId": projectIDProp}, "id"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct{ ID, ProjectID string }](args)
				return e.Music.Import(ctx, a.ProjectID, Actor{Kind: "mcp", Name: client}, a.ID)
			}},
		lookTool(),
		{Name: "get_frame", Title: "看画面", Description: "取某个素材在指定时间的画面（JPEG 图片），用于判断镜头内容。",
			InputSchema: obj(map[string]any{"mediaId": str("素材 ID"), "atUs": us("素材内时间"), "projectId": projectIDProp}, "mediaId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					MediaID   string `json:"mediaId"`
					AtUs      int64  `json:"atUs"`
					ProjectID string `json:"projectId"`
				}](args)
				path, err := e.Thumbnail(ctx, e.resolveIDSafe(a.ProjectID), a.MediaID, a.AtUs, 360)
				if err != nil {
					return nil, err
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return nil, err
				}
				if b, err = cutjob.JPEG(b); err != nil {
					return nil, err
				}
				return imageContent{Data: base64.StdEncoding.EncodeToString(b), MIME: "image/jpeg"}, nil
			}},

		opTool("add_clip", "放入素材", "把素材放到时间线。不传 trackId：视频/图片进主轨末尾（磁吸），音频进音频轨。",
			map[string]any{"mediaId": str("素材 ID"), "trackId": str("目标轨道 ID"), "startUs": us("时间线起点；主轨上表示插入位置"), "inUs": us("素材入点"), "durationUs": us("长度；图片默认 3 秒"), "asAudio": boo("只取视频的声音。同一段视频已在时间线上时，视频自带的原声会自动静音，不会响两遍")}, "mediaId"),
		opTool("add_text", "添加文本 / 贴纸", "在文本轨添加一段文字，水平居中；sticker=true 时作为贴纸（一般是表情）放进贴纸轨。写字幕用 set_captions，不要用它一句句加。",
			map[string]any{"sticker": boo("贴纸：放进贴纸轨"), "text": str("文字内容"), "startUs": us("起点"), "durationUs": us("时长，默认 3 秒"), "y": num("垂直位置 -1(底)..1(顶)，默认 -0.45"), "style": styleSchema, "trackId": str("文本轨 ID")}, "text"),
		opTool("set_captions", "写入字幕", "批量写入字幕到「字幕」轨，界面上一条一条出现。比开口晚的会按人声波形自动提前到开口处，返回里会说明几条；要完全照给的时间写就传 exact=true。写好就是水平居中的，字幕保持水平居中，除非用户明确要求换位置。中英双语在 batch_edit 或 submit_edit_plan 里用 set_bilingual_captions。",
			map[string]any{"cues": arr(obj(map[string]any{"startUs": us("起点"), "durationUs": us("时长"), "text": str("字幕")}, "startUs", "durationUs", "text"), "字幕条"), "style": styleSchema, "replace": boo("先清空原字幕"), "exact": boo("时间照给的写，不自动对齐开口")}, "cues"),
		opTool("shift_captions", "字幕整体提前 / 延后", "把字幕整体移动一点：传 clipIds 移这几条，传 trackId 移整条字幕轨。间隔不变。", map[string]any{"clipIds": arr(str("字幕片段 ID"), "只移这几条"), "trackId": str("字幕轨 ID"), "deltaUs": us("负数提前，正数延后")}, "deltaUs"),
		opTool("add_solid", "添加色块", "添加纯色画面（黑场、转场垫底）。",
			map[string]any{"color": str("#RRGGBB"), "startUs": us("起点；不传则主轨末尾"), "durationUs": us("时长"), "trackId": str("轨道 ID")}),
		opTool("add_effect", "添加特效", "加一段特效。effect：blur 模糊 | mosaic 马赛克 | shake 抖动 | glow 光晕 | glitch 故障 | vignette 暗角 | pulse 心跳 | rgb RGB 分离 | grain 颗粒 | filter 滤镜条（要给 look）| adjust 调节条（要给 grade）。"+
			"不给 clipId 时放在特效轨上，作用于它下面所有画面；给 clipId 就附在那一段视频、图片或纯色片段上，跟着它移动、裁剪、分割、复制，不写时间 = 整段。"+
			"只想处理画面的一块（例如给脸打码）就给 mask：{shape: rect 矩形|circle 圆形, x、y 中心 -2..2（0 = 正中，±1 = 边缘，y 向上）, w 宽、h 高（占画面的比例；圆形只有 h）, rotation, feather 羽化 0..1, invert 反选}，"+
			"要跟着人走就用 add_keyframe 给 maskX、maskY 等打关键帧。改参数用 set_clip（mask、strength、effects、grade），改起止用 trim_clip，删除用 delete_clips，都传返回的编号。",
			map[string]any{"effect": str("特效 ID"), "startUs": us("起点（时间线时间）"), "durationUs": us("时长；特效轨上默认 2 秒"), "trackId": str("特效轨 ID"), "clipId": str("附到这个片段上"),
				"strength": num("强弱 0..1，默认 0.5"), "look": str("滤镜：clear|film|cyber|warm|cool|mono|retro|sakura|noir"), "grade": anyObj("调节参数，同 set_clip 的 grade"), "mask": anyObj("作用区域，不给 = 整个画面")}, "effect"),
		opTool("attach_effect", "特效加到片段上", "把一段特效加到视频片段上，成为这一段自己的特效。区域在画面上的位置、强弱、时间一起带过去；时间要和片段有重叠。",
			map[string]any{"clipId": str("特效的编号"), "toClipId": str("目标片段 ID"), "startUs": us("特效的新起点，不给 = 不变"), "removeEmptyTrack": boo("原来的特效轨空了就一起删掉，默认不删")}, "clipId", "toClipId"),
		opTool("detach_effect", "特效拆回特效轨", "把附在片段上的特效拆出来，放回特效轨。",
			map[string]any{"clipId": str("特效的编号"), "trackId": str("特效轨 ID，不给 = 自动选"), "startUs": us("新起点，不给 = 不变")}, "clipId"),
		opTool("add_track", "新建轨道", "新建轨道。", map[string]any{"kind": str("video | audio | text | sticker（贴纸）| effect（特效）"), "name": str("轨道名")}, "kind"),
		opTool("set_track", "轨道设置", "轨道静音 / 独奏 / 整轨音量 / 锁定 / 隐藏 / 重命名；主轨可关掉磁吸（free=true，片段之间可以留空）。",
			map[string]any{"trackId": str("轨道 ID"), "name": str("名称"), "muted": boo("静音"), "locked": boo("锁定"), "hidden": boo("隐藏"), "solo": boo("独奏：只听这条轨道"), "volumeDb": num("整轨音量，分贝，-60 到 12，0 = 不变"), "free": boo("主轨关掉磁吸")}, "trackId"),
		opTool("move_track", "轨道换位", "把一条轨道上移或下移，片段内容和时间不变。画中画、贴纸、特效、文字轨越靠上越盖在前面，主轨固定在它们最下面；声音轨只在声音轨之间换。direction、aboveTrackId、belowTrackId 给一个。",
			map[string]any{"trackId": str("要移动的轨道 ID"), "direction": str("up | down：和相邻的一条互换"), "aboveTrackId": str("放到这条轨道的上面"), "belowTrackId": str("放到这条轨道的下面")}, "trackId"),
		opTool("close_gaps", "补空位", "同一轨道里后面的片段依次往前接。不传 trackIds 时处理全部未锁定的视频和音频轨；字幕等轨道要指明才会动。",
			map[string]any{"trackIds": arr(str("轨道 ID"), "只处理这些轨道")}),
		opTool("mix_audio", "混音", "duck：有人声的地方自动压低音乐；unduck：取消压低；normalize：测量并统一响度。不传 clipIds 时 duck 自动找音乐片段，normalize 处理全部有声片段。",
			map[string]any{"action": str("duck | unduck | normalize"), "clipIds": arr(str("片段 ID"), "只处理这些片段"), "amountDb": num("duck：压低幅度，-60 到 0，默认 -12"), "under": arr(str("轨道 ID"), "duck：只在这些轨道有声时压低，不传则自动判断人声"), "targetDb": num("normalize：目标响度 LUFS，-40 到 -5，默认 -16")}, "action"),
		opTool("move_clip", "移动片段", "移动片段到新起点 / 其它轨道。主轨上移动 = 调整顺序。",
			map[string]any{"clipId": str("片段 ID"), "startUs": us("新起点"), "trackId": str("目标轨道 ID"), "newTrack": boo("放到新建的同类轨道（视频 = 画中画轨）"), "removeEmptyTrack": boo("原来的轨道空了就一起删掉（主轨除外），默认不删")}, "clipId", "startUs"),
		opTool("trim_clip", "修剪", "把片段左边或右边拉到时间线上的某个位置。特效也能用；clipId 写「tr:片段编号」就是改这个片段入场转场的时长。",
			map[string]any{"clipId": str("片段 ID"), "side": str("left | right"), "toUs": us("新边界（时间线时间）")}, "clipId", "side", "toUs"),
		opTool("detach_audio", "分离原声", "将视频原声独立到对白轨，保留时间、变速和音量关键帧，原视频静音。用它，不要用 add_clip asAudio 再放一份。可以一次分离多段：传 clipIds，或传 trackId 分离整条视频轨；没有声音的自动跳过。", map[string]any{"clipId": str("视频片段 ID"), "clipIds": arr(str("片段 ID"), "一次分离多段"), "trackId": str("分离这条视频轨上的全部片段")}),
		opTool("fix_echoes", "去掉重复的原声", "视频自带的声音和声音轨上同一段原声同时响时，把视频那份静音，声音轨那份保留。不传 clipIds 时处理全部。", map[string]any{"clipIds": arr(str("视频片段 ID"), "只处理这些视频片段")}),
		opTool("split_clip", "分割", "在时间线某点分割。传 clipId 只切该片段；传 trackId 只切该轨；都不传则切所有轨上该点的片段。",
			map[string]any{"atUs": us("分割点"), "clipId": str("片段 ID"), "trackId": str("轨道 ID")}, "atUs"),
		opTool("delete_clips", "删除", "删除片段。主轨自动补位；ripple=true 时其它轨也向前补位。",
			map[string]any{"clipIds": arr(str("片段 ID"), "要删除的片段"), "ripple": boo("波纹删除")}, "clipIds"),
		opTool("duplicate_clip", "复制片段", "复制片段并放在它后面。", map[string]any{"clipId": str("片段 ID")}, "clipId"),
		opTool("create_folder", "新建素材文件夹", "在素材面板里新建文件夹（只是分组，不动磁盘文件）。", map[string]any{"parent": str("上级文件夹，空 = 最外层"), "name": str("文件夹名")}, "name"),
		opTool("rename_folder", "重命名素材文件夹", "重命名素材面板里的文件夹。", map[string]any{"path": str("文件夹路径，如「外景/第一天」"), "name": str("新名字")}, "path", "name"),
		opTool("delete_folder", "删除素材文件夹", "删除素材面板里的文件夹。默认只删分组，里面的素材移到上一级；withMedia=true 时连同素材一起从草稿移除。电脑上的文件不受影响。",
			map[string]any{"path": str("文件夹路径"), "withMedia": boo("连同里面的素材一起移除"), "removeClips": boo("withMedia 时：时间线上用到这些素材的片段也一起删")}, "path"),
		opTool("move_media", "移动素材到文件夹", "把素材移到素材面板的某个文件夹。", map[string]any{"mediaIds": arr(str("素材 ID"), "要移动的素材"), "folder": str("目标文件夹，空 = 最外层")}, "mediaIds"),
		opTool("delete_media", "移除素材", "把素材从草稿里移除，可撤销，电脑上的原文件不受影响。时间线上还在用时默认拒绝并说明用了几处；removeClips=true 才连片段一起删。锁定轨道上在用的不能删。",
			map[string]any{"mediaIds": arr(str("素材 ID"), "要移除的素材"), "removeClips": boo("时间线上用到这些素材的片段也一起删")}, "mediaIds"),
		opTool("paste_clips", "粘贴片段", "把几个片段复制一份，保持相对位置，最早的一段落在 atUs。默认放回各自轨道（主轨磁吸时插入），传 trackId 放到指定轨道。",
			map[string]any{"clipIds": arr(str("片段 ID"), "要复制的片段"), "atUs": us("粘贴位置"), "trackId": str("目标轨道 ID")}, "clipIds", "atUs"),
		opTool("create_compound", "新建复合片段", "把几段（可以跨轨道）合成一段，当成一段视频来移动、裁剪、变速、调画面和音量。可以嵌套。选了主轨上的片段就放在主轨，否则放在画中画轨。改名用 set_clip 的 name。",
			map[string]any{"clipIds": arr(str("片段 ID"), "要合在一起的片段"), "name": str("名字，不填自动编号")}, "clipIds"),
		opTool("dissolve_compound", "解除复合片段", "把里面的片段放回时间线。套在整段上的画面调整、曲线变速带不到每一段上，结果的 info 里会说明。",
			map[string]any{"clipId": str("复合片段 ID"), "compoundId": str("它在另一个复合片段里面时，填外面那个的 ID")}, "clipId"),
		opTool("freeze_frame", "定格", "在片段某点插入定格画面。",
			map[string]any{"clipId": str("片段 ID"), "atUs": us("定格点（时间线时间）"), "durationUs": us("定格时长，默认 3 秒")}, "clipId"),
		opTool("set_clip", "片段属性", "修改片段属性。patch 可含：speed(0.1-100)、reversed、volume(1=原声)、fadeInUs、fadeOutUs、"+
			"transform{x,y,scale,rotation,opacity,flipX,flipY}（字幕保持水平居中，除非用户明确要求换位置：对字幕改 x、align 或打 x 关键帧都不生效，slide_left / slide_right / pan_left / pan_right 会换成淡入淡出，返回里会说明；上下和大小照改）、grade{look,intensity 滤镜强度 0..1（查到的 grade 有 look 却没有 lookMix 是老数据，画面上是全强度；重新写 intensity 后按数值生效）,exposure,contrast,saturation,temperature,tint,sharpen 0..1,vignette 0..1,"+
			"shadows|midtones|highlights 三段明暗 -1..1，shadowWheel|midtoneWheel|highlightWheel 三段偏色 {x,y}（圆内位置，x 向右 y 向下，红 0° 绿 120° 蓝 240°，null = 归零）}、"+
			"crop{l,t,r,b 各边裁掉的比例 0..0.9}、blend: normal|multiply|screen|overlay|lighten|darken|add、background{kind: blur|color, blur 0..1, color}（画面没铺满时的背景）、"+
			"anim{in: fade_in|zoom_in|zoom_out|slide_left|slide_right|slide_up|slide_down|rotate_in|pop, inUs, out: fade_out|zoom_in|zoom_out|slide_left|slide_right|slide_up|slide_down|rotate_out, outUs, "+
			"combo: zoom_slow|zoom_slow_out|pan_left|pan_right|swing|float（组合动画占满整段，与入场出场互斥）}、denoise、enhance（人声增强）、voice: chipmunk|deep|robot|echo（变声）、"+
			"mask 蒙版，只露出画面的一部分，其余透出下层（视频、图片、纯色片段）：{shape: linear 线性，露出线的上面|mirror 镜面，露出两线之间|circle 圆形|rect 矩形|heart 爱心|star 星形, "+
			"x、y 中心 -2..2（0 = 画面正中，±1 = 画面边缘，y 向上）, h 高 0.01..5（占画面高的比例，圆形、爱心、星形的大小就是它，默认 0.5）, w 宽 0.01..5（占画面宽的比例，只有矩形和镜面有；镜面不给 = 两端不限）, "+
			"rotation 顺时针角度, feather 羽化 0..1, round 矩形圆角 0..1, invert 反转}。先给 shape，之后只写要改的字段；mask:null 清除。蒙版跟着片段的位置、缩放、旋转走、"+
			"style 另含 italic、shadow、shadowBlur、lineHeight、letterSpacing、"+
			"effects[]、transitionIn{kind: dissolve|fade_black|wipe_left|wipe_right|zoom|flash|glitch, durationUs}（最长不超过两边片段，超过会自动收短并说明）、strength（特效的强弱 0..1）、text、style、color、name。"+
			"曲线变速 ramp：{preset: montage(蒙太奇)|hero(英雄时刻)|bullet(子弹时间)|jump(跳接)|flash_in(闪进)|flash_out(闪出)} 或 {points:[{t:0..1,speed:0.1..10}]}（速度在点之间线性变化），"+
			"设置后 speed 自动变为曲线平均速度、时长随之改变；ramp:null 或只改 speed 即取消曲线（仅视频 / 音频片段）。"+
			"keyframes 整体替换关键帧列表；逐个增删请用 add_keyframe / delete_keyframes。",
			map[string]any{"clipId": str("片段 ID"), "patch": anyObj("要修改的字段"), "keepOffCenter": boo(offCentreAsk)}, "clipId", "patch"),
		opTool("add_keyframe", "关键帧", "在片段内某时刻添加关键帧（同属性同时刻则覆盖）。property: x|y|scale|rotation|opacity|volume，有蒙版时还可以用 maskX|maskY|maskW|maskH|maskRotation|maskFeather（取值同 mask 的 x、y、w、h、rotation、feather），"+
			"x/y 为画面中心偏移（-1..1 = 半个画布，y 向上），scale 1=适配，rotation 角度，opacity 0..1，volume 1=原声。"+
			"有关键帧的属性按关键帧插值、忽略静态值；ease 作用于本帧到下一帧：linear|in|out|inout|hold。不给 value 则记录当前值。预览与导出一致。",
			map[string]any{"clipId": str("片段 ID"), "property": str("x | y | scale | rotation | opacity | volume | maskX | maskY | maskW | maskH | maskRotation | maskFeather"), "atUs": us("相对片段起点的时间（0..片段时长）"),
				"value": num("值"), "ease": str("linear | in | out | inout | hold"), "keepOffCenter": boo(offCentreAsk)}, "clipId", "property", "atUs"),
		opTool("delete_keyframes", "删除关键帧", "删除关键帧：不给 property 删所有属性；给 atUs（相对片段起点）只删该时刻（±1/60 秒），否则删该属性全部。",
			map[string]any{"clipId": str("片段 ID"), "property": str("属性，可空"), "atUs": us("时刻，可空")}, "clipId"),
		opTool("replace_clip", "换素材", "给片段换一段素材：位置、时长、变速、调色、动画等全部保留，只换画面来源和入点（换镜头用它，不要删了再加）。",
			map[string]any{"clipId": str("片段 ID"), "mediaId": str("新素材 ID"), "inUs": us("新素材入点")}, "clipId", "mediaId"),
		opTool("set_project", "草稿设置", "修改草稿名、画幅、分辨率、帧率、剧本 / 文案、成片类型。", map[string]any{"name": str("名称"), "ratio": str("画幅，original = 跟随素材实际大小"), "shortSide": intg("短边 720|1080|1440|2160"), "fps": intg("24|25|30|50|60"), "script": str("剧本 / 文案"), "template": str("talk|sell|vlog|mix|drama|free")}),
		opTool("note_media", "画面笔记", "看过素材后记下画面内容，最多 800 字；只供剪辑参考，不会出现在画面上。文件变了笔记自动作废。",
			map[string]any{"mediaId": str("素材 ID"), "text": str("笔记，空 = 清除")}, "mediaId", "text"),
		opTool("add_marker", "标记点", "在时间线上加标记点。", map[string]any{"atUs": us("位置"), "label": str("说明"), "color": str("颜色")}, "atUs"),
		opTool("delete_markers", "删除标记", "删除标记点。", map[string]any{"markerIds": arr(str("标记 ID"), "")}, "markerIds"),

		{Name: "batch_edit", Title: "批量操作", Description: "一次提交多个操作，要么全部写入、要么都不写入，整组一次撤销。界面上由多个光标逐个演示，做完才返回；预计超过 40 步时设 async=true，马上返回 planId，再用 get_edit_plan_status 查。" +
			"多步剪辑优先用 submit_edit_plan 分小批提交。ops: [{type, args}]，type 取 get_editor_info 返回的 ops。",
			InputSchema: obj(map[string]any{"async": boo("马上返回 planId，不等做完"), "label": str("撤销记录名"), "ops": arr(obj(map[string]any{"type": str("操作"), "args": anyObj("参数")}, "type"), "操作列表"), "projectId": projectIDProp}, "ops"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					Async     bool   `json:"async"`
					Label     string `json:"label"`
					Ops       []Op   `json:"ops"`
					ProjectID string `json:"projectId"`
				}](args)
				return e.answerMCP(ctx, a.ProjectID, Actor{Kind: "mcp", Name: client, Color: "#22D3EE"}, a.Label, a.Ops, a.Async, func(j *mcpJob) map[string]any {
					return map[string]any{"ok": true, "results": j.results, "rev": j.project.Rev}
				})
			}},
		{Name: "submit_edit_plan", Title: "提交剪辑计划", Description: "提交一批剪辑步骤，马上返回，界面立刻开始做。边想边提交：按「镜头 → 字幕 → 声音」分小批，每批 4～12 步，想好一批就提交，不用等上一批做完，会按先后接着执行，界面上算同一次剪辑。" +
			"按设置自动执行或等待用户点「执行」（等待时也可以继续提交后面的批次）。没有先后关系的步骤由多个光标同时做，每一批可以单独撤销。" +
			"步骤可设 ref，后续步骤 args 里用 \"$ref\" 引用它产生的第一个片段 ID，\"$ref#1\" 第二个，\"$ref.track\" 轨道 ID；引用会自动成为依赖，也可以引用前面几批里的 ref。dependsOn 为之前步骤的下标（0 起）。" +
			"全部提交完再用 get_edit_plan_status 核对；某一批没有完成时，排在它后面的批次不会执行。",
			InputSchema: obj(map[string]any{
				"title": str("这一批做什么，如「第 1 场 · 镜头」"), "summary": str("一句话说明"), "continueFrom": str("接着哪一批做：上一批返回的 planId。不传时，同一个工具接连提交的自动接上"), "projectId": projectIDProp,
				"steps": arr(obj(map[string]any{"label": str("步骤名（显示在光标旁）"), "group": str("镜头 | 字幕 | 音频 | 调色 | 包装"), "ref": str("引用名"),
					"op": obj(map[string]any{"type": str("操作"), "args": anyObj("参数")}, "type"), "dependsOn": arr(intg("下标"), "依赖")}, "label", "op"), "步骤"),
			}, "title", "steps"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					Title        string      `json:"title"`
					Summary      string      `json:"summary"`
					ProjectID    string      `json:"projectId"`
					ContinueFrom string      `json:"continueFrom"`
					Steps        []*PlanStep `json:"steps"`
				}](args)
				p, err := e.SubmitMCPPlan(a.ProjectID, client, a.Title, a.Summary, a.ContinueFrom, a.Steps)
				if err != nil {
					return nil, err
				}
				hint := "已显示在花花剪辑中，等待用户点「执行」。后面的批次可以先继续提交，用户会一起确认"
				if p.Status != "pending" {
					hint = "已开始执行，不用等它做完，现在就可以提交下一批"
				}
				if len(a.Steps) > 16 {
					hint += "。这一批步骤偏多，下次拆小一点先提交，用户能更早看到"
				}
				return map[string]any{"planId": p.ID, "status": p.Status, "hint": hint}, nil
			}},
		{Name: "get_edit_plan_status", Title: "计划进度", Description: "查询剪辑计划状态与每一步结果。",
			InputSchema: obj(map[string]any{"planId": str("计划 ID"), "waitMs": intg("最多等待毫秒数（0-60000），等计划结束或状态变化")}, "planId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					PlanID string `json:"planId"`
					WaitMs int    `json:"waitMs"`
				}](args)
				if a.WaitMs > 60000 {
					a.WaitMs = 60000
				}
				deadline := time.Now().Add(time.Duration(a.WaitMs) * time.Millisecond)
				first, err := e.GetPlan(a.PlanID)
				if err != nil {
					return nil, err
				}
				admitted(ctx)
				defer e.toldStopped(a.PlanID)
				for time.Now().Before(deadline) {
					p, _ := e.GetPlan(a.PlanID)
					if p != nil && (p.Status == "done" || p.Status == "failed" || p.Status == "discarded" || p.Status == "stopped" || p.Status != first.Status) {
						return p, nil
					}
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(80 * time.Millisecond):
					}
				}
				return e.GetPlan(a.PlanID)
			}},
		{Name: "discard_edit_plan", Title: "放弃计划", Description: "放弃一个还没执行的计划。", InputSchema: obj(map[string]any{"planId": str("计划 ID")}, "planId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					PlanID string `json:"planId"`
				}](args)
				return map[string]any{"ok": true}, e.DiscardPlan(a.PlanID)
			}},
		{Name: "undo", Title: "撤销", Description: "撤销上一步。", InputSchema: obj(map[string]any{"projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ProjectID string `json:"projectId"`
				}](args)
				_, label, err := e.Undo(a.ProjectID, Actor{Kind: "mcp", Name: client})
				return map[string]any{"undone": label}, err
			}},
		{Name: "redo", Title: "重做", Description: "重做。", InputSchema: obj(map[string]any{"projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ProjectID string `json:"projectId"`
				}](args)
				_, label, err := e.Redo(a.ProjectID, Actor{Kind: "mcp", Name: client})
				return map[string]any{"redone": label}, err
			}},
		{Name: "list_local_services", Title: "本机能力", Description: "列出本机免费剪辑服务。", InputSchema: obj(map[string]any{}),
			run: func(ctx context.Context, e *Engine, client string, _ json.RawMessage) (any, error) {
				return e.AI.Catalog(false), nil
			}},
		{Name: "run_local_task", Title: "本机剪辑任务", Description: "仅运行本机服务。返回任务 ID，用 get_local_task 查询。", InputSchema: obj(map[string]any{"capability": str("能力 ID"), "serviceId": str("服务 ID"), "input": anyObj("输入，如 {clipIds:[...]}"), "projectId": projectIDProp}, "capability"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					Capability string          `json:"capability"`
					ServiceID  string          `json:"serviceId"`
					Input      json.RawMessage `json:"input"`
					ProjectID  string          `json:"projectId"`
				}](args)
				return e.AI.StartTask(a.ProjectID, a.Capability, a.ServiceID, a.Input)
			}},
		{Name: "get_local_task", Title: "本机进度", Description: "查询本机任务。", InputSchema: obj(map[string]any{"taskId": str("任务 ID")}, "taskId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					TaskID string `json:"taskId"`
				}](args)
				return e.AI.Task(a.TaskID)
			}},

		// ---------- 素材分析 / AI 粗剪 ----------
		{Name: "analyze_media", Title: "分析素材", Description: "分析素材：镜头分割、节拍（本机，免费）；装了本机语音识别时也在本机识别人声，免费。" +
			"已完成的步骤不重复做。waitMs 可等待到结束。结果用 get_media_analysis 读。",
			InputSchema: obj(map[string]any{"mediaIds": arr(str("素材 ID"), "不传 = 全部素材"), "waitMs": intg("最多等待毫秒数，0 = 立即返回"), "projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					MediaIDs  []string `json:"mediaIds"`
					Cloud     bool     `json:"cloud"`
					WaitMs    int      `json:"waitMs"`
					ProjectID string   `json:"projectId"`
				}](args)
				st, err := e.StartAnalysis(a.ProjectID, a.MediaIDs, a.Cloud)
				if err != nil || a.WaitMs <= 0 {
					return st, err
				}
				wctx, cancel := context.WithTimeout(ctx, time.Duration(min(a.WaitMs, 600000))*time.Millisecond)
				defer cancel()
				st, _ = e.WaitAnalysis(wctx, st.ProjectID)
				return st, nil
			}},
		{Name: "get_media_analysis", Title: "素材分析结果", Description: "读取素材分析结果：shots（镜头入出点、画面描述 desc、关键词 tags）、speech（人声分段与文字）、beats（节拍，微秒）。",
			InputSchema: obj(map[string]any{"mediaId": str("只看一个素材；不传 = 全部"), "projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					MediaID   string `json:"mediaId"`
					ProjectID string `json:"projectId"`
				}](args)
				st, err := e.Analysis(a.ProjectID)
				if err != nil || a.MediaID == "" {
					return st, err
				}
				for _, m := range st.Media {
					if m.MediaID == a.MediaID {
						return m, nil
					}
				}
				return nil, errors.New("素材不存在")
			}},
		{Name: "build_storyboard", Title: "生成分镜表", Description: "把剧本拆成分镜段落并为每段匹配素材（口播按台词对齐人声，空镜按画面描述），覆盖原分镜表。" +
			"script / template 不传用草稿里的；仅使用本机规则。之后可用 update_storyboard 修改，generate_local_cut 落到时间线。",
			InputSchema: obj(map[string]any{"script": str("剧本：一行一个镜头，可在【】里写画面提示"), "template": str("talk | sell | vlog | mix | drama | free"), "projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					BuildOptions
					ProjectID string `json:"projectId"`
				}](args)
				return e.BuildStoryboard(ctx, a.ProjectID, a.BuildOptions)
			}},
		{Name: "get_storyboard", Title: "读取分镜表", Description: "读取分镜表：rows[{id, text 台词, visual 画面要求, durUs, kind talk|broll, pick{mediaId,inUs,outUs}, alts}]、voice（空镜 AI 配音）、captions（字幕）、music（配乐素材）。",
			InputSchema: obj(map[string]any{"projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ProjectID string `json:"projectId"`
				}](args)
				return e.GetStoryboard(a.ProjectID)
			}},
		{Name: "update_storyboard", Title: "修改分镜表", Description: "整体替换分镜表（先 get_storyboard，改 rows / voice / captions / music 后传回）。手动换过镜头的行设 locked=true，重新匹配时保留。",
			InputSchema: obj(map[string]any{"storyboard": anyObj("完整分镜表"), "projectId": projectIDProp}, "storyboard"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					Storyboard Storyboard `json:"storyboard"`
					ProjectID  string     `json:"projectId"`
				}](args)
				return e.SaveStoryboard(a.ProjectID, &a.Storyboard)
			}},
		{Name: "generate_local_cut", Title: "生成粗剪", Description: "按分镜表生成粗剪：仅支持本地素材，请先关闭云端声音与 AI 配音。多光标把镜头、配音、配乐、字幕落到时间线（整组一次撤销）。返回剪辑计划，用 get_edit_plan_status 看进度。",
			InputSchema: obj(map[string]any{"cursors": intg("光标数 1-16，不传用设置"), "projectId": projectIDProp}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					GenerateOptions
					ProjectID string `json:"projectId"`
				}](args)
				plan, _, err := e.GenerateRoughCut(ctx, a.ProjectID, a.GenerateOptions)
				return plan, err
			}},

		// ---------- 导出 ----------
		{Name: "get_export_status", Title: "导出进度", Description: "查询导出任务（status: queued | running | done | failed | canceled，progress 0-1）。waitMs 可等待到结束。",
			InputSchema: obj(map[string]any{"exportId": str("导出任务 ID"), "waitMs": intg("最多等待毫秒数（0-120000），等到任务结束")}, "exportId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ExportID string `json:"exportId"`
					WaitMs   int    `json:"waitMs"`
				}](args)
				if a.WaitMs > 120000 {
					a.WaitMs = 120000
				}
				deadline := time.Now().Add(time.Duration(a.WaitMs) * time.Millisecond)
				for {
					j, err := e.Export.Get(a.ExportID)
					if err != nil || j.finished() || !time.Now().Before(deadline) {
						return j, err
					}
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(400 * time.Millisecond):
					}
				}
			}},
		{Name: "list_exports", Title: "导出队列", Description: "列出导出队列与历史（新的在前）。", InputSchema: obj(map[string]any{}),
			run: func(ctx context.Context, e *Engine, client string, _ json.RawMessage) (any, error) {
				return map[string]any{"exports": e.Export.List(), "defaultDir": e.exportDir(), "jianyingDir": e.JianyingRoot()}, nil
			}},
		{Name: "cancel_export", Title: "取消导出", Description: "取消排队中或正在进行的导出。", InputSchema: obj(map[string]any{"exportId": str("导出任务 ID")}, "exportId"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, _ := decode[struct {
					ExportID string `json:"exportId"`
				}](args)
				return map[string]bool{"ok": true}, e.Export.Cancel(a.ExportID)
			}},
		{Name: "extract_audio", Title: "提取声音", Description: "把素材或整条时间线（可指定范围）的声音导出为单声道 WAV，返回本机文件路径。用于识别字幕、文稿匹配：" +
			"拿到文件后用你自己的语音识别能力得到带时间的文字，再用 set_captions 写回（时间要加上 startUs 偏移）。",
			InputSchema: obj(map[string]any{"projectId": projectIDProp, "mediaId": str("素材 ID；不传则为整条时间线的混音"),
				"startUs": intg("起点（微秒）"), "endUs": intg("终点（微秒），不传到结尾"), "sampleRate": intg("采样率，默认 16000")}),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, err := decode[struct {
					ProjectID  string `json:"projectId"`
					MediaID    string `json:"mediaId"`
					StartUs    int64  `json:"startUs"`
					EndUs      int64  `json:"endUs"`
					SampleRate int    `json:"sampleRate"`
				}](args)
				if err != nil {
					return nil, err
				}
				path, dur, err := e.ExtractAudio(ctx, a.ProjectID, a.MediaID, a.StartUs, a.EndUs, a.SampleRate)
				if err != nil {
					return nil, err
				}
				return map[string]any{"path": path, "startUs": a.StartUs, "durationUs": dur, "sampleRate": firstPositive(a.SampleRate, 16000)}, nil
			}},
		{Name: "list_skills", Title: "剪辑方法", Description: "查看本次声音来源 soundMode、字幕 selectedSkill 和方法列表。choicePending 为真时等待用户确认两项，再用 get_skill 读取方法。",
			InputSchema: obj(map[string]any{}),
			run: func(ctx context.Context, e *Engine, client string, _ json.RawMessage) (any, error) {
				skill, mode, pending := e.mcpMethod()
				return map[string]any{"selectedSkill": skill, "soundMode": mode, "choicePending": pending, "skills": e.Skills.Methods(), "hint": "get_skill(name) 读取 SKILL.md；文中提到的其它文件用 get_skill(name, file) 读取；脚本在返回的 dir 目录下，用绝对路径运行", "captions": "字幕保持水平居中，除非用户明确要求换位置。中英两行同一中线，对字幕改 transform.x、align 或打 x 关键帧都不生效，左右滑动的动画会换成淡入淡出，返回里会说明，要避让画面就上下挪；只有用户亲口要求字幕放到侧边时，才在 args 里带 keepOffCenter=true"}, nil
			}},
		{Name: "get_skill", Title: "读取剪辑方法", Description: "读取一个 Skill 的说明（默认 SKILL.md）或其中的其它文本文件，并返回该 Skill 在本机的目录 dir 与文件清单。文中脚本路径相对于 dir。",
			InputSchema: obj(map[string]any{"name": str("Skill 名称，来自 list_skills"), "file": str("Skill 内的相对路径，默认 SKILL.md")}, "name"),
			run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
				a, err := decode[struct {
					Name string `json:"name"`
					File string `json:"file"`
				}](args)
				if err != nil {
					return nil, err
				}
				info, content, err := e.Skills.Get(a.Name, a.File)
				if err != nil {
					return nil, err
				}
				return map[string]any{"name": info.Name, "source": info.Source, "dir": info.Dir, "file": firstNonEmpty(a.File, "SKILL.md"), "files": info.Files, "content": content}, nil
			}},
	}
	return tools
}

func firstPositive(v ...int) int {
	for _, n := range v {
		if n > 0 {
			return n
		}
	}
	return 0
}

type imageContent struct {
	Data string
	MIME string
}

func (e *Engine) mcpMethod() (string, string, bool) {
	e.mu.Lock()
	mode, skill := e.Settings.SoundMode, e.Settings.EditingSkill
	e.mu.Unlock()
	if mode == "cloud" {
		mode = ""
	}
	if skill != e.EditingMethod() {
		skill = ""
	}
	return skill, mode, skill == "" || mode == ""
}

// MCPServer 处理 JSON-RPC。
type MCPServer struct {
	e        *Engine
	tools    []mcpTool
	index    map[string]*mcpTool
	mu       sync.Mutex
	replays  map[[32]byte]*mcpReplay
	sessions map[string]string // Mcp-Session-Id → 客户端名
}

func NewMCPServer(e *Engine) *MCPServer {
	s := &MCPServer{e: e, tools: mcpTools(), index: map[string]*mcpTool{}, sessions: map[string]string{}}
	for i := range s.tools {
		s.index[s.tools[i].Name] = &s.tools[i]
	}
	return s
}

func (s *MCPServer) ToolNames() []string {
	out := make([]string, len(s.tools))
	for i, t := range s.tools {
		out[i] = t.Name
	}
	return out
}

// Handle 处理一条 JSON-RPC 消息；通知返回 nil。
func (s *MCPServer) Handle(ctx context.Context, client string, req rpcReq) *rpcResp {
	isNotify := len(req.ID) == 0 || string(req.ID) == "null"
	ok := func(v any) *rpcResp { return &rpcResp{JSONRPC: "2.0", ID: req.ID, Result: v} }
	fail := func(code int, msg string) *rpcResp {
		return &rpcResp{JSONRPC: "2.0", ID: req.ID, Error: &rpcErr{Code: code, Message: msg}}
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ver := mcpProtocol
		for _, v := range mcpSupported {
			if v == p.ProtocolVersion {
				ver = v
			}
		}
		if p.ClientInfo.Name != "" {
			_, _, missing := s.e.mcpMethod()
			s.e.mu.Lock()
			prompt := missing && !s.e.methodPromptSent
			s.e.methodPromptSent = missing
			s.e.mu.Unlock()
			s.e.Hub.Publish(Event{Type: "mcp.client", Data: map[string]any{"name": p.ClientInfo.Name, "prompt": prompt}})
		}
		return ok(map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "huahua-cut", "title": "花花剪辑", "version": s.e.Version},
			"instructions":    "花花剪辑本机剪辑软件。连接时先调用 list_skills。若 choicePending=true，先问声音来源 local 本机音效库（免费）、lx 洛雪音乐（免费），再问单行字幕、中英双语或本地 Skill，等待用户一并确认。已确认则遵循 soundMode 和 selectedSkill，用 get_skill 读取全文。此版本仅支持本机 MCP 剪辑，禁止云端 AI 与扣费。仅编辑草稿，剪辑完成后由用户手动导出。先 get_editor_info / get_project 了解时间线，时间单位微秒。多步剪辑用 submit_edit_plan 边想边提交：按镜头、字幕、声音分小批，每批 4～12 步，想好一批就提交，不等上一批做完，也不要攒到最后一次提交，用户要看到剪辑过程。pending 时请用户到计划卡点「执行」，后面的批次可以继续提交，不要改用单步或批处理绕过审批。全部提交后用 get_edit_plan_status 核对完成状态。字幕保持水平居中，除非用户明确要求换位置。",
		})
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		return ok(map[string]any{})
	case "tools/list":
		list := make([]map[string]any, 0, len(s.tools))
		for _, t := range s.tools {
			list = append(list, map[string]any{"name": t.Name, "title": t.Title, "description": t.Description, "inputSchema": t.InputSchema})
		}
		return ok(map[string]any{"tools": list})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(-32602, "参数错误")
		}
		t, found := s.index[p.Name]
		if !found {
			return fail(-32602, "未知工具: "+p.Name)
		}
		if len(p.Arguments) == 0 {
			p.Arguments = json.RawMessage("{}")
		}
		s.e.Hub.Publish(Event{Type: "mcp.call", Data: map[string]any{"client": client, "tool": p.Name}})
		p.Arguments = s.e.pinArguments(t, client, p.Arguments)
		out, err := t.run(ctx, s.e, client, p.Arguments)
		if err != nil {
			return ok(map[string]any{"content": []map[string]any{{"type": "text", "text": "错误：" + err.Error()}}, "isError": true})
		}
		if parts, ok2 := out.(mcpContent); ok2 {
			return ok(map[string]any{"content": []map[string]any(parts)})
		}
		if img, isImg := out.(imageContent); isImg {
			return ok(map[string]any{"content": []map[string]any{{"type": "image", "data": img.Data, "mimeType": img.MIME}}})
		}
		b, _ := json.Marshal(out)
		res := map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}}
		var structured map[string]any
		if json.Unmarshal(b, &structured) == nil {
			res["structuredContent"] = structured
		}
		return ok(res)
	}
	if isNotify {
		return nil
	}
	return fail(-32601, "未知方法: "+req.Method)
}

// ServeHTTP 实现 Streamable HTTP 传输（单次 JSON 响应，不需要服务器主动推流）。
func (s *MCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// stdio 桥接：修改一排进队就先把响应头发回去，它好接着送下一个，几个修改才能同时演示
	ctx, early := r.Context(), false
	if r.Header.Get(bridgeHeader) != "" {
		ctx = context.WithValue(ctx, admittedKey{}, func() {
			if fl, ok := w.(http.Flusher); ok && !early {
				early = true
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				fl.Flush()
			}
		})
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	sid := r.Header.Get("Mcp-Session-Id")
	if sid == "" {
		sid = newID("mcp")
	}
	w.Header().Set("Mcp-Session-Id", sid)
	s.mu.Lock()
	client := s.sessions[sid]
	s.mu.Unlock()
	if client == "" {
		client = r.Header.Get("X-Client-Name")
	}
	if client == "" {
		client = "MCP"
	}
	remember := func(name string) {
		if name != "" && name != client {
			s.mu.Lock()
			if len(s.sessions) > 1000 {
				s.sessions = map[string]string{}
			}
			s.sessions[sid] = name
			s.mu.Unlock()
		}
	}
	trimmed := strings.TrimSpace(string(body))
	var out any
	if strings.HasPrefix(trimmed, "[") {
		var reqs []rpcReq
		if err := json.Unmarshal(body, &reqs); err != nil {
			writeJSON(w, 400, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32700, "解析失败"}})
			return
		}
		var resps []*rpcResp
		for _, rq := range reqs {
			name := clientName(rq, client)
			remember(name)
			if rp := s.handleSession(r.Context(), sid, name, rq); rp != nil {
				resps = append(resps, rp)
			}
		}
		if len(resps) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		out = resps
	} else {
		var rq rpcReq
		if err := json.Unmarshal(body, &rq); err != nil {
			writeJSON(w, 400, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32700, "解析失败"}})
			return
		}
		name := clientName(rq, client)
		remember(name)
		rp := s.handleSession(ctx, sid, name, rq)
		if early {
			_ = json.NewEncoder(w).Encode(rp)
			return
		}
		if rp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		out = rp
	}
	writeJSON(w, 200, out)
}

func clientName(rq rpcReq, fallback string) string {
	if rq.Method == "initialize" {
		var p struct {
			ClientInfo struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		if json.Unmarshal(rq.Params, &p) == nil && p.ClientInfo.Name != "" {
			return p.ClientInfo.Name
		}
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// ErrNoEngine：stdio 桥接找不到正在运行的花花剪辑。
var ErrNoEngine = errors.New("花花剪辑没有运行：请先打开花花剪辑")

// EngineInfo 写在数据目录的 engine.json，供 stdio 桥接和外部工具发现本机地址。
type EngineInfo struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

func (i EngineInfo) MCPURL() string { return fmt.Sprintf("%s/mcp", i.URL) }
