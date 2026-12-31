package main

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const guiVersion = "1.6.0"

// configPathForBase returns the client config path shown to the user and
// passed to the CLI.
func configPathForBase(baseDir string) string {
	return filepath.Join(baseDir, configFileName)
}

// interactiveNotice extracts a short, user-actionable hint (verification code,
// confirmation prompt, pair_hint, approval request) from a CLI log line. The
// GUI shows the last such hint in the status card while connecting so the
// interactive prompt is visible even if the console window is behind the GUI.
func interactiveNotice(line string) string {
	line = strings.TrimRight(line, "\r\n")
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	// Strip the log prefix: "wvtun: 2026/12/31 22:00:00 message".
	if idx := strings.Index(line, "wvtun: "); idx >= 0 {
		line = line[idx+len("wvtun: "):]
		fields := strings.Fields(line)
		if len(fields) >= 3 && strings.Count(fields[0], "/") == 2 && strings.Count(fields[1], ":") >= 2 {
			line = strings.TrimSpace(strings.TrimPrefix(line, fields[0]+" "+fields[1]))
		}
	}
	lower := strings.ToLower(line)
	for _, key := range []string{"pair_hint", "pair_code", "验证码", "need_confirm", "批准", "确认", "请输入", "账号", "密码", "审批"} {
		if strings.Contains(lower, key) || strings.Contains(line, key) {
			if utf8.RuneCountInString(line) > 96 {
				runes := []rune(line)
				line = string(runes[:96]) + "…"
			}
			return line
		}
	}
	return ""
}
