// Package speech 在用户电脑上识别人声：下载并管理识别程序和模型，把素材的声音变成带逐词时间的句子。
// 声音不离开这台电脑，不调用任何云端服务。
package speech

import (
	"runtime"
	"slices"
)

// 识别程序和模型来自 k2-fsa/sherpa-onnx 的发布页。大小和 SHA-256 与官方 checksum.txt 一致，
// 不对就不会装。许可证见 licenses 目录。
const (
	DefaultBase   = "https://github.com/k2-fsa/sherpa-onnx/releases/download"
	engineVersion = "2.0.4"
)

type packFile struct {
	Base string // 压缩包里的文件名
	Size int64
}

// Pack 是一个要下载的文件。Path 接在下载地址后面。
type Pack struct {
	ID       string
	Path     string
	Size     int64
	SHA256   string
	Files    []packFile // 只取出这些文件；为空表示下载的就是成品
	Unpacked int64
	Platform string // 只有识别程序分平台
}

const (
	packModel   = "sensevoice"
	packEnglish = "parakeet"
	packVAD     = "vad"
	packEngine  = "engine"
)

var models = []Pack{
	{ID: packModel, Path: "asr-models/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17.tar.bz2", Size: 163002883,
		SHA256: "7d1efa2138a65b0b488df37f8b89e3d91a60676e416f515b952358d83dfd347e",
		Files:  []packFile{{"model.int8.onnx", 239233841}, {"tokens.txt", 315894}}},
	{ID: packVAD, Path: "asr-models/silero_vad.onnx", Size: 643854,
		SHA256: "9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6"},
	{ID: packEnglish, Path: "asr-models/sherpa-onnx-nemo-parakeet-tdt-0.6b-v2-int8.tar.bz2", Size: 482423982,
		SHA256: "32138e576b4f074155bb3c51f3a7c242c741948b5fce2c6e670cfbf43ccd4775",
		Files:  []packFile{{"encoder.int8.onnx", 42502569}, {"encoder.int8.weights", 609820416}, {"decoder.int8.onnx", 7257753}, {"joiner.int8.onnx", 1739080}, {"tokens.txt", 9384}}},
}

// Prior Parakeet releases stored the weights in the encoder. Keep signed-off
// offline archives and installed copies usable without a 482 MB redownload.
var previousEnglish = Pack{ID: packEnglish, Path: "asr-models/sherpa-onnx-nemo-parakeet-tdt-0.6b-v2-int8.tar.bz2", Size: 482440461,
	SHA256: "6fc4426b54aa549a0019b8a75b8dea59164e71790a37ac56a045ad57f915f714",
	Files:  []packFile{{"encoder.int8.onnx", 652282309}, {"decoder.int8.onnx", 7257753}, {"joiner.int8.onnx", 1739080}, {"tokens.txt", 9384}}}

var engines = []Pack{
	{Platform: "windows/amd64", Path: "v2.0.4/sherpa-onnx-v2.0.4-win-x64-shared-MT-Release-no-tts.tar.bz2", Size: 32427158,
		SHA256: "156c0bc9d11c2e487988af145b1884e52b407930e4fbe5f0ff16fb65c7a639a8",
		Files:  []packFile{{"sherpa-onnx-offline.exe", 3924480}, {"sherpa-onnx-vad.exe", 1317888}, {"onnxruntime.dll", 17799168}, {"onnxruntime_providers_shared.dll", 104960}}},
	{Platform: "darwin", Path: "v2.0.4/sherpa-onnx-v2.0.4-osx-universal2-shared-no-tts.tar.bz2", Size: 63946322,
		SHA256: "45b7e718e7cc33421b1f19351578b8fbe74badc7672e58eb1f61314254c93a0d",
		Files:  []packFile{{"sherpa-onnx-offline", 9578704}, {"sherpa-onnx-vad", 2153680}, {"libonnxruntime.dylib", 61117136}}},
	{Platform: "linux/amd64", Path: "v2.0.4/sherpa-onnx-v2.0.4-linux-x64-shared-no-tts.tar.bz2", Size: 41877951,
		SHA256: "cfcec5d93bf52bd3d4653fe766a6cf6018ca2986563a4245617b9353c1eb1327",
		Files:  []packFile{{"sherpa-onnx-offline", 5313432}, {"sherpa-onnx-vad", 1249216}, {"libonnxruntime.so", 27026609}}},
}

func init() {
	for _, f := range previousEnglish.Files {
		previousEnglish.Unpacked += f.Size
	}
	for _, list := range [][]Pack{models, engines} {
		for i := range list {
			p := &list[i]
			if p.ID == "" {
				p.ID = packEngine
			}
			if len(p.Files) == 0 {
				p.Unpacked = p.Size
			}
			for _, f := range p.Files {
				p.Unpacked += f.Size
			}
		}
	}
}

func engineFor(platform string) (Pack, bool) {
	for _, p := range engines {
		if p.Platform == platform || p.Platform == "darwin" && (platform == "darwin/amd64" || platform == "darwin/arm64") ||
			p.Platform == "windows/amd64" && platform == "windows/arm64" { // Windows on ARM 可以运行 x64 程序
			return p, true
		}
	}
	return Pack{}, false
}

// Packs 列出一个平台要的文件。english 为真时包含可选的英文增强模型。
func Packs(platform string, english bool) ([]Pack, bool) {
	eng, ok := engineFor(platform)
	if !ok {
		return nil, false
	}
	out := []Pack{eng}
	for _, m := range models {
		if m.ID != packEnglish || english {
			out = append(out, m)
		}
	}
	return out, true
}

// ThisPlatform 是正在运行的平台。
func ThisPlatform() string { return runtime.GOOS + "/" + runtime.GOARCH }

func packBySum(sum string) (Pack, bool) {
	all := importablePacks()
	i := slices.IndexFunc(all, func(p Pack) bool { return p.SHA256 == sum })
	if i < 0 {
		return Pack{}, false
	}
	return all[i], true
}

func importablePacks() []Pack {
	return append(append(slices.Clone(engines), models...), previousEnglish)
}
