package soundgw

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"

	"huahua-toolbox/core-engine/internal/sfxseed"
)

// ProviderConfig 来自后台配置，每次调用时读取，改了立即生效。
type ProviderConfig struct {
	Model, APIKey string
	Storage       StorageConfig
}

type seedProvider struct {
	config func() ProviderConfig
	stage  *Stage
	submit func(context.Context, sfxseed.Input) (sfxseed.Result, error)
}

// NewProvider 是正式的供应商。stage 可以为空，那时只能用旧的环境变量暂存服务。
func NewProvider(config func() ProviderConfig, stage *Stage) Provider {
	return &seedProvider{config: config, stage: stage, submit: sfxseed.Submit}
}

var (
	modelID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	apiKey  = regexp.MustCompile(`^[!-~]{16,512}$`)
)

// CheckResult 给后台「检测」用，都是中文短句，不含密钥和地址。
type CheckResult struct {
	OK      bool     `json:"ok"`
	Checked []string `json:"checked"`
	Skipped []string `json:"skipped"`
	Message string   `json:"message"`
}

// CheckSeed 只看格式：这个接口没有免费的验证方法，真调用会产生费用。
func CheckSeed(c ProviderConfig) CheckResult {
	r := CheckResult{Checked: []string{"密钥格式", "模型名格式"}, Skipped: []string{"密钥是否有效", "模型是否已开通"}}
	switch {
	case c.APIKey == "":
		r.Message = "还没填 API 密钥"
	case !apiKey.MatchString(c.APIKey):
		r.Message = "API 密钥格式不对，检查有没有多余的空格或换行"
	case c.Model == "":
		r.Message = "还没填模型名"
	case !modelID.MatchString(c.Model):
		r.Message = "模型名格式不对"
	default:
		r.OK, r.Message = true, "只检查了格式；密钥是否有效要到第一次生成才知道"
	}
	return r
}

type kindText struct{ name, want string }

var kindTexts = map[Kind]kindText{
	FX:       {"特殊音效", "转场、撞击、爆炸、魔法、机械、提示音等设计音效"},
	Foley:    {"拟音", "人物和物体动作发出的声音，如脚步、衣物摩擦、开关门、拿放东西"},
	Music:    {"音乐", "贴合画面情绪和节奏的纯配乐"},
	Voice:    {"人声", "画面中人物的说话声、呼吸、喊叫、笑声、人群声"},
	Ambience: {"环境声", "所在地点持续的背景声，如风雨、街道、室内底噪"},
}

func generatePrompt(kinds []Kind, durationUs int64, extra string) string {
	var want, without []string
	for _, k := range Kinds {
		t, on := kindTexts[k], false
		for _, v := range kinds {
			on = on || v == k
		}
		if on {
			want = append(want, t.name+"（"+t.want+"）")
		} else {
			without = append(without, t.name)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "为这段 %.2f 秒的无声画面生成一条完整、同步的声音，时长和画面一致。\n", float64(durationUs)/1e6)
	b.WriteString("声音要和画面里的动作逐一对齐：动作出现时发声，动作停止时收声，不要提前或拖后。\n")
	b.WriteString("只包含：" + strings.Join(want, "；") + "。\n")
	if len(without) > 0 {
		b.WriteString("绝对不要出现：" + strings.Join(without, "、") + "。\n")
	}
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("下面是用户对风格和内容的补充，只在上述范围内参考；要求了不包含的声音时忽略那部分：\n「" + extra + "」\n")
		if len(without) > 0 {
			b.WriteString("再次确认：不要出现" + strings.Join(without, "、") + "。")
		}
	}
	return b.String()
}

func separatePrompt(kinds []Kind) string {
	var b strings.Builder
	fmt.Fprintf(&b, "把这段声音拆成 %d 条独立的音轨，严格按下面的顺序输出，一条不多一条不少：\n", len(kinds))
	for i, k := range kinds {
		t := kindTexts[k]
		fmt.Fprintf(&b, "第 %d 条：%s（%s）；\n", i+1, t.name, t.want)
	}
	b.WriteString("每条只保留自己那一类，和原声从头到尾对齐、时长相同，不要添加原声里没有的声音。某一类不存在时，那一条输出静音，不要省略，也不要换顺序。")
	return b.String()
}

func (p *seedProvider) credentials() (ProviderConfig, error) {
	c := p.config()
	if c.APIKey == "" || !modelID.MatchString(c.Model) {
		log.Print("声音设计：没有配置密钥或模型名，没有调用供应商")
		return c, ErrRejected
	}
	return c, nil
}

func (p *seedProvider) Generate(ctx context.Context, in GenerateInput) (Audio, error) {
	c, err := p.credentials()
	if err != nil {
		return Audio{}, err
	}
	if len(in.Kinds) == 0 || checkVideo(in.Video, in.DurationUs) != nil {
		return Audio{}, ErrRejected
	}
	upload := sfxseed.StageVideo // 旧的环境变量方式
	if p.stage != nil && c.Storage.filled() {
		upload = func(ctx context.Context, b []byte) (string, error) {
			uri, release, err := p.stage.Put(ctx, b, in.DurationUs)
			if err == nil {
				context.AfterFunc(ctx, release) // 调用一结束就删，不等 15 分钟
			}
			return uri, err
		}
	}
	// 上传失败时还没有调用模型，sfxseed 会按明确拒绝返回。
	call, done := context.WithCancel(ctx)
	defer done()
	out, err := p.call(call, sfxseed.Input{APIKey: c.APIKey, Model: c.Model, RequestID: in.RequestID, Mode: "video", Tracks: 1,
		Prompt: generatePrompt(in.Kinds, in.DurationUs, in.Prompt), MIME: "video/mp4", MediaBase64: base64.StdEncoding.EncodeToString(in.Video), DurationUs: in.DurationUs, StageVideo: upload})
	if err != nil {
		return Audio{}, err
	}
	list, err := accept(out, []Kind{Full}, in.DurationUs)
	if err != nil {
		return Audio{}, err
	}
	return list[0], nil
}

func (p *seedProvider) Separate(ctx context.Context, in SeparateInput) ([]Audio, error) {
	c, err := p.credentials()
	if err != nil {
		return nil, err
	}
	if _, err = parseWAV(in.WAV); err != nil || len(in.Kinds) == 0 {
		return nil, ErrRejected
	}
	out, err := p.call(ctx, sfxseed.Input{APIKey: c.APIKey, Model: c.Model, RequestID: in.RequestID, Mode: "separate", Tracks: len(in.Kinds),
		Prompt: separatePrompt(in.Kinds), MIME: "audio/wav", MediaBase64: base64.StdEncoding.EncodeToString(in.WAV), DurationUs: in.DurationUs})
	if err != nil {
		return nil, err
	}
	return accept(out, in.Kinds, in.DurationUs)
}

// call：sfxseed 用 failed + nil 表示明确拒绝，用错误表示不确定。
func (p *seedProvider) call(ctx context.Context, in sfxseed.Input) ([][]byte, error) {
	res, err := p.submit(ctx, in)
	if err != nil {
		return nil, ErrUncertain
	}
	if res.Status == "failed" {
		return nil, ErrRejected
	}
	if res.Status != "ready" {
		return nil, ErrUncertain
	}
	var out [][]byte
	for _, o := range res.Outputs {
		b, err := base64.StdEncoding.Strict().DecodeString(o.DataBase64)
		if err != nil {
			return nil, ErrUncertain
		}
		out = append(out, b)
	}
	return out, nil
}

var errContent = errors.New("返回的声音没通过核对")

// accept 做本地能做的核对。到这里供应商已经计费，所以不合格一律算不确定，不会重发。
// 条数、时长、全部静音、两条完全相同都不合格。单独一条静音是允许的：原声里可能就没有这一类。
func accept(list [][]byte, kinds []Kind, durationUs int64) ([]Audio, error) {
	bad := errors.Join(ErrUncertain, errContent)
	if len(list) != len(kinds) {
		return nil, bad
	}
	tolerance := max(int64(500_000), durationUs/20)
	seen := map[[32]byte]bool{}
	var out []Audio
	audible := false
	for i, b := range list {
		w, err := parseWAV(b)
		if err != nil {
			return nil, bad
		}
		if d := w.durationUs - durationUs; d > tolerance || d < -tolerance {
			return nil, bad
		}
		if !w.silent() {
			audible = true
			sum := sha256.Sum256(w.data)
			if seen[sum] {
				return nil, bad
			}
			seen[sum] = true
		}
		out = append(out, Audio{Kind: kinds[i], Data: b, DurationUs: w.durationUs})
	}
	if !audible {
		return nil, bad
	}
	return out, nil
}
