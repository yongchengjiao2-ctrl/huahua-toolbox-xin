package editing

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Ask the offline Windows tokenizer for word boundaries in one batch.
// Script text is plain stdin data, never interpolated into the command.
func init() {
	captionTokens = windowsCaptionTokens
}
func windowsCaptionTokens(lines []string) [][]string {
	const tokenize = `$ErrorActionPreference='Stop'
[Console]::InputEncoding=[Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
$seg=[Windows.Data.Text.WordsSegmenter,Windows.Data.Text,ContentType=WindowsRuntime]::new('zh-CN')
while ($null -ne ($line=[Console]::ReadLine())) {
 [Console]::WriteLine((($seg.GetTokens($line) | ForEach-Object {$_.Text}) -join ' '))
}`
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if !filepath.IsAbs(exe) {
		return nil
	}
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command", tokenize)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	data, err := cmd.Output()
	if err != nil {
		return nil
	}
	rows := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(rows) != len(lines) {
		return nil
	}
	out := make([][]string, len(rows))
	for i, row := range rows {
		tokens := strings.Fields(row)
		if strings.Join(tokens, "") == lines[i] {
			out[i] = tokens
		}
	}
	return out
}
