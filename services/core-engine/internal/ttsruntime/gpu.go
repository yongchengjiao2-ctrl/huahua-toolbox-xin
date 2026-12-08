package ttsruntime

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

// CleanLocalNetworkEnv strips all proxy environment variables (upper/lowercase) and sets
// loopback NO_PROXY + GRADIO_ANALYTICS_ENABLED=False, mirroring TtsLocalNetwork.cs.
func CleanLocalNetworkEnv(baseEnv []string) []string {
	if baseEnv == nil {
		baseEnv = os.Environ()
	}
	blocked := map[string]bool{
		"HTTP_PROXY":               true,
		"HTTPS_PROXY":              true,
		"ALL_PROXY":                true,
		"NO_PROXY":                 true,
		"GRADIO_ANALYTICS_ENABLED": true,
	}
	out := make([]string, 0, len(baseEnv)+3)
	for _, entry := range baseEnv {
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			continue
		}
		keyUpper := strings.ToUpper(strings.TrimSpace(entry[:eq]))
		if blocked[keyUpper] {
			continue
		}
		out = append(out, entry)
	}
	out = append(out,
		"NO_PROXY=127.0.0.1,localhost,::1",
		"no_proxy=127.0.0.1,localhost,::1",
		"GRADIO_ANALYTICS_ENABLED=False",
	)
	return out
}

// SetOrReplaceEnv updates or appends key=val in an env slice (case-insensitive key match on Windows).
func SetOrReplaceEnv(env []string, key, val string) []string {
	keyUpper := strings.ToUpper(strings.TrimSpace(key))
	for i, entry := range env {
		eq := strings.IndexByte(entry, '=')
		if eq > 0 && strings.ToUpper(entry[:eq]) == keyUpper {
			env[i] = key + "=" + val
			return env
		}
	}
	return append(env, key+"="+val)
}

// ProbeGPU executes nvidia-smi to obtain GPU model and total/used/free VRAM in MiB.
func ProbeGPU(ctx context.Context) GPUInfo {
	tCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tCtx, "nvidia-smi",
		"--query-gpu=name,memory.total,memory.used,memory.free",
		"--format=csv,noheader,nounits",
	)
	applyHiddenProcessAttrs(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return GPUInfo{
			Available:       false,
			LowVRAM:         true,
			RecommendedTTS2: "cpu",
			Reason:          "未检测到可用的 NVIDIA 独立显卡或 nvidia-smi，推荐 CPU 模式运行",
			ProbeError:      strings.TrimSpace(err.Error()),
		}
	}

	lines := strings.Split(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 4 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		totalMiB, err1 := strconv.Atoi(strings.TrimSpace(parts[1]))
		usedMiB, err2 := strconv.Atoi(strings.TrimSpace(parts[2]))
		freeMiB, err3 := strconv.Atoi(strings.TrimSpace(parts[3]))
		if err1 != nil || err2 != nil || err3 != nil || totalMiB <= 0 {
			continue
		}
		lowVRAM := totalMiB < LowVRAMThreshold
		rec := "cuda"
		reason := fmt.Sprintf("检测到 %s（%.1f GB 显存），支持 Index-TTS2 与 VoxCPM2 GPU 并行加速", name, float64(totalMiB)/1024.0)
		if lowVRAM {
			rec = "cpu"
			reason = fmt.Sprintf("检测到 %s（%.1f GB < 22 GB），当 Index-TTS2 占用显卡时自动让 VoxCPM2 走 CPU 并行，避免 OOM 爆显存", name, float64(totalMiB)/1024.0)
		}
		return GPUInfo{
			Available:       true,
			Name:            name,
			TotalMiB:        totalMiB,
			UsedMiB:         usedMiB,
			FreeMiB:         freeMiB,
			TotalGB:         math.Round(float64(totalMiB)/1024.0*10) / 10,
			UsedGB:          math.Round(float64(usedMiB)/1024.0*10) / 10,
			FreeGB:          math.Round(float64(freeMiB)/1024.0*10) / 10,
			LowVRAM:         lowVRAM,
			RecommendedTTS2: rec,
			Reason:          reason,
		}
	}

	return GPUInfo{
		Available:       false,
		LowVRAM:         true,
		RecommendedTTS2: "cpu",
		Reason:          "nvidia-smi 未返回有效显存数据，默认采用 CPU 兼容策略",
	}
}

// ResolveTTS2Device determines the --device flag for VoxCPM2 and whether TTS1 should be gracefully stopped first.
func ResolveTTS2Device(gpu GPUInfo, tts1Running bool, policy string) (device string, needStopTTS1 bool, note string) {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case PolicyForceCPU:
		return "cpu", false, "用户指定强制 CPU 模式（不占用显卡，可与 Index-TTS2 同时运行）"
	case PolicyForceGPU:
		if !gpu.Available {
			return "cpu", false, "未检测到 NVIDIA GPU，已安全回退到 CPU 模式"
		}
		if gpu.LowVRAM && tts1Running {
			return "cuda", true, fmt.Sprintf("强制 GPU 独占模式：检测到显存 %.1f GB 且 Index-TTS2 正在运行，将先优雅停止 Index-TTS2 释放显存", gpu.TotalGB)
		}
		return "cuda", false, fmt.Sprintf("强制 GPU 加速模式（%s）", gpu.Name)
	default: // PolicyAuto
		if !gpu.Available {
			return "cpu", false, "未检测到独立显卡，自动选择 CPU 模式"
		}
		if gpu.LowVRAM && tts1Running {
			return "cpu", false, fmt.Sprintf("显存协同策略：%s 总显存 %d MiB (< 22000 MiB) 且 Index-TTS2 运行中，VoxCPM2 自动使用 CPU 模式保持双服务同时在线", gpu.Name, gpu.TotalMiB)
		}
		if gpu.LowVRAM && gpu.FreeMiB > 0 && gpu.FreeMiB < 5500 {
			return "cpu", false, fmt.Sprintf("显存协同策略：当前空闲显存仅 %d MiB，VoxCPM2 自动使用 CPU 避免 OOM", gpu.FreeMiB)
		}
		return "cuda", false, fmt.Sprintf("显存充足（空闲 %.1f GB），VoxCPM2 自动启用 CUDA GPU 加速推理", gpu.FreeGB)
	}
}

// SelectLargestNonSystemDrive returns all fixed non-system drives sorted by free space descending,
// plus the best drive satisfying minFreeBytes (if any).
func SelectLargestNonSystemDrive(minFreeBytes int64) (drives []runtimehub.DriveSpaceInfo, best *runtimehub.DriveSpaceInfo) {
	drives = runtimehub.EnumerateNonSystemFixedDrives()
	sort.Slice(drives, func(i, j int) bool {
		return drives[i].FreeBytes > drives[j].FreeBytes
	})
	for i := range drives {
		if drives[i].FreeBytes >= minFreeBytes {
			cp := drives[i]
			return drives, &cp
		}
	}
	return drives, nil
}
